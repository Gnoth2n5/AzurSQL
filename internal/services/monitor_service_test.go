package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"

	"azursql/internal/oracle"
)

func init() {
	sql.Register("azur_g05_mon_mock", &g05MonDriver{})
}

type g05MonDriver struct{}

func (d *g05MonDriver) Open(string) (driver.Conn, error) { return &g05MonConn{}, nil }

type g05MonConn struct{}

func (c *g05MonConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not impl") }
func (c *g05MonConn) Close() error                        { return nil }
func (c *g05MonConn) Begin() (driver.Tx, error)           { return &g04MockTx{}, nil }
func (c *g05MonConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}

func (c *g05MonConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	up := strings.ToUpper(query)
	if strings.Contains(up, "FROM V$LOCKED_OBJECT") {
		return nil, errors.New("ORA-00942: table or view does not exist")
	}
	if strings.Contains(up, "FROM V$SESSION") {
		return &g04MemRows{
			cols: []string{"SID", "SERIAL#", "USERNAME", "OSUSER", "MACHINE", "PROGRAM", "STATUS", "EVENT", "WAIT_CLASS", "SEC", "BLK", "SQL_ID", "SQL_TEXT", "LOGON"},
			data: [][]driver.Value{
				{int64(42), int64(1001), "APP", "dev", "WINBOX", "AzurSQL.exe", "ACTIVE", "SQL*Net message", "Idle", int64(2), int64(77), "abc123", "SELECT * FROM DUAL", "2026-12-17 10:00:00"},
			},
		}, nil
	}
	return &g04MemRows{}, io.EOF
}

type g05MonOracleDriver struct{}

func (g05MonOracleDriver) Open(context.Context, oracle.ConnConfig) (oracle.RawSession, error) {
	db, err := sql.Open("azur_g05_mon_mock", "")
	if err != nil {
		return nil, err
	}
	return &sqliteMockSession{db: db}, nil
}

func TestMonitorServiceSessionsAndGracefulPermissionDenied(t *testing.T) {
	mgr := oracle.NewSessionManager(g05MonOracleDriver{}, oracle.NoopEmitter{})
	defer mgr.Stop()
	if _, err := mgr.ConnectTab(context.Background(), "mon-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}

	ms := NewMonitorService(mgr)
	res, err := ms.ListSessions(context.Background(), "mon-1", "", "", "ALL")
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if res.PermissionDenied || len(res.Sessions) != 1 || res.Sessions[0].SID != 42 || *res.Sessions[0].BlockingSession != 77 {
		t.Fatalf("unexpected ListSessions: %+v", res)
	}

	locks, err := ms.ListLocks(context.Background(), "mon-1")
	if err != nil {
		t.Fatalf("ListLocks should return graceful PermissionDenied instead of error, got err=%v", err)
	}
	if !locks.PermissionDenied || locks.PermissionMessage == "" {
		t.Fatalf("expected PermissionDenied=true for ORA-00942, got %+v", locks)
	}

	if err := ms.KillSession(context.Background(), "mon-1", 42, 1001, true); err != nil {
		t.Fatalf("KillSession: %v", err)
	}
}
