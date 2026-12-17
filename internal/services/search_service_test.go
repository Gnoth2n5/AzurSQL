package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"azursql/internal/oracle"
)

func init() {
	sql.Register("azur_g05_search_mock", &g05SearchDriver{})
}

type g05SearchDriver struct{}

func (d *g05SearchDriver) Open(string) (driver.Conn, error) { return &g05SearchConn{}, nil }

type g05SearchConn struct{}

func (c *g05SearchConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not impl") }
func (c *g05SearchConn) Close() error                        { return nil }
func (c *g05SearchConn) Begin() (driver.Tx, error)           { return &g04MockTx{}, nil }
func (c *g05SearchConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}

func (c *g05SearchConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	up := strings.ToUpper(query)
	switch {
	case strings.Contains(up, "FROM ALL_TABLES"):
		return &g04MemRows{
			cols: []string{"TABLE_NAME", "NUM_ROWS"},
			data: [][]driver.Value{
				{"ORDERS", int64(100)},
				{"ORDERS_LOG", int64(50)},
				{"BIG_ITEMS", int64(5000000)},
			},
		}, nil
	case strings.Contains(up, "FROM ALL_TAB_COLUMNS"):
		return &g04MemRows{
			cols: []string{"TABLE_NAME", "COLUMN_NAME"},
			data: [][]driver.Value{
				{"ORDERS", "LOT_CODE"},
				{"ORDERS", "NOTE"},
				{"ORDERS_LOG", "LOT_CODE"},
				{"BIG_ITEMS", "LOT_CODE"},
			},
		}, nil
	case strings.Contains(up, "EXISTS"):
		if strings.Contains(up, `"ORDERS"`) {
			return &g04MemRows{cols: []string{"1"}, data: [][]driver.Value{{int64(1)}}}, nil
		}
		return &g04MemRows{cols: []string{"1"}, data: nil}, nil
	case strings.Contains(up, "COUNT(CASE WHEN"):
		return &g04MemRows{
			cols: []string{"C1", "C2"},
			data: [][]driver.Value{{int64(3), int64(0)}},
		}, nil
	}
	return &g04MemRows{cols: []string{"X"}, data: nil}, io.EOF
}

type g05OracleDriver struct {
	openCount atomic.Int64
}

func (d *g05OracleDriver) Open(context.Context, oracle.ConnConfig) (oracle.RawSession, error) {
	d.openCount.Add(1)
	db, err := sql.Open("azur_g05_search_mock", "")
	if err != nil {
		return nil, err
	}
	return &sqliteMockSession{db: db}, nil
}

func TestSearchServiceFiltersAndWorkerPool(t *testing.T) {
	if !matchesAnySkipPattern("PPSFC_LOG", []string{"*_LOG", "*TEMP*"}) {
		t.Fatalf("expected *_LOG skip match")
	}
	if matchesAnySkipPattern("PPSFCDATA", []string{"*_LOG", "*TEMP*", "*_HIS"}) {
		t.Fatalf("did not expect PPSFCDATA to match skip patterns")
	}

	drv := &g05OracleDriver{}
	mgr := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	defer mgr.Stop()
	if _, err := mgr.ConnectTab(context.Background(), "srch-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}

	baseG := runtime.NumGoroutine()
	svc := NewSearchService(drv, mgr, oracle.NoopEmitter{})
	res, err := svc.StartQuickSearch(context.Background(), QuickSearchRequest{
		TabID:        "srch-1",
		Owner:        "APP",
		SearchValue:  "P136F",
		ExactMatch:   false,
		SkipPatterns: []string{"*_LOG"},
		MaxRows:      2000000,
		Workers:      4,
	})
	if err != nil {
		t.Fatalf("StartQuickSearch: %v", err)
	}
	// Only ORDERS should be scanned (ORDERS_LOG skipped by *_LOG, BIG_ITEMS skipped by MaxRows)
	if res.TotalTables != 1 || res.ScannedTables != 1 || res.TotalHits != 1 {
		t.Fatalf("unexpected search summary: %+v", res)
	}
	if res.Hits[0].TableName != "ORDERS" || res.Hits[0].ColumnName != "LOT_CODE" || res.Hits[0].MatchCount != 3 {
		t.Fatalf("unexpected search hit: %+v", res.Hits[0])
	}
	if !strings.Contains(res.Hits[0].SampleSQL, `SELECT t.*, t.rowid FROM "APP"."ORDERS"`) {
		t.Fatalf("unexpected sample SQL: %s", res.Hits[0].SampleSQL)
	}

	time.Sleep(20 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > baseG+4 {
		t.Fatalf("potential goroutine leak: before=%d after=%d", baseG, after)
	}
}
