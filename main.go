package main

import (
	"context"
	"embed"
	"flag"
	"io"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"sync/atomic"
	"time"

	"azursql/internal/app"
	"azursql/internal/applog"
	"azursql/internal/config"
	"azursql/internal/crypto"
	"azursql/internal/oracle"
	"azursql/internal/pipeline"
	"azursql/internal/pluginhost"
	"azursql/internal/services"
	"azursql/internal/storage"
	"azursql/internal/updater"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	bootStart := time.Now()
	pprofAddr := flag.String("pprof", "", "Optional loopback address for net/http/pprof diagnostics (e.g. 127.0.0.1:6060)")
	flag.Parse()

	var startupFiles []string
	for _, arg := range flag.Args() {
		p := strings.TrimSpace(arg)
		if p == "" {
			continue
		}
		info, statErr := os.Stat(p)
		if statErr != nil || info.IsDir() {
			continue
		}
		if abs, absErr := filepath.Abs(p); absErr == nil {
			p = abs
		}
		startupFiles = append(startupFiles, p)
	}

	if *pprofAddr != "" {
		go func(addr string) {
			log.Printf("AzurSQL pprof diagnostics listening on http://%s/debug/pprof/", addr)
			if err := http.ListenAndServe(addr, nil); err != nil {
				log.Printf("pprof server stopped: %v", err)
			}
		}(*pprofAddr)
	}

	paths, err := config.ResolvePaths("")
	if err != nil {
		log.Fatalf("resolve portable paths: %v", err)
	}
	if exePath, exeErr := os.Executable(); exeErr == nil {
		updater.CleanupOldExecutable(exePath)
	}
	updater.CleanupPluginArtifacts(paths.PluginsDir)

	if fileLog, logErr := applog.Init(paths.LogDir); logErr == nil {
		defer applog.Close()
		log.SetOutput(io.MultiWriter(os.Stderr, fileLog))
		applog.Info("APP", "AzurSQL v%s started pid=%d os=%s/%s exeDir=%s dataDir=%s logFile=%s",
			config.AppVersion, os.Getpid(), stdruntime.GOOS, stdruntime.GOARCH, paths.ExeDir, paths.DataDir, fileLog.CurrentFilePath())
	} else {
		log.Printf("file logger init warning: %v", logErr)
	}
	defer func() {
		if r := recover(); r != nil {
			applog.LogPanic("main", r)
			applog.Close()
			panic(r)
		}
	}()

	prot, err := crypto.NewProtector(paths.DataDir)
	if err != nil {
		log.Fatalf("init credential protector: %v", err)
	}

	db, err := storage.Open(paths.DBPath)
	if err != nil {
		log.Fatalf("open sqlite db: %v", err)
	}
	defer db.Close()
	applog.Info("PERF", "storage.Open elapsedMs=%d", time.Since(bootStart).Milliseconds())

	repo := storage.NewConnectionRepo(db, prot)
	browserRepo := storage.NewBrowserRepo(db)
	metadataRepo := storage.NewMetadataRepo(db)
	testRepo := storage.NewTestRepo(db)
	toolsRepo := storage.NewToolsRepo(db)
	settings, err := repo.GetSettings()
	if err != nil {
		settings = config.DefaultSettings()
	}

	emitter := app.NewWailsEmitter()
	drv := oracle.NewGoOraDriver()
	sessMgr := oracle.NewSessionManager(drv, emitter)

	var (
		histStore      atomic.Bool
		histStoreErrs  atomic.Bool
		histMaxEntries atomic.Int64
	)

	querySvc := services.NewQueryService(sessMgr, emitter)
	querySvc.SetHistoryRecorder(func(profileID int64, profileName, username, dbName, sqlText string, elapsedMs int64, status, errMsg, rowsInfo string) {
		if !histStore.Load() {
			return
		}
		if status == "ERROR" && !histStoreErrs.Load() {
			return
		}
		_, _ = toolsRepo.AddHistoryEntry(storage.QueryHistoryEntry{
			ProfileID:    profileID,
			ProfileName:  profileName,
			Username:     username,
			DatabaseName: dbName,
			SQLText:      sqlText,
			ElapsedMs:    elapsedMs,
			Status:       status,
			ErrorMsg:     errMsg,
			RowsInfo:     rowsInfo,
		})
		if maxEntries := int(histMaxEntries.Load()); maxEntries > 0 {
			_ = toolsRepo.TrimHistory(maxEntries)
		}
	})
	browserSvc := services.NewBrowserService(sessMgr)
	programSvc := services.NewProgramService(sessMgr, emitter)
	metadataSvc := services.NewMetadataService(sessMgr, metadataRepo)
	testSvc := services.NewTestService(sessMgr, testRepo)
	planSvc := services.NewPlanService(sessMgr, testRepo)
	searchSvc := services.NewSearchService(drv, sessMgr, emitter)
	monitorSvc := services.NewMonitorService(sessMgr)
	importSvc := services.NewImportService(sessMgr, emitter)

	applyRuntimeSettings := func(s config.AppSettings) {
		sessMgr.SetMode(oracle.SessionMode(s.SessionMode))
		sessMgr.SetKeepAlive(time.Duration(s.KeepAliveSeconds) * time.Second)
		sessMgr.SetSessionInitSQL(s.SessionInitSQL)
		querySvc.SetForUpdateLockMode(s.ForUpdateLockMode)
		querySvc.SetQueryTimeoutSeconds(s.QueryTimeoutSeconds)
		querySvc.SetDBMSOutputBufferSize(s.DbmsOutputBufferSize)
		browserSvc.SetUseDBAViews(s.UseDBAViews)
		metadataSvc.SetUseDBAViews(s.UseDBAViews)
		histStore.Store(s.StoreQueryHistory)
		histStoreErrs.Store(s.HistoryStoreErrors)
		histMaxEntries.Store(int64(s.HistoryMaxEntries))
		if s.StoreQueryHistory && s.HistoryMaxEntries > 0 {
			maxEntries := s.HistoryMaxEntries
			go func() {
				_ = toolsRepo.TrimHistory(maxEntries)
			}()
		}
	}
	applyRuntimeSettings(settings)

	connAPI := app.NewConnectionAPI(paths, repo, drv, sessMgr, querySvc)
	connAPI.SetOnApplySettings(applyRuntimeSettings)
	connAPI.SetOnTabDisconnect(func(tabID string) {
		querySvc.CancelTab(tabID)
		querySvc.CloseTabCursors(tabID)
		programSvc.CancelInvalidCompile(tabID)
		testSvc.CancelTab(tabID)
		searchSvc.CancelTab(tabID)
		importSvc.CancelTab(tabID)
	})
	queryAPI := app.NewQueryAPI(querySvc, repo, paths.DataDir)
	browserAPI := app.NewBrowserAPI(browserSvc, browserRepo)
	programAPI := app.NewProgramAPI(paths, repo, drv, programSvc, metadataSvc)
	if len(startupFiles) > 0 {
		programAPI.SetStartupFiles(startupFiles)
	}
	testAPI := app.NewTestAPI(testSvc, planSvc)
	toolsAPI := app.NewToolsAPI(searchSvc, monitorSvc, toolsRepo)
	pluginMgr := pluginhost.NewManager(paths.PluginsDir, paths.DataDir)
	pluginAPI := app.NewPluginAPI(pluginMgr, querySvc)
	pipelineStore := pipeline.NewStore(filepath.Join(paths.DataDir, "pipelines"))
	pipelineAPI := app.NewPipelineAPI(pipelineStore, repo, paths.DataDir)
	importAPI := app.NewImportAPI(importSvc)
	updaterAPI := app.NewUpdaterAPI(paths, repo)
	updaterAPI.SetBeforeApply(pluginMgr.StopNativeWebHosts)

	if err := wails.Run(&options.App{
		Title:            "AzurSQL",
		Width:            1120,
		Height:           700,
		MinWidth:         900,
		MinHeight:        600,
		Frameless:        true,
		WindowStartState: options.Maximised,
		BackgroundColour: &options.RGBA{R: 0x1F, G: 0x30, B: 0x33, A: 255},
		Windows: &windows.Options{
			Theme:                           windows.Dark,
			DisableFramelessWindowDecorations: false,
			CustomTheme: &windows.ThemeSettings{
				DarkModeBorder:         windows.RGB(0x17, 0x24, 0x27),
				DarkModeBorderInactive: windows.RGB(0x13, 0x1E, 0x20),
			},
		},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
		},
		OnStartup: func(ctx context.Context) {
			emitter.SetContext(ctx)
			connAPI.SetContext(ctx)
			queryAPI.SetContext(ctx)
			browserAPI.SetContext(ctx)
			programAPI.SetContext(ctx)
			testAPI.SetContext(ctx)
			toolsAPI.SetContext(ctx)
			pluginAPI.SetContext(ctx)
			pipelineAPI.SetContext(ctx)
			importAPI.SetContext(ctx)
			updaterAPI.SetContext(ctx)
			sessMgr.Start()
			applog.Info("PERF", "OnStartup elapsedMs=%d", time.Since(bootStart).Milliseconds())

			runtime.OnFileDrop(ctx, func(x, y int, dropped []string) {
				if len(dropped) > 0 {
					emitter.Emit("app:file-dropped", dropped)
				}
			})
		},
		OnBeforeClose: func(ctx context.Context) (prevent bool) {
			if updaterAPI.IsRestarting() {
				return false
			}
			hasTx := sessMgr.HasDirtyTransactions()
			dirtyCount := connAPI.DirtyEditorCount()
			if !hasTx && dirtyCount == 0 {
				return false
			}
			msg := "You have"
			if dirtyCount > 0 {
				msg += " unsaved editor changes"
			}
			if dirtyCount > 0 && hasTx {
				msg += " and"
			}
			if hasTx {
				msg += " uncommitted Oracle transactions (F10 Commit / Shift+F10 Rollback)"
			}
			msg += ".\n\nAre you sure you want to exit AzurSQL?"
			choice, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
				Type:          runtime.QuestionDialog,
				Title:         "Confirm Exit — AzurSQL",
				Message:       msg,
				Buttons:       []string{"Yes", "No"},
				DefaultButton: "No",
				CancelButton:  "No",
			})
			if err != nil {
				return false
			}
			return choice != "Yes"
		},
		OnShutdown: func(ctx context.Context) {
			applog.Info("APP", "AzurSQL shutting down")
			go func() {
				time.Sleep(4 * time.Second)
				os.Exit(0)
			}()
			querySvc.CloseAll()
			for _, s := range sessMgr.ListTabSessions() {
				programSvc.CancelInvalidCompile(s.TabID)
				testSvc.CancelTab(s.TabID)
				searchSvc.CancelTab(s.TabID)
				importSvc.CancelTab(s.TabID)
			}
			sessMgr.Stop()
			pluginMgr.Close()
			_ = db.Close()
			applog.Close()
		},
		Bind: []interface{}{
			connAPI,
			queryAPI,
			browserAPI,
			programAPI,
			testAPI,
			toolsAPI,
			pluginAPI,
			pipelineAPI,
			importAPI,
			updaterAPI,
		},
	}); err != nil {
		log.Fatalf("wails run error: %v", err)
	}
	os.Exit(0)
}
