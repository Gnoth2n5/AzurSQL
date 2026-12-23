package updater

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const ExeFileName = "AzurSQL.exe"

// Manifest describes the latest build served by the local update channel.
type Manifest struct {
	Version       string   `json:"version"`
	ExeSHA256     string   `json:"exeSha256"`
	ExeSize       int64    `json:"exeSize"`
	BuiltAt       string   `json:"builtAt"`
	PluginsSHA256 string   `json:"pluginsSha256,omitempty"`
	PluginsSize   int64    `json:"pluginsSize,omitempty"`
	PluginFiles   []string `json:"pluginFiles,omitempty"`
}

// CheckResult reports whether an update is available compared with the local binary and plugins.
type CheckResult struct {
	Available        bool   `json:"available"`
	ExeChanged       bool   `json:"exeChanged"`
	PluginsChanged   bool   `json:"pluginsChanged"`
	ChannelURL       string `json:"channelUrl"`
	CurrentSHA256    string `json:"currentSha256"`
	RemoteVersion    string `json:"remoteVersion"`
	RemoteSHA256     string `json:"remoteSha256"`
	RemoteSize       int64  `json:"remoteSize"`
	BuiltAt          string `json:"builtAt"`
	PluginsAvailable bool   `json:"pluginsAvailable"`
	Summary          string `json:"summary"`
}

// ApplyResult summarizes the outcome of downloading and staging an update.
type ApplyResult struct {
	UpdatedExe      bool   `json:"updatedExe"`
	UpdatedPlugins  bool   `json:"updatedPlugins"`
	RestartRequired bool   `json:"restartRequired"`
	Message         string `json:"message"`
}

// NormalizeChannelURL trims whitespace/trailing slashes and validates http(s) scheme.
func NormalizeChannelURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("update channel URL is empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid update channel URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("update channel URL must use http:// or https:// (got %q)", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("update channel URL is missing host")
	}
	return trimmed, nil
}

func isDirectHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// NewHTTPClient builds an HTTP client that bypasses corporate proxies for loopback/private hosts.
func NewHTTPClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy: func(req *http.Request) (*url.URL, error) {
			if req != nil && req.URL != nil && isDirectHost(req.URL.Hostname()) {
				return nil, nil
			}
			return http.ProxyFromEnvironment(req)
		},
		DialContext: (&net.Dialer{
			Timeout:   timeout,
			KeepAlive: 15 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout: timeout,
		DisableKeepAlives:   true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

// FileSHA256 computes the hex SHA-256 digest, size, and mod time of path.
func FileSHA256(filePath string) (string, int64, time.Time, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", 0, time.Time{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", 0, time.Time{}, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, time.Time{}, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, info.ModTime(), nil
}

func shouldSkipPluginEntry(relSlash string) bool {
	parts := strings.Split(relSlash, "/")
	for _, p := range parts {
		if p == ".git" || p == ".DS_Store" || p == "Thumbs.db" {
			return true
		}
	}
	return strings.HasSuffix(strings.ToLower(relSlash), ".tmp")
}

// PluginsDirSnapshot returns a deterministic SHA-256 hash and sorted POSIX relative file list.
func PluginsDirSnapshot(pluginsDir string) (string, []string, error) {
	info, err := os.Stat(pluginsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, nil
		}
		return "", nil, err
	}
	if !info.IsDir() {
		return "", nil, fmt.Errorf("plugins path %s is not a directory", pluginsDir)
	}

	var files []string
	err = filepath.WalkDir(pluginsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(pluginsDir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if shouldSkipPluginEntry(relSlash) {
			return nil
		}
		files = append(files, relSlash)
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	if len(files) == 0 {
		return "", nil, nil
	}
	sort.Strings(files)

	h := sha256.New()
	for _, relSlash := range files {
		_, _ = io.WriteString(h, relSlash)
		_, _ = h.Write([]byte{0})
		f, err := os.Open(filepath.Join(pluginsDir, filepath.FromSlash(relSlash)))
		if err != nil {
			return "", nil, err
		}
		_, copyErr := io.Copy(h, f)
		closeErr := f.Close()
		if copyErr != nil {
			return "", nil, copyErr
		}
		if closeErr != nil {
			return "", nil, closeErr
		}
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), files, nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	written, err := c.w.Write(p)
	c.n += int64(written)
	return written, err
}

// BuildPluginsZip writes pluginsDir as a zip archive with POSIX paths into w.
func BuildPluginsZip(pluginsDir string, w io.Writer) (int64, error) {
	info, err := os.Stat(pluginsDir)
	if err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return 0, fmt.Errorf("plugins path %s is not a directory", pluginsDir)
	}

	cw := &countingWriter{w: w}
	zw := zip.NewWriter(cw)

	var files []string
	err = filepath.WalkDir(pluginsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(pluginsDir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if shouldSkipPluginEntry(relSlash) {
			return nil
		}
		files = append(files, relSlash)
		return nil
	})
	if err != nil {
		_ = zw.Close()
		return cw.n, err
	}
	sort.Strings(files)

	for _, relSlash := range files {
		full := filepath.Join(pluginsDir, filepath.FromSlash(relSlash))
		fi, err := os.Stat(full)
		if err != nil {
			_ = zw.Close()
			return cw.n, err
		}
		hdr, err := zip.FileInfoHeader(fi)
		if err != nil {
			_ = zw.Close()
			return cw.n, err
		}
		hdr.Name = relSlash
		hdr.Method = zip.Deflate
		ew, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return cw.n, err
		}
		f, err := os.Open(full)
		if err != nil {
			_ = zw.Close()
			return cw.n, err
		}
		_, copyErr := io.Copy(ew, f)
		closeErr := f.Close()
		if copyErr != nil {
			_ = zw.Close()
			return cw.n, copyErr
		}
		if closeErr != nil {
			_ = zw.Close()
			return cw.n, closeErr
		}
	}
	if err := zw.Close(); err != nil {
		return cw.n, err
	}
	return cw.n, nil
}

// BuildManifest inspects portableDir for AzurSQL.exe and optional plugins/.
func BuildManifest(portableDir, version string) (Manifest, error) {
	exePath := filepath.Join(portableDir, ExeFileName)
	sha, size, modTime, err := FileSHA256(exePath)
	if err != nil {
		return Manifest{}, fmt.Errorf("read %s: %w", exePath, err)
	}
	if strings.TrimSpace(version) == "" {
		version = "1.5.0"
	}
	m := Manifest{
		Version:   strings.TrimSpace(version),
		ExeSHA256: sha,
		ExeSize:   size,
		BuiltAt:   modTime.UTC().Format(time.RFC3339),
	}

	pluginsDir := filepath.Join(portableDir, "plugins")
	pSha, pFiles, err := PluginsDirSnapshot(pluginsDir)
	if err != nil {
		return Manifest{}, fmt.Errorf("scan plugins dir: %w", err)
	}
	if pSha != "" {
		zSize, zErr := BuildPluginsZip(pluginsDir, io.Discard)
		if zErr != nil {
			return Manifest{}, fmt.Errorf("measure plugins zip: %w", zErr)
		}
		m.PluginsSHA256 = pSha
		m.PluginsSize = zSize
		m.PluginFiles = pFiles
	}
	return m, nil
}

func fetchManifest(ctx context.Context, client *http.Client, baseURL string) (Manifest, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/manifest.json", nil)
	if err != nil {
		return Manifest{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return Manifest{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Manifest{}, fmt.Errorf("manifest request returned HTTP %d", resp.StatusCode)
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("decode manifest.json: %w", err)
	}
	if strings.TrimSpace(m.ExeSHA256) == "" {
		return Manifest{}, errors.New("manifest.json is missing exeSha256")
	}
	m.ExeSHA256 = strings.ToLower(strings.TrimSpace(m.ExeSHA256))
	m.PluginsSHA256 = strings.ToLower(strings.TrimSpace(m.PluginsSHA256))
	return m, nil
}

// Check compares the remote manifest against the local executable and plugins directory.
func Check(ctx context.Context, channelURL, exePath, pluginsDir string, syncPlugins bool) (CheckResult, error) {
	baseURL, err := NormalizeChannelURL(channelURL)
	if err != nil {
		return CheckResult{}, err
	}
	timeout := 4 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem > 0 && rem < timeout {
			timeout = rem
		}
	}
	client := NewHTTPClient(timeout)
	m, err := fetchManifest(ctx, client, baseURL)
	if err != nil {
		return CheckResult{}, err
	}

	curSha, _, _, err := FileSHA256(exePath)
	if err != nil {
		return CheckResult{}, fmt.Errorf("hash current executable: %w", err)
	}
	curSha = strings.ToLower(curSha)
	exeChanged := curSha != m.ExeSHA256

	pluginsChanged := false
	if syncPlugins && m.PluginsSHA256 != "" {
		localPSHA, _, pErr := PluginsDirSnapshot(pluginsDir)
		if pErr != nil {
			return CheckResult{}, fmt.Errorf("hash local plugins: %w", pErr)
		}
		pluginsChanged = strings.ToLower(localPSHA) != m.PluginsSHA256
	}

	available := exeChanged || (syncPlugins && pluginsChanged)
	var summary string
	switch {
	case exeChanged && pluginsChanged:
		summary = fmt.Sprintf("Update available: %s + plugins (%.1f MB)", ExeFileName, float64(m.ExeSize)/(1024*1024))
	case exeChanged:
		summary = fmt.Sprintf("Update available: %s v%s (%.1f MB)", ExeFileName, m.Version, float64(m.ExeSize)/(1024*1024))
	case pluginsChanged:
		summary = "Plugin updates available."
	default:
		summary = "AzurSQL is up to date."
	}

	return CheckResult{
		Available:        available,
		ExeChanged:       exeChanged,
		PluginsChanged:   pluginsChanged,
		ChannelURL:       baseURL,
		CurrentSHA256:    curSha,
		RemoteVersion:    m.Version,
		RemoteSHA256:     m.ExeSHA256,
		RemoteSize:       m.ExeSize,
		BuiltAt:          m.BuiltAt,
		PluginsAvailable: m.PluginsSHA256 != "",
		Summary:          summary,
	}, nil
}

// DownloadAndStage downloads updated executable (verified by SHA-256) and optionally syncs plugins/.
func DownloadAndStage(ctx context.Context, channelURL, exePath, pluginsDir string, syncPlugins bool) (stagedExe string, updatedPlugins bool, manifest Manifest, err error) {
	baseURL, err := NormalizeChannelURL(channelURL)
	if err != nil {
		return "", false, Manifest{}, err
	}
	client := NewHTTPClient(60 * time.Second)
	manifest, err = fetchManifest(ctx, client, baseURL)
	if err != nil {
		return "", false, Manifest{}, err
	}

	curSha, _, _, err := FileSHA256(exePath)
	if err != nil {
		return "", false, manifest, fmt.Errorf("hash current executable: %w", err)
	}
	if strings.ToLower(curSha) != manifest.ExeSHA256 {
		tmpExe := exePath + ".new"
		if err := downloadAndVerifyExe(ctx, client, baseURL+"/download/"+ExeFileName, tmpExe, manifest.ExeSHA256); err != nil {
			_ = os.Remove(tmpExe)
			return "", false, manifest, err
		}
		stagedExe = tmpExe
	}

	if syncPlugins && manifest.PluginsSHA256 != "" {
		localPSHA, _, pErr := PluginsDirSnapshot(pluginsDir)
		if pErr != nil {
			return stagedExe, false, manifest, fmt.Errorf("hash local plugins: %w", pErr)
		}
		if strings.ToLower(localPSHA) != manifest.PluginsSHA256 {
			if err := downloadAndExtractPlugins(ctx, client, baseURL+"/download/plugins.zip", pluginsDir); err != nil {
				return stagedExe, false, manifest, err
			}
			updatedPlugins = true
		}
	}

	return stagedExe, updatedPlugins, manifest, nil
}

func downloadAndVerifyExe(ctx context.Context, client *http.Client, dlURL, destPath, expectedSHA string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download executable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download executable returned HTTP %d", resp.StatusCode)
	}

	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("create staged executable: %w", err)
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("write staged executable: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close staged executable: %w", closeErr)
	}

	gotSHA := hex.EncodeToString(h.Sum(nil))
	if strings.ToLower(gotSHA) != strings.ToLower(expectedSHA) {
		return fmt.Errorf("SHA-256 mismatch (expected %s, got %s)", expectedSHA, gotSHA)
	}
	return nil
}

func downloadAndExtractPlugins(ctx context.Context, client *http.Client, dlURL, pluginsDir string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download plugins archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download plugins archive returned HTTP %d", resp.StatusCode)
	}

	tmpZip, err := os.CreateTemp("", "azursql-plugins-*.zip")
	if err != nil {
		return err
	}
	tmpZipPath := tmpZip.Name()
	defer os.Remove(tmpZipPath)

	if _, err := io.Copy(tmpZip, resp.Body); err != nil {
		_ = tmpZip.Close()
		return fmt.Errorf("save plugins archive: %w", err)
	}
	if err := tmpZip.Close(); err != nil {
		return err
	}

	zr, err := zip.OpenReader(tmpZipPath)
	if err != nil {
		return fmt.Errorf("open plugins archive: %w", err)
	}
	defer zr.Close()

	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return fmt.Errorf("create plugins dir: %w", err)
	}
	absBase, err := filepath.Abs(pluginsDir)
	if err != nil {
		return err
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleanSlash := path.Clean("/" + strings.ReplaceAll(f.Name, `\`, "/"))
		cleanSlash = strings.TrimPrefix(cleanSlash, "/")
		if cleanSlash == "" || strings.HasPrefix(cleanSlash, "..") || strings.Contains(cleanSlash, ":") {
			return fmt.Errorf("unsafe plugin archive path %q", f.Name)
		}
		target := filepath.Join(absBase, filepath.FromSlash(cleanSlash))
		rel, err := filepath.Rel(absBase, target)
		if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return fmt.Errorf("plugin archive path escapes directory: %q", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		tmpTarget := target + ".tmp"
		out, err := os.OpenFile(tmpTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeOutErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			_ = os.Remove(tmpTarget)
			return copyErr
		}
		if closeOutErr != nil {
			_ = os.Remove(tmpTarget)
			return closeOutErr
		}
		if err := os.Rename(tmpTarget, target); err != nil {
			_ = os.Remove(tmpTarget)
			return err
		}
	}
	return nil
}

// SwapExecutable atomically moves the current executable to .old and installs stagedExePath.
func SwapExecutable(exePath, stagedExePath string) error {
	oldPath := exePath + ".old"
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale backup executable: %w", err)
	}
	if err := os.Rename(exePath, oldPath); err != nil {
		return fmt.Errorf("move current executable aside: %w", err)
	}
	if err := os.Rename(stagedExePath, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		return fmt.Errorf("install new executable: %w", err)
	}
	return nil
}

// CleanupOldExecutable silently deletes leftover .old / .new artifacts from a previous self-update.
func CleanupOldExecutable(exePath string) {
	if strings.TrimSpace(exePath) == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
	_ = os.Remove(exePath + ".new")
}
