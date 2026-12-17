package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"azursql/internal/oracle"
)

func init() {
	sql.Register("azur_g06_soak", &g06SoakSQLDriver{})
}

var (
	g06ForceDrop atomic.Bool
)

type g06SoakSQLDriver struct{}

func (d *g06SoakSQLDriver) Open(string) (driver.Conn, error) { return &g06SoakConn{}, nil }

type g06SoakConn struct{}

func (c *g06SoakConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not impl") }
func (c *g06SoakConn) Close() error                        { return nil }
func (c *g06SoakConn) Begin() (driver.Tx, error)           { return &g04MockTx{}, nil }

func (c *g06SoakConn) ExecContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if g06ForceDrop.Load() {
		return nil, errors.New("ORA-03114: not connected to ORACLE")
	}
	return driver.RowsAffected(1), nil
}

func (c *g06SoakConn) QueryContext(ctx context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if g06ForceDrop.Load() {
		return nil, errors.New("ORA-03113: end-of-file on communication channel")
	}
	up := strings.ToUpper(query)
	if strings.Contains(up, "100K_STREAM") {
		return &g06BigRows{total: 100000}, nil
	}
	if strings.Contains(up, "SLOW_CANCEL") {
		select {
		case <-ctx.Done():
			return nil, errors.New("ORA-01013: user requested cancel of current operation")
		case <-time.After(2 * time.Second):
		}
	}
	return &g04MemRows{
		cols: []string{"VAL"},
		data: [][]driver.Value{{"OK"}},
	}, nil
}

type g06BigRows struct {
	total int
	cur   int
}

func (r *g06BigRows) Columns() []string { return []string{"ID", "LABEL", "PAYLOAD"} }
func (r *g06BigRows) Close() error      { return nil }
func (r *g06BigRows) Next(dest []driver.Value) error {
	if r.cur >= r.total {
		return io.EOF
	}
	r.cur++
	dest[0] = int64(r.cur)
	dest[1] = fmt.Sprintf("ROW_%06d", r.cur)
	dest[2] = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	return nil
}

type g06OracleDriver struct{}

func (g06OracleDriver) Open(context.Context, oracle.ConnConfig) (oracle.RawSession, error) {
	db, err := sql.Open("azur_g06_soak", "")
	if err != nil {
		return nil, err
	}
	return &sqliteMockSession{db: db}, nil
}

type countEmitter struct {
	disconn atomic.Int64
	reconn  atomic.Int64
}

func (e *countEmitter) Emit(name string, _ ...any) {
	switch name {
	case "session:disconnected":
		e.disconn.Add(1)
	case "session:reconnected":
		e.reconn.Add(1)
	}
}

func TestHardening_NetworkDropAndReconnectSoak(t *testing.T) {
	g06ForceDrop.Store(false)
	defer g06ForceDrop.Store(false)

	runtime.GC()
	baseGoroutines := runtime.NumGoroutine()

	em := &countEmitter{}
	sm := oracle.NewSessionManager(g06OracleDriver{}, em)
	sm.SetMode(oracle.ModeMulti)
	sm.SetKeepAlive(40 * time.Millisecond)
	sm.Start()
	defer sm.Stop()

	qs := NewQueryService(sm, oracle.NoopEmitter{})
	ctx := context.Background()
	const numTabs = 20
	for i := 0; i < numTabs; i++ {
		tabID := fmt.Sprintf("soak-tab-%d", i)
		if _, err := sm.ConnectTab(ctx, tabID, 1, "SOAK", "QAS", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
			t.Fatalf("connect %s: %v", tabID, err)
		}
	}

	// Phase 1: Rapid concurrent queries + repeated Break bursts
	var wg sync.WaitGroup
	for i := 0; i < numTabs; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			tabID := fmt.Sprintf("soak-tab-%d", idx)
			if idx%4 == 0 {
				go func() {
					time.Sleep(15 * time.Millisecond)
					qs.CancelTab(tabID)
				}()
				_, _ = qs.Execute(ctx, ExecuteRequest{TabID: tabID, SQL: "SELECT * FROM SLOW_CANCEL"})
			} else {
				res, err := qs.Execute(ctx, ExecuteRequest{TabID: tabID, SQL: "SELECT 1 FROM DUAL"})
				if err != nil || res.Results[0].Error != "" {
					t.Errorf("soak query %s failed: err=%v res=%+v", tabID, err, res)
				}
			}
		}(i)
	}
	wg.Wait()

	// Phase 2: Sudden network drop across all 20 tabs -> zero panic, safe StatusDisconnected
	g06ForceDrop.Store(true)
	for i := 0; i < numTabs; i++ {
		tabID := fmt.Sprintf("soak-tab-%d", i)
		res, err := qs.Execute(ctx, ExecuteRequest{TabID: tabID, SQL: "SELECT 1 FROM DUAL"})
		if err != nil {
			t.Fatalf("expected handled disconnect instead of top-level err on %s: %v", tabID, err)
		}
		if res.Results[0].Error == "" {
			t.Fatalf("expected ORA-03113 disconnect error on %s", tabID)
		}
	}
	if em.disconn.Load() < numTabs {
		t.Fatalf("expected >= %d disconnect events, got %d", numTabs, em.disconn.Load())
	}

	// Phase 3: Network restores -> ReconnectTab succeeds on all 20 tabs
	g06ForceDrop.Store(false)
	for i := 0; i < numTabs; i++ {
		tabID := fmt.Sprintf("soak-tab-%d", i)
		info, err := sm.ReconnectTab(ctx, tabID)
		if err != nil || info.Status != oracle.StatusConnected {
			t.Fatalf("ReconnectTab(%s) failed: err=%v info=%+v", tabID, err, info)
		}
		qs.CloseTabCursors(tabID)
		_ = sm.DisconnectTab(tabID)
	}
	sm.Stop()

	time.Sleep(40 * time.Millisecond)
	runtime.GC()
	afterG := runtime.NumGoroutine()
	if afterG > baseGoroutines+6 {
		t.Fatalf("goroutine leak detected: base=%d after=%d", baseGoroutines, afterG)
	}
	if qs.ActiveCursorCount() != 0 {
		t.Fatalf("expected 0 active cursors after soak, got %d", qs.ActiveCursorCount())
	}
}

func TestHardening_MemoryAndCursorLeak(t *testing.T) {
	g06ForceDrop.Store(false)
	runtime.GC()
	var mBefore runtime.MemStats
	runtime.ReadMemStats(&mBefore)
	baseG := runtime.NumGoroutine()

	sm := oracle.NewSessionManager(g06OracleDriver{}, oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	qs := NewQueryService(sm, oracle.NoopEmitter{})
	ctx := context.Background()
	tmpDir := t.TempDir()

	// Open 24 tabs, stream 100k rows through FetchNextPage, FetchAll, and full XLSX/CSV export, then close cleanly
	const numTabs = 24
	for i := 0; i < numTabs; i++ {
		tabID := fmt.Sprintf("mem-tab-%d", i)
		if _, err := sm.ConnectTab(ctx, tabID, 1, "MEM", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
			t.Fatal(err)
		}
		res, err := qs.Execute(ctx, ExecuteRequest{
			TabID:    tabID,
			SQL:      "SELECT * FROM 100K_STREAM",
			PageSize: 100,
		})
		if err != nil || len(res.Results) != 1 || !res.Results[0].HasMore {
			t.Fatalf("tab %s initial stream failed: err=%v res=%+v", tabID, err, res)
		}
		rs := res.Results[0]

		switch i % 3 {
		case 0:
			// Drain full 100k cursor via FetchAll on first tab, others partial
			if i == 0 {
				all, fErr := qs.FetchAll(ctx, rs.ResultID, 150000)
				if fErr != nil || all.TotalFetched != 100000 || all.HasMore {
					t.Fatalf("FetchAll 100k failed: err=%v total=%d hasMore=%v", fErr, all.TotalFetched, all.HasMore)
				}
			} else {
				if _, fErr := qs.FetchNextPage(rs.ResultID, 500); fErr != nil {
					t.Fatalf("FetchNextPage failed: %v", fErr)
				}
			}
		case 1:
			// Stream full cursor directly to CSV without retaining rows in RAM
			if i == 1 {
				sum, eErr := qs.ExportResult(ctx, ExportRequest{
					FilePath:  filepath.Join(tmpDir, "stream_100k.csv"),
					Format:    "csv",
					ResultID:  rs.ResultID,
					StreamAll: true,
					Columns:   rs.Columns,
					Rows:      rs.Rows,
				})
				if eErr != nil || sum.RowCount != 100000 {
					t.Fatalf("CSV stream 100k failed: err=%v sum=%+v", eErr, sum)
				}
			}
		case 2:
			// Stream 10k XLSX export sample
			if i == 2 {
				sum, eErr := qs.ExportResult(ctx, ExportRequest{
					FilePath:  filepath.Join(tmpDir, "sample.xlsx"),
					Format:    "xlsx",
					ResultID:  rs.ResultID,
					StreamAll: false,
					Columns:   rs.Columns,
					Rows:      rs.Rows,
				})
				if eErr != nil || sum.RowCount != 100 {
					t.Fatalf("XLSX export failed: err=%v sum=%+v", eErr, sum)
				}
			}
		}

		qs.CloseTabCursors(tabID)
		_ = sm.DisconnectTab(tabID)
	}
	sm.Stop()

	runtime.GC()
	runtime.GC()
	time.Sleep(30 * time.Millisecond)

	var mAfter runtime.MemStats
	runtime.ReadMemStats(&mAfter)
	afterG := runtime.NumGoroutine()

	if qs.ActiveCursorCount() != 0 {
		t.Fatalf("cursor leak: ActiveCursorCount=%d (expected 0)", qs.ActiveCursorCount())
	}
	if afterG > baseG+5 {
		t.Fatalf("goroutine leak: base=%d after=%d", baseG, afterG)
	}

	heapBeforeMB := float64(mBefore.HeapAlloc) / (1024 * 1024)
	heapAfterMB := float64(mAfter.HeapAlloc) / (1024 * 1024)
	t.Logf("Hardening MemStats: HeapBefore=%.2f MB HeapAfter=%.2f MB Goroutines=%d->%d ActiveCursors=%d",
		heapBeforeMB, heapAfterMB, baseG, afterG, qs.ActiveCursorCount())
	if heapAfterMB-heapBeforeMB > 64.0 {
		t.Fatalf("excessive retained heap after closing 24 tabs & 100k cursors: %.2f MB -> %.2f MB", heapBeforeMB, heapAfterMB)
	}
}
