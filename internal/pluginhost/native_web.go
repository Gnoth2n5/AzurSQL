package pluginhost

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"azursql/internal/applog"
)

type nativeWebBridge struct {
	manager  *Manager
	pluginID string

	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	running bool
	ready   bool

	subMu sync.Mutex
	subs  map[chan string]struct{}
}

func newNativeWebBridge(m *Manager, pluginID string) *nativeWebBridge {
	return &nativeWebBridge{
		manager:  m,
		pluginID: pluginID,
		subs:     make(map[chan string]struct{}),
	}
}

func (m *Manager) nativeHostExePath(pluginID string) string {
	return filepath.Join(m.pluginsDir, pluginID, "webview-host.exe")
}

func (m *Manager) isNativeWebAvailable(pluginID string) bool {
	if !isSafeID(pluginID) {
		return false
	}
	fi, err := os.Stat(m.nativeHostExePath(pluginID))
	return err == nil && !fi.IsDir()
}

func (m *Manager) getNativeBridge(pluginID string, create bool) *nativeWebBridge {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nativeBridges == nil {
		m.nativeBridges = make(map[string]*nativeWebBridge)
	}
	b, ok := m.nativeBridges[pluginID]
	if !ok && create {
		b = newNativeWebBridge(m, pluginID)
		m.nativeBridges[pluginID] = b
	}
	return b
}

func (b *nativeWebBridge) buildExtPayload() []map[string]any {
	exts, _ := b.manager.ListExtensions(b.pluginID)
	out := make([]map[string]any, 0, len(exts))
	for _, ex := range exts {
		out = append(out, map[string]any{
			"id":        ex.ID,
			"name":      ex.Name,
			"dir":       ex.Dir,
			"enabled":   ex.Enabled,
			"popupPath": ex.PopupPath,
		})
	}
	return out
}

func (b *nativeWebBridge) status() (available, running, ready bool) {
	available = b.manager.isNativeWebAvailable(b.pluginID)
	b.mu.Lock()
	running = b.running
	ready = b.ready
	b.mu.Unlock()
	return
}

func (b *nativeWebBridge) subscribe() chan string {
	ch := make(chan string, 64)
	b.subMu.Lock()
	b.subs[ch] = struct{}{}
	b.subMu.Unlock()
	return ch
}

func (b *nativeWebBridge) unsubscribe(ch chan string) {
	b.subMu.Lock()
	delete(b.subs, ch)
	close(ch)
	b.subMu.Unlock()
}

func (b *nativeWebBridge) broadcast(line string) {
	b.subMu.Lock()
	for ch := range b.subs {
		select {
		case ch <- line:
		default:
		}
	}
	b.subMu.Unlock()
}

func (b *nativeWebBridge) ensureStarted() error {
	b.mu.Lock()
	if b.running && b.cmd != nil && b.stdin != nil {
		b.mu.Unlock()
		return nil
	}
	exePath := b.manager.nativeHostExePath(b.pluginID)
	if fi, err := os.Stat(exePath); err != nil || fi.IsDir() {
		b.mu.Unlock()
		return fmt.Errorf("webview-host.exe not found in plugins/%s/", b.pluginID)
	}

	cmd := exec.Command(exePath)
	hideProcessWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		b.mu.Unlock()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		b.mu.Unlock()
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		b.mu.Unlock()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		b.mu.Unlock()
		return err
	}

	b.cmd = cmd
	b.stdin = stdin
	b.running = true
	b.ready = false
	b.mu.Unlock()

	ownerHwnd := findCurrentProcessMainHWND()
	applog.Info("MINIWEB", "Started native webview-host pid=%d plugin=%s ownerHwnd=0x%x", cmd.Process.Pid, b.pluginID, ownerHwnd)

	// Stdout reader -> SSE broadcast + log events
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var ev struct {
				Event   string `json:"event"`
				Message string `json:"message"`
			}
			if json.Unmarshal([]byte(line), &ev) == nil {
				switch ev.Event {
				case "ready":
					b.mu.Lock()
					b.ready = true
					b.mu.Unlock()
					applog.Info("MINIWEB", "Native webview-host ready plugin=%s", b.pluginID)
				case "error":
					applog.Error("MINIWEB", "Native webview-host error plugin=%s: %s", b.pluginID, ev.Message)
				}
			}
			b.broadcast(line)
		}
	}()

	// Stderr reader -> app log
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			txt := strings.TrimSpace(sc.Text())
			if txt != "" {
				applog.Warn("MINIWEB", "webview-host stderr plugin=%s: %s", b.pluginID, txt)
			}
		}
	}()

	// Waiter goroutine -> reset state on exit
	go func() {
		waitErr := cmd.Wait()
		b.mu.Lock()
		if b.cmd == cmd {
			b.cmd = nil
			b.stdin = nil
			b.running = false
			b.ready = false
		}
		b.mu.Unlock()
		applog.Info("MINIWEB", "Native webview-host exited plugin=%s err=%v", b.pluginID, waitErr)
		b.broadcast(`{"event":"exit"}`)
	}()

	// Send init payload immediately
	profileDir := filepath.Join(b.manager.dataDir, "plugins", b.pluginID, "wv2-profile")
	initCmd := map[string]any{
		"cmd":          "init",
		"ownerHwnd":    ownerHwnd,
		"ownerPid":     os.Getpid(),
		"userDataDir":  profileDir,
		"extensions":   b.buildExtPayload(),
		"adBlockHosts": blockedAdSuffixes,
	}
	return b.sendCommand(initCmd)
}

func (b *nativeWebBridge) sendCommand(payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.running || b.stdin == nil {
		return fmt.Errorf("native webview-host not running")
	}
	_, err = b.stdin.Write(raw)
	return err
}

func (b *nativeWebBridge) syncExtensionsIfRunning() {
	b.mu.Lock()
	running := b.running
	b.mu.Unlock()
	if !running {
		return
	}
	_ = b.sendCommand(map[string]any{
		"cmd":        "sync-extensions",
		"extensions": b.buildExtPayload(),
	})
}

func (b *nativeWebBridge) close() {
	b.mu.Lock()
	cmd := b.cmd
	stdin := b.stdin
	running := b.running
	b.cmd = nil
	b.stdin = nil
	b.running = false
	b.ready = false
	b.mu.Unlock()
	if !running || cmd == nil {
		return
	}
	if stdin != nil {
		_, _ = stdin.Write([]byte("{\"cmd\":\"quit\"}\n"))
		_ = stdin.Close()
	}
	done := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1200 * time.Millisecond):
		_ = cmd.Process.Kill()
	}
}

func (m *Manager) syncNativeExtensions(pluginID string) {
	if b := m.getNativeBridge(pluginID, false); b != nil {
		b.syncExtensionsIfRunning()
	}
}

func (m *Manager) handleNativeWeb(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeQueryOrHeader(r) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/native-web/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) < 2 || !isSafeID(parts[0]) {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	pluginID, action := parts[0], parts[1]

	switch action {
	case "status":
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		b := m.getNativeBridge(pluginID, false)
		avail := m.isNativeWebAvailable(pluginID)
		running, ready := false, false
		if b != nil {
			avail, running, ready = b.status()
		}
		writeJSON(w, map[string]any{
			"available":           avail,
			"running":             running,
			"ready":               ready,
			"extensionsSupported": avail,
		})

	case "cmd":
		if r.Method != http.MethodPost {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&payload); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid json command")
			return
		}
		cmdName, _ := payload["cmd"].(string)
		b := m.getNativeBridge(pluginID, false)
		if (cmdName == "quit" || cmdName == "hide" || cmdName == "close-ext-popup") && b == nil {
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if cmdName == "quit" {
			b.close()
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if b == nil {
			b = m.getNativeBridge(pluginID, true)
		}
		if cmdName == "hide" || cmdName == "close-ext-popup" {
			_, running, _ := b.status()
			if !running {
				writeJSON(w, map[string]any{"ok": true})
				return
			}
		}
		if err := b.ensureStarted(); err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		if cmdName == "sync-extensions" {
			payload["extensions"] = b.buildExtPayload()
		}
		if err := b.sendCommand(payload); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true})

	case "events":
		if r.Method != http.MethodGet {
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		b := m.getNativeBridge(pluginID, true)
		ch := b.subscribe()
		defer b.unsubscribe(ch)

		_, running, ready := b.status()
		_, _ = fmt.Fprintf(w, "data: {\"event\":\"sse-connected\",\"running\":%t,\"ready\":%t}\n\n", running, ready)
		flusher.Flush()

		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
				flusher.Flush()
			case <-ticker.C:
				_, _ = io.WriteString(w, ": ping\n\n")
				flusher.Flush()
			}
		}

	default:
		writeJSONError(w, http.StatusNotFound, "not found")
	}
}
