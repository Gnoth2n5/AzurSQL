package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"azursql/internal/config"
)

func TestListCustomThemes(t *testing.T) {
	dataDir := t.TempDir()
	api := NewConnectionAPI(config.Paths{DataDir: dataDir}, nil, nil, nil, nil)

	// Missing directory returns non-nil empty slice (JSON "[]").
	empty, err := api.ListCustomThemes()
	if err != nil {
		t.Fatalf("ListCustomThemes missing dir: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}
	b, _ := json.Marshal(empty)
	if string(b) != "[]" {
		t.Fatalf("expected JSON [], got %s", string(b))
	}

	themesDir := filepath.Join(dataDir, "themes")
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		t.Fatalf("mkdir themes: %v", err)
	}
	// Valid theme
	if err := os.WriteFile(filepath.Join(themesDir, "Catppuccin Mocha.json"), []byte(`{"name":"Catppuccin","mode":"dark","colors":{"surface":"#1E1E2E"}}`), 0o644); err != nil {
		t.Fatalf("write valid theme: %v", err)
	}
	// Invalid JSON must be skipped safely
	if err := os.WriteFile(filepath.Join(themesDir, "broken.json"), []byte(`{invalid`), 0o644); err != nil {
		t.Fatalf("write broken theme: %v", err)
	}
	// Example file must be ignored
	if err := os.WriteFile(filepath.Join(themesDir, "demo.json.example"), []byte(`{"name":"Demo"}`), 0o644); err != nil {
		t.Fatalf("write example: %v", err)
	}
	// Oversized file (> 128 KB) must be skipped safely
	big := make([]byte, 130*1024)
	for i := range big {
		big[i] = ' '
	}
	big[0] = '{'
	big[len(big)-1] = '}'
	if err := os.WriteFile(filepath.Join(themesDir, "huge.json"), big, 0o644); err != nil {
		t.Fatalf("write huge theme: %v", err)
	}

	got, err := api.ListCustomThemes()
	if err != nil {
		t.Fatalf("ListCustomThemes populated: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 valid theme, got %d (%+v)", len(got), got)
	}
	if got[0].ID != "custom:catppuccin-mocha" || got[0].FileName != "Catppuccin Mocha.json" {
		t.Fatalf("unexpected theme metadata: %+v", got[0])
	}
}
