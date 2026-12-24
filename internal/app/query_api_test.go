package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveExportTarget(t *testing.T) {
	dataDir := t.TempDir()
	api := NewQueryAPI(nil, nil, dataDir)

	// 1. Default fallback to <dataDir>/export and auto-append extension.
	info, err := api.ResolveExportTarget("", "ppship", "xlsx")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	wantDir := filepath.Join(dataDir, "export")
	if info.Dir != wantDir || info.FileName != "ppship.xlsx" || info.FullPath != filepath.Join(wantDir, "ppship.xlsx") || info.Exists {
		t.Fatalf("unexpected target info: %+v", info)
	}

	// 2. Preserve existing uppercase extension.
	info2, err := api.ResolveExportTarget(wantDir, "report.XLSX", "xlsx")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if info2.FileName != "report.XLSX" {
		t.Fatalf("expected report.XLSX, got %q", info2.FileName)
	}

	// 3. Sanitize invalid filename characters.
	info3, err := api.ResolveExportTarget(wantDir, "a:b/c*d", "csv")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if info3.FileName != "a_b_c_d.csv" {
		t.Fatalf("expected a_b_c_d.csv, got %q", info3.FileName)
	}

	// 4. Detect existing file for overwrite confirmation.
	customDir := filepath.Join(dataDir, "custom")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	existing := filepath.Join(customDir, "exists.sql")
	if err := os.WriteFile(existing, []byte("-- test"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	info4, err := api.ResolveExportTarget(customDir, "exists", "sql")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !info4.Exists || info4.FullPath != existing {
		t.Fatalf("expected Exists=true for %q, got %+v", existing, info4)
	}
}
