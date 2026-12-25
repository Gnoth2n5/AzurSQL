package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azursql/internal/oracle"

	"github.com/xuri/excelize/v2"
)

func TestExecuteBatchExport_CombinedBothAndDedupe(t *testing.T) {
	seed := `
		CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);
		INSERT INTO items(id, name) VALUES (1, 'A');
		INSERT INTO items(id, name) VALUES (2, 'O''Brien');
		CREATE TABLE empty_tbl (id INTEGER PRIMARY KEY, code TEXT);
	`
	drv := &sqliteMockDriver{seedSQL: seed}
	mgr := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := mgr.ConnectTab(ctx, "tab-be", 1, "DEV", "DEV", oracle.ConnConfig{Username: "U", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()

	qs := NewQueryService(mgr, oracle.NoopEmitter{})
	base := filepath.Join(t.TempDir(), "CHECK_P01.xlsx")
	res, err := qs.ExecuteBatchExport(ctx, BatchExportRequest{
		TabID:    "tab-be",
		Format:   "both",
		FileMode: "combined",
		BasePath: base,
		SQL: `
			SELECT id, name FROM items ORDER BY id;
			SELECT id, name FROM items WHERE id = 1;
			SELECT id, code FROM empty_tbl;
			SELECT * FROM missing_tbl;
		`,
		ContinueOnError: true,
		SkipEmpty:       true,
	})
	if err != nil {
		t.Fatalf("ExecuteBatchExport failed: %v", err)
	}
	if res.TotalQueries != 4 || res.SuccessCount != 2 || res.EmptyCount != 1 || res.ErrorCount != 1 || res.TotalRows != 3 {
		t.Fatalf("unexpected summary: %+v", res)
	}
	if len(res.PrimaryFiles) != 2 {
		t.Fatalf("expected 2 primary files (.xlsx + .sql), got %v", res.PrimaryFiles)
	}

	xf, err := excelize.OpenFile(res.PrimaryFiles[0])
	if err != nil {
		t.Fatalf("open xlsx: %v", err)
	}
	sheets := xf.GetSheetList()
	_ = xf.Close()
	wantSheets := []string{"_SUMMARY", "ITEMS", "ITEMS_2"}
	if strings.Join(sheets, ",") != strings.Join(wantSheets, ",") {
		t.Fatalf("sheets = %v, want %v", sheets, wantSheets)
	}

	sqlBytes, err := os.ReadFile(res.PrimaryFiles[1])
	if err != nil {
		t.Fatalf("read sql: %v", err)
	}
	sqlText := string(sqlBytes)
	if strings.Contains(sqlText, "SET DEFINE OFF") {
		t.Fatalf("did not expect SQL*Plus SET DEFINE OFF in exported SQL:\n%s", sqlText)
	}
	for _, want := range []string{
		"INSERT INTO ITEMS",
		"O''Brien",
		"-- [EMPTY 03]",
		"-- [ERROR 04]",
		"COMMIT;",
	} {
		if !strings.Contains(sqlText, want) {
			t.Fatalf("expected combined SQL to contain %q, got:\n%s", want, sqlText)
		}
	}
}

func TestExecuteBatchExport_PerQueryAndStopOnError(t *testing.T) {
	seed := `
		CREATE TABLE orders (id INTEGER PRIMARY KEY, note TEXT);
		INSERT INTO orders(id, note) VALUES (10, 'hello');
		CREATE TABLE blank_tbl (id INTEGER PRIMARY KEY);
	`
	drv := &sqliteMockDriver{seedSQL: seed}
	mgr := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := mgr.ConnectTab(ctx, "tab-pq", 1, "DEV", "DEV", oracle.ConnConfig{Username: "U", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()

	qs := NewQueryService(mgr, oracle.NoopEmitter{})
	base := filepath.Join(t.TempDir(), "PLANT_A")

	res, err := qs.ExecuteBatchExport(ctx, BatchExportRequest{
		TabID:    "tab-pq",
		Format:   "both",
		FileMode: "per_query",
		BasePath: base,
		SQL: `
			-- @sheet: ORD_CUSTOM
			-- @table: SALES.ORDERS
			SELECT id, note FROM orders;
			SELECT id FROM blank_tbl;
		`,
		ContinueOnError: true,
		SkipEmpty:       true,
	})
	if err != nil {
		t.Fatalf("ExecuteBatchExport per_query failed: %v", err)
	}
	if res.SuccessCount != 1 || res.EmptyCount != 1 || res.ErrorCount != 0 {
		t.Fatalf("unexpected per_query result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(base, "01_ORD_CUSTOM.xlsx")); err != nil {
		t.Fatalf("expected 01_ORD_CUSTOM.xlsx: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "01_ORD_CUSTOM.sql")); err != nil {
		t.Fatalf("expected 01_ORD_CUSTOM.sql: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "_SUMMARY.xlsx")); err != nil {
		t.Fatalf("expected _SUMMARY.xlsx: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "02_BLANK_TBL.xlsx")); !os.IsNotExist(err) {
		t.Fatalf("expected empty query file to be skipped")
	}
	rawSQL, _ := os.ReadFile(filepath.Join(base, "01_ORD_CUSTOM.sql"))
	if !strings.Contains(string(rawSQL), "INSERT INTO SALES.ORDERS") {
		t.Fatalf("expected @table override in per-query SQL, got:\n%s", string(rawSQL))
	}

	// ContinueOnError: false stops on missing table
	stopBase := filepath.Join(t.TempDir(), "STOP_TEST.sql")
	resStop, err := qs.ExecuteBatchExport(ctx, BatchExportRequest{
		TabID:    "tab-pq",
		Format:   "sql",
		FileMode: "combined",
		BasePath: stopBase,
		SQL: `
			SELECT * FROM missing_tbl;
			SELECT id, note FROM orders;
		`,
		ContinueOnError: false,
		SkipEmpty:       true,
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(resStop.Items) != 1 || resStop.ErrorCount != 1 || resStop.SuccessCount != 0 {
		t.Fatalf("expected stop after first error, got %+v", resStop)
	}
}
