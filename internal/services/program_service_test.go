package services

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"azursql/internal/oracle"
	"azursql/internal/storage"
)

type recordingEmitter struct {
	mu     sync.Mutex
	events []string
}

func (e *recordingEmitter) Emit(eventName string, _ ...any) {
	e.mu.Lock()
	e.events = append(e.events, eventName)
	e.mu.Unlock()
}

type programMockSession struct {
	mu       sync.Mutex
	execFn   func(query string, args ...any) (sql.Result, error)
	queryFn  func(query string, args ...any) (*sql.Rows, error)
	sqliteDB *sql.DB
}

func (s *programMockSession) Ping(context.Context) error        { return nil }
func (s *programMockSession) BeginTx(context.Context) error     { return nil }
func (s *programMockSession) Commit() error                     { return nil }
func (s *programMockSession) Rollback() error                   { return nil }
func (s *programMockSession) InTx() bool                        { return false }
func (s *programMockSession) SessionID(context.Context) (string, error) { return "77", nil }
func (s *programMockSession) Close() error {
	if s.sqliteDB != nil {
		return s.sqliteDB.Close()
	}
	return nil
}
func (s *programMockSession) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	if s.execFn != nil {
		return s.execFn(query, args...)
	}
	return nil, nil
}
func (s *programMockSession) QueryContext(_ context.Context, query string, args ...any) (*sql.Rows, error) {
	if s.queryFn != nil {
		return s.queryFn(query, args...)
	}
	return s.sqliteDB.Query(query)
}

type singleMockDriver struct {
	sess oracle.RawSession
}

func (d *singleMockDriver) Open(context.Context, oracle.ConnConfig) (oracle.RawSession, error) {
	return d.sess, nil
}

func TestParseAndFormatProgramFile(t *testing.T) {
	pck := `CREATE OR REPLACE PACKAGE app.pkg_orders AS
  PROCEDURE p_run(p_id IN NUMBER);
END pkg_orders;
/
CREATE OR REPLACE PACKAGE BODY app.pkg_orders AS
  PROCEDURE p_run(p_id IN NUMBER) IS
  BEGIN
    NULL;
  END p_run;
END pkg_orders;
/`
	src := ParseProgramFile("/tmp/pkg_orders.pck", pck)
	if !src.HasBody || src.Owner != "APP" || src.ObjectName != "PKG_ORDERS" || src.ObjectType != "PACKAGE" {
		t.Fatalf("unexpected ParseProgramFile(.pck): %+v", src)
	}
	if !strings.Contains(src.SpecSource, "PACKAGE app.pkg_orders") || !strings.Contains(src.BodySource, "PACKAGE BODY app.pkg_orders") {
		t.Fatalf("unexpected Spec/Body split: spec=%q body=%q", src.SpecSource, src.BodySource)
	}
	formatted := FormatProgramFile(src)
	if strings.Count(formatted, "\n/\n") != 2 {
		t.Fatalf("expected two '/' delimiters in FormatProgramFile, got:\n%s", formatted)
	}

	bdy := ParseProgramFile("/tmp/pkg_orders.bdy", "CREATE OR REPLACE PACKAGE BODY pkg_x IS BEGIN NULL; END;")
	if !bdy.HasBody || bdy.BodySource == "" || bdy.SpecSource != "" || bdy.ObjectName != "PKG_X" {
		t.Fatalf("unexpected .bdy parse: %+v", bdy)
	}
}

func TestCompileProgramAndErrorsMapping(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TABLE fake_errors (line INTEGER, position INTEGER, text TEXT, attribute TEXT);
		INSERT INTO fake_errors VALUES (4, 12, 'PLS-00103: Encountered the symbol "X"', 'ERROR');
	`); err != nil {
		t.Fatal(err)
	}

	var executed []string
	sess := &programMockSession{
		sqliteDB: db,
		execFn: func(query string, _ ...any) (sql.Result, error) {
			executed = append(executed, query)
			if strings.Contains(strings.ToUpper(query), "BAD_PROC") {
				return nil, errors.New("ORA-24344: success with compilation error")
			}
			return nil, nil
		},
		queryFn: func(query string, _ ...any) (*sql.Rows, error) {
			up := strings.ToUpper(query)
			switch {
			case strings.Contains(up, "FROM DUAL"):
				return db.Query(`SELECT 'APP'`)
			case strings.Contains(up, "FROM ALL_ERRORS"):
				if len(executed) > 0 && strings.Contains(strings.ToUpper(executed[len(executed)-1]), "BAD_PROC") {
					return db.Query(`SELECT line, position, text, attribute FROM fake_errors`)
				}
				return db.Query(`SELECT line, position, text, attribute FROM fake_errors WHERE 1=0`)
			case strings.Contains(up, "FROM ALL_OBJECTS"):
				if len(executed) > 0 && strings.Contains(strings.ToUpper(executed[len(executed)-1]), "BAD_PROC") {
					return db.Query(`SELECT 'INVALID'`)
				}
				return db.Query(`SELECT 'VALID'`)
			}
			return db.Query(`SELECT '' WHERE 1=0`)
		},
	}

	sm := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := sm.ConnectTab(ctx, "prog-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer sm.Stop()

	ps := NewProgramService(sm, oracle.NoopEmitter{})

	// 1. Valid compilation
	okRes, err := ps.CompileProgram(ctx, "prog-1", CompileRequest{
		Section:    "spec",
		SpecSource: "CREATE OR REPLACE PROCEDURE good_proc IS\nBEGIN\n  NULL;\nEND;\n/",
	})
	if err != nil || !okRes.OK || okRes.SpecStatus != "VALID" || len(okRes.Errors) != 0 {
		t.Fatalf("expected valid compile result, got err=%v res=%+v", err, okRes)
	}
	if strings.Contains(executed[0], "/") {
		t.Fatalf("expected trailing '/' stripped before execution, got %q", executed[0])
	}

	// 2. ORA-24344 maps ALL_ERRORS accurately
	badRes, err := ps.CompileProgram(ctx, "prog-1", CompileRequest{
		Section:    "spec",
		SpecSource: "CREATE OR REPLACE PROCEDURE bad_proc IS\nBEGIN\n  x\nEND;",
	})
	if err != nil {
		t.Fatalf("CompileProgram should map ORA-24344 into CompileResult, got err: %v", err)
	}
	if badRes.OK || badRes.SpecStatus != "INVALID" || len(badRes.Errors) != 1 {
		t.Fatalf("expected 1 mapped compile error, got %+v", badRes)
	}
	if badRes.Errors[0].Line != 4 || badRes.Errors[0].Position != 12 || badRes.Errors[0].Section != "spec" {
		t.Fatalf("unexpected error coordinates: %+v", badRes.Errors[0])
	}
}

func TestCompileInvalidObjectsOrderAndEvents(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}

	var stmts []string
	sess := &programMockSession{
		sqliteDB: db,
		execFn: func(query string, _ ...any) (sql.Result, error) {
			stmts = append(stmts, query)
			return nil, nil
		},
		queryFn: func(query string, _ ...any) (*sql.Rows, error) {
			up := strings.ToUpper(query)
			if strings.Contains(up, "FROM ALL_OBJECTS") {
				return db.Query(`SELECT 'VALID'`)
			}
			return db.Query(`SELECT 1, 1, '', '' WHERE 1=0`)
		},
	}

	em := &recordingEmitter{}
	sm := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := sm.ConnectTab(ctx, "inv-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer sm.Stop()

	ps := NewProgramService(sm, em)
	outcomes, err := ps.CompileInvalidObjects(ctx, "inv-1", []InvalidObject{
		{Owner: "APP", ObjectName: "TRG_A", ObjectType: "TRIGGER", Status: "INVALID"},
		{Owner: "APP", ObjectName: "PKG_A", ObjectType: "PACKAGE BODY", Status: "INVALID"},
		{Owner: "APP", ObjectName: "PKG_A", ObjectType: "PACKAGE", Status: "INVALID"},
		{Owner: "APP", ObjectName: "V_A", ObjectType: "VIEW", Status: "INVALID"},
	})
	if err != nil || len(outcomes) != 4 {
		t.Fatalf("CompileInvalidObjects failed: err=%v outcomes=%+v", err, outcomes)
	}
	// Dependency order: VIEW -> PACKAGE -> PACKAGE BODY -> TRIGGER
	wantOrder := []string{
		`ALTER VIEW "APP"."V_A" COMPILE`,
		`ALTER PACKAGE "APP"."PKG_A" COMPILE`,
		`ALTER PACKAGE "APP"."PKG_A" COMPILE BODY`,
		`ALTER TRIGGER "APP"."TRG_A" COMPILE`,
	}
	for i, w := range wantOrder {
		if stmts[i] != w {
			t.Fatalf("compile order[%d] = %q, want %q", i, stmts[i], w)
		}
	}
	if len(em.events) != 4 || em.events[0] != "compiler:invalid-progress" {
		t.Fatalf("expected 4 compiler:invalid-progress events, got %+v", em.events)
	}
}

func TestMetadataServiceCacheAndSQLitePersistence(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mrepo := storage.NewMetadataRepo(db)

	oraDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oraDB.Exec(`
		CREATE TABLE fake_objs (owner TEXT, object_name TEXT, object_type TEXT);
		INSERT INTO fake_objs VALUES ('APP', 'ORDERS', 'TABLE');
		INSERT INTO fake_objs VALUES ('APP', 'PKG_BILLING', 'PACKAGE');
		INSERT INTO fake_objs VALUES ('APP', 'V_ORDERS', 'VIEW');
	`); err != nil {
		t.Fatal(err)
	}

	var queries int
	sess := &programMockSession{
		sqliteDB: oraDB,
		queryFn: func(query string, _ ...any) (*sql.Rows, error) {
			queries++
			if strings.Contains(strings.ToUpper(query), "USER_OBJECTS") {
				return oraDB.Query(`SELECT owner, object_name, object_type FROM fake_objs`)
			}
			return oraDB.Query(`SELECT owner, object_name, object_type FROM fake_objs WHERE 1=0`)
		},
	}

	sm := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := sm.ConnectTab(ctx, "m-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer sm.Stop()

	ms := NewMetadataService(sm, mrepo)
	sum, err := ms.RefreshSchemaMetadata(ctx, "m-1", "prof-1")
	if err != nil || sum.ObjectCount != 3 {
		t.Fatalf("RefreshSchemaMetadata failed: err=%v sum=%+v", err, sum)
	}

	hits, err := ms.GetSchemaObjects(ctx, "m-1", "prof-1", "ORD", 20)
	if err != nil || len(hits) != 2 {
		t.Fatalf("expected 2 filtered objects (ORDERS, V_ORDERS), got err=%v hits=%+v", err, hits)
	}

	// New MetadataService instance without hitting Oracle reads directly from SQLite cache!
	queriesBefore := queries
	ms2 := NewMetadataService(sm, mrepo)
	hits2, err := ms2.GetSchemaObjects(ctx, "", "prof-1", "PKG", 10)
	if err != nil || len(hits2) != 1 || hits2[0].Name != "PKG_BILLING" {
		t.Fatalf("expected SQLite warm cache hit for PKG_BILLING, got err=%v hits=%+v", err, hits2)
	}
	if queries != queriesBefore {
		t.Fatalf("expected 0 Oracle queries on SQLite cache hit, got %d", queries-queriesBefore)
	}
}
