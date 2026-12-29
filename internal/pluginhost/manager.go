package pluginhost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"azursql/internal/applog"
)

const defaultPluginListenAddr = "127.0.0.1:47821"

var reHeadClose = regexp.MustCompile(`(?i)</head>`)

// Manager discovers external plugins under PluginsDir and serves them plus an optional
// loopback proxy / Chrome extension runtime over 127.0.0.1:0.
type Manager struct {
	pluginsDir string
	dataDir    string
	token      string

	mu              sync.RWMutex
	baseURL         string
	server          *http.Server
	proxyClients    map[string]*pluginHTTPClient
	proxyOpts       map[string]ProxyOptions
	localGrants     map[string]string
	localGrantOrder []string
	nativeBridges   map[string]*nativeWebBridge
	localDB         *localDBService
}

func NewManager(pluginsDir, dataDir string) *Manager {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return &Manager{
		pluginsDir:    pluginsDir,
		dataDir:       dataDir,
		token:         hex.EncodeToString(b),
		proxyClients:  make(map[string]*pluginHTTPClient),
		proxyOpts:     make(map[string]ProxyOptions),
		localGrants:   make(map[string]string),
		nativeBridges: make(map[string]*nativeWebBridge),
		localDB:       newLocalDBService(filepath.Join(dataDir, "local-db"), filepath.Join(dataDir, "export")),
	}
}

func (m *Manager) PluginsDir() string { return m.pluginsDir }

func (m *Manager) ExtensionsDir(pluginID string) string {
	return m.extensionsRoot(pluginID)
}

func isSafeID(s string) bool {
	if s == "" || s == "." || s == ".." || strings.ContainsAny(s, `/\:*?"<>|`) {
		return false
	}
	return true
}

func resolveUnder(root, rel string) (string, bool) {
	cleanRel := filepath.FromSlash(strings.TrimPrefix(strings.TrimSpace(rel), "/"))
	if cleanRel == "" {
		cleanRel = "index.html"
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	target := filepath.Join(absRoot, cleanRel)
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", false
	}
	if absTarget != absRoot && !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
		return "", false
	}
	return absTarget, true
}

// ListPlugins scans PluginsDir/*/manifest.json and returns valid plugins sorted by name.
func (m *Manager) ListPlugins() ([]PluginManifest, error) {
	entries, err := os.ReadDir(m.pluginsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []PluginManifest{}, nil
		}
		return nil, err
	}
	list := make([]PluginManifest, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || !isSafeID(e.Name()) {
			continue
		}
		dir := filepath.Join(m.pluginsDir, e.Name())
		raw, rerr := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if rerr != nil {
			continue
		}
		var pm PluginManifest
		if json.Unmarshal(raw, &pm) != nil {
			continue
		}
		if strings.TrimSpace(pm.ID) == "" {
			pm.ID = e.Name()
		}
		if !isSafeID(pm.ID) {
			continue
		}
		if strings.TrimSpace(pm.Entry) == "" {
			pm.Entry = "index.html"
		}
		if strings.TrimSpace(pm.Name) == "" {
			pm.Name = pm.ID
		}
		if strings.TrimSpace(pm.TabTitle) == "" {
			pm.TabTitle = pm.Name
		}
		pm.Dir = dir
		list = append(list, pm)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list, nil
}

func (m *Manager) findPlugin(pluginID string) (PluginManifest, error) {
	if !isSafeID(pluginID) {
		return PluginManifest{}, fmt.Errorf("invalid plugin id %q", pluginID)
	}
	list, err := m.ListPlugins()
	if err != nil {
		return PluginManifest{}, err
	}
	for _, p := range list {
		if p.ID == pluginID {
			return p, nil
		}
	}
	return PluginManifest{}, fmt.Errorf("plugin %q not found", pluginID)
}

// EnsureStarted lazily starts the loopback-only HTTP server on 127.0.0.1:0.
func (m *Manager) EnsureStarted() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.baseURL != "" {
		return m.baseURL, nil
	}

	ln, err := net.Listen("tcp", defaultPluginListenAddr)
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/runtime/ext-shim.js", m.handleRuntimeJS(extShimJS))
	mux.HandleFunc("/runtime/page-bridge.js", m.handleRuntimeJS(pageBridgeJS))
	mux.HandleFunc("/plugin/", m.handlePluginStatic)
	mux.HandleFunc("/api/storage/", m.handlePluginStorage)
	mux.HandleFunc("/api/proxy-opts/", m.handleProxyOpts)
	mux.HandleFunc("/api/extensions/", m.handleExtensionsAPI)
	mux.HandleFunc("/api/ext-storage/", m.handleExtStorage)
	mux.HandleFunc("/api/localdb/", m.handleLocalDB)
	mux.HandleFunc("/api/local-file/", m.handleLocalFileGrant)
	mux.HandleFunc("/api/native-web/", m.handleNativeWeb)
	mux.HandleFunc("/local/", m.handleLocalFileServe)
	mux.HandleFunc("/api/log/", m.handlePluginLog)
	mux.HandleFunc("/ext-raw/", m.handleExtRaw)
	mux.HandleFunc("/ext-bg/", m.handleExtBackground)
	mux.HandleFunc("/ext-content/", m.handleExtContent)
	mux.HandleFunc("/ext-fetch", m.handleExtFetch)
	mux.HandleFunc("/p/", m.handleProxy)
	mux.HandleFunc("/", m.handleRootFallback)

	srv := &http.Server{Handler: mux}
	m.server = srv
	m.baseURL = "http://" + ln.Addr().String()
	applog.Info("MINIWEB", "PluginHost HTTP server started at %s", m.baseURL)
	go func() {
		_ = srv.Serve(ln)
	}()
	return m.baseURL, nil
}

// HasPlugin reports whether the given plugin folder currently exists with a valid manifest.json.
func (m *Manager) HasPlugin(pluginID string) bool {
	_, err := m.findPlugin(pluginID)
	return err == nil
}

// ListLocalDBs lists Local DB workbooks only when the local-db plug-in is installed.
func (m *Manager) ListLocalDBs() ([]LocalDBInfo, error) {
	if !m.HasPlugin("local-db") {
		return nil, errors.New("local-db plug-in is not installed")
	}
	return m.localDB.listDBs()
}

// ListLocalDBTables lists sheets inside a Local DB workbook only when the local-db plug-in is installed.
func (m *Manager) ListLocalDBTables(dbName string) ([]LocalDBTable, error) {
	if !m.HasPlugin("local-db") {
		return nil, errors.New("local-db plug-in is not installed")
	}
	db, err := m.localDB.openExistingDB(dbName)
	if err != nil {
		return nil, err
	}
	return listTables(db)
}

// ImportRowsToLocalDB streams external tabular rows (e.g. from Oracle query results)
// into a Local DB workbook when the local-db plug-in is installed.
func (m *Manager) ImportRowsToLocalDB(req LocalDBBulkImportSpec, stream func(emit func([]string) error) (int, error)) (LocalDBImportResult, error) {
	if !m.HasPlugin("local-db") {
		return LocalDBImportResult{}, errors.New("local-db plug-in is not installed")
	}
	return m.localDB.importExternalRows(req, stream)
}

// PluginEntryURL starts the server if needed and returns the iframe URL for pluginID.
func (m *Manager) PluginEntryURL(pluginID string) (PluginManifest, string, error) {
	pm, err := m.findPlugin(pluginID)
	if err != nil {
		return PluginManifest{}, "", err
	}
	base, err := m.EnsureStarted()
	if err != nil {
		return PluginManifest{}, "", err
	}
	u := fmt.Sprintf("%s/plugin/%s/%s?token=%s", base, url.PathEscape(pm.ID), strings.TrimPrefix(pm.Entry, "/"), url.QueryEscape(m.token))
	return pm, u, nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	srv := m.server
	m.server = nil
	m.baseURL = ""
	bridges := make([]*nativeWebBridge, 0, len(m.nativeBridges))
	for _, b := range m.nativeBridges {
		bridges = append(bridges, b)
	}
	m.nativeBridges = make(map[string]*nativeWebBridge)
	m.mu.Unlock()
	for _, b := range bridges {
		b.close()
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	if m.localDB != nil {
		m.localDB.CloseAll()
	}
}

func (m *Manager) handleRootFallback(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/" || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/plugin/") ||
		strings.HasPrefix(p, "/runtime/") || strings.HasPrefix(p, "/ext-") {
		http.NotFound(w, r)
		return
	}
	refTarget, pluginID, ok := extractProxiedURL(r.Header.Get("Referer"))
	if !ok {
		if p != "/favicon.ico" {
			applog.Warn("MINIWEB", "Unmatched local request %s %s (referer=%q)", r.Method, r.URL.RequestURI(), r.Header.Get("Referer"))
		}
		http.NotFound(w, r)
		return
	}
	resolved := refTarget.ResolveReference(&url.URL{Path: p, RawQuery: r.URL.RawQuery})
	proxiedPath := buildProxyPath(pluginID, resolved)
	if r.Method == http.MethodGet && isDocumentNavigationRequest(r) {
		http.Redirect(w, r, proxiedPath, http.StatusFound)
		return
	}
	parsedProxy, err := url.Parse(proxiedPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path = parsedProxy.Path
	r2.URL.RawPath = parsedProxy.RawPath
	r2.URL.RawQuery = parsedProxy.RawQuery
	m.handleProxy(w, r2)
}

func (m *Manager) handleRuntimeJS(code string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, code)
	}
}

func (m *Manager) handlePluginStatic(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/plugin/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) == 0 || !isSafeID(parts[0]) {
		http.NotFound(w, r)
		return
	}
	pm, err := m.findPlugin(parts[0])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	rel := pm.Entry
	if len(parts) == 2 && parts[1] != "" {
		rel = parts[1]
	}
	fullPath, ok := resolveUnder(pm.Dir, rel)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if strings.EqualFold(filepath.Ext(fullPath), ".html") {
		raw, rerr := os.ReadFile(fullPath)
		if rerr != nil {
			http.NotFound(w, r)
			return
		}
		cfgJSON, _ := json.Marshal(map[string]string{
			"pluginId": pm.ID,
			"token":    m.token,
		})
		inject := `<script>window.__AZUR_PLUGIN_CFG__=` + string(cfgJSON) + `;</script>`
		txt := string(raw)
		if reHeadOpen.MatchString(txt) {
			loc := reHeadOpen.FindStringIndex(txt)
			txt = txt[:loc[1]] + inject + txt[loc[1]:]
		} else {
			txt = inject + txt
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, txt)
		return
	}
	serveStaticFile(w, r, fullPath)
}

func (m *Manager) authorizeQueryOrHeader(r *http.Request) bool {
	return r.URL.Query().Get("token") == m.token || r.Header.Get("X-Azur-Token") == m.token
}

func (m *Manager) handleJSONFileStorage(w http.ResponseWriter, r *http.Request, filePath string) {
	if !m.authorizeQueryOrHeader(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch r.Method {
	case http.MethodGet:
		raw, err := os.ReadFile(filePath)
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = io.WriteString(w, "{}")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(raw)
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !json.Valid(body) {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.WriteFile(filePath, body, 0o600); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, `{"ok":true}`)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (m *Manager) handlePluginStorage(w http.ResponseWriter, r *http.Request) {
	pluginID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/storage/"), "/")
	if !isSafeID(pluginID) {
		http.NotFound(w, r)
		return
	}
	m.handleJSONFileStorage(w, r, filepath.Join(m.dataDir, "plugins", pluginID, "state.json"))
}

func (m *Manager) handlePluginLog(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeQueryOrHeader(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	pluginID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/log/"), "/")
	if !isSafeID(pluginID) {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Level   string `json:"level"`
		Message string `json:"message"`
		Detail  string `json:"detail"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	source := strings.ToUpper(strings.ReplaceAll(pluginID, "-", ""))
	applog.LogClient(req.Level, source, req.Message, req.Detail)
	writeJSON(w, map[string]bool{"ok": true})
}

func (m *Manager) handleProxyOpts(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeQueryOrHeader(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	pluginID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/proxy-opts/"), "/")
	if !isSafeID(pluginID) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, m.getProxyOptions(pluginID))
		return
	}
	if r.Method == http.MethodPut || r.Method == http.MethodPost {
		var o ProxyOptions
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&o); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.setProxyOptions(pluginID, o)
		writeJSON(w, o)
		return
	}
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func (m *Manager) handleExtensionsAPI(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeQueryOrHeader(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/extensions/"), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 1 && isSafeID(parts[0]) && r.Method == http.MethodGet {
		list, err := m.ListExtensions(parts[0])
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, list)
		return
	}
	if len(parts) == 3 && isSafeID(parts[0]) && isSafeID(parts[1]) && parts[2] == "toggle" && r.Method == http.MethodPost {
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := m.SetExtensionEnabled(parts[0], parts[1], req.Enabled); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]bool{"ok": true, "enabled": req.Enabled})
		return
	}
	http.NotFound(w, r)
}

func (m *Manager) handleExtStorage(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/ext-storage/"), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 3 || !isSafeID(parts[0]) || !isSafeID(parts[1]) || (parts[2] != "local" && parts[2] != "sync") {
		http.NotFound(w, r)
		return
	}
	filePath := filepath.Join(m.dataDir, "plugins", parts[0], "ext_storage", parts[1], parts[2]+".json")
	m.handleJSONFileStorage(w, r, filePath)
}

func (m *Manager) handleExtBackground(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("token") != m.token {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/ext-bg/"), "/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) != 2 || !isSafeID(parts[0]) || !isSafeID(parts[1]) {
		http.NotFound(w, r)
		return
	}
	exts, err := m.ListExtensions(parts[0])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	for _, ext := range exts {
		if ext.ID == parts[1] && ext.Enabled && ext.BackgroundScript != "" {
			cfgJSON, _ := json.Marshal(map[string]string{
				"pluginId": parts[0],
				"extId":    ext.ID,
				"token":    m.token,
				"role":     "background",
			})
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = fmt.Fprintf(w,
				`<!doctype html><html><head><meta charset="utf-8"><script>window.__AZUR_SHIM_CFG__=%s;</script><script src="/runtime/ext-shim.js"></script></head><body><script src="/ext-raw/%s/%s/%s?token=%s"></script></body></html>`,
				string(cfgJSON),
				html.EscapeString(url.PathEscape(parts[0])),
				html.EscapeString(url.PathEscape(ext.ID)),
				html.EscapeString(ext.BackgroundScript),
				html.EscapeString(url.QueryEscape(m.token)),
			)
			return
		}
	}
	http.NotFound(w, r)
}

func (m *Manager) handleExtRaw(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/ext-raw/")
	parts := strings.SplitN(trimmed, "/", 3)
	if len(parts) < 3 {
		http.NotFound(w, r)
		return
	}
	pluginID, extID, rel := parts[0], parts[1], parts[2]
	if !isSafeID(pluginID) || !isSafeID(extID) {
		http.NotFound(w, r)
		return
	}
	extRoot := filepath.Join(m.extensionsRoot(pluginID), extID)
	fullPath, ok := resolveUnder(extRoot, rel)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if strings.EqualFold(filepath.Ext(fullPath), ".html") {
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		cfgJSON, _ := json.Marshal(map[string]string{
			"pluginId":  pluginID,
			"extId":     extID,
			"token":     m.token,
			"role":      "popup",
			"targetUrl": r.URL.Query().Get("target"),
		})
		inject := `<script>window.__AZUR_SHIM_CFG__=` + string(cfgJSON) + `;</script><script src="/runtime/ext-shim.js"></script>`
		txt := string(raw)
		if reHeadClose.MatchString(txt) {
			loc := reHeadClose.FindStringIndex(txt)
			txt = txt[:loc[0]] + inject + txt[loc[0]:]
		} else if reHeadOpen.MatchString(txt) {
			loc := reHeadOpen.FindStringIndex(txt)
			txt = txt[:loc[1]] + inject + txt[loc[1]:]
		} else {
			txt = inject + txt
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, txt)
		return
	}
	serveStaticFile(w, r, fullPath)
}

func serveStaticFile(w http.ResponseWriter, r *http.Request, fullPath string) {
	if ct := mime.TypeByExtension(filepath.Ext(fullPath)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, fullPath)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
