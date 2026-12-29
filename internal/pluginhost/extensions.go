package pluginhost

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"azursql/internal/applog"
)

type rawChromeManifest struct {
	ManifestVersion int               `json:"manifest_version"`
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	Description     string            `json:"description"`
	Icons           map[string]string `json:"icons"`
	ContentScripts  []struct {
		Matches   []string `json:"matches"`
		JS        []string `json:"js"`
		CSS       []string `json:"css"`
		AllFrames bool     `json:"all_frames"`
		RunAt     string   `json:"run_at"`
	} `json:"content_scripts"`
	Background struct {
		ServiceWorker string   `json:"service_worker"`
		Scripts       []string `json:"scripts"`
	} `json:"background"`
	Action struct {
		DefaultIcon  any    `json:"default_icon"`
		DefaultPopup string `json:"default_popup"`
	} `json:"action"`
	BrowserAction struct {
		DefaultIcon  any    `json:"default_icon"`
		DefaultPopup string `json:"default_popup"`
	} `json:"browser_action"`
}

func pickManifestIcon(m rawChromeManifest) string {
	for _, k := range []string{"48", "32", "19", "16", "128"} {
		if v := strings.TrimSpace(m.Icons[k]); v != "" {
			return strings.TrimPrefix(v, "/")
		}
	}
	for _, src := range []any{m.Action.DefaultIcon, m.BrowserAction.DefaultIcon} {
		switch tv := src.(type) {
		case string:
			if strings.TrimSpace(tv) != "" {
				return strings.TrimPrefix(strings.TrimSpace(tv), "/")
			}
		case map[string]any:
			for _, k := range []string{"32", "19", "16", "48"} {
				if s, ok := tv[k].(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimPrefix(strings.TrimSpace(s), "/")
				}
			}
		}
	}
	return ""
}

func cleanRelPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(p))), "/")
		if p == "" || p == "." || strings.HasPrefix(p, "..") {
			continue
		}
		out = append(out, p)
	}
	return out
}

func parseExtensionDir(id, extDir string, enabled bool) (ExtensionInfo, error) {
	raw, err := os.ReadFile(filepath.Join(extDir, "manifest.json"))
	if err != nil {
		return ExtensionInfo{}, err
	}
	var m rawChromeManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return ExtensionInfo{}, err
	}
	name := strings.TrimSpace(m.Name)
	if name == "" {
		name = id
	}
	bgScript := strings.TrimPrefix(strings.TrimSpace(m.Background.ServiceWorker), "/")
	if bgScript == "" && len(m.Background.Scripts) > 0 {
		bgScript = strings.TrimPrefix(strings.TrimSpace(m.Background.Scripts[0]), "/")
	}
	popup := strings.TrimPrefix(strings.TrimSpace(m.Action.DefaultPopup), "/")
	if popup == "" {
		popup = strings.TrimPrefix(strings.TrimSpace(m.BrowserAction.DefaultPopup), "/")
	}
	cssScripts := make([]ExtensionContentScript, 0, len(m.ContentScripts))
	for _, cs := range m.ContentScripts {
		cssScripts = append(cssScripts, ExtensionContentScript{
			Matches:   cs.Matches,
			JS:        cleanRelPaths(cs.JS),
			CSS:       cleanRelPaths(cs.CSS),
			AllFrames: cs.AllFrames,
			RunAt:     cs.RunAt,
		})
	}
	return ExtensionInfo{
		ID:               id,
		Name:             name,
		Version:          strings.TrimSpace(m.Version),
		Description:      strings.TrimSpace(m.Description),
		Enabled:          enabled,
		HasBackground:    bgScript != "",
		BackgroundScript: bgScript,
		PopupPath:        popup,
		IconPath:         pickManifestIcon(m),
		ContentScripts:   cssScripts,
		Dir:              extDir,
	}, nil
}

func (m *Manager) extStatePath(pluginID string) string {
	return filepath.Join(m.dataDir, "plugins", pluginID, "extensions_state.json")
}

func (m *Manager) loadExtState(pluginID string) map[string]bool {
	out := make(map[string]bool)
	raw, err := os.ReadFile(m.extStatePath(pluginID))
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (m *Manager) saveExtState(pluginID string, state map[string]bool) error {
	p := m.extStatePath(pluginID)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o600)
}

func (m *Manager) extensionsRoot(pluginID string) string {
	return filepath.Join(m.pluginsDir, pluginID, "extensions")
}

// ListExtensions discovers unpacked Chrome extensions under plugins/<pluginID>/extensions/.
func (m *Manager) ListExtensions(pluginID string) ([]ExtensionInfo, error) {
	if !isSafeID(pluginID) {
		return nil, fmt.Errorf("invalid plugin id %q", pluginID)
	}
	root := m.extensionsRoot(pluginID)
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []ExtensionInfo{}, nil
		}
		return nil, err
	}

	m.mu.RLock()
	states := m.loadExtState(pluginID)
	m.mu.RUnlock()

	list := make([]ExtensionInfo, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id := e.Name()
		if !isSafeID(id) {
			continue
		}
		enabled := true
		if v, ok := states[id]; ok {
			enabled = v
		}
		info, perr := parseExtensionDir(id, filepath.Join(root, id), enabled)
		if perr != nil {
			continue
		}
		list = append(list, info)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list, nil
}

// SetExtensionEnabled enables or disables an installed extension for pluginID.
func (m *Manager) SetExtensionEnabled(pluginID, extID string, enabled bool) error {
	if !isSafeID(pluginID) || !isSafeID(extID) {
		return errors.New("invalid plugin or extension id")
	}
	m.mu.Lock()
	states := m.loadExtState(pluginID)
	states[extID] = enabled
	err := m.saveExtState(pluginID, states)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	applog.Info("MINIWEB", "Extension %s (%s) enabled=%v", extID, pluginID, enabled)
	m.syncNativeExtensions(pluginID)
	return nil
}

func sanitizeFolderID(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-.")
	if s == "" || s == "." || s == ".." {
		return "custom-extension"
	}
	return s
}

// InstallExtensionDir validates and copies an unpacked Chrome extension folder into plugins/<pluginID>/extensions/.
func (m *Manager) InstallExtensionDir(pluginID, srcDir string) (ExtensionInfo, error) {
	if !isSafeID(pluginID) {
		return ExtensionInfo{}, fmt.Errorf("invalid plugin id %q", pluginID)
	}
	srcAbs, err := filepath.Abs(strings.TrimSpace(srcDir))
	if err != nil {
		return ExtensionInfo{}, err
	}
	if _, err := os.Stat(filepath.Join(srcAbs, "manifest.json")); err != nil {
		return ExtensionInfo{}, fmt.Errorf("manifest.json not found in %s", srcAbs)
	}
	extID := sanitizeFolderID(filepath.Base(srcAbs))
	if _, err := parseExtensionDir(extID, srcAbs, true); err != nil {
		return ExtensionInfo{}, fmt.Errorf("invalid extension manifest.json: %w", err)
	}

	destDir := filepath.Join(m.extensionsRoot(pluginID), extID)
	if err := os.MkdirAll(m.extensionsRoot(pluginID), 0o755); err != nil {
		return ExtensionInfo{}, err
	}
	_ = os.RemoveAll(destDir)
	if err := copyDirFiltered(srcAbs, destDir); err != nil {
		return ExtensionInfo{}, err
	}
	_ = m.SetExtensionEnabled(pluginID, extID, true)
	info, err := parseExtensionDir(extID, destDir, true)
	if err != nil {
		return ExtensionInfo{}, err
	}
	applog.Info("MINIWEB", "Installed extension %q (%s) into %s (content_scripts=%d)", info.Name, info.ID, pluginID, len(info.ContentScripts))
	m.syncNativeExtensions(pluginID)
	return info, nil
}

func copyDirFiltered(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == "node_modules" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		outPath := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		_, cpErr := io.Copy(out, in)
		closeErr := out.Close()
		if cpErr != nil {
			return cpErr
		}
		return closeErr
	})
}

// matchURLPattern checks Chrome extension match patterns like <all_urls> or *://*.example.com/*.
func matchURLPattern(pattern, targetURL string) bool {
	pat := strings.TrimSpace(pattern)
	if pat == "" {
		return false
	}
	if pat == "<all_urls>" || pat == "*://*/*" || pat == "*" {
		return true
	}
	u, err := url.Parse(targetURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	schemeSep := strings.Index(pat, "://")
	if schemeSep < 0 {
		return false
	}
	patScheme := strings.ToLower(pat[:schemeSep])
	if patScheme != "*" && patScheme != strings.ToLower(u.Scheme) {
		return false
	}
	rest := pat[schemeSep+3:]
	slashIdx := strings.IndexByte(rest, '/')
	patHost := rest
	patPath := "/*"
	if slashIdx >= 0 {
		patHost = rest[:slashIdx]
		patPath = rest[slashIdx:]
	}
	host := strings.ToLower(u.Hostname())
	patHost = strings.ToLower(patHost)
	if patHost != "*" {
		if strings.HasPrefix(patHost, "*.") {
			suf := patHost[1:] // ".domain"
			base := patHost[2:]
			if host != base && !strings.HasSuffix(host, suf) {
				return false
			}
		} else if host != patHost {
			return false
		}
	}
	return wildcardMatch(patPath, u.EscapedPath())
}

func wildcardMatch(pattern, str string) bool {
	if pattern == "" || pattern == "/*" || pattern == "*" {
		return true
	}
	if str == "" {
		str = "/"
	}
	pi, si := 0, 0
	starIdx, matchIdx := -1, 0
	for si < len(str) {
		if pi < len(pattern) && pattern[pi] == str[si] {
			pi++
			si++
		} else if pi < len(pattern) && pattern[pi] == '*' {
			starIdx = pi
			matchIdx = si
			pi++
		} else if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			si = matchIdx
		} else {
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}
