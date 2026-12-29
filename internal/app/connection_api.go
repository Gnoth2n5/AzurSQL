package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	stdruntime "runtime"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"azursql/internal/applog"
	"azursql/internal/config"
	"azursql/internal/oracle"
	"azursql/internal/oracle/tns"
	"azursql/internal/services"
	"azursql/internal/storage"
	"azursql/internal/sysmem"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type AppInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	DataDir string `json:"dataDir"`
	DBPath  string `json:"dbPath"`
	ExeDir  string `json:"exeDir"`
	LogDir  string `json:"logDir"`
	LogFile string `json:"logFile"`
}

type TestResult struct {
	OK        bool   `json:"ok"`
	SID       string `json:"sid"`
	LatencyMs int64  `json:"latencyMs"`
	Message   string `json:"message"`
}

type TNSDiscovery struct {
	Files   []string       `json:"files"`
	Entries []tns.TNSEntry `json:"entries"`
	Active  string         `json:"activeFile"`
}

// ConnectionAPI is the Wails-bound facade for connection profiles, TNS discovery,
// settings, and stateful tab Oracle sessions.
type ConnectionAPI struct {
	ctx             context.Context
	paths           config.Paths
	repo            *storage.ConnectionRepo
	driver          oracle.Driver
	sessions        *oracle.SessionManager
	query           *services.QueryService
	onTabDisconnect func(tabID string)
	onApplySettings func(config.AppSettings)
	dirtyEditors    atomic.Int32
}

func NewConnectionAPI(
	paths config.Paths,
	repo *storage.ConnectionRepo,
	driver oracle.Driver,
	sessions *oracle.SessionManager,
	query *services.QueryService,
) *ConnectionAPI {
	return &ConnectionAPI{
		paths:    paths,
		repo:     repo,
		driver:   driver,
		sessions: sessions,
		query:    query,
	}
}

func (a *ConnectionAPI) SetOnApplySettings(fn func(config.AppSettings)) {
	a.onApplySettings = fn
}

func (a *ConnectionAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *ConnectionAPI) GetAppInfo() AppInfo {
	return AppInfo{
		Name:    "AzurSQL",
		Version: "1.6.0",
		DataDir: a.paths.DataDir,
		DBPath:  a.paths.DBPath,
		ExeDir:  a.paths.ExeDir,
		LogDir:  a.paths.LogDir,
		LogFile: a.GetLogFilePath(),
	}
}

func (a *ConnectionAPI) LogClientEvent(level, source, message, detail string) {
	applog.LogClient(level, source, message, detail)
}

func (a *ConnectionAPI) GetLogFilePath() string {
	if p := applog.CurrentFilePath(); p != "" {
		return p
	}
	return filepath.Join(a.paths.LogDir, fmt.Sprintf("azursql-%s.txt", time.Now().Format("2006-01-02")))
}

func (a *ConnectionAPI) OpenLogFile() error {
	p := a.GetLogFilePath()
	applog.Info("APP", "Opening debug log file: %s", p)
	return openWithOS(p)
}

func (a *ConnectionAPI) OpenLogFolder() error {
	p := a.GetLogFilePath()
	switch stdruntime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", "/select,"+p).Start()
	case "darwin":
		return exec.Command("open", "-R", p).Start()
	default:
		return exec.Command("xdg-open", a.paths.LogDir).Start()
	}
}

func (a *ConnectionAPI) GetMemoryUsage() sysmem.MemoryUsage {
	return sysmem.SampleProcessTreeMemory()
}

func (a *ConnectionAPI) SetDirtyEditorCount(n int) {
	if n < 0 {
		n = 0
	}
	a.dirtyEditors.Store(int32(n))
}

func (a *ConnectionAPI) DirtyEditorCount() int {
	return int(a.dirtyEditors.Load())
}

func (a *ConnectionAPI) AddRecentFile(path string) ([]string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		st, err := a.repo.GetSettings()
		return st.RecentFiles, err
	}
	st, err := a.repo.GetSettings()
	if err != nil {
		return nil, err
	}
	next := make([]string, 0, 15)
	next = append(next, p)
	for _, existing := range st.RecentFiles {
		if !strings.EqualFold(existing, p) {
			next = append(next, existing)
			if len(next) >= 15 {
				break
			}
		}
	}
	st.RecentFiles = next
	saved, err := a.repo.SaveSettings(st)
	return saved.RecentFiles, err
}

func (a *ConnectionAPI) ClearRecentFiles() ([]string, error) {
	st, err := a.repo.GetSettings()
	if err != nil {
		return nil, err
	}
	st.RecentFiles = []string{}
	saved, err := a.repo.SaveSettings(st)
	return saved.RecentFiles, err
}

func (a *ConnectionAPI) GetSettings() (config.AppSettings, error) {
	return a.repo.GetSettings()
}

func (a *ConnectionAPI) SaveSettings(s config.AppSettings) (config.AppSettings, error) {
	saved, err := a.repo.SaveSettings(s)
	if err != nil {
		return saved, err
	}
	if a.onApplySettings != nil {
		a.onApplySettings(saved)
	} else {
		a.sessions.SetMode(oracle.SessionMode(saved.SessionMode))
		a.sessions.SetKeepAlive(time.Duration(saved.KeepAliveSeconds) * time.Second)
		if a.query != nil {
			a.query.SetForUpdateLockMode(saved.ForUpdateLockMode)
		}
	}
	return saved, nil
}

func (a *ConnectionAPI) ResetSettings() (config.AppSettings, error) {
	return a.SaveSettings(config.DefaultSettings())
}

func (a *ConnectionAPI) ChooseDirectory(title string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("wails context unavailable")
	}
	if strings.TrimSpace(title) == "" {
		title = "Select Directory"
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: title,
	})
}

func (a *ConnectionAPI) ChooseHTMLFile(title string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("wails context unavailable")
	}
	if strings.TrimSpace(title) == "" {
		title = "Open HTML File"
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: title,
		Filters: []runtime.FileFilter{
			{DisplayName: "HTML Files (*.html, *.htm)", Pattern: "*.html;*.htm"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
}

func (a *ConnectionAPI) DiscoverTNS(customPath string) (TNSDiscovery, error) {
	start := time.Now()
	if strings.TrimSpace(customPath) == "" {
		if st, err := a.repo.GetSettings(); err == nil {
			customPath = st.TNSAdminPath
		}
	}
	files := tns.DiscoverFiles(customPath, a.paths.ExeDir, a.paths.DataDir)
	out := TNSDiscovery{Files: files, Entries: make([]tns.TNSEntry, 0)}
	if len(files) > 0 {
		entries, err := tns.ParseFile(files[0])
		if err != nil {
			applog.Info("PERF", "DiscoverTNS files=%d active=%q elapsedMs=%d err=%v", len(files), files[0], time.Since(start).Milliseconds(), err)
			return out, err
		}
		out.Active = files[0]
		out.Entries = entries
	}
	applog.Info("PERF", "DiscoverTNS files=%d active=%q elapsedMs=%d", len(out.Files), out.Active, time.Since(start).Milliseconds())
	return out, nil
}

func (a *ConnectionAPI) ListTNSEntries(filePath string) ([]tns.TNSEntry, error) {
	if strings.TrimSpace(filePath) == "" {
		d, err := a.DiscoverTNS("")
		return d.Entries, err
	}
	return tns.ParseFile(filePath)
}

// ChooseTNSFile opens a native OS file picker for tnsnames.ora, saves the chosen path
// in AppSettings, and returns parsed entries immediately without manual typing.
func (a *ConnectionAPI) ChooseTNSFile() (TNSDiscovery, error) {
	if a.ctx == nil {
		return TNSDiscovery{}, errors.New("wails context unavailable")
	}
	chosen, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select tnsnames.ora",
		Filters: []runtime.FileFilter{
			{DisplayName: "Oracle TNS Names (tnsnames.ora; *.ora)", Pattern: "*.ora"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil {
		return TNSDiscovery{}, err
	}
	if strings.TrimSpace(chosen) == "" {
		return a.DiscoverTNS("")
	}
	entries, err := tns.ParseFile(chosen)
	if err != nil {
		return TNSDiscovery{}, err
	}
	if st, err := a.repo.GetSettings(); err == nil {
		st.TNSAdminPath = chosen
		_, _ = a.repo.SaveSettings(st)
	}
	files := tns.DiscoverFiles(chosen, a.paths.ExeDir, a.paths.DataDir)
	return TNSDiscovery{
		Files:   files,
		Entries: entries,
		Active:  chosen,
	}, nil
}

// AutoDetectTNS clears custom override path and re-discovers tnsnames.ora from environment/PATH/Oracle dirs.
func (a *ConnectionAPI) AutoDetectTNS() (TNSDiscovery, error) {
	if st, err := a.repo.GetSettings(); err == nil {
		st.TNSAdminPath = ""
		_, _ = a.repo.SaveSettings(st)
	}
	return a.DiscoverTNS("")
}

func (a *ConnectionAPI) ListFolders() ([]storage.Folder, error) {
	return a.repo.ListFolders()
}

func (a *ConnectionAPI) SaveFolder(f storage.Folder) (storage.Folder, error) {
	return a.repo.SaveFolder(f)
}

func (a *ConnectionAPI) DeleteFolder(id int64) error {
	return a.repo.DeleteFolder(id)
}

func (a *ConnectionAPI) ReorderFolders(orderedIDs []int64) error {
	return a.repo.ReorderFolders(orderedIDs)
}

func (a *ConnectionAPI) ListConnections() ([]storage.ConnectionProfile, error) {
	items, err := a.repo.ListConnections()
	if err != nil {
		return nil, err
	}
	// Redact plaintext password in list payloads; ConnectTab resolves decrypted password internally.
	for i := range items {
		items[i].Password = ""
	}
	return items, nil
}

func (a *ConnectionAPI) SaveConnection(p storage.ConnectionProfile) (storage.ConnectionProfile, error) {
	saved, err := a.repo.SaveConnection(p)
	if err != nil {
		return saved, err
	}
	saved.Password = ""
	return saved, nil
}

func (a *ConnectionAPI) DeleteConnection(id int64) error {
	return a.repo.DeleteConnection(id)
}

func (a *ConnectionAPI) ReorderConnections(folderID *int64, orderedIDs []int64) error {
	return a.repo.ReorderConnections(folderID, orderedIDs)
}

func (a *ConnectionAPI) resolveConnConfig(p storage.ConnectionProfile, passwordOverride string) (oracle.ConnConfig, storage.ConnectionProfile, error) {
	return resolveStoredConnConfig(a.paths, a.repo, p, passwordOverride)
}

func resolveStoredConnConfig(
	paths config.Paths,
	repo *storage.ConnectionRepo,
	p storage.ConnectionProfile,
	passwordOverride string,
) (oracle.ConnConfig, storage.ConnectionProfile, error) {
	if p.ID > 0 && (passwordOverride == "" || p.Username == "") {
		stored, err := repo.GetConnection(p.ID)
		if err == nil {
			if passwordOverride == "" {
				passwordOverride = stored.Password
			}
			if p.Username == "" {
				p = stored
			}
		}
	}

	pwd := passwordOverride
	if pwd == "" {
		pwd = p.Password
	}

	cfg := oracle.ConnConfig{
		ConnType:       p.ConnType,
		TNSDescriptor:  p.TNSDescriptor,
		TNSAlias:       p.TNSAlias,
		Host:           p.Host,
		Port:           p.Port,
		ServiceName:    p.ServiceName,
		SID:            p.SID,
		Username:       p.Username,
		Password:       pwd,
		ConnectAs:      p.ConnectAs,
		TimeoutSeconds: 15,
	}

	// Always resolve TNSAlias from discovered tnsnames.ora when available so stale descriptors never override edits;
	// fall back to saved TNSDescriptor only if tnsnames.ora is unavailable or lacks the alias.
	if strings.ToLower(cfg.ConnType) == "tns" && strings.TrimSpace(cfg.TNSAlias) != "" {
		customPath := ""
		if st, err := repo.GetSettings(); err == nil {
			customPath = st.TNSAdminPath
		}
		files := tns.DiscoverFiles(customPath, paths.ExeDir, paths.DataDir)
		for _, f := range files {
			if entries, err := tns.ParseFile(f); err == nil {
				resolvedDesc := ""
				for _, e := range entries {
					if strings.EqualFold(e.Alias, cfg.TNSAlias) {
						resolvedDesc = e.RawDescriptor
						break
					}
				}
				if resolvedDesc != "" {
					cfg.TNSDescriptor = resolvedDesc
					break
				}
			}
		}
		if strings.TrimSpace(cfg.TNSDescriptor) == "" {
			return cfg, p, fmt.Errorf("TNS alias %q was not found in tnsnames.ora", cfg.TNSAlias)
		}
	}
	return cfg, p, nil
}

func (a *ConnectionAPI) TestConnection(p storage.ConnectionProfile, passwordOverride string) TestResult {
	cfg, _, err := a.resolveConnConfig(p, passwordOverride)
	if err != nil {
		applog.Error("DB", "TestConnection config failed profile=%s user=%s err=%v", p.Name, p.Username, err)
		return TestResult{OK: false, Message: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	t0 := time.Now()
	sess, err := a.driver.Open(ctx, cfg)
	if err != nil {
		applog.Error("DB", "TestConnection failed profile=%s user=%s type=%s err=%v", p.Name, cfg.Username, cfg.ConnType, err)
		return TestResult{OK: false, LatencyMs: time.Since(t0).Milliseconds(), Message: err.Error()}
	}
	defer sess.Close()
	sid, _ := sess.SessionID(ctx)
	return TestResult{
		OK:        true,
		SID:       sid,
		LatencyMs: time.Since(t0).Milliseconds(),
		Message:   fmt.Sprintf("Connected (SID=%s) in %d ms", sid, time.Since(t0).Milliseconds()),
	}
}

func (a *ConnectionAPI) ConnectTab(tabID string, profile storage.ConnectionProfile, passwordOverride string) (oracle.TabSessionInfo, error) {
	t0 := time.Now()
	cfg, resolved, err := a.resolveConnConfig(profile, passwordOverride)
	if err != nil {
		applog.Error("DB", "ConnectTab resolve failed tab=%s profile=%s err=%v", tabID, profile.Name, err)
		return oracle.TabSessionInfo{}, err
	}
	if a.onTabDisconnect != nil {
		a.onTabDisconnect(tabID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	info, err := a.sessions.ConnectTab(ctx, tabID, resolved.ID, resolved.Name, resolved.EnvTag, cfg)
	if err != nil {
		applog.Error("DB", "ConnectTab failed tab=%s profile=%s user=%s type=%s elapsedMs=%d err=%v",
			tabID, resolved.Name, cfg.Username, cfg.ConnType, time.Since(t0).Milliseconds(), err)
		return info, err
	}
	target := cfg.TNSAlias
	if strings.TrimSpace(target) == "" {
		target = fmt.Sprintf("%s:%d/%s", cfg.Host, cfg.Port, cfg.ServiceName)
	}
	applog.Info("DB", "Connected tab=%s profile=%s user=%s type=%s target=%s sid=%s verified=%s@%s elapsedMs=%d",
		tabID, resolved.Name, cfg.Username, cfg.ConnType, target, info.SID, info.ActualUser, info.ActualDB, time.Since(t0).Milliseconds())
	if resolved.ID > 0 {
		_ = a.repo.TouchLastUsed(resolved.ID)
	}
	return info, nil
}

func (a *ConnectionAPI) SwitchTabConnection(tabID string, profileID int64, passwordOverride string) (oracle.TabSessionInfo, error) {
	if profileID <= 0 {
		return oracle.TabSessionInfo{}, errors.New("valid profileId is required")
	}
	p, err := a.repo.GetConnection(profileID)
	if err != nil {
		return oracle.TabSessionInfo{}, err
	}
	return a.ConnectTab(tabID, p, passwordOverride)
}

func (a *ConnectionAPI) SetOnTabDisconnect(fn func(tabID string)) {
	a.onTabDisconnect = fn
}

func (a *ConnectionAPI) DisconnectTab(tabID string) error {
	if a.onTabDisconnect != nil {
		a.onTabDisconnect(tabID)
	}
	err := a.sessions.DisconnectTab(tabID)
	if err != nil {
		applog.Error("DB", "DisconnectTab failed tab=%s err=%v", tabID, err)
	}
	return err
}

func (a *ConnectionAPI) ReconnectTab(tabID string) (oracle.TabSessionInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	info, err := a.sessions.ReconnectTab(ctx, tabID)
	if err != nil {
		applog.Error("DB", "ReconnectTab failed tab=%s err=%v", tabID, err)
		return info, err
	}
	applog.Info("DB", "Reconnected tab=%s profile=%s sid=%s", tabID, info.ProfileName, info.SID)
	return info, nil
}

func (a *ConnectionAPI) CommitTab(tabID string) (oracle.TabSessionInfo, error) {
	if a.query != nil {
		a.query.CloseTabCursors(tabID)
	}
	info, err := a.sessions.CommitTab(tabID)
	if err != nil {
		applog.Error("DB", "CommitTab failed tab=%s err=%v", tabID, err)
	}
	return info, err
}

func (a *ConnectionAPI) RollbackTab(tabID string) (oracle.TabSessionInfo, error) {
	if a.query != nil {
		a.query.CloseTabCursors(tabID)
	}
	info, err := a.sessions.RollbackTab(tabID)
	if err != nil {
		applog.Error("DB", "RollbackTab failed tab=%s err=%v", tabID, err)
	}
	return info, err
}

func (a *ConnectionAPI) ListTabSessions() []oracle.TabSessionInfo {
	return a.sessions.ListTabSessions()
}

// CustomThemeFile represents a user-supplied JSON theme loaded from <dataDir>/themes.
type CustomThemeFile struct {
	ID       string `json:"id"`
	FileName string `json:"fileName"`
	FilePath string `json:"filePath"`
	RawJSON  string `json:"rawJson"`
}

func (a *ConnectionAPI) themesDir() string {
	return filepath.Join(a.paths.DataDir, "themes")
}

func sanitizeThemeSlug(stem string) string {
	lower := strings.ToLower(strings.TrimSpace(stem))
	var b strings.Builder
	for i := 0; i < len(lower); i++ {
		c := lower[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-_")
	if len(slug) > 64 {
		slug = strings.Trim(slug[:64], "-_")
	}
	return slug
}

// ListCustomThemes loads valid *.json custom theme files (<= 128 KB) from <dataDir>/themes.
func (a *ConnectionAPI) ListCustomThemes() ([]CustomThemeFile, error) {
	out := []CustomThemeFile{}
	dir := a.themesDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, err
	}

	seen := make(map[string]bool)
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".json") {
			continue
		}
		fullPath := filepath.Join(dir, name)
		info, iErr := ent.Info()
		if iErr != nil {
			continue
		}
		if info.Size() == 0 || info.Size() > 128*1024 {
			applog.Warn("THEME", "Skipping custom theme %s: invalid size %d bytes", name, info.Size())
			continue
		}
		raw, rErr := os.ReadFile(fullPath)
		if rErr != nil {
			applog.Warn("THEME", "Skipping custom theme %s: read error %v", name, rErr)
			continue
		}
		if !json.Valid(raw) {
			applog.Warn("THEME", "Skipping custom theme %s: invalid JSON", name)
			continue
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		slug := sanitizeThemeSlug(stem)
		if slug == "" {
			continue
		}
		id := "custom:" + slug
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, CustomThemeFile{
			ID:       id,
			FileName: name,
			FilePath: fullPath,
			RawJSON:  string(raw),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].FileName < out[j].FileName
	})
	return out, nil
}

// OpenThemesFolder ensures <dataDir>/themes exists, seeds an example if empty, and opens it in Explorer.
func (a *ConnectionAPI) OpenThemesFolder() error {
	dir := a.themesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err == nil && len(entries) == 0 {
		example := `{
  "name": "Catppuccin Mocha",
  "mode": "dark",
  "colors": {
    "surface": "#1E1E2E",
    "chrome": "#181825",
    "sidebar": "#11111B",
    "text": "#CDD6F4",
    "accent": "#CBA6F7"
  }
}
`
		readme := "AzurSQL Custom Themes\r\n=====================\r\nDrop any *.json theme file into this folder and click 'Reload Custom Themes' in the Theme Switcher.\r\nRename _example-catppuccin.json.example -> catppuccin.json to try it out.\r\n"
		_ = os.WriteFile(filepath.Join(dir, "_example-catppuccin.json.example"), []byte(example), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "README.txt"), []byte(readme), 0o644)
	}
	return openWithOS(dir)
}

// ExportCustomTheme prompts the user to save a JSON theme template into <dataDir>/themes.
func (a *ConnectionAPI) ExportCustomTheme(defaultName, content string) (string, error) {
	if a.ctx == nil {
		return "", errors.New("wails context unavailable")
	}
	dir := a.themesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	chosen, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:            "Export Custom Theme JSON",
		DefaultDirectory: dir,
		DefaultFilename:  sanitizeDefaultFilename(defaultName, ".json"),
		Filters: []runtime.FileFilter{
			{DisplayName: "Theme JSON (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil {
		return "", err
	}
	chosen = strings.TrimSpace(chosen)
	if chosen == "" {
		return "", nil
	}
	if err := os.WriteFile(chosen, []byte(content), 0o644); err != nil {
		return "", err
	}
	return chosen, nil
}
