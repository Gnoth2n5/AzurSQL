package config

import (
	"os"
	"path/filepath"
)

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
