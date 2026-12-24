package services

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"azursql/internal/importer"
	"azursql/internal/oracle"

	go_ora "github.com/sijms/go-ora/v2"
)

func TestNormalizeNumberForGoOraRoundTrip(t *testing.T) {
	cases := []struct {
		in   string
		norm string
		want string
	}{
		{"0", "0", "0"},
		{"-0", "0", "0"},
		{"0.00", "0", "0"},
		{"007", "7", "7"},
		{"007.500", "7.5", "7.5"},
		{"0.5", "5e-1", "0.5"},
		{"0.05", "5e-2", "0.05"},
		{"0.005", "5e-3", "0.005"},
		{"-0.005", "-5e-3", "-0.005"},
		{"0.00525", "5.25e-3", "0.00525"},
		{"123.45", "123.45", "123.45"},
		{"1234567890123456789012345", "1234567890123456789012345", "1234567890123456789012345"},
	}

	for _, tc := range cases {
		gotNorm := normalizeNumberForGoOra(tc.in)
		if gotNorm != tc.norm {
			t.Errorf("normalizeNumberForGoOra(%q) = %q, want %q", tc.in, gotNorm, tc.norm)
		}
		num, err := go_ora.NewNumberFromString(gotNorm)
		if err != nil {
			t.Errorf("go_ora.NewNumberFromString(%q) failed: %v", gotNorm, err)
			continue
		}
		gotStr, err := num.String()
		if err != nil {
			t.Errorf("num.String() for %q failed: %v", tc.in, err)
			continue
		}
		if gotStr != tc.want {
			t.Errorf("round-trip %q (norm=%q) = %q, want %q", tc.in, gotNorm, gotStr, tc.want)
		}
	}
}

type bulkExecCall struct {
	query string
	args  []any
}

type bulkMockSession struct {
	mu         sync.Mutex
	inTx       bool
	committed  int
	rolledBack int
	calls      []bulkExecCall
	onExec     func(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (s *bulkMockSession) Ping(context.Context) error { return nil }
func (s *bulkMockSession) BeginTx(context.Context) error {
	s.mu.Lock()
	s.inTx = true
	s.mu.Unlock()
	return nil
}
func (s *bulkMockSession) Commit() error {
	s.mu.Lock()
	s.inTx = false
	s.committed++
	s.mu.Unlock()
	return nil
}
func (s *bulkMockSession) Rollback() error {
	s.mu.Lock()
	s.inTx = false
	s.rolledBack++
	s.mu.Unlock()
	return nil
}
func (s *bulkMockSession) InTx() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inTx
}
func (s *bulkMockSession) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s.mu.Lock()
	copied := make([]any, len(args))
	copy(copied, args)
	s.calls = append(s.calls, bulkExecCall{query: query, args: copied})
	fn := s.onExec
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, query, args...)
	}
	return nil, nil
}
func (s *bulkMockSession) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, nil
}
func (s *bulkMockSession) SessionID(context.Context) (string, error) { return "99", nil }
func (s *bulkMockSession) Close() error                              { return nil }

func TestImportService_ExecuteBulkImport(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "rows.csv")
	content := "NAME,QTY,DT\n" +
		"R1,10,2026-12-24\n" +
		"R2,0.005,2026-12-25\n" +
		"R3,,\n"
	if err := os.WriteFile(csvPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	cols := []importer.ColumnMap{
		{SourceIndex: 0, TargetColumn: "NAME", DataType: "VARCHAR2", Include: true},
		{SourceIndex: 1, TargetColumn: "QTY", DataType: "NUMBER", Include: true},
		{SourceIndex: 2, TargetColumn: "DT", DataType: "DATE", Include: true},
	}

	sess := &bulkMockSession{}
	emitter := &recordingEmitter{}
	sm := oracle.NewSessionManager(&singleMockDriver{sess: sess}, emitter)
	ctx := context.Background()
	if _, err := sm.ConnectTab(ctx, "imp-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer sm.Stop()

	svc := NewImportService(sm, emitter)

	// 1. BatchSize=2 over 3 rows -> truncate + 2-row slice bind + 1-row scalar bind + commit.
	res, err := svc.ExecuteBulkImport(ctx, BulkImportRequest{
		TabID: "imp-1",
		Build: importer.BuildRequest{
			FilePath:      csvPath,
			HasHeader:     true,
			TrimValues:    true,
			TargetOwner:   "APP",
			TargetTable:   "TEST_IMP",
			DuplicateMode: "normal",
			BatchSize:     2,
			Columns:       cols,
		},
		BeforeMode:        "truncate",
		CommitAfterImport: true,
	})
	if err != nil {
		t.Fatalf("ExecuteBulkImport failed: %v", err)
	}
	if res.InsertedRows != 3 || res.Batches != 2 || !res.Committed || res.DirtyTx {
		t.Fatalf("unexpected bulk result: %+v", res)
	}
	if sess.committed != 1 {
		t.Fatalf("expected 1 commit, got %d", sess.committed)
	}
	if len(sess.calls) != 3 {
		t.Fatalf("expected 3 exec calls (TRUNCATE + 2 batches), got %d", len(sess.calls))
	}
	if !strings.HasPrefix(sess.calls[0].query, "TRUNCATE TABLE APP.TEST_IMP") {
		t.Fatalf("expected TRUNCATE first, got %q", sess.calls[0].query)
	}
	// First insert batch (2 rows) must pass typed slices.
	if _, ok := sess.calls[1].args[0].([]sql.NullString); !ok {
		t.Fatalf("expected []sql.NullString for batch 1 col 0, got %T", sess.calls[1].args[0])
	}
	if nums, ok := sess.calls[1].args[1].([]*go_ora.Number); !ok || len(nums) != 2 {
		t.Fatalf("expected []*go_ora.Number len=2 for batch 1 col 1, got %T", sess.calls[1].args[1])
	}
	if _, ok := sess.calls[1].args[2].([]go_ora.NullTimeStamp); !ok {
		t.Fatalf("expected []go_ora.NullTimeStamp for batch 1 col 2, got %T", sess.calls[1].args[2])
	}
	// Trailing 1-row batch must pass scalar values.
	if v, ok := sess.calls[2].args[0].(sql.NullString); !ok || v.String != "R3" {
		t.Fatalf("expected scalar sql.NullString R3 for batch 2 col 0, got %#v", sess.calls[2].args[0])
	}
	if v, ok := sess.calls[2].args[1].(*go_ora.Number); !ok || v != nil {
		t.Fatalf("expected nil *go_ora.Number for batch 2 col 1, got %#v", sess.calls[2].args[1])
	}
	if v, ok := sess.calls[2].args[2].(go_ora.NullTimeStamp); !ok || v.Valid {
		t.Fatalf("expected null go_ora.NullTimeStamp for batch 2 col 2, got %#v", sess.calls[2].args[2])
	}

	progressCount := 0
	for _, ev := range emitter.events {
		if ev == "import:progress" {
			progressCount++
		}
	}
	if progressCount != 2 {
		t.Fatalf("expected 2 import:progress events, got %d", progressCount)
	}

	// 2. Delete mode + uncommitted + cancellation after batch 1.
	sess.mu.Lock()
	sess.calls = nil
	sess.onExec = func(_ context.Context, query string, _ ...any) (sql.Result, error) {
		if strings.HasPrefix(query, "INSERT INTO") {
			svc.CancelTab("imp-1")
		}
		return nil, nil
	}
	sess.mu.Unlock()

	cancelRes, err := svc.ExecuteBulkImport(ctx, BulkImportRequest{
		TabID: "imp-1",
		Build: importer.BuildRequest{
			FilePath:      csvPath,
			HasHeader:     true,
			TrimValues:    true,
			TargetOwner:   "APP",
			TargetTable:   "TEST_IMP",
			DuplicateMode: "normal",
			BatchSize:     2,
			Columns:       cols,
		},
		BeforeMode:        "delete",
		CommitAfterImport: false,
	})
	if err != nil {
		t.Fatalf("cancelled ExecuteBulkImport returned unexpected error: %v", err)
	}
	if !cancelRes.Cancelled || cancelRes.InsertedRows != 2 || !cancelRes.DirtyTx {
		t.Fatalf("unexpected cancelled result: %+v", cancelRes)
	}
	if !strings.HasPrefix(sess.calls[0].query, "DELETE FROM APP.TEST_IMP") {
		t.Fatalf("expected DELETE first, got %q", sess.calls[0].query)
	}
}
