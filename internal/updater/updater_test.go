package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func TestBuildManifestCheckAndDownload(t *testing.T) {
	remoteDir := t.TempDir()
	localDir := t.TempDir()

	writeTestFile(t, filepath.Join(remoteDir, ExeFileName), "remote-binary-v2")
	writeTestFile(t, filepath.Join(remoteDir, "plugins", "mini-web", "manifest.json"), `{"id":"mini-web","v":2}`)

	writeTestFile(t, filepath.Join(localDir, ExeFileName), "local-binary-v1")
	writeTestFile(t, filepath.Join(localDir, "plugins", "mini-web", "manifest.json"), `{"id":"mini-web","v":1}`)

	tamper := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			m, err := BuildManifest(remoteDir, "1.5.1")
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if tamper {
				m.ExeSHA256 = strings.Repeat("0", 64)
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/download/" + ExeFileName:
			http.ServeFile(w, r, filepath.Join(remoteDir, ExeFileName))
		case "/download/plugins.zip":
			_, err := BuildPluginsZip(filepath.Join(remoteDir, "plugins"), w)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	localExe := filepath.Join(localDir, ExeFileName)
	localPlugins := filepath.Join(localDir, "plugins")

	// 1. Check detects both exe and plugin changes.
	res, err := Check(context.Background(), srv.URL, localExe, localPlugins, true)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !res.Available || !res.ExeChanged || !res.PluginsChanged {
		t.Fatalf("expected exe+plugins available, got %+v", res)
	}

	// 2. Tampered manifest SHA-256 is rejected and leaves no .new file.
	tamper = true
	if _, _, _, err := DownloadAndStage(context.Background(), srv.URL, localExe, localPlugins, false); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}
	if _, err := os.Stat(localExe + ".new"); !os.IsNotExist(err) {
		t.Fatalf("expected .new file removed on mismatch")
	}

	// 3. Valid download stages .new and syncs plugins/.
	tamper = false
	staged, updatedPlugins, _, err := DownloadAndStage(context.Background(), srv.URL, localExe, localPlugins, true)
	if err != nil {
		t.Fatalf("DownloadAndStage failed: %v", err)
	}
	if staged == "" || !updatedPlugins {
		t.Fatalf("expected staged exe and updatedPlugins=true, got staged=%q plugins=%v", staged, updatedPlugins)
	}

	// 4. SwapExecutable atomically replaces exe and keeps .old until cleanup.
	if err := SwapExecutable(localExe, staged); err != nil {
		t.Fatalf("SwapExecutable failed: %v", err)
	}
	gotExe, _ := os.ReadFile(localExe)
	if string(gotExe) != "remote-binary-v2" {
		t.Fatalf("unexpected swapped exe content: %q", string(gotExe))
	}
	gotPlugin, _ := os.ReadFile(filepath.Join(localPlugins, "mini-web", "manifest.json"))
	if string(gotPlugin) != `{"id":"mini-web","v":2}` {
		t.Fatalf("unexpected synced plugin content: %q", string(gotPlugin))
	}

	CleanupOldExecutable(localExe)
	if _, err := os.Stat(localExe + ".old"); !os.IsNotExist(err) {
		t.Fatalf("expected .old file cleaned up")
	}

	// 5. Subsequent Check reports up to date even with user extensions/ present.
	writeTestFile(t, filepath.Join(localPlugins, "mini-web", "extensions", "my-ext", "content.js"), "console.log('user ext')")
	res2, err := Check(context.Background(), srv.URL, localExe, localPlugins, true)
	if err != nil {
		t.Fatalf("second Check failed: %v", err)
	}
	if res2.Available || res2.ExeChanged || res2.PluginsChanged {
		t.Fatalf("expected up to date (ignoring user extensions/), got %+v", res2)
	}

	// 6. Unchanged read-only file is skipped, changed read-only file is safely overwritten.
	indexPath := filepath.Join(localPlugins, "mini-web", "index.html")
	writeTestFile(t, filepath.Join(remoteDir, "plugins", "mini-web", "index.html"), "<html>v2</html>")
	writeTestFile(t, indexPath, "<html>v1</html>")
	if err := os.Chmod(indexPath, 0o444); err != nil {
		t.Fatalf("chmod read-only: %v", err)
	}
	manifestPath := filepath.Join(localPlugins, "mini-web", "manifest.json")
	if err := os.Chmod(manifestPath, 0o444); err != nil {
		t.Fatalf("chmod manifest read-only: %v", err)
	}
	_, updatedPlugins2, _, err := DownloadAndStage(context.Background(), srv.URL, localExe, localPlugins, true)
	if err != nil {
		t.Fatalf("DownloadAndStage with read-only files failed: %v", err)
	}
	if !updatedPlugins2 {
		t.Fatalf("expected updatedPlugins2=true")
	}
	gotIndex, _ := os.ReadFile(indexPath)
	if string(gotIndex) != "<html>v2</html>" {
		t.Fatalf("expected overwritten index.html, got %q", string(gotIndex))
	}
}

func TestPluginArtifactsAndSafeExeWrite(t *testing.T) {
	if !shouldSkipPluginEntry("mini-web/webview-host.exe.old") || !shouldSkipPluginEntry("mini-web/webview-host.exe.tmp") {
		t.Fatal("expected .old and .tmp plugin entries to be skipped")
	}
	if shouldSkipPluginEntry("mini-web/webview-host.exe") {
		t.Fatal("did not expect real .exe entry to be skipped")
	}

	dir := t.TempDir()
	exePath := filepath.Join(dir, "mini-web", "webview-host.exe")
	writeTestFile(t, exePath, "old-bin")
	if err := writeFileSafe(exePath, []byte("new-bin")); err != nil {
		t.Fatalf("writeFileSafe failed: %v", err)
	}
	got, err := os.ReadFile(exePath)
	if err != nil || string(got) != "new-bin" {
		t.Fatalf("unexpected exe content: err=%v got=%q", err, string(got))
	}

	oldArt := filepath.Join(dir, "mini-web", "webview-host.exe.old")
	tmpArt := filepath.Join(dir, "mini-web", "index.html.tmp")
	extArt := filepath.Join(dir, "mini-web", "extensions", "keep.old")
	writeTestFile(t, oldArt, "old")
	writeTestFile(t, tmpArt, "tmp")
	writeTestFile(t, extArt, "user-ext")

	CleanupPluginArtifacts(dir)

	if _, err := os.Stat(oldArt); !os.IsNotExist(err) {
		t.Fatalf("expected %s removed, err=%v", oldArt, err)
	}
	if _, err := os.Stat(tmpArt); !os.IsNotExist(err) {
		t.Fatalf("expected %s removed, err=%v", tmpArt, err)
	}
	if _, err := os.Stat(exePath); err != nil {
		t.Fatalf("expected real exe kept, err=%v", err)
	}
	if _, err := os.Stat(extArt); err != nil {
		t.Fatalf("expected extensions/ entry untouched, err=%v", err)
	}
}
