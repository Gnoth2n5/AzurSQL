package config

import (
	"os"
	"path/filepath"
	"strings"
)

// AppVersion is the single Go source of truth for the AzurSQL release version.
const AppVersion = "1.7.0"

// SanitizeFilename replaces Windows-forbidden and control characters with '_',
// trims leading/trailing dots and spaces, falls back when empty, and truncates to maxRunes if > 0.
func SanitizeFilename(raw, fallback string, maxRunes int) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			if r < 0x20 {
				b.WriteByte('_')
			} else {
				b.WriteRune(r)
			}
		}
	}
	clean := strings.Trim(b.String(), ". ")
	if clean == "" {
		return fallback
	}
	if maxRunes > 0 {
		if runes := []rune(clean); len(runes) > maxRunes {
			return string(runes[:maxRunes])
		}
	}
	return clean
}

// Paths holds resolved portable directories relative to the executable.
type Paths struct {
	ExeDir     string
	DataDir    string
	DBPath     string
	LogDir     string
	PluginsDir string
}

// ResolvePaths locates <exeDir>/data (or uses overrideDataDir when provided)
// and creates the data directory if it does not yet exist.
func ResolvePaths(overrideDataDir string) (Paths, error) {
	exeDir := "."
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir = filepath.Dir(exe)
	}

	dataDir := overrideDataDir
	if dataDir == "" {
		dataDir = filepath.Join(exeDir, "data")
	}
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return Paths{}, err
	}
	if err := os.MkdirAll(absData, 0o700); err != nil {
		return Paths{}, err
	}
	logDir := filepath.Join(absData, "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return Paths{}, err
	}

	return Paths{
		ExeDir:     exeDir,
		DataDir:    absData,
		DBPath:     filepath.Join(absData, "azursql.db"),
		LogDir:     logDir,
		PluginsDir: filepath.Join(exeDir, "plugins"),
	}, nil
}
