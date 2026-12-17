package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"azursql/internal/oracle"
	"azursql/internal/storage"
)

func init() {
	sql.Register("azur_g04_mock", &g04MockSQLDriver{})
}

type g04MockSQLDriver struct{}

func (d *g04MockSQLDriver) Open(string) (driver.Conn, error) { return &g04MockConn{}, nil }

type g04MockConn struct{}

func (c *g04MockConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not impl") }
func (c *g04MockConn) Close() error                        { return nil }
func (c *g04MockConn) Begin() (driver.Tx, error)           { return &g04MockTx{}, nil }

type g04MockTx struct{}

func (t *g04MockTx) Commit() error   { return nil }
func (t *g04MockTx) Rollback() error { return nil }

func (c *g04MockConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	up := strings.ToUpper(query)
	switch {
	case strings.Contains(up, "FROM ALL_ARGUMENTS"):
		return &g04MemRows{
			cols: []string{"ARGUMENT_NAME", "POSITION", "SEQUENCE", "DATA_TYPE", "IN_OUT", "DATA_SCALE"},
			data: [][]driver.Value{
				{"", int64(0), int64(1), "NUMBER", "OUT", int64(0)},
				{"P_NAME", int64(1), int64(2), "VARCHAR2", "IN", int64(0)},
				{"P_CUR", int64(2), int64(3), "REF CURSOR", "OUT", int64(0)},
			},
		}, nil
	case strings.Contains(up, "DBMS_XPLAN.DISPLAY"):
		return &g04MemRows{
			cols: []string{"PLAN_TABLE_OUTPUT"},
			data: [][]driver.Value{
				{"Plan hash value: 987654321"},
				{"| 0 | SELECT STATEMENT | | 10 | 400 | 150 |"},
			},
		}, nil
	case strings.Contains(up, "FROM PLAN_TABLE"):
		return &g04MemRows{
			cols: []string{"ID", "PARENT_ID", "DEPTH", "OPERATION", "OPTIONS", "OBJECT_OWNER", "OBJECT_NAME", "COST", "CARDINALITY", "BYTES", "CPU_COST", "IO_COST", "ACCESS_PREDICATES", "FILTER_PREDICATES"},
			data: [][]driver.Value{
				{int64(0), int64(-1), int64(0), "SELECT STATEMENT", "", "", "", float64(150), float64(10), float64(400), float64(12000), float64(149), "", ""},
				{int64(1), int64(0), int64(1), "TABLE ACCESS", "FULL", "APP", "ORDERS", float64(150), float64(5000), float64(40000), float64(12000), float64(149), "", `"ORDERS"."STATUS"='OPEN'`},
			},
		}, nil
	}
	return &g04MemRows{}, nil
}

func (c *g04MockConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(1), nil
}

type g04MemRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *g04MemRows) Columns() []string { return r.cols }
func (r *g04MemRows) Close() error      { return nil }
func (r *g04MemRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}

type g04OracleDriver struct{}

func (g04OracleDriver) Open(context.Context, oracle.ConnConfig) (oracle.RawSession, error) {
	db, err := sql.Open("azur_g04_mock", "")
	if err != nil {
		return nil, err
	}
	return &sqliteMockSession{db: db}, nil
}

func TestGenerateTestScriptFromAllArgumentsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	trepo := storage.NewTestRepo(db)

	if err := trepo.SaveBindValues("APP.PKG_DEMO.FN_FIND", []storage.BindValueRecord{
		{ScriptKey: "APP.PKG_DEMO.FN_FIND", VarName: "P_NAME", VarType: "String", Direction: "IN", VarValue: "VN_TEST", IsNull: false},
	}); err != nil {
		t.Fatal(err)
	}

	mgr := oracle.NewSessionManager(g04OracleDriver{}, oracle.NoopEmitter{})
	defer mgr.Stop()
	if _, err := mgr.ConnectTab(context.Background(), "t1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}

	svc := NewTestService(mgr, trepo)
	gen, err := svc.GenerateTestScript(context.Background(), "t1", "APP", "PKG_DEMO", "FN_FIND", "")
	if err != nil {
		t.Fatalf("GenerateTestScript: %v", err)
	}
	if !strings.Contains(gen.Script, ":result := APP.PKG_DEMO.FN_FIND(") || !strings.Contains(gen.Script, "p_cur => :p_cur") {
		t.Fatalf("unexpected script:\n%s", gen.Script)
	}
	if len(gen.Binds) != 3 {
		t.Fatalf("expected 3 binds, got %+v", gen.Binds)
	}
	if gen.Binds[0].Name != "result" || gen.Binds[0].Type != "Integer" || gen.Binds[0].Direction != "OUT" {
		t.Fatalf("unexpected return bind: %+v", gen.Binds[0])
	}
	if gen.Binds[1].Name != "p_name" || gen.Binds[1].Value != "VN_TEST" || gen.Binds[1].IsNull {
		t.Fatalf("expected saved bind value restored, got %+v", gen.Binds[1])
	}
	if gen.Binds[2].Name != "p_cur" || gen.Binds[2].Type != "Cursor" || gen.Binds[2].Direction != "OUT" {
		t.Fatalf("unexpected cursor bind: %+v", gen.Binds[2])
	}
}
