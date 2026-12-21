package services

import (
	"context"
	"database/sql"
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

func TestBrowserService_GetObjectDDLIncludesCommentsAndGrants(t *testing.T) {
	oraDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer oraDB.Close()

	if _, err := oraDB.Exec(`
		CREATE TABLE fake_ddl (owner TEXT, obj_name TEXT, ddl TEXT);
		CREATE TABLE fake_tab_cmt (owner TEXT, table_name TEXT, comments TEXT);
		CREATE TABLE fake_col_cmt (owner TEXT, table_name TEXT, column_name TEXT, column_id INT, comments TEXT);
		CREATE TABLE fake_idx (owner TEXT, index_name TEXT, table_owner TEXT, table_name TEXT, uniqueness TEXT, index_type TEXT, tablespace_name TEXT, column_name TEXT, descend TEXT, column_position INT);
		CREATE TABLE fake_privs (owner TEXT, table_name TEXT, grantee TEXT, privilege TEXT, grantable TEXT);
		INSERT INTO fake_ddl VALUES ('APP', 'ORDERS', 'CREATE TABLE "APP"."ORDERS" ("ID" NUMBER)');
		INSERT INTO fake_ddl VALUES ('APP', 'PLAIN_TBL', 'CREATE TABLE "APP"."PLAIN_TBL" ("ID" NUMBER)');
		INSERT INTO fake_ddl VALUES ('APP', 'V_ORDERS', 'CREATE VIEW "APP"."V_ORDERS" AS SELECT * FROM "APP"."ORDERS"');
		INSERT INTO fake_tab_cmt VALUES ('APP', 'ORDERS', 'Main order header');
		INSERT INTO fake_col_cmt VALUES ('APP', 'ORDERS', 'STATUS', 2, 'Order''s status code');
		INSERT INTO fake_col_cmt VALUES ('APP', 'ORDERS', 'ID', 1, 'Primary key');
		INSERT INTO fake_idx VALUES ('APP', 'IX_ORDERS_DT', 'APP', 'ORDERS', 'NONUNIQUE', 'NORMAL', 'INDX_TS', 'CREATED_AT', 'DESC', 1);
		INSERT INTO fake_idx VALUES ('APP', 'IX_ORDERS_DT', 'APP', 'ORDERS', 'NONUNIQUE', 'NORMAL', 'INDX_TS', 'STATUS', 'ASC', 2);
		INSERT INTO fake_idx VALUES ('APP', 'UX_ORDERS_CODE', 'APP', 'ORDERS', 'UNIQUE', 'NORMAL', '', 'ORDER_CODE', 'ASC', 1);
		INSERT INTO fake_idx VALUES ('APP', 'BM_ORDERS_FLAG', 'APP', 'ORDERS', 'NONUNIQUE', 'BITMAP', '', 'FLAG', 'ASC', 1);
		INSERT INTO fake_privs VALUES ('APP', 'ORDERS', 'ROLE_RO', 'SELECT', 'NO');
		INSERT INTO fake_privs VALUES ('APP', 'ORDERS', 'ROLE_RW', 'INSERT', 'NO');
		INSERT INTO fake_privs VALUES ('APP', 'ORDERS', 'ROLE_RW', 'SELECT', 'NO');
		INSERT INTO fake_privs VALUES ('APP', 'ORDERS', 'USER_ADMIN', 'SELECT', 'YES');
		INSERT INTO fake_privs VALUES ('APP', 'ORDERS', 'PUBLIC', 'SELECT', 'NO');
	`); err != nil {
		t.Fatal(err)
	}

	strArg := func(a any) string {
		switch v := a.(type) {
		case sql.NullString:
			return v.String
		case string:
			return v
		default:
			return ""
		}
	}

	var execStmts []string
	sess := &programMockSession{
		sqliteDB: oraDB,
		execFn: func(query string, args ...any) (sql.Result, error) {
			execStmts = append(execStmts, query)
			return nil, nil
		},
		queryFn: func(query string, args ...any) (*sql.Rows, error) {
			up := strings.ToUpper(query)
			switch {
			case strings.Contains(up, "DBMS_METADATA.GET_DDL"):
				return oraDB.Query(`SELECT ddl FROM fake_ddl WHERE owner = ? AND obj_name = ?`, strArg(args[2]), strArg(args[1]))
			case strings.Contains(up, "TAB_COMMENTS"):
				return oraDB.Query(`SELECT comments FROM fake_tab_cmt WHERE owner = ? AND table_name = ?`, strArg(args[0]), strArg(args[1]))
			case strings.Contains(up, "COL_COMMENTS"):
				return oraDB.Query(`SELECT column_name, comments FROM fake_col_cmt WHERE owner = ? AND table_name = ? ORDER BY column_id ASC`, strArg(args[0]), strArg(args[1]))
			case strings.Contains(up, "_INDEXES"):
				return oraDB.Query(`SELECT owner, index_name, uniqueness, index_type, tablespace_name, column_name, descend, column_position FROM fake_idx WHERE table_owner = ? AND table_name = ? ORDER BY owner ASC, index_name ASC, column_position ASC`, strArg(args[0]), strArg(args[1]))
			case strings.Contains(up, "TAB_PRIVS"):
				return oraDB.Query(`SELECT grantee, privilege, grantable FROM fake_privs WHERE owner = ? AND table_name = ? ORDER BY grantee ASC, privilege ASC`, strArg(args[0]), strArg(args[1]))
			default:
				return oraDB.Query(`SELECT 1 WHERE 1=0`)
			}
		},
	}

	mgr := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := mgr.ConnectTab(ctx, "ddl-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()

	bs := NewBrowserService(mgr)
	got, err := bs.GetObjectDDL(ctx, "ddl-1", "APP", "TABLE", "ORDERS")
	if err != nil {
		t.Fatalf("GetObjectDDL(ORDERS) failed: %v", err)
	}

	if len(execStmts) == 0 || !strings.Contains(execStmts[0], "STORAGE") || !strings.Contains(execStmts[0], "CONSTRAINTS_AS_ALTER") {
		t.Fatalf("expected DBMS_METADATA transform params for TABLE, got: %v", execStmts)
	}

	for _, want := range []string{
		`CREATE TABLE "APP"."ORDERS" ("ID" NUMBER);`,
		`-- Add comments to the table`,
		`COMMENT ON TABLE "APP"."ORDERS" IS 'Main order header';`,
		`-- Add comments to the columns`,
		`COMMENT ON COLUMN "APP"."ORDERS"."ID" IS 'Primary key';`,
		`COMMENT ON COLUMN "APP"."ORDERS"."STATUS" IS 'Order''s status code';`,
		`-- Create/Recreate indexes`,
		`CREATE BITMAP INDEX "APP"."BM_ORDERS_FLAG" ON "APP"."ORDERS" (FLAG);`,
		`CREATE INDEX "APP"."IX_ORDERS_DT" ON "APP"."ORDERS" (CREATED_AT DESC, STATUS) TABLESPACE INDX_TS;`,
		`CREATE UNIQUE INDEX "APP"."UX_ORDERS_CODE" ON "APP"."ORDERS" (ORDER_CODE);`,
		`-- Grant/Revoke object privileges`,
		`GRANT SELECT ON "APP"."ORDERS" TO PUBLIC;`,
		`GRANT SELECT ON "APP"."ORDERS" TO ROLE_RO;`,
		`GRANT INSERT, SELECT ON "APP"."ORDERS" TO ROLE_RW;`,
		`GRANT SELECT ON "APP"."ORDERS" TO USER_ADMIN WITH GRANT OPTION;`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in DDL:\n%s", want, got)
		}
	}
	if strings.Index(got, `"ID" IS 'Primary key'`) > strings.Index(got, `"STATUS" IS`) {
		t.Fatalf("expected column comments ordered by column_id:\n%s", got)
	}
	if strings.Index(got, `-- Add comments to the columns`) > strings.Index(got, `-- Create/Recreate indexes`) ||
		strings.Index(got, `-- Create/Recreate indexes`) > strings.Index(got, `-- Grant/Revoke object privileges`) {
		t.Fatalf("expected Comments -> Indexes -> Grants ordering:\n%s", got)
	}

	plain, err := bs.GetObjectDDL(ctx, "ddl-1", "APP", "TABLE", "PLAIN_TBL")
	if err != nil {
		t.Fatalf("GetObjectDDL(PLAIN_TBL) failed: %v", err)
	}
	if plain != `CREATE TABLE "APP"."PLAIN_TBL" ("ID" NUMBER)` {
		t.Fatalf("expected untouched base DDL without empty sections, got:\n%s", plain)
	}

	execStmts = nil
	if _, err := bs.GetObjectDDL(ctx, "ddl-1", "APP", "VIEW", "V_ORDERS"); err != nil {
		t.Fatalf("GetObjectDDL(V_ORDERS) failed: %v", err)
	}
	if len(execStmts) == 0 || !strings.Contains(execStmts[0], "'DEFAULT'") || !strings.Contains(execStmts[0], "'PRETTY'") || !strings.Contains(execStmts[0], "'SQLTERMINATOR'") {
		t.Fatalf("expected reset/pretty/sqlterminator transform params for VIEW, got: %v", execStmts)
	}
	if strings.Contains(execStmts[0], "CONSTRAINTS_AS_ALTER") {
		t.Fatalf("did not expect CONSTRAINTS_AS_ALTER for VIEW, got: %v", execStmts[0])
	}
}
