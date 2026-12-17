package main

import (
	"context"
	"embed"
	"log"
	"time"

	"azursql/internal/app"
	"azursql/internal/config"
	"azursql/internal/crypto"
	"azursql/internal/oracle"
	"azursql/internal/services"
	"azursql/internal/storage"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	paths, err := config.ResolvePaths("")
	if err != nil {
		log.Fatalf("resolve portable paths: %v", err)
	}

	prot, err := crypto.NewProtector(paths.DataDir)
	if err != nil {
		log.Fatalf("init credential protector: %v", err)
	}

	db, err := storage.Open(paths.DBPath)
	if err != nil {
		log.Fatalf("open sqlite db: %v", err)
	}
	defer db.Close()

	repo := storage.NewConnectionRepo(db, prot)
	browserRepo := storage.NewBrowserRepo(db)
	metadataRepo := storage.NewMetadataRepo(db)
	settings, err := repo.GetSettings()
	if err != nil {
		settings = config.DefaultSettings()
	}

	emitter := app.NewWailsEmitter()
	drv := oracle.NewGoOraDriver()
	sessMgr := oracle.NewSessionManager(drv, emitter)
	sessMgr.SetMode(oracle.SessionMode(settings.SessionMode))
	sessMgr.SetKeepAlive(time.Duration(settings.KeepAliveSeconds) * time.Second)

	querySvc := services.NewQueryService(sessMgr, emitter)
	browserSvc := services.NewBrowserService(sessMgr)
	programSvc := services.NewProgramService(sessMgr, emitter)
	metadataSvc := services.NewMetadataService(sessMgr, metadataRepo)

	connAPI := app.NewConnectionAPI(paths, repo, drv, sessMgr)
	connAPI.SetOnTabDisconnect(func(tabID string) {
		querySvc.CancelTab(tabID)
		querySvc.CloseTabCursors(tabID)
		programSvc.CancelInvalidCompile(tabID)
	})
	queryAPI := app.NewQueryAPI(querySvc)
	browserAPI := app.NewBrowserAPI(browserSvc, browserRepo)
	programAPI := app.NewProgramAPI(paths, repo, drv, programSvc, metadataSvc)

	if err := wails.Run(&options.App{
		Title:     "AzurSQL",
		Width:     1280,
		Height:    800,
		MinWidth:  900,
		MinHeight: 600,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup: func(ctx context.Context) {
			emitter.SetContext(ctx)
			connAPI.SetContext(ctx)
			queryAPI.SetContext(ctx)
			browserAPI.SetContext(ctx)
			programAPI.SetContext(ctx)
			sessMgr.Start()
		},
		OnShutdown: func(ctx context.Context) {
			sessMgr.Stop()
		},
		Bind: []interface{}{
			connAPI,
			queryAPI,
			browserAPI,
			programAPI,
		},
	}); err != nil {
		log.Fatalf("wails run error: %v", err)
	}
}
