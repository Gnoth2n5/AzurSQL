package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

func TestMetadataService_OwnerQualifiedOnDemandAndPrefixOrder(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "meta_owner.db")
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mrepo := storage.NewMetadataRepo(db)

	oraDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer oraDB.Close()
	if _, err := oraDB.Exec(`
		CREATE TABLE fake_objs (owner TEXT, object_name TEXT, object_type TEXT);
		CREATE TABLE fake_users (username TEXT);
		INSERT INTO fake_objs VALUES ('APP', 'ORDERS', 'TABLE');
		INSERT INTO fake_users VALUES ('APP');
		INSERT INTO fake_users VALUES ('TIBCOEAI');
		INSERT INTO fake_objs VALUES ('TIBCOEAI', 'MY_ERP_LOG', 'TABLE');
		INSERT INTO fake_objs VALUES ('TIBCOEAI', 'ERPPGIRESPONSE', 'TABLE');
	`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 90; i++ {
		if _, err := oraDB.Exec(`INSERT INTO fake_objs VALUES ('TIBCOEAI', ?, 'TABLE')`, fmt.Sprintf("AAA_%02d", i)); err != nil {
			t.Fatal(err)
		}
	}

	var ownerQueries int
	sess := &programMockSession{
		sqliteDB: oraDB,
		queryFn: func(query string, args ...any) (*sql.Rows, error) {
			up := strings.ToUpper(query)
			switch {
			case strings.Contains(up, "FROM USER_OBJECTS"):
				return oraDB.Query(`SELECT owner, object_name, object_type FROM fake_objs WHERE owner = 'APP'`)
			case strings.Contains(up, "ALL_USERS"):
				return oraDB.Query(`SELECT username FROM fake_users ORDER BY username ASC`)
			case strings.Contains(up, "WHERE OWNER ="):
				ownerQueries++
				own := ""
				if len(args) > 0 {
					own, _ = args[0].(string)
				}
				return oraDB.Query(`SELECT owner, object_name, object_type FROM fake_objs WHERE owner = ? ORDER BY object_name ASC`, own)
			default:
				return oraDB.Query(`SELECT owner, object_name, object_type FROM fake_objs WHERE 1=0`)
			}
		},
	}

	sm := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := sm.ConnectTab(ctx, "m-2", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer sm.Stop()

	ms := NewMetadataService(sm, mrepo)
	if _, err := ms.RefreshSchemaMetadata(ctx, "m-2", "prof-2"); err != nil {
		t.Fatalf("RefreshSchemaMetadata failed: err=%v", err)
	}

	// 1. Typing "tibcoeai.erp" queries TIBCOEAI on demand and ranks prefix match ERPPGIRESPONSE first.
	hits, err := ms.GetSchemaObjects(ctx, "m-2", "prof-2", "tibcoeai.erp", 50)
	if err != nil {
		t.Fatalf("GetSchemaObjects(tibcoeai.erp) failed: %v", err)
	}
	if len(hits) != 2 || hits[0].Owner != "TIBCOEAI" || hits[0].Name != "ERPPGIRESPONSE" || hits[1].Name != "MY_ERP_LOG" {
		t.Fatalf("unexpected tibcoeai.erp hits: %+v", hits)
	}
	if ownerQueries != 1 {
		t.Fatalf("expected 1 owner query, got %d", ownerQueries)
	}

	// 2. Repeated lookup hits in-memory per-owner cache (0 Oracle queries).
	hits2, err := ms.GetSchemaObjects(ctx, "m-2", "prof-2", "tibcoeai.erp", 50)
	if err != nil || len(hits2) != 2 || hits2[0].Name != "ERPPGIRESPONSE" {
		t.Fatalf("repeated lookup failed: err=%v hits=%+v", err, hits2)
	}
	if ownerQueries != 1 {
		t.Fatalf("expected RAM cache hit (still 1 owner query), got %d", ownerQueries)
	}

	// 3. New MetadataService instance reads per-owner objects from SQLite without an active session.
	ms2 := NewMetadataService(sm, mrepo)
	hits3, err := ms2.GetSchemaObjects(ctx, "", "prof-2", "tibcoeai.erp", 50)
	if err != nil || len(hits3) != 2 || hits3[0].Name != "ERPPGIRESPONSE" {
		t.Fatalf("expected SQLite owner cache hit, got err=%v hits=%+v", err, hits3)
	}
	if ownerQueries != 1 {
		t.Fatalf("expected 0 Oracle queries on SQLite owner cache hit, got %d", ownerQueries)
	}

	// 4. Schema names appear in unqualified lookup (e.g. "tibco" -> TIBCOEAI SCHEMA).
	schemaHits, err := ms.GetSchemaObjects(ctx, "m-2", "prof-2", "tibco", 20)
	if err != nil {
		t.Fatalf("schema lookup failed: %v", err)
	}
	foundSchema := false
	for _, h := range schemaHits {
		if h.Name == "TIBCOEAI" && h.Type == "SCHEMA" {
			foundSchema = true
			break
		}
	}
	if !foundSchema {
		t.Fatalf("expected TIBCOEAI SCHEMA hint in %+v", schemaHits)
	}

	// 5. RefreshSchemaMetadata invalidates per-owner cache so next lookup re-queries Oracle.
	if _, err := ms.RefreshSchemaMetadata(ctx, "m-2", "prof-2"); err != nil {
		t.Fatalf("second RefreshSchemaMetadata failed: %v", err)
	}
	if _, err := ms.GetSchemaObjects(ctx, "m-2", "prof-2", "tibcoeai.", 150); err != nil {
		t.Fatalf("post-refresh owner query failed: %v", err)
	}
	if ownerQueries != 2 {
		t.Fatalf("expected owner cache invalidation after refresh (2 queries), got %d", ownerQueries)
	}
}

func TestMetadataService_InvalidateColumnCache(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "meta_inv.db")
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mrepo := storage.NewMetadataRepo(db)

	oraDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer oraDB.Close()
	if _, err := oraDB.Exec(`
		CREATE TABLE fake_cols (owner TEXT, table_name TEXT, col_id INTEGER, col_name TEXT, data_type TEXT, nullable INTEGER, pk_flag INTEGER, comments TEXT, data_default TEXT);
		INSERT INTO fake_cols VALUES ('APP', 'EMP', 1, 'EMP_ID', 'NUMBER', 0, 1, '', '');
		INSERT INTO fake_cols VALUES ('APP', 'EMP_LOG', 1, 'LOG_ID', 'NUMBER', 0, 1, '', '');
		INSERT INTO fake_cols VALUES ('APP', 'DEPT', 1, 'DEPT_ID', 'NUMBER', 0, 1, '', '');
	`); err != nil {
		t.Fatal(err)
	}

	colQueries := make(map[string]int)
	sess := &programMockSession{
		sqliteDB: oraDB,
		queryFn: func(query string, args ...any) (*sql.Rows, error) {
			up := strings.ToUpper(query)
			if strings.Contains(up, "TAB_COLUMNS") {
				own := ""
				switch v := args[0].(type) {
				case sql.NullString:
					own = v.String
				case string:
					own = v
				}
				tbl, _ := args[1].(string)
				colQueries[own+"."+tbl]++
				return oraDB.Query(`SELECT col_id, owner, table_name, col_name, data_type, nullable, pk_flag, comments, data_default FROM fake_cols WHERE owner = ? AND table_name = ? ORDER BY col_id`, own, tbl)
			}
			return oraDB.Query(`SELECT 1 WHERE 1=0`)
		},
	}

	sm := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := sm.ConnectTab(ctx, "inv-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer sm.Stop()

	ms := NewMetadataService(sm, mrepo)

	for _, tbl := range []string{"EMP", "EMP_LOG", "DEPT"} {
		if _, err := ms.GetTableColumns(ctx, "inv-1", "prof_1", "APP", tbl); err != nil {
			t.Fatalf("GetTableColumns(%s) failed: %v", tbl, err)
		}
	}
	if colQueries["APP.EMP"] != 1 || colQueries["APP.EMP_LOG"] != 1 || colQueries["APP.DEPT"] != 1 {
		t.Fatalf("unexpected initial query counts: %+v", colQueries)
	}

	// Single-table invalidation clears APP.EMP (RAM + SQLite) without touching APP.EMP_LOG or APP.DEPT.
	ms.InvalidateColumnCache("prof_1", "APP", "EMP")
	if _, _, found, _ := mrepo.Get("cols4:prof_1:APP.EMP"); found {
		t.Fatalf("expected SQLite cache for APP.EMP to be removed")
	}
	if _, _, found, _ := mrepo.Get("cols4:prof_1:APP.EMP_LOG"); !found {
		t.Fatalf("expected SQLite cache for APP.EMP_LOG to remain intact")
	}
	for _, tbl := range []string{"EMP", "EMP_LOG", "DEPT"} {
		if _, err := ms.GetTableColumns(ctx, "inv-1", "prof_1", "APP", tbl); err != nil {
			t.Fatalf("post-invalidate GetTableColumns(%s) failed: %v", tbl, err)
		}
	}
	if colQueries["APP.EMP"] != 2 || colQueries["APP.EMP_LOG"] != 1 || colQueries["APP.DEPT"] != 1 {
		t.Fatalf("unexpected query counts after single-table invalidation: %+v", colQueries)
	}

	// Unqualified invalidation clears APP.EMP across owners without touching APP.DEPT.
	ms.InvalidateColumnCache("prof_1", "", "EMP")
	if _, _, found, _ := mrepo.Get("cols4:prof_1:APP.EMP"); found {
		t.Fatalf("expected unqualified invalidation to remove APP.EMP from SQLite")
	}
	if _, _, found, _ := mrepo.Get("cols4:prof_1:APP.DEPT"); !found {
		t.Fatalf("expected APP.DEPT to remain cached after unqualified EMP invalidation")
	}

	// Profile-wide invalidation clears all cached tables for prof_1.
	ms.InvalidateColumnCache("prof_1", "", "")
	for _, tbl := range []string{"EMP_LOG", "DEPT"} {
		if _, _, found, _ := mrepo.Get("cols4:prof_1:APP." + tbl); found {
			t.Fatalf("expected SQLite cache for APP.%s to be cleared", tbl)
		}
	}
	if _, err := ms.GetTableColumns(ctx, "inv-1", "prof_1", "APP", "DEPT"); err != nil {
		t.Fatal(err)
	}
	if colQueries["APP.DEPT"] != 2 {
		t.Fatalf("expected APP.DEPT to re-query after profile invalidation, got %d", colQueries["APP.DEPT"])
	}
}

func TestMetadataService_RefreshSchemaMetadataSingleFlightPerTab(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "meta_sf.db")
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mrepo := storage.NewMetadataRepo(db)

	oraDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer oraDB.Close()
	if _, err := oraDB.Exec(`
		CREATE TABLE fake_objs (owner TEXT, object_name TEXT, object_type TEXT);
		INSERT INTO fake_objs VALUES ('APP', 'EMP', 'TABLE');
	`); err != nil {
		t.Fatal(err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	var userObjCalls atomic.Int32

	sess := &programMockSession{
		sqliteDB: oraDB,
		queryFn: func(query string, args ...any) (*sql.Rows, error) {
			up := strings.ToUpper(query)
			if strings.Contains(up, "USER_OBJECTS") {
				if userObjCalls.Add(1) == 1 {
					close(entered)
					<-release
				}
				return oraDB.Query(`SELECT owner, object_name, object_type FROM fake_objs`)
			}
			return oraDB.Query(`SELECT owner, object_name, object_type FROM fake_objs WHERE 1=0`)
		},
	}

	sm := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := sm.ConnectTab(ctx, "sf-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer sm.Stop()

	ms := NewMetadataService(sm, mrepo)

	var wg sync.WaitGroup
	var err1, err2 error
	var sum1, sum2 SchemaCatalogSummary

	wg.Add(1)
	go func() {
		defer wg.Done()
		sum1, err1 = ms.RefreshSchemaMetadata(ctx, "sf-1", "prof_sf")
	}()

	<-entered

	// Second concurrent call on the same tab must return immediately without querying Oracle.
	sum2, err2 = ms.RefreshSchemaMetadata(ctx, "sf-1", "prof_sf")
	close(release)
	wg.Wait()

	if err1 != nil || err2 != nil {
		t.Fatalf("unexpected errors: err1=%v err2=%v", err1, err2)
	}
	if sum1.ObjectCount != 1 {
		t.Fatalf("expected first refresh ObjectCount=1, got %+v", sum1)
	}
	if sum2.ProfileKey != "prof_sf" {
		t.Fatalf("expected second refresh ProfileKey=prof_sf, got %+v", sum2)
	}
	if got := userObjCalls.Load(); got != 1 {
		t.Fatalf("expected single USER_OBJECTS query while in-flight, got %d", got)
	}

	// After the first call completes, a subsequent call must run again normally.
	if _, err := ms.RefreshSchemaMetadata(ctx, "sf-1", "prof_sf"); err != nil {
		t.Fatalf("post-completion refresh failed: %v", err)
	}
	if got := userObjCalls.Load(); got != 2 {
		t.Fatalf("expected second sequential refresh to execute (2 total), got %d", got)
	}
}
