package pluginhost

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azursql/internal/applog"
)

func TestPluginDiscoveryAndTraversalProtection(t *testing.T) {
	pluginsDir := t.TempDir()
	dataDir := t.TempDir()

	pDir := filepath.Join(pluginsDir, "mini-web")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "manifest.json"), []byte(`{
		"id":"mini-web","name":"Mini Web Reader","tabTitle":"SQL Notes","version":"2.0.0","entry":"index.html"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "index.html"), []byte(`<html><head></head><body>OK</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(pluginsDir, dataDir)
	defer mgr.Close()

	list, err := mgr.ListPlugins()
	if err != nil || len(list) != 1 || list[0].TabTitle != "SQL Notes" {
		t.Fatalf("unexpected plugin list: err=%v list=%+v", err, list)
	}

	_, entryURL, err := mgr.PluginEntryURL("mini-web")
	if err != nil || !strings.Contains(entryURL, "/plugin/mini-web/index.html") {
		t.Fatalf("PluginEntryURL failed: err=%v url=%q", err, entryURL)
	}

	resp, err := http.Get(entryURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "__AZUR_PLUGIN_CFG__") {
		t.Fatalf("unexpected plugin entry response %d: %s", resp.StatusCode, string(body))
	}

	if _, ok := resolveUnder(pDir, "../secret.txt"); ok {
		t.Fatal("expected traversal rejection for ../secret.txt")
	}
}

func TestExtensionsDiscoveryAndRealTranslatorManifest(t *testing.T) {
	pluginsDir := t.TempDir()
	dataDir := t.TempDir()

	srcExt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(srcExt, "src", "inject"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcExt, "manifest.json"), []byte(`{
		"name":"Demo Translator",
		"version":"2.1.0",
		"manifest_version":3,
		"action":{"default_popup":"popup.html"}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcExt, "popup.html"), []byte(`<html><head></head><body>Popup</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(pluginsDir, dataDir)
	defer mgr.Close()

	info, err := mgr.InstallExtensionDir("mini-web", srcExt)
	if err != nil {
		t.Fatalf("InstallExtensionDir failed: %v", err)
	}
	if !info.Enabled || info.PopupPath != "popup.html" {
		t.Fatalf("unexpected ExtensionInfo: %+v", info)
	}

	if err := mgr.SetExtensionEnabled("mini-web", info.ID, false); err != nil {
		t.Fatal(err)
	}
	list, err := mgr.ListExtensions("mini-web")
	if err != nil || len(list) != 1 || list[0].Enabled {
		t.Fatalf("expected disabled extension after toggle, got err=%v list=%+v", err, list)
	}

	realTrans := "/home/v25050017/project/Javascript/stv-realtime-translator-2.1.0"
	if _, err := os.Stat(filepath.Join(realTrans, "manifest.json")); err == nil {
		extReal, err := parseExtensionDir("stv", realTrans, true)
		if err != nil || extReal.PopupPath == "" {
			t.Fatalf("parseExtensionDir failed on real stv-realtime-translator: err=%v ext=%+v", err, extReal)
		}
	}
}

func TestPluginLog(t *testing.T) {
	logDir := t.TempDir()
	if _, err := applog.Init(logDir); err != nil {
		t.Fatal(err)
	}
	defer applog.Close()

	mgr := NewManager(t.TempDir(), t.TempDir())
	defer mgr.Close()
	base, err := mgr.EnsureStarted()
	if err != nil {
		t.Fatal(err)
	}

	unauthResp, err := http.Post(base+"/api/log/mini-web", "application/json", bytes.NewBufferString(`{"level":"INFO","message":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", unauthResp.StatusCode)
	}

	logResp, err := http.Post(base+"/api/log/mini-web?token="+mgr.token, "application/json", bytes.NewBufferString(`{"level":"ERROR","message":"frame failed","detail":"timeout"}`))
	if err != nil {
		t.Fatal(err)
	}
	logResp.Body.Close()
	if logResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", logResp.StatusCode)
	}

	entries, err := os.ReadDir(logDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected log file written in %s, err=%v", logDir, err)
	}
	logBytes, err := os.ReadFile(filepath.Join(logDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logBytes), "[UI:MINIWEB] frame failed | timeout") {
		t.Fatalf("expected client miniweb log line in file, got:\n%s", string(logBytes))
	}
}

func TestPreferredPortFallback(t *testing.T) {
	m1 := NewManager(t.TempDir(), t.TempDir())
	defer m1.Close()
	m2 := NewManager(t.TempDir(), t.TempDir())
	defer m2.Close()

	u1, err := m1.EnsureStarted()
	if err != nil {
		t.Fatalf("first manager failed to start: %v", err)
	}
	u2, err := m2.EnsureStarted()
	if err != nil {
		t.Fatalf("second manager failed to fall back to ephemeral port: %v", err)
	}
	if u1 == u2 {
		t.Fatalf("expected distinct listen URLs when preferred port is busy, both got %q", u1)
	}
}

func TestNativeWebStatusAndAuth(t *testing.T) {
	pluginsDir := t.TempDir()
	m := NewManager(pluginsDir, t.TempDir())
	defer m.Close()
	baseURL, err := m.EnsureStarted()
	if err != nil {
		t.Fatalf("EnsureStarted: %v", err)
	}

	noTok, err := http.Get(baseURL + "/api/native-web/mini-web/status")
	if err != nil {
		t.Fatal(err)
	}
	_ = noTok.Body.Close()
	if noTok.StatusCode != http.StatusForbidden {
		t.Fatalf("missing token status = %d, want 403", noTok.StatusCode)
	}

	resp, err := http.Get(baseURL + "/api/native-web/mini-web/status?token=" + url.QueryEscape(m.token))
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Available bool `json:"available"`
		Running   bool `json:"running"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		_ = resp.Body.Close()
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if st.Available || st.Running {
		t.Fatalf("expected unavailable when exe missing, got %+v", st)
	}

	mwDir := filepath.Join(pluginsDir, "mini-web")
	if err := os.MkdirAll(mwDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mwDir, "webview-host.exe"), []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	resp2, err := http.Get(baseURL + "/api/native-web/mini-web/status?token=" + url.QueryEscape(m.token))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(resp2.Body).Decode(&st); err != nil {
		_ = resp2.Body.Close()
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if !st.Available {
		t.Fatalf("expected available=true when exe exists, got %+v", st)
	}
}
