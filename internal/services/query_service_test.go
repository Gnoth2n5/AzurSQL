package services

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"azursql/internal/oracle"

	"github.com/xuri/excelize/v2"
	_ "modernc.org/sqlite"
)

type sqliteMockSession struct {
	mu   sync.Mutex
	db   *sql.DB
	tx   *sql.Tx
	inTx bool
}

func (s *sqliteMockSession) Ping(context.Context) error { return s.db.Ping() }
func (s *sqliteMockSession) BeginTx(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tx != nil {
		return nil
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	s.tx = tx
	s.inTx = true
	return nil
}
func (s *sqliteMockSession) Commit() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tx == nil {
		s.inTx = false
		return nil
	}
	err := s.tx.Commit()
	s.tx = nil
	s.inTx = false
	return err
}
func (s *sqliteMockSession) Rollback() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tx == nil {
		s.inTx = false
		return nil
	}
	err := s.tx.Rollback()
	s.tx = nil
	s.inTx = false
	return err
}
func (s *sqliteMockSession) InTx() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inTx
}
func (s *sqliteMockSession) SessionID(context.Context) (string, error) { return "99", nil }
func (s *sqliteMockSession) Close() error                            { return s.db.Close() }
func (s *sqliteMockSession) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s.mu.Lock()
	tx := s.tx
	s.mu.Unlock()
	if tx != nil {
		return tx.ExecContext(ctx, query, args...)
	}
	return s.db.ExecContext(ctx, query, args...)
}
func (s *sqliteMockSession) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	s.mu.Lock()
	tx := s.tx
	s.mu.Unlock()
	if tx != nil {
		return tx.QueryContext(ctx, query, args...)
	}
	return s.db.QueryContext(ctx, query, args...)
}

type sqliteMockDriver struct {
	seedSQL string
}

func (d *sqliteMockDriver) Open(_ context.Context, _ oracle.ConnConfig) (oracle.RawSession, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	if d.seedSQL != "" {
		if _, err := db.Exec(d.seedSQL); err != nil {
			return nil, err
		}
	}
	return &sqliteMockSession{db: db}, nil
}

func TestQueryServicePaginationBatchAndExport(t *testing.T) {
	seed := `CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT);`
	for i := 1; i <= 15; i++ {
		seed += "INSERT INTO items(id, name) VALUES(" + string(rune('0'+i/10)) + string(rune('0'+i%10)) + ", 'Row " + string(rune('0'+i/10)) + string(rune('0'+i%10)) + "');"
	}

	drv := &sqliteMockDriver{seedSQL: seed}
	mgr := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := mgr.ConnectTab(ctx, "tab-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "U", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()

	qs := NewQueryService(mgr, oracle.NoopEmitter{})

	// 1. Query with lazy pagination
	resp, err := qs.Execute(ctx, ExecuteRequest{
		TabID:    "tab-1",
		SQL:      "SELECT id, name FROM items ORDER BY id;",
		PageSize: 5,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(resp.Results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(resp.Results))
	}
	r0 := resp.Results[0]
	if r0.Error != "" || len(r0.Rows) != 5 || !r0.HasMore {
		t.Fatalf("unexpected page 1: rows=%d hasMore=%v err=%s", len(r0.Rows), r0.HasMore, r0.Error)
	}
	if resp.DirtyTx {
		t.Fatalf("expected DirtyTx=false after SELECT")
	}

	// Fetch page 2 (5 rows)
	p2, err := qs.FetchNextPage(r0.ResultID, 5)
	if err != nil || len(p2.Rows) != 5 || !p2.HasMore || p2.TotalFetched != 10 {
		t.Fatalf("unexpected page 2: %+v err=%v", p2, err)
	}

	// Export loaded + stream remaining directly to XLSX, CSV, SQL
	dir := t.TempDir()
	xlsxPath := filepath.Join(dir, "out.xlsx")
	sumX, err := qs.ExportResult(ctx, ExportRequest{
		FilePath:  xlsxPath,
		Format:    "xlsx",
		ResultID:  r0.ResultID,
		StreamAll: true,
		Columns:   r0.Columns,
		Rows:      append(r0.Rows, p2.Rows...),
	})
	if err != nil || sumX.RowCount != 15 {
		t.Fatalf("Export XLSX failed: sum=%+v err=%v", sumX, err)
	}
	xf, err := excelize.OpenFile(xlsxPath)
	if err != nil {
		t.Fatalf("Open exported xlsx: %v", err)
	}
	xrows, err := xf.GetRows(xf.GetSheetName(0))
	_ = xf.Close()
	if err != nil || len(xrows) != 16 { // 1 header + 15 rows
		t.Fatalf("expected 16 xlsx rows, got %d err=%v", len(xrows), err)
	}

	csvPath := filepath.Join(dir, "out.csv")
	if sumC, err := qs.ExportResult(ctx, ExportRequest{FilePath: csvPath, Format: "csv", Columns: r0.Columns, Rows: r0.Rows}); err != nil || sumC.RowCount != 5 {
		t.Fatalf("Export CSV failed: %+v err=%v", sumC, err)
	}
	sqlPath := filepath.Join(dir, "out.sql")
	if sumS, err := qs.ExportResult(ctx, ExportRequest{FilePath: sqlPath, Format: "sql", TableName: "ITEMS", Columns: r0.Columns, Rows: r0.Rows}); err != nil || sumS.RowCount != 5 {
		t.Fatalf("Export SQL failed: %+v err=%v", sumS, err)
	}
	sqlBytes, _ := os.ReadFile(sqlPath)
	if !strings.Contains(string(sqlBytes), `INSERT INTO ITEMS`) || !strings.Contains(string(sqlBytes), `COMMIT;`) {
		t.Fatalf("unexpected SQL export content: %s", string(sqlBytes))
	}

	// 2. Multi-statement DML batch + Commit clears DirtyTx
	dmlResp, err := qs.Execute(ctx, ExecuteRequest{
		TabID: "tab-1",
		SQL:   "UPDATE items SET name = 'Updated' WHERE id = 1; SELECT name FROM items WHERE id = 1;",
	})
	if err != nil || len(dmlResp.Results) != 2 || !dmlResp.DirtyTx {
		t.Fatalf("DML batch failed: resp=%+v err=%v", dmlResp, err)
	}
	if dmlResp.Results[0].RowsAffected != 1 || dmlResp.Results[1].Rows[0][0].Text != "Updated" {
		t.Fatalf("unexpected DML batch results: %+v", dmlResp.Results)
	}
	if info, err := mgr.CommitTab("tab-1"); err != nil || info.DirtyTx {
		t.Fatalf("CommitTab failed: %+v err=%v", info, err)
	}
}

func TestFormatOracleTimeAndEditPlaceholder(t *testing.T) {
	loc := time.FixedZone("ICT", 7*3600)
	tWhole := time.Date(2026, 12, 25, 13, 50, 12, 0, loc)
	tFrac := time.Date(2026, 12, 25, 13, 50, 12, 123456000, loc)

	cases := []struct {
		name   string
		val    time.Time
		dbType string
		want   string
	}{
		{"date whole", tWhole, "DATE", "2026-12-25 13:50:12"},
		{"timestamp whole", tWhole, "TimeStampDTY", "2026-12-25 13:50:12"},
		{"timestamp frac", tFrac, "TimeStampDTY", "2026-12-25 13:50:12.123456"},
		{"timestamp tz dty whole", tWhole, "TimeStampTZ_DTY", "2026-12-25 13:50:12 +07:00"},
		{"timestamp tz dty frac", tFrac, "TimeStampTZ_DTY", "2026-12-25 13:50:12.123456 +07:00"},
		{"timestamp with time zone frac", tFrac, "TIMESTAMP WITH TIME ZONE", "2026-12-25 13:50:12.123456 +07:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatCellValue(tc.val, ColumnMeta{DatabaseType: tc.dbType})
			if got.Text != tc.want {
				t.Fatalf("formatCellValue(%s) = %q, want %q", tc.dbType, got.Text, tc.want)
			}
		})
	}

	colTypes := map[string]string{
		"D":   "DATE",
		"TS":  "TimeStampDTY",
		"TST": "TimeStampTZ_DTY",
	}
	phCases := []struct {
		col  string
		val  string
		want string
	}{
		{"D", "2026-12-25 13:50:12", "TO_DATE(:1, 'YYYY-MM-DD HH24:MI:SS')"},
		{"TS", "2026-12-25 13:50:12.123456", "TO_TIMESTAMP(:1, 'YYYY-MM-DD HH24:MI:SS.FF')"},
		{"TST", "2026-12-25 13:50:12 +07:00", "TO_TIMESTAMP_TZ(:1, 'YYYY-MM-DD HH24:MI:SS TZH:TZM')"},
		{"TST", "2026-12-25 13:50:12.123456 +07:00", "TO_TIMESTAMP_TZ(:1, 'YYYY-MM-DD HH24:MI:SS.FF TZH:TZM')"},
	}
	for _, pc := range phCases {
		got, _ := formatEditPlaceholder(pc.col, pc.val, colTypes, 1)
		if got != pc.want {
			t.Fatalf("formatEditPlaceholder(%s, %q) = %q, want %q", pc.col, pc.val, got, pc.want)
		}
	}

	mgr := oracle.NewSessionManager(&sqliteMockDriver{}, oracle.NoopEmitter{})
	defer mgr.Stop()
	qs := NewQueryService(mgr, oracle.NoopEmitter{})
	sqlPath := filepath.Join(t.TempDir(), "ts.sql")
	_, err := qs.ExportResult(context.Background(), ExportRequest{
		FilePath:  sqlPath,
		Format:    "sql",
		TableName: "EVENTS",
		Columns: []ColumnMeta{
			{Name: "D", DatabaseType: "DATE"},
			{Name: "TS", DatabaseType: "TimeStampDTY"},
			{Name: "TST", DatabaseType: "TimeStampTZ_DTY"},
			{Name: "TST_WHOLE", DatabaseType: "TimeStampTZ_DTY"},
		},
		Rows: [][]CellValue{
			{
				{Text: "2026-12-25 13:50:12"},
				{Text: "2026-12-25 13:50:12.123456"},
				{Text: "2026-12-25 13:50:12.123456 +07:00"},
				{Text: "2026-12-25 13:50:12 +07:00"},
			},
		},
	})
	if err != nil {
		t.Fatalf("ExportResult sql: %v", err)
	}
	raw, err := os.ReadFile(sqlPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	sqlText := string(raw)
	for _, want := range []string{
		"TO_DATE('2026-12-25 13:50:12', 'YYYY-MM-DD HH24:MI:SS')",
		"TO_TIMESTAMP('2026-12-25 13:50:12.123456', 'YYYY-MM-DD HH24:MI:SS.FF')",
		"TO_TIMESTAMP_TZ('2026-12-25 13:50:12.123456 +07:00', 'YYYY-MM-DD HH24:MI:SS.FF TZH:TZM')",
		"TO_TIMESTAMP_TZ('2026-12-25 13:50:12 +07:00', 'YYYY-MM-DD HH24:MI:SS TZH:TZM')",
	} {
		if !strings.Contains(sqlText, want) {
			t.Fatalf("expected SQL export to contain %q, got:\n%s", want, sqlText)
		}
	}
}

func TestApplyExecErrorCancelVsTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var timedOut atomic.Bool
	var rs QueryResultSet
	rawCancelErr := errors.New("ORA-01013: user requested cancel of current operation\n error occur at position: 140")
	applyExecError(ctx, &timedOut, 30, &rs, rawCancelErr)
	if !rs.Cancelled {
		t.Fatalf("expected rs.Cancelled=true on user cancel, got false")
	}
	if rs.Error != "ORA-01013: query cancelled by user" {
		t.Fatalf("unexpected cancel error message: %q", rs.Error)
	}
	if strings.Contains(rs.Error, "error occur at position") {
		t.Fatalf("cancel error should strip go-ora position suffix, got %q", rs.Error)
	}

	var rsTimeout QueryResultSet
	timedOut.Store(true)
	applyExecError(ctx, &timedOut, 15, &rsTimeout, rawCancelErr)
	if rsTimeout.Cancelled {
		t.Fatalf("expected rsTimeout.Cancelled=false on query timeout")
	}
	if !strings.Contains(rsTimeout.Error, "timed out after 15s") {
		t.Fatalf("unexpected timeout error message: %q", rsTimeout.Error)
	}
}
