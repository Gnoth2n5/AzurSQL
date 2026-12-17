package services

import (
	"context"
	"strings"
	"testing"

	"azursql/internal/oracle"
)

func TestBrowserServiceValidationAndLikePattern(t *testing.T) {
	if p := buildLikePattern(""); p != "%" {
		t.Fatalf("expected '%%', got %q", p)
	}
	if p := buildLikePattern("ppsfc"); p != "%PPSFC%" {
		t.Fatalf("expected '%%PPSFC%%', got %q", p)
	}
	if p := buildLikePattern("PPSFC_%"); p != "PPSFC_%" {
		t.Fatalf("expected wildcard preserved, got %q", p)
	}

	drv := &sqliteMockDriver{seedSQL: `CREATE TABLE t(x INT);`}
	mgr := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := mgr.ConnectTab(ctx, "tab-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "U", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()

	bs := NewBrowserService(mgr)
	if _, err := bs.ListObjects(ctx, "tab-1", "MY", "BAD_TYPE", ""); err == nil || !strings.Contains(err.Error(), "unsupported object type") {
		t.Fatalf("expected unsupported type error, got %v", err)
	}
	if err := bs.DropObject(ctx, "tab-1", "U", "BAD_TYPE", "X"); err == nil {
		t.Fatalf("expected disallowed drop type error")
	}
	if _, err := bs.RecompileObject(ctx, "tab-1", "U", "TABLE", "X"); err == nil {
		t.Fatalf("expected cannot recompile TABLE error")
	}
}
