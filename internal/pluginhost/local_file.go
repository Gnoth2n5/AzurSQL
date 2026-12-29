package pluginhost

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"azursql/internal/applog"
)

const (
	maxLocalHTMLBytes = 32 * 1024 * 1024
	maxLocalGrants    = 64
)

var reFileURLWinDrive = regexp.MustCompile(`^/[A-Za-z]:`)

func stripMatchingQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return strings.TrimSpace(s[1 : len(s)-1])
		}
	}
	return s
}

func buildCanonicalFileURL(absPath string) string {
	slashed := filepath.ToSlash(absPath)
	if strings.HasPrefix(slashed, "/") {
		return "file://" + slashed
	}
	return "file:///" + slashed
}

func isLocalHTMLFileExt(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".html" || ext == ".htm"
}

func isLocalImageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".bmp", ".avif":
		return true
	}
	return false
}

func parseLocalHTMLPath(raw string) (absPath string, canonicalFileURL string, err error) {
	s := stripMatchingQuotes(strings.TrimSpace(raw))
	if s == "" {
		return "", "", fmt.Errorf("file path is empty")
	}

	if strings.HasPrefix(strings.ToLower(s), "file://") {
		u, uerr := url.Parse(s)
		if uerr != nil {
			return "", "", fmt.Errorf("invalid file URL: %w", uerr)
		}
		p := u.Path
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			p = "//" + u.Host + p
		} else if reFileURLWinDrive.MatchString(p) {
			p = p[1:]
		}
		s = filepath.FromSlash(p)
	}

	abs, aerr := filepath.Abs(filepath.Clean(s))
	if aerr != nil {
		return "", "", fmt.Errorf("invalid local path: %w", aerr)
	}
	if !isLocalHTMLFileExt(abs) {
		return "", "", fmt.Errorf("only .html and .htm files are supported")
	}
	fi, serr := os.Stat(abs)
	if serr != nil {
		return "", "", fmt.Errorf("file not found: %s", abs)
	}
	if fi.IsDir() {
		return "", "", fmt.Errorf("path is a directory, expected an .html or .htm file")
	}
	return abs, buildCanonicalFileURL(abs), nil
}

func (m *Manager) grantLocalDir(dir string) string {
	cleanDir := filepath.Clean(dir)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.localGrants == nil {
		m.localGrants = make(map[string]string)
	}
	for id, existing := range m.localGrants {
		if runtime.GOOS == "windows" {
			if strings.EqualFold(existing, cleanDir) {
				return id
			}
		} else if existing == cleanDir {
			return id
		}
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	m.localGrants[id] = cleanDir
	m.localGrantOrder = append(m.localGrantOrder, id)
	for len(m.localGrantOrder) > maxLocalGrants {
		oldest := m.localGrantOrder[0]
		m.localGrantOrder = m.localGrantOrder[1:]
		delete(m.localGrants, oldest)
	}
	return id
}

func (m *Manager) handleLocalFileGrant(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeQueryOrHeader(r) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	pluginID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/local-file/"), "/")
	if !isSafeID(pluginID) {
		writeJSONError(w, http.StatusNotFound, "invalid plugin id")
		return
	}

	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	absPath, canonicalFileURL, err := parseLocalHTMLPath(req.Path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	grantID := m.grantLocalDir(filepath.Dir(absPath))
	fileName := filepath.Base(absPath)
	serveURL := fmt.Sprintf("/local/%s/%s/%s", url.PathEscape(pluginID), grantID, url.PathEscape(fileName))
	applog.Info("MINIWEB", "Granted local HTML %s (grant=%s)", absPath, grantID)
	writeJSON(w, map[string]any{
		"ok":       true,
		"url":      serveURL,
		"fileUrl":  canonicalFileURL,
		"fileName": fileName,
	})
}

func (m *Manager) handleLocalFileServe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Reject raw URL-encoded traversal sequences before decoding/resolving.
	rawLow := strings.ToLower(r.URL.EscapedPath())
	if strings.Contains(rawLow, "%2e%2e") || strings.Contains(rawLow, "%5c") {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	trimmed := strings.TrimPrefix(r.URL.Path, "/local/")
	parts := strings.SplitN(trimmed, "/", 3)
	if len(parts) < 3 || !isSafeID(parts[0]) || !isSafeID(parts[1]) {
		http.NotFound(w, r)
		return
	}
	pluginID, grantID, relPath := parts[0], parts[1], parts[2]

	m.mu.RLock()
	rootDir, ok := m.localGrants[grantID]
	m.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}

	fullPath, safe := resolveUnder(rootDir, relPath)
	if !safe {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	fi, err := os.Stat(fullPath)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Cache-Control", "no-cache")
	ext := strings.ToLower(filepath.Ext(fullPath))

	if ext == ".html" || ext == ".htm" {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			return
		}
		f, oerr := os.Open(fullPath)
		if oerr != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		rawBytes, rerr := io.ReadAll(io.LimitReader(f, maxLocalHTMLBytes+1))
		if rerr != nil {
			http.Error(w, rerr.Error(), http.StatusInternalServerError)
			return
		}
		if len(rawBytes) > maxLocalHTMLBytes {
			http.Error(w, "HTML file exceeds 32 MB limit", http.StatusRequestEntityTooLarge)
			return
		}
		utf8HTML := decodeHTMLToUTF8(rawBytes, "text/html")
		targetURL, _ := url.Parse(buildCanonicalFileURL(fullPath))
		rewritten, _ := m.rewriteAndInjectHTML(pluginID, targetURL, utf8HTML)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(rewritten)
		return
	}

	opts := m.getProxyOptions(pluginID)
	if opts.NoImg && isLocalImageExt(ext) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if opts.NoCSS && ext == ".css" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.ServeFile(w, r, fullPath)
}
