//go:build oracle_integration

package services_test

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"azursql/internal/app"
	"azursql/internal/config"
	"azursql/internal/crypto"
	"azursql/internal/oracle"
	"azursql/internal/oracle/tns"
	"azursql/internal/services"
	"azursql/internal/storage"

	"github.com/xuri/excelize/v2"
)

var testSeq atomic.Int64

func uniqueSuffix() string {
	n := testSeq.Add(1)
	return fmt.Sprintf("%d_%d", time.Now().Unix()%100000, n)
}

func liveOracleConfig(t *testing.T) oracle.ConnConfig {
	t.Helper()
	host := strings.TrimSpace(os.Getenv("AZURSQL_ORACLE_HOST"))
	if host == "" {
		host = "127.0.0.1"
	}
	port := 1521
	if pStr := strings.TrimSpace(os.Getenv("AZURSQL_ORACLE_PORT")); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			port = p
		}
	}
	service := strings.TrimSpace(os.Getenv("AZURSQL_ORACLE_SERVICE"))
	if service == "" {
		service = "freepdb1"
	}
	user := strings.TrimSpace(os.Getenv("AZURSQL_ORACLE_USER"))
	if user == "" {
		user = "app"
	}
	pass := os.Getenv("AZURSQL_ORACLE_PASS")
	if pass == "" {
		pass = "app"
	}
	return oracle.ConnConfig{
		ConnType:       "direct",
		Host:           host,
		Port:           port,
		ServiceName:    service,
		Username:       user,
		Password:       pass,
		ConnectAs:      "NORMAL",
		TimeoutSeconds: 15,
	}
}

func cleanupOracleObjects(t *testing.T, cfg oracle.ConnConfig, stmts ...string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		sess, err := oracle.NewGoOraDriver().Open(ctx, cfg)
		if err != nil {
			t.Logf("cleanup open error: %v", err)
			return
		}
		defer sess.Close()
		for _, s := range stmts {
			_, _ = sess.ExecContext(ctx, s)
		}
	})
}

func TestLiveOracle_G01_DirectAndTNSConnection(t *testing.T) {
	cfg := liveOracleConfig(t)
	drv := oracle.NewGoOraDriver()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 1. Direct connection + SID + UTF-8 Vietnamese
	sess, err := drv.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Direct Open failed: %v", err)
	}
	sid, err := sess.SessionID(ctx)
	if err != nil || sid == "" {
		_ = sess.Close()
		t.Fatalf("SessionID failed: sid=%q err=%v", sid, err)
	}
	var utfVal string
	rows, err := sess.QueryContext(ctx, `SELECT 'Tiếng Việt ₫100' FROM DUAL`)
	if err != nil {
		_ = sess.Close()
		t.Fatalf("UTF-8 query failed: %v", err)
	}
	if !rows.Next() || rows.Scan(&utfVal) != nil {
		_ = rows.Close()
		_ = sess.Close()
		t.Fatalf("UTF-8 scan failed")
	}
	_ = rows.Close()
	_ = sess.Close()
	if utfVal != "Tiếng Việt ₫100" {
		t.Fatalf("unexpected UTF-8 value: got %q", utfVal)
	}

	// 2. TNS descriptor parse + Open
	tmpDir := t.TempDir()
	tnsPath := filepath.Join(tmpDir, "tnsnames.ora")
	tnsBody := fmt.Sprintf(
		"DEV_ORACLE_LOCAL = (DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=%s)(PORT=%d))(CONNECT_DATA=(SERVICE_NAME=%s)))\n",
		cfg.Host, cfg.Port, cfg.ServiceName,
	)
	if err := os.WriteFile(tnsPath, []byte(tnsBody), 0o600); err != nil {
		t.Fatalf("write tnsnames.ora: %v", err)
	}
	entries, err := tns.ParseFile(tnsPath)
	if err != nil || len(entries) != 1 {
		t.Fatalf("tns.ParseFile failed: len=%d err=%v", len(entries), err)
	}
	tnsCfg := cfg
	tnsCfg.ConnType = "tns"
	tnsCfg.TNSAlias = entries[0].Alias
	tnsCfg.TNSDescriptor = entries[0].RawDescriptor

	tnsSess, err := drv.Open(ctx, tnsCfg)
	if err != nil {
		t.Fatalf("TNS Open failed: %v", err)
	}
	if err := tnsSess.Ping(ctx); err != nil {
		_ = tnsSess.Close()
		t.Fatalf("TNS Ping failed: %v", err)
	}
	tnsSID, err := tnsSess.SessionID(ctx)
	_ = tnsSess.Close()
	if err != nil || tnsSID == "" {
		t.Fatalf("TNS SessionID failed: sid=%q err=%v", tnsSID, err)
	}

	// 3. Full G01 Stack: storage + crypto + SessionManager + ConnectionAPI
	dbPath := filepath.Join(tmpDir, "azur.db")
	db, err := storage.Open(dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()

	prot, err := crypto.NewProtector(tmpDir)
	if err != nil {
		t.Fatalf("crypto.NewProtector: %v", err)
	}
	repo := storage.NewConnectionRepo(db, prot)
	sm := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	defer sm.Stop()

	connAPI := app.NewConnectionAPI(config.Paths{DataDir: tmpDir, DBPath: dbPath, ExeDir: tmpDir}, repo, drv, sm, nil)

	saved, err := connAPI.SaveConnection(storage.ConnectionProfile{
		Name:         "Local Dev Oracle",
		EnvTag:       "DEV",
		ConnType:     "direct",
		Host:         cfg.Host,
		Port:         cfg.Port,
		ServiceName:  cfg.ServiceName,
		Username:     cfg.Username,
		Password:     cfg.Password,
		SavePassword: true,
		ConnectAs:    "NORMAL",
	})
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if saved.Password != "" || !saved.HasPassword {
		t.Fatalf("expected redacted Password in SaveConnection response, got hasPwd=%v len=%d", saved.HasPassword, len(saved.Password))
	}

	testRes := connAPI.TestConnection(saved, "")
	if !testRes.OK || testRes.SID == "" {
		t.Fatalf("TestConnection failed: %+v", testRes)
	}

	tabInfo, err := connAPI.ConnectTab("sql-tab-1", saved, "")
	if err != nil {
		t.Fatalf("ConnectTab failed: %v", err)
	}
	if tabInfo.Status != oracle.StatusConnected || tabInfo.SID == "" {
		t.Fatalf("unexpected TabSessionInfo: %+v", tabInfo)
	}
	list := connAPI.ListTabSessions()
	if len(list) != 1 || list[0].TabID != "sql-tab-1" {
		t.Fatalf("ListTabSessions unexpected: %+v", list)
	}
	if err := connAPI.DisconnectTab("sql-tab-1"); err != nil {
		t.Fatalf("DisconnectTab failed: %v", err)
	}
	if len(connAPI.ListTabSessions()) != 0 {
		t.Fatalf("expected 0 sessions after DisconnectTab")
	}
}

func TestLiveOracle_G01_SessionModesAndPinning(t *testing.T) {
	cfg := liveOracleConfig(t)
	drv := oracle.NewGoOraDriver()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// ModeMulti: distinct SIDs per tab
	smMulti := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	smMulti.SetMode(oracle.ModeMulti)
	defer smMulti.Stop()

	a, err := smMulti.ConnectTab(ctx, "tab-a", 1, "Dev1", "DEV", cfg)
	if err != nil {
		t.Fatalf("Multi connect tab-a: %v", err)
	}
	b, err := smMulti.ConnectTab(ctx, "tab-b", 1, "Dev1", "DEV", cfg)
	if err != nil {
		t.Fatalf("Multi connect tab-b: %v", err)
	}
	if a.SID == b.SID {
		t.Fatalf("ModeMulti expected distinct SIDs, got both %q", a.SID)
	}

	// SwitchTabConnection (pin tab-a to profile 2)
	pinned, err := smMulti.SwitchTabConnection(ctx, "tab-a", 2, "DevPinned", "QAS", cfg)
	if err != nil {
		t.Fatalf("SwitchTabConnection failed: %v", err)
	}
	if pinned.ProfileID != 2 || pinned.ProfileName != "DevPinned" || pinned.SID == "" {
		t.Fatalf("SwitchTabConnection unexpected info: %+v", pinned)
	}
	smMulti.Stop()

	// ModeDual: work tabs share SID, __browser__ gets distinct SID
	smDual := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	smDual.SetMode(oracle.ModeDual)
	defer smDual.Stop()

	t1, err := smDual.ConnectTab(ctx, "tab-1", 1, "Dev1", "DEV", cfg)
	if err != nil {
		t.Fatalf("Dual connect tab-1: %v", err)
	}
	t2, err := smDual.ConnectTab(ctx, "tab-2", 1, "Dev1", "DEV", cfg)
	if err != nil {
		t.Fatalf("Dual connect tab-2: %v", err)
	}
	br, err := smDual.ConnectTab(ctx, "__browser__", 1, "Dev1", "DEV", cfg)
	if err != nil {
		t.Fatalf("Dual connect __browser__: %v", err)
	}
	if t1.SID != t2.SID {
		t.Fatalf("ModeDual expected shared work SID, got %s vs %s", t1.SID, t2.SID)
	}
	if br.SID == t1.SID {
		t.Fatalf("ModeDual expected __browser__ distinct SID, got same %s", br.SID)
	}
	smDual.Stop()

	// ModeSingle: all tabs + __browser__ share one SID
	smSingle := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	smSingle.SetMode(oracle.ModeSingle)
	defer smSingle.Stop()

	s1, err := smSingle.ConnectTab(ctx, "tab-x", 1, "Dev1", "DEV", cfg)
	if err != nil {
		t.Fatalf("Single connect tab-x: %v", err)
	}
	s2, err := smSingle.ConnectTab(ctx, "tab-y", 1, "Dev1", "DEV", cfg)
	if err != nil {
		t.Fatalf("Single connect tab-y: %v", err)
	}
	if s1.SID != s2.SID {
		t.Fatalf("ModeSingle expected shared SID, got %s vs %s", s1.SID, s2.SID)
	}
}

func TestLiveOracle_G01_TxIsolationCommitRollbackReconnect(t *testing.T) {
	cfg := liveOracleConfig(t)
	tbl := "AZUR_TEST_TX_" + uniqueSuffix()
	cleanupOracleObjects(t, cfg, fmt.Sprintf("DROP TABLE %s PURGE", tbl))

	drv := oracle.NewGoOraDriver()
	sm := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := sm.ConnectTab(ctx, "writer", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect writer: %v", err)
	}
	if _, err := sm.ConnectTab(ctx, "reader", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect reader: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})

	// Create table
	ddlRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "writer",
		SQL:   fmt.Sprintf("CREATE TABLE %s (id NUMBER PRIMARY KEY, val VARCHAR2(100))", tbl),
	})
	if err != nil || ddlRes.Results[0].Error != "" {
		t.Fatalf("CREATE TABLE failed: err=%v rsErr=%v", err, ddlRes.Results)
	}

	countRows := func(tab string) int64 {
		res, err := qs.Execute(ctx, services.ExecuteRequest{
			TabID: tab,
			SQL:   fmt.Sprintf("SELECT COUNT(*) FROM %s", tbl),
		})
		if err != nil || res.Results[0].Error != "" {
			t.Fatalf("countRows(%s) failed: err=%v rs=%+v", tab, err, res.Results)
		}
		n, err := strconv.ParseInt(res.Results[0].Rows[0][0].Text, 10, 64)
		if err != nil {
			t.Fatalf("parse count %q: %v", res.Results[0].Rows[0][0].Text, err)
		}
		return n
	}

	// Uncommitted INSERT on writer -> DirtyTx=true, visible on writer, invisible on reader
	insRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "writer",
		SQL:   fmt.Sprintf("INSERT INTO %s VALUES (1, 'uncommitted')", tbl),
	})
	if err != nil || insRes.Results[0].Error != "" || !insRes.DirtyTx {
		t.Fatalf("INSERT failed: err=%v res=%+v", err, insRes)
	}
	if c := countRows("writer"); c != 1 {
		t.Fatalf("writer expected 1 row before rollback, got %d", c)
	}
	if c := countRows("reader"); c != 0 {
		t.Fatalf("reader expected 0 rows before commit, got %d", c)
	}

	// RollbackTab -> clears DirtyTx and removes row on writer
	rbInfo, err := sm.RollbackTab("writer")
	if err != nil || rbInfo.DirtyTx {
		t.Fatalf("RollbackTab failed: err=%v info=%+v", err, rbInfo)
	}
	if c := countRows("writer"); c != 0 {
		t.Fatalf("writer expected 0 rows after rollback, got %d", c)
	}

	// Re-insert + CommitTab -> reader sees 1 row
	insRes2, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "writer",
		SQL:   fmt.Sprintf("INSERT INTO %s VALUES (2, 'committed')", tbl),
	})
	if err != nil || insRes2.Results[0].Error != "" || !insRes2.DirtyTx {
		t.Fatalf("second INSERT failed: err=%v res=%+v", err, insRes2)
	}
	cmInfo, err := sm.CommitTab("writer")
	if err != nil || cmInfo.DirtyTx {
		t.Fatalf("CommitTab failed: err=%v info=%+v", err, cmInfo)
	}
	if c := countRows("reader"); c != 1 {
		t.Fatalf("reader expected 1 row after commit, got %d", c)
	}

	// ReconnectTab
	reInfo, err := sm.ReconnectTab(ctx, "writer")
	if err != nil || reInfo.Status != oracle.StatusConnected || reInfo.SID == "" {
		t.Fatalf("ReconnectTab failed: err=%v info=%+v", err, reInfo)
	}
	if c := countRows("writer"); c != 1 {
		t.Fatalf("writer expected 1 row after reconnect, got %d", c)
	}
}

func TestLiveOracle_G01_KeepAliveAndCancelQuery(t *testing.T) {
	cfg := liveOracleConfig(t)
	drv := oracle.NewGoOraDriver()
	sm := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	sm.SetKeepAlive(500 * time.Millisecond)
	sm.Start()
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if _, err := sm.ConnectTab(ctx, "tab-cancel", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect tab-cancel: %v", err)
	}

	// Let keep-alive tick twice while idle
	time.Sleep(1300 * time.Millisecond)

	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	pingRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-cancel",
		SQL:   "SELECT 1 FROM DUAL",
	})
	if err != nil || pingRes.Results[0].Error != "" {
		t.Fatalf("post-keepalive query failed: err=%v res=%+v", err, pingRes)
	}

	// Cancel a long-running query mid-flight (Cartesian join avoids ORA-30009 memory limit)
	doneCh := make(chan services.ExecuteBatchResponse, 1)
	errCh := make(chan error, 1)
	go func() {
		r, e := qs.Execute(context.Background(), services.ExecuteRequest{
			TabID: "tab-cancel",
			SQL:   "SELECT COUNT(*) FROM (SELECT LEVEL n FROM DUAL CONNECT BY LEVEL <= 15000) a, (SELECT LEVEL m FROM DUAL CONNECT BY LEVEL <= 15000) b",
		})
		if e != nil {
			errCh <- e
			return
		}
		doneCh <- r
	}()

	time.Sleep(250 * time.Millisecond)
	qs.CancelTab("tab-cancel")

	select {
	case e := <-errCh:
		t.Fatalf("Execute returned unexpected top-level error instead of statement result: %v", e)
	case r := <-doneCh:
		if len(r.Results) == 0 || r.Results[0].Error == "" {
			t.Fatalf("expected ORA-01013/cancel error on canceled query, got %+v", r)
		}
		errMsg := r.Results[0].Error
		if !strings.Contains(errMsg, "ORA-01013") && !strings.Contains(strings.ToLower(errMsg), "cancel") {
			t.Fatalf("expected true cancellation error (ORA-01013/cancel), got %q", errMsg)
		}
		t.Logf("canceled cleanly with error: %s", errMsg)
	case <-time.After(8 * time.Second):
		t.Fatalf("CancelTab did not abort running query within 8s")
	}

	// Session must remain usable after cancel
	afterRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-cancel",
		SQL:   "SELECT 42 FROM DUAL",
	})
	if err != nil || afterRes.Results[0].Error != "" || afterRes.Results[0].Rows[0][0].Text != "42" {
		t.Fatalf("session unusable after cancel: err=%v res=%+v", err, afterRes)
	}
}

func createAndSeedDataTable(t *testing.T, qs *services.QueryService, sm *oracle.SessionManager, tabID, tbl string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ddl := fmt.Sprintf(`
CREATE TABLE %s (
  ID         NUMBER PRIMARY KEY,
  NAME       VARCHAR2(200),
  NOTE       CLOB,
  BIN_DATA   BLOB,
  CREATED_AT DATE,
  AMOUNT     NUMBER(12,2) DEFAULT 0 CHECK (AMOUNT >= 0)
)`, tbl)
	r, err := qs.Execute(ctx, services.ExecuteRequest{TabID: tabID, SQL: ddl})
	if err != nil || r.Results[0].Error != "" {
		t.Fatalf("create data table %s failed: err=%v res=%+v", tbl, err, r.Results)
	}

	seedPLSQL := fmt.Sprintf(`
BEGIN
  FOR i IN 1 .. 25 LOOP
    INSERT INTO %s (ID, NAME, NOTE, BIN_DATA, CREATED_AT, AMOUNT)
    VALUES (
      i,
      'Dòng tiếng Việt số ' || i,
      CASE WHEN i = 2 THEN NULL ELSE RPAD('CLOB_VN_' || i || '_', 320, 'X') END,
      HEXTORAW('DEADBEEF0102'),
      TO_DATE('2026-12-17 10:20:30', 'YYYY-MM-DD HH24:MI:SS'),
      i * 10.5
    );
  END LOOP;
  COMMIT;
END;`, tbl)
	sr, err := qs.Execute(ctx, services.ExecuteRequest{TabID: tabID, SQL: seedPLSQL})
	if err != nil || sr.Results[0].Error != "" {
		t.Fatalf("seed data table failed: err=%v res=%+v", err, sr.Results)
	}
	if sr.DirtyTx {
		if _, err := sm.CommitTab(tabID); err != nil {
			t.Fatalf("CommitTab after seed: %v", err)
		}
	}
}

func TestLiveOracle_G02_BatchParseTypesAndPagination(t *testing.T) {
	cfg := liveOracleConfig(t)
	tbl := "AZUR_TEST_DATA_" + uniqueSuffix()
	cleanupOracleObjects(t, cfg, fmt.Sprintf("DROP TABLE %s PURGE", tbl))

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "qtab", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect qtab: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	createAndSeedDataTable(t, qs, sm, "qtab", tbl)

	// 1. AutoSelect (F8 statement-at-cursor)
	multiBuf := "SELECT 111 FROM DUAL;\nSELECT 222 FROM DUAL;\nSELECT 333 FROM DUAL;"
	autoRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:      "qtab",
		SQL:        multiBuf,
		AutoSelect: true,
		CursorLine: 2,
		CursorCol:  5,
	})
	if err != nil || len(autoRes.Results) != 1 || autoRes.Results[0].Error != "" {
		t.Fatalf("AutoSelect failed: err=%v res=%+v", err, autoRes)
	}
	if autoRes.Results[0].Rows[0][0].Text != "222" {
		t.Fatalf("AutoSelect expected 222, got %q", autoRes.Results[0].Rows[0][0].Text)
	}

	// 2. Lazy streaming pagination + Oracle column types inspection
	page1, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:    "qtab",
		SQL:      fmt.Sprintf("SELECT id, name, note, bin_data, created_at, amount FROM %s ORDER BY id", tbl),
		PageSize: 7,
	})
	if err != nil || len(page1.Results) != 1 || page1.Results[0].Error != "" {
		t.Fatalf("Page 1 query failed: err=%v res=%+v", err, page1)
	}
	rs := page1.Results[0]
	if len(rs.Rows) != 7 || !rs.HasMore || rs.TotalFetched != 7 {
		t.Fatalf("unexpected page1 metadata: len=%d hasMore=%v total=%d", len(rs.Rows), rs.HasMore, rs.TotalFetched)
	}

	// Validate row 1 cell formatting: ID, UTF-8 NAME, CLOB NOTE, BLOB BIN_DATA, DATE CREATED_AT, NUMBER AMOUNT
	r0 := rs.Rows[0]
	if r0[0].Text != "1" {
		t.Fatalf("expected ID=1, got %+v", r0[0])
	}
	if r0[1].Text != "Dòng tiếng Việt số 1" {
		t.Fatalf("expected UTF-8 name, got %+v", r0[1])
	}
	if !r0[2].IsLOB || len(r0[2].Text) < 300 {
		t.Fatalf("expected CLOB IsLOB=true len>=300, got isLob=%v len=%d text=%q", r0[2].IsLOB, len(r0[2].Text), r0[2].Text)
	}
	if !r0[3].IsBinary || !r0[3].IsLOB || r0[3].ByteLen != 6 {
		t.Fatalf("expected BLOB IsBinary=true ByteLen=6, got %+v (colMeta=%+v)", r0[3], rs.Columns[3])
	}
	rawBytes, err := base64.StdEncoding.DecodeString(r0[3].RawBase64)
	if err != nil || fmt.Sprintf("%X", rawBytes) != "DEADBEEF0102" {
		t.Fatalf("expected BLOB DEADBEEF0102, got %X err=%v", rawBytes, err)
	}
	if r0[4].Text != "2026-12-17 10:20:30" {
		t.Fatalf("expected DATE 2026-12-17 10:20:30, got %+v", r0[4])
	}
	if r0[5].Text != "10.5" && r0[5].Text != "10.50" {
		t.Fatalf("expected AMOUNT ~10.5, got %+v", r0[5])
	}
	// Row 2 has NULL NOTE
	if !rs.Rows[1][2].IsNull {
		t.Fatalf("expected row 2 NOTE IsNull=true, got %+v", rs.Rows[1][2])
	}

	// FetchNextPage(7) -> total 14, still HasMore
	page2, err := qs.FetchNextPage(rs.ResultID, 7)
	if err != nil {
		t.Fatalf("FetchNextPage failed: %v", err)
	}
	if len(page2.Rows) != 7 || !page2.HasMore || page2.TotalFetched != 14 {
		t.Fatalf("unexpected page2: len=%d hasMore=%v total=%d", len(page2.Rows), page2.HasMore, page2.TotalFetched)
	}

	// FetchAll -> remaining 11 rows, total 25, HasMore=false
	rest, err := qs.FetchAll(ctx, rs.ResultID, 1000)
	if err != nil {
		t.Fatalf("FetchAll failed: %v", err)
	}
	if len(rest.Rows) != 11 || rest.HasMore || rest.TotalFetched != 25 {
		t.Fatalf("unexpected FetchAll: len=%d hasMore=%v total=%d", len(rest.Rows), rest.HasMore, rest.TotalFetched)
	}

	// 3. Multi-statement batch where an earlier SELECT has > PageSize rows followed by another SELECT and DML
	batchSQL := fmt.Sprintf(`
SELECT id FROM %s ORDER BY id;
INSERT INTO %s (ID, NAME, AMOUNT) VALUES (100, 'Batch Row', 55.5);
SELECT id, name FROM %s WHERE id = 100;
COMMIT;
`, tbl, tbl, tbl)
	batchRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:    "qtab",
		SQL:      batchSQL,
		PageSize: 5,
	})
	if err != nil {
		t.Fatalf("multi-statement batch failed: %v", err)
	}
	if len(batchRes.Results) != 4 {
		t.Fatalf("expected 4 results in batch, got %d: %+v", len(batchRes.Results), batchRes.Results)
	}
	for i, r := range batchRes.Results {
		if r.Error != "" {
			t.Fatalf("batch statement #%d failed (%s): %s", i, r.Statement, r.Error)
		}
	}
	if len(batchRes.Results[2].Rows) != 1 || batchRes.Results[2].Rows[0][1].Text != "Batch Row" {
		t.Fatalf("expected inserted Batch Row in statement #3, got %+v", batchRes.Results[2].Rows)
	}
	if batchRes.DirtyTx {
		t.Fatalf("expected DirtyTx=false after trailing COMMIT in batch")
	}
	if batchRes.Results[0].HasMore {
		p2, p2Err := qs.FetchNextPage(batchRes.Results[0].ResultID, 5)
		if p2Err != nil || len(p2.Rows) != 5 {
			t.Fatalf("FetchNextPage on batch result #1 failed: err=%v p2=%+v", p2Err, p2)
		}
	}
}

func TestLiveOracle_G02_InlineEditingRealRowID(t *testing.T) {
	cfg := liveOracleConfig(t)
	tbl := "AZUR_TEST_EDIT_" + uniqueSuffix()
	cleanupOracleObjects(t, cfg, fmt.Sprintf("DROP TABLE %s PURGE", tbl))

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "editor", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect editor: %v", err)
	}
	if _, err := sm.ConnectTab(ctx, "observer", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect observer: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	createAndSeedDataTable(t, qs, sm, "editor", tbl)

	// Fetch editable query with ROWID
	selRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:    "editor",
		SQL:      fmt.Sprintf("SELECT t.*, t.rowid FROM %s t ORDER BY t.id", tbl),
		PageSize: 50,
	})
	if err != nil || selRes.Results[0].Error != "" {
		t.Fatalf("editable select failed: err=%v res=%+v", err, selRes.Results)
	}
	rs := selRes.Results[0]
	if rs.Editable == nil {
		t.Fatalf("expected rs.Editable != nil, got nil")
	}
	if rs.Editable.TableName != strings.ToUpper(tbl) {
		t.Fatalf("expected Editable.TableName=%s, got %s", strings.ToUpper(tbl), rs.Editable.TableName)
	}
	if rs.RowIDColIndex < 0 || !rs.Columns[rs.RowIDColIndex].IsRowID {
		t.Fatalf("expected valid RowIDColIndex, got %d (cols=%+v)", rs.RowIDColIndex, rs.Columns)
	}
	rid0 := rs.Rows[0][rs.RowIDColIndex].Text
	rid1 := rs.Rows[1][rs.RowIDColIndex].Text
	if rid0 == "" || rid1 == "" {
		t.Fatalf("expected non-empty ROWIDs, got %q / %q", rid0, rid1)
	}
	t.Logf("scanned Oracle ROWIDs: row0=%s row1=%s", rid0, rid1)

	editReq := services.InlineEditRequest{
		Owner:     rs.Editable.Owner,
		TableName: rs.Editable.TableName,
		Updates: []services.RowUpdate{
			{
				RowID:  rid0,
				Values: map[string]string{"NAME": "Đã sửa UTF-8"},
				Nulls:  map[string]bool{"NOTE": true},
			},
		},
		Inserts: []services.RowInsert{
			{
				Values: map[string]string{"ID": "999", "NAME": "Row Mới", "AMOUNT": "123.45"},
			},
		},
		Deletes: []string{rid1},
	}

	// 1. ApplyInlineEdits + Rollback
	editOut, err := qs.ApplyInlineEdits(ctx, "editor", editReq)
	if err != nil {
		t.Fatalf("ApplyInlineEdits failed: %v", err)
	}
	if !editOut.DirtyTx || editOut.Updated != 1 || editOut.Inserted != 1 || editOut.Deleted != 1 {
		t.Fatalf("unexpected InlineEditResult: %+v", editOut)
	}

	// Writer sees edited state; observer does not
	obsCheck, _ := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "observer",
		SQL:   fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE ID IN (2, 999)", tbl),
	})
	if obsCheck.Results[0].Rows[0][0].Text != "1" { // ID=2 exists, 999 does not
		t.Fatalf("observer saw uncommitted edits! count=%s", obsCheck.Results[0].Rows[0][0].Text)
	}

	if _, err := sm.RollbackTab("editor"); err != nil {
		t.Fatalf("RollbackTab failed: %v", err)
	}
	afterRB, _ := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "editor",
		SQL:   fmt.Sprintf("SELECT name FROM %s WHERE id = 1", tbl),
	})
	if afterRB.Results[0].Rows[0][0].Text != "Dòng tiếng Việt số 1" {
		t.Fatalf("expected rollback to restore ID=1 name, got %q", afterRB.Results[0].Rows[0][0].Text)
	}

	// 2. Re-apply + Commit -> persisted to observer
	editOut2, err := qs.ApplyInlineEdits(ctx, "editor", editReq)
	if err != nil || !editOut2.DirtyTx {
		t.Fatalf("re-ApplyInlineEdits failed: err=%v out=%+v", err, editOut2)
	}
	cm, err := sm.CommitTab("editor")
	if err != nil || cm.DirtyTx {
		t.Fatalf("CommitTab after edits failed: err=%v info=%+v", err, cm)
	}

	verifyObs, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "observer",
		SQL:   fmt.Sprintf("SELECT id, name, CASE WHEN note IS NULL THEN 'IS_NULL' ELSE 'NOT_NULL' END FROM %s WHERE id IN (1, 2, 999) ORDER BY id", tbl),
	})
	if err != nil || verifyObs.Results[0].Error != "" {
		t.Fatalf("observer verify query failed: err=%v res=%+v", err, verifyObs.Results)
	}
	rows := verifyObs.Results[0].Rows
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows (1 & 999, with 2 deleted), got %d: %+v", len(rows), rows)
	}
	if rows[0][0].Text != "1" || rows[0][1].Text != "Đã sửa UTF-8" || rows[0][2].Text != "IS_NULL" {
		t.Fatalf("unexpected row 1 after commit: %+v", rows[0])
	}
	if rows[1][0].Text != "999" || rows[1][1].Text != "Row Mới" {
		t.Fatalf("unexpected row 999 after commit: %+v", rows[1])
	}
}

func TestLiveOracle_G02_ExportStreamingXlsxCsvSql(t *testing.T) {
	cfg := liveOracleConfig(t)
	tbl := "AZUR_TEST_EXP_" + uniqueSuffix()
	cleanupOracleObjects(t, cfg, fmt.Sprintf("DROP TABLE %s PURGE", tbl))

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "exptab", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect exptab: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	createAndSeedDataTable(t, qs, sm, "exptab", tbl)

	tmpDir := t.TempDir()
	querySQL := fmt.Sprintf("SELECT id, name, amount, created_at FROM %s ORDER BY id", tbl)

	runOpenPage5 := func() services.QueryResultSet {
		res, err := qs.Execute(ctx, services.ExecuteRequest{TabID: "exptab", SQL: querySQL, PageSize: 5})
		if err != nil || res.Results[0].Error != "" || !res.Results[0].HasMore {
			t.Fatalf("open page5 query failed: err=%v res=%+v", err, res.Results)
		}
		return res.Results[0]
	}

	// 1. XLSX streaming export
	rsX := runOpenPage5()
	xlsxPath := filepath.Join(tmpDir, "export.xlsx")
	sumX, err := qs.ExportResult(ctx, services.ExportRequest{
		FilePath:  xlsxPath,
		Format:    "xlsx",
		ResultID:  rsX.ResultID,
		StreamAll: true,
		Columns:   rsX.Columns,
		Rows:      rsX.Rows,
	})
	if err != nil || sumX.RowCount != 25 {
		t.Fatalf("XLSX export failed: err=%v sum=%+v", err, sumX)
	}
	xf, err := excelize.OpenFile(xlsxPath)
	if err != nil {
		t.Fatalf("excelize.OpenFile failed: %v", err)
	}
	xRows, err := xf.GetRows(xf.GetSheetName(0))
	_ = xf.Close()
	if err != nil || len(xRows) != 26 || xRows[1][1] != "Dòng tiếng Việt số 1" || xRows[25][0] != "25" {
		t.Fatalf("unexpected XLSX content: err=%v rows=%d first=%+v", err, len(xRows), xRows)
	}

	// 2. CSV streaming export (UTF-8 BOM)
	rsC := runOpenPage5()
	csvPath := filepath.Join(tmpDir, "export.csv")
	sumC, err := qs.ExportResult(ctx, services.ExportRequest{
		FilePath:  csvPath,
		Format:    "csv",
		ResultID:  rsC.ResultID,
		StreamAll: true,
		Columns:   rsC.Columns,
		Rows:      rsC.Rows,
	})
	if err != nil || sumC.RowCount != 25 {
		t.Fatalf("CSV export failed: err=%v sum=%+v", err, sumC)
	}
	csvRaw, err := os.ReadFile(csvPath)
	if err != nil || len(csvRaw) < 3 || csvRaw[0] != 0xEF || csvRaw[1] != 0xBB || csvRaw[2] != 0xBF {
		t.Fatalf("expected UTF-8 BOM in CSV, err=%v", err)
	}
	csvRecs, err := csv.NewReader(strings.NewReader(string(csvRaw[3:]))).ReadAll()
	if err != nil || len(csvRecs) != 26 || csvRecs[1][1] != "Dòng tiếng Việt số 1" {
		t.Fatalf("unexpected CSV records: err=%v len=%d", err, len(csvRecs))
	}

	// 3. SQL INSERT streaming export
	rsS := runOpenPage5()
	sqlPath := filepath.Join(tmpDir, "export.sql")
	sumS, err := qs.ExportResult(ctx, services.ExportRequest{
		FilePath:  sqlPath,
		Format:    "sql",
		TableName: tbl,
		ResultID:  rsS.ResultID,
		StreamAll: true,
		Columns:   rsS.Columns,
		Rows:      rsS.Rows,
	})
	if err != nil || sumS.RowCount != 25 {
		t.Fatalf("SQL export failed: err=%v sum=%+v", err, sumS)
	}
	sqlBytes, err := os.ReadFile(sqlPath)
	if err != nil {
		t.Fatalf("read exported sql: %v", err)
	}
	sqlText := string(sqlBytes)
	if strings.Count(sqlText, "INSERT INTO "+tbl) != 25 || !strings.Contains(sqlText, "TO_DATE('2026-12-17 10:20:30'") || !strings.HasSuffix(sqlText, "COMMIT;\n") {
		t.Fatalf("unexpected exported SQL script:\n%s", sqlText)
	}
}

func TestLiveOracle_G02_ObjectBrowserFullLifecycle(t *testing.T) {
	cfg := liveOracleConfig(t)
	suf := uniqueSuffix()
	tbl := "AZUR_TEST_OBJ_" + suf
	idx := "AZUR_TEST_IDX_" + suf
	vw := "AZUR_TEST_VW_" + suf
	proc := "AZUR_TEST_PROC_" + suf
	trg := "AZUR_TEST_TRG_" + suf

	cleanupOracleObjects(t, cfg,
		fmt.Sprintf("DROP TRIGGER %s", trg),
		fmt.Sprintf("DROP PROCEDURE %s", proc),
		fmt.Sprintf("DROP VIEW %s", vw),
		fmt.Sprintf("DROP TABLE %s PURGE", tbl),
	)

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "__browser__", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect __browser__: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	bs := services.NewBrowserService(sm)

	ddls := []string{
		fmt.Sprintf(`CREATE TABLE %s (
  ID         NUMBER PRIMARY KEY,
  CODE       VARCHAR2(40) NOT NULL,
  AMT        NUMBER(10,2) DEFAULT 99.5,
  CONSTRAINT AZUR_TEST_CHK_%s CHECK (AMT >= 0)
)`, tbl, suf),
		fmt.Sprintf(`CREATE INDEX %s ON %s (CODE)`, idx, tbl),
		fmt.Sprintf(`CREATE VIEW %s AS SELECT ID, CODE, AMT FROM %s`, vw, tbl),
		fmt.Sprintf(`CREATE PROCEDURE %s AS
  v_cnt NUMBER;
BEGIN
  SELECT COUNT(*) INTO v_cnt FROM %s;
END;`, proc, tbl),
		fmt.Sprintf(`CREATE TRIGGER %s
BEFORE INSERT ON %s
FOR EACH ROW
BEGIN
  IF :NEW.AMT IS NULL THEN
    :NEW.AMT := 0;
  END IF;
END;`, trg, tbl),
	}

	for _, d := range ddls {
		r, err := qs.Execute(ctx, services.ExecuteRequest{TabID: "__browser__", SQL: d})
		if err != nil || len(r.Results) == 0 || r.Results[0].Error != "" {
			t.Fatalf("setup DDL failed (%s): err=%v res=%+v", d, err, r.Results)
		}
	}

	// 1. ListOwners contains APP
	owners, err := bs.ListOwners(ctx, "__browser__")
	if err != nil {
		t.Fatalf("ListOwners failed: %v", err)
	}
	foundOwner := false
	for _, o := range owners {
		if strings.EqualFold(o, cfg.Username) {
			foundOwner = true
			break
		}
	}
	if !foundOwner {
		t.Fatalf("expected owner %s in ListOwners, got %+v", cfg.Username, owners)
	}

	// 2. ListObjects across Tables, Views, Procedures, Triggers, Indexes
	assertHasObj := func(scope, objType, filter, wantName string) {
		t.Helper()
		items, err := bs.ListObjects(ctx, "__browser__", scope, objType, filter)
		if err != nil {
			t.Fatalf("ListObjects(%s, %s, %s) failed: %v", scope, objType, filter, err)
		}
		for _, it := range items {
			if it.ObjectName == wantName {
				return
			}
		}
		t.Fatalf("ListObjects(%s, %s, %s) did not return %s; got %+v", scope, objType, filter, wantName, items)
	}
	assertHasObj("MY", "Tables", "AZUR_TEST_OBJ_"+suf, tbl)
	assertHasObj(strings.ToUpper(cfg.Username), "Views", "AZUR_TEST_VW_"+suf, vw)
	assertHasObj("MY", "Procedures", "AZUR_TEST_PROC_"+suf, proc)
	assertHasObj("MY", "Triggers", "AZUR_TEST_TRG_"+suf, trg)
	assertHasObj("MY", "Indexes", "AZUR_TEST_IDX_"+suf, idx)

	ownerUpper := strings.ToUpper(cfg.Username)

	// 3. ListTableColumns
	cols, err := bs.ListTableColumns(ctx, "__browser__", ownerUpper, tbl)
	if err != nil || len(cols) != 3 {
		t.Fatalf("ListTableColumns failed: err=%v cols=%+v", err, cols)
	}
	if cols[0].ColumnName != "ID" || !cols[0].IsPK || cols[0].Nullable {
		t.Fatalf("expected ID PK non-null, got %+v", cols[0])
	}
	if cols[1].ColumnName != "CODE" || cols[1].DataType != "VARCHAR2(40)" {
		t.Fatalf("expected CODE VARCHAR2(40), got %+v", cols[1])
	}
	if cols[2].ColumnName != "AMT" || !strings.Contains(cols[2].DataDefault, "99.5") {
		t.Fatalf("expected AMT DataDefault ~99.5, got %+v", cols[2])
	}

	// 4. ListTableIndexes
	idxs, err := bs.ListTableIndexes(ctx, "__browser__", ownerUpper, tbl)
	if err != nil || len(idxs) < 2 { // PK index + custom index
		t.Fatalf("ListTableIndexes failed: err=%v idxs=%+v", err, idxs)
	}
	foundIdx := false
	for _, ix := range idxs {
		if ix.IndexName == idx && ix.Columns == "CODE" {
			foundIdx = true
		}
	}
	if !foundIdx {
		t.Fatalf("expected index %s(CODE), got %+v", idx, idxs)
	}

	// 5. ListTableConstraints
	cons, err := bs.ListTableConstraints(ctx, "__browser__", ownerUpper, tbl)
	if err != nil || len(cons) < 2 {
		t.Fatalf("ListTableConstraints failed: err=%v cons=%+v", err, cons)
	}
	var sawPK, sawCHK bool
	for _, c := range cons {
		if c.ConstraintType == "P" && c.Columns == "ID" {
			sawPK = true
		}
		if c.ConstraintName == "AZUR_TEST_CHK_"+suf && strings.Contains(c.SearchCond, "AMT >= 0") {
			sawCHK = true
		}
	}
	if !sawPK || !sawCHK {
		t.Fatalf("missing PK(%v) or CHECK(%v) in constraints: %+v", sawPK, sawCHK, cons)
	}

	// 6. ListTableTriggers
	trgs, err := bs.ListTableTriggers(ctx, "__browser__", ownerUpper, tbl)
	if err != nil || len(trgs) != 1 || trgs[0].ObjectName != trg {
		t.Fatalf("ListTableTriggers failed: err=%v trgs=%+v", err, trgs)
	}

	// 7. ListReferences (Used By)
	refs, err := bs.ListReferences(ctx, "__browser__", ownerUpper, tbl)
	if err != nil {
		t.Fatalf("ListReferences failed: %v", err)
	}
	refNames := map[string]bool{}
	for _, r := range refs {
		refNames[r.ObjectName] = true
	}
	if !refNames[vw] || !refNames[proc] {
		t.Fatalf("expected view %s and proc %s in ListReferences, got %+v", vw, proc, refs)
	}

	// 8. GetObjectDDL for TABLE, VIEW, PROCEDURE, TRIGGER
	for _, tc := range []struct{ typ, name string }{
		{"TABLE", tbl},
		{"VIEW", vw},
		{"PROCEDURE", proc},
		{"TRIGGER", trg},
	} {
		ddl, err := bs.GetObjectDDL(ctx, "__browser__", ownerUpper, tc.typ, tc.name)
		if err != nil || !strings.Contains(strings.ToUpper(ddl), tc.name) {
			t.Fatalf("GetObjectDDL(%s, %s) failed: err=%v ddl=%q", tc.typ, tc.name, err, ddl)
		}
	}

	// 9. RecompileObject on VIEW and PROCEDURE
	if msg, err := bs.RecompileObject(ctx, "__browser__", ownerUpper, "VIEW", vw); err != nil || msg == "" {
		t.Fatalf("RecompileObject VIEW failed: err=%v msg=%q", err, msg)
	}
	if msg, err := bs.RecompileObject(ctx, "__browser__", ownerUpper, "PROCEDURE", proc); err != nil || msg == "" {
		t.Fatalf("RecompileObject PROCEDURE failed: err=%v msg=%q", err, msg)
	}

	// 10. DropObject cleanup & verify removed
	for _, d := range []struct{ typ, name string }{
		{"TRIGGER", trg},
		{"PROCEDURE", proc},
		{"VIEW", vw},
		{"TABLE", tbl},
	} {
		if err := bs.DropObject(ctx, "__browser__", ownerUpper, d.typ, d.name); err != nil {
			t.Fatalf("DropObject(%s, %s) failed: %v", d.typ, d.name, err)
		}
	}
	rem, err := bs.ListObjects(ctx, "__browser__", "MY", "Tables", tbl)
	if err != nil || len(rem) != 0 {
		t.Fatalf("expected dropped table %s gone, got err=%v rem=%+v", tbl, err, rem)
	}
}

type liveEventCollector struct {
	mu     sync.Mutex
	events []string
}

func (c *liveEventCollector) Emit(eventName string, _ ...any) {
	c.mu.Lock()
	c.events = append(c.events, eventName)
	c.mu.Unlock()
}

func TestLiveOracle_G03_ProgramCompileErrorsAndInvalidObjects(t *testing.T) {
	cfg := liveOracleConfig(t)
	suf := uniqueSuffix()
	pkg := "AZUR_TEST_PKG_" + suf
	tbl := "AZUR_TEST_BASE_" + suf
	vw := "AZUR_TEST_VWDEP_" + suf

	cleanupOracleObjects(t, cfg,
		fmt.Sprintf("DROP VIEW %s", vw),
		fmt.Sprintf("DROP TABLE %s PURGE", tbl),
		fmt.Sprintf("DROP PACKAGE BODY %s", pkg),
		fmt.Sprintf("DROP PACKAGE %s", pkg),
	)

	em := &liveEventCollector{}
	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "prog-live", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect prog-live: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	ps := services.NewProgramService(sm, em)
	ownerUpper := strings.ToUpper(cfg.Username)

	specValid := fmt.Sprintf(`CREATE OR REPLACE PACKAGE %s AS
  PROCEDURE do_step(p_id IN NUMBER, p_msg OUT VARCHAR2);
  FUNCTION calc_val(p_x IN NUMBER) RETURN NUMBER;
END %s;`, pkg, pkg)

	bodyValid := fmt.Sprintf(`CREATE OR REPLACE PACKAGE BODY %s AS
  PROCEDURE do_step(p_id IN NUMBER, p_msg OUT VARCHAR2) IS
  BEGIN
    p_msg := 'OK_' || p_id;
  END do_step;

  FUNCTION calc_val(p_x IN NUMBER) RETURN NUMBER IS
  BEGIN
    RETURN p_x * 2;
  END calc_val;
END %s;`, pkg, pkg)

	// 1. Compile valid Package Spec & Body
	compOK, err := ps.CompileProgram(ctx, "prog-live", services.CompileRequest{
		Owner:      ownerUpper,
		ObjectName: pkg,
		ObjectType: "PACKAGE",
		Section:    "both",
		SpecSource: specValid,
		BodySource: bodyValid,
	})
	if err != nil || !compOK.OK || compOK.SpecStatus != "VALID" || compOK.BodyStatus != "VALID" || len(compOK.Errors) != 0 {
		t.Fatalf("CompileProgram valid failed: err=%v res=%+v", err, compOK)
	}

	// 2. LoadProgramSource returns both Spec and Body
	loaded, err := ps.LoadProgramSource(ctx, "prog-live", ownerUpper, "PACKAGE", pkg)
	if err != nil || !loaded.HasBody || !strings.Contains(loaded.SpecSource, "DO_STEP") && !strings.Contains(strings.ToUpper(loaded.SpecSource), "DO_STEP") {
		t.Fatalf("LoadProgramSource failed: err=%v loaded=%+v", err, loaded)
	}

	// 3. Compile Body with intentional syntax error -> ORA-24344 + ALL_ERRORS mapped
	bodyBroken := fmt.Sprintf(`CREATE OR REPLACE PACKAGE BODY %s AS
  PROCEDURE do_step(p_id IN NUMBER, p_msg OUT VARCHAR2) IS
  BEGIN
    undefined_var := p_id;
  END do_step;

  FUNCTION calc_val(p_x IN NUMBER) RETURN NUMBER IS
  BEGIN
    RETURN p_x * 2;
  END calc_val;
END %s;`, pkg, pkg)

	compErr, err := ps.CompileProgram(ctx, "prog-live", services.CompileRequest{
		Owner:      ownerUpper,
		ObjectName: pkg,
		ObjectType: "PACKAGE",
		Section:    "body",
		BodySource: bodyBroken,
	})
	if err != nil {
		t.Fatalf("CompileProgram broken returned top-level error instead of CompileResult: %v", err)
	}
	if compErr.OK || compErr.BodyStatus != "INVALID" || len(compErr.Errors) == 0 {
		t.Fatalf("expected INVALID with ALL_ERRORS on broken body, got %+v", compErr)
	}
	if compErr.Errors[0].Section != "body" || compErr.Errors[0].Line < 1 || compErr.Errors[0].Text == "" {
		t.Fatalf("unexpected ALL_ERRORS mapping: %+v", compErr.Errors[0])
	}

	// 4. ListInvalidObjects detects broken PACKAGE BODY
	invs, err := ps.ListInvalidObjects(ctx, "prog-live", "MY")
	if err != nil {
		t.Fatalf("ListInvalidObjects failed: %v", err)
	}
	foundBroken := false
	for _, iv := range invs {
		if iv.ObjectName == pkg && iv.ObjectType == "PACKAGE BODY" {
			foundBroken = true
		}
	}
	if !foundBroken {
		t.Fatalf("expected %s PACKAGE BODY in ListInvalidObjects, got %+v", pkg, invs)
	}

	// 5. Fix body, and create a dependent View that gets invalidated by ALTER TABLE -> CompileInvalidObjects fixes it!
	fixedRes, err := ps.CompileProgram(ctx, "prog-live", services.CompileRequest{
		Owner:      ownerUpper,
		ObjectName: pkg,
		ObjectType: "PACKAGE",
		Section:    "body",
		BodySource: bodyValid,
	})
	if err != nil || !fixedRes.OK {
		t.Fatalf("fix body compile failed: err=%v res=%+v", err, fixedRes)
	}

	for _, sqlStmt := range []string{
		fmt.Sprintf("CREATE TABLE %s (ID NUMBER PRIMARY KEY, CODE VARCHAR2(20))", tbl),
		fmt.Sprintf("CREATE VIEW %s AS SELECT ID, CODE FROM %s", vw, tbl),
		fmt.Sprintf("ALTER TABLE %s MODIFY CODE VARCHAR2(40)", tbl), // invalidates view in Oracle
	} {
		if r, e := qs.Execute(ctx, services.ExecuteRequest{TabID: "prog-live", SQL: sqlStmt}); e != nil || r.Results[0].Error != "" {
			t.Fatalf("setup invalid view stmt (%s) failed: e=%v r=%+v", sqlStmt, e, r.Results)
		}
	}

	outcomes, err := ps.CompileInvalidObjects(ctx, "prog-live", []services.InvalidObject{
		{Owner: ownerUpper, ObjectName: vw, ObjectType: "VIEW", Status: "INVALID"},
	})
	if err != nil || len(outcomes) != 1 || outcomes[0].Status != "VALID" {
		t.Fatalf("CompileInvalidObjects failed to revalidate view %s: err=%v outcomes=%+v", vw, err, outcomes)
	}

	// Also verify LoadProgramSource on VIEW works cleanly
	vwSrc, err := ps.LoadProgramSource(ctx, "prog-live", ownerUpper, "VIEW", vw)
	if err != nil || !strings.Contains(strings.ToUpper(vwSrc.SpecSource), tbl) {
		t.Fatalf("LoadProgramSource(VIEW) failed: err=%v src=%+v", err, vwSrc)
	}

	em.mu.Lock()
	evCount := len(em.events)
	em.mu.Unlock()
	if evCount == 0 {
		t.Fatalf("expected compiler:invalid-progress event to be emitted")
	}
}

func TestLiveOracle_G03_MetadataCacheAndCodeAssistant(t *testing.T) {
	cfg := liveOracleConfig(t)
	suf := uniqueSuffix()
	tbl := "AZUR_TEST_META_" + suf
	pkg := "AZUR_TEST_MPKG_" + suf

	cleanupOracleObjects(t, cfg,
		fmt.Sprintf("DROP TABLE %s PURGE", tbl),
		fmt.Sprintf("DROP PACKAGE BODY %s", pkg),
		fmt.Sprintf("DROP PACKAGE %s", pkg),
	)

	tmpDir := t.TempDir()
	db, err := storage.Open(filepath.Join(tmpDir, "meta.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()
	mrepo := storage.NewMetadataRepo(db)

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "meta-live", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect meta-live: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	ps := services.NewProgramService(sm, oracle.NoopEmitter{})
	ms := services.NewMetadataService(sm, mrepo)
	ownerUpper := strings.ToUpper(cfg.Username)

	if r, e := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "meta-live",
		SQL:   fmt.Sprintf("CREATE TABLE %s (ORDER_ID NUMBER PRIMARY KEY, CUST_NAME VARCHAR2(80) NOT NULL)", tbl),
	}); e != nil || r.Results[0].Error != "" {
		t.Fatalf("create meta table failed: e=%v r=%+v", e, r.Results)
	}

	compPkg, err := ps.CompileProgram(ctx, "meta-live", services.CompileRequest{
		Owner:      ownerUpper,
		ObjectName: pkg,
		ObjectType: "PACKAGE",
		Section:    "spec",
		SpecSource: fmt.Sprintf(`CREATE OR REPLACE PACKAGE %s AS
  PROCEDURE sync_order(p_id IN NUMBER, p_note OUT VARCHAR2);
  FUNCTION get_status(p_id IN NUMBER) RETURN VARCHAR2;
END %s;`, pkg, pkg),
	})
	if err != nil || !compPkg.OK {
		t.Fatalf("compile meta pkg failed: err=%v res=%+v", err, compPkg)
	}

	// 1. RefreshSchemaMetadata + SQLite persistence
	sum, err := ms.RefreshSchemaMetadata(ctx, "meta-live", "prof_live")
	if err != nil || sum.ObjectCount < 2 {
		t.Fatalf("RefreshSchemaMetadata failed: err=%v sum=%+v", err, sum)
	}

	// 2. GetSchemaObjects filtered
	objs, err := ms.GetSchemaObjects(ctx, "meta-live", "prof_live", tbl, 20)
	if err != nil || len(objs) != 1 || objs[0].Name != tbl {
		t.Fatalf("GetSchemaObjects expected %s, got err=%v objs=%+v", tbl, err, objs)
	}

	// 3. GetTableColumns (PK + types)
	cols, err := ms.GetTableColumns(ctx, "meta-live", "prof_live", "", tbl)
	if err != nil || len(cols) != 2 {
		t.Fatalf("GetTableColumns failed: err=%v cols=%+v", err, cols)
	}
	if cols[0].Name != "ORDER_ID" || !cols[0].IsPK || cols[1].Name != "CUST_NAME" || cols[1].Nullable {
		t.Fatalf("unexpected ColumnHints: %+v", cols)
	}

	// 4. GetPackageMembers from ALL_PROCEDURES + ALL_ARGUMENTS
	members, err := ms.GetPackageMembers(ctx, "meta-live", "prof_live", "", pkg)
	if err != nil || len(members) != 2 {
		t.Fatalf("GetPackageMembers failed: err=%v members=%+v", err, members)
	}
	byMember := map[string]services.PackageMemberHint{}
	for _, m := range members {
		byMember[m.MemberName] = m
	}
	if byMember["SYNC_ORDER"].Kind != "PROCEDURE" || !strings.Contains(byMember["SYNC_ORDER"].Signature, "P_OUT") && !strings.Contains(byMember["SYNC_ORDER"].Signature, "P_NOTE OUT") {
		t.Fatalf("unexpected SYNC_ORDER signature: %+v", byMember["SYNC_ORDER"])
	}
	if byMember["GET_STATUS"].Kind != "FUNCTION" || !strings.Contains(byMember["GET_STATUS"].Signature, "RETURN VARCHAR2") {
		t.Fatalf("unexpected GET_STATUS signature: %+v", byMember["GET_STATUS"])
	}
}

func TestLiveOracle_G04_TestWindowBindsRefCursorAndDbmsOutput(t *testing.T) {
	cfg := liveOracleConfig(t)
	suf := uniqueSuffix()
	tbl := "AZUR_TEST_TWT_" + suf
	pkg := "AZUR_TEST_TWP_" + suf
	cleanupOracleObjects(t, cfg,
		fmt.Sprintf("DROP PACKAGE %s", pkg),
		fmt.Sprintf("DROP TABLE %s PURGE", tbl),
	)

	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "g04.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	trepo := storage.NewTestRepo(db)

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "tw-live", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect tw-live: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	ps := services.NewProgramService(sm, oracle.NoopEmitter{})
	ts := services.NewTestService(sm, trepo)
	ownerUpper := strings.ToUpper(cfg.Username)

	if r, e := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tw-live",
		SQL:   fmt.Sprintf("CREATE TABLE %s (ID NUMBER PRIMARY KEY, LABEL VARCHAR2(100), PAYLOAD CLOB)", tbl),
	}); e != nil || r.Results[0].Error != "" {
		t.Fatalf("create table failed: e=%v r=%+v", e, r.Results)
	}

	compRes, err := ps.CompileProgram(ctx, "tw-live", services.CompileRequest{
		Owner:      ownerUpper,
		ObjectName: pkg,
		ObjectType: "PACKAGE",
		Section:    "both",
		SpecSource: fmt.Sprintf(`CREATE OR REPLACE PACKAGE %s AS
  PROCEDURE run_demo(
    p_id    IN NUMBER,
    p_note  IN OUT VARCHAR2,
    p_clob  IN CLOB,
    p_out_c OUT CLOB,
    p_cur   OUT SYS_REFCURSOR
  );
END %s;`, pkg, pkg),
		BodySource: fmt.Sprintf(`CREATE OR REPLACE PACKAGE BODY %s AS
  PROCEDURE run_demo(
    p_id    IN NUMBER,
    p_note  IN OUT VARCHAR2,
    p_clob  IN CLOB,
    p_out_c OUT CLOB,
    p_cur   OUT SYS_REFCURSOR
  ) IS
  BEGIN
    INSERT INTO %s (ID, LABEL, PAYLOAD) VALUES (p_id, p_note || ' [VN]', p_clob);
    DBMS_OUTPUT.PUT_LINE('ROW_INSERTED=' || p_id);
    p_note := p_note || '_DONE';
    p_out_c := p_clob || '_ECHO';
    OPEN p_cur FOR SELECT ID, LABEL FROM %s ORDER BY ID;
  END run_demo;
END %s;`, pkg, tbl, tbl, pkg),
	})
	if err != nil || !compRes.OK {
		t.Fatalf("compile test pkg failed: err=%v res=%+v", err, compRes)
	}

	// 1. Auto-generate test script from ALL_ARGUMENTS
	gen, err := ts.GenerateTestScript(ctx, "tw-live", ownerUpper, pkg, "RUN_DEMO", "")
	if err != nil {
		t.Fatalf("GenerateTestScript: %v", err)
	}
	if len(gen.Binds) != 5 {
		t.Fatalf("expected 5 binds from ALL_ARGUMENTS, got %+v", gen.Binds)
	}

	// Populate IN / IN OUT bind values
	for i := range gen.Binds {
		switch strings.ToUpper(gen.Binds[i].Name) {
		case "P_ID":
			gen.Binds[i].Type = "Integer"
			gen.Binds[i].Value = "7"
			gen.Binds[i].IsNull = false
		case "P_NOTE":
			gen.Binds[i].Type = "String"
			gen.Binds[i].Direction = "IN OUT"
			gen.Binds[i].Value = "Tiếng Việt"
			gen.Binds[i].IsNull = false
		case "P_CLOB":
			gen.Binds[i].Type = "CLOB"
			gen.Binds[i].Value = "CLOB_INPUT_PAYLOAD"
			gen.Binds[i].IsNull = false
		case "P_OUT_C":
			gen.Binds[i].Type = "CLOB"
			gen.Binds[i].Direction = "OUT"
		case "P_CUR":
			gen.Binds[i].Type = "Cursor"
			gen.Binds[i].Direction = "OUT"
		}
	}

	execRes, err := ts.ExecuteTest(ctx, services.TestExecuteRequest{
		TabID:            "tw-live",
		Script:           gen.Script,
		ScriptKey:        gen.ScriptKey,
		Binds:            gen.Binds,
		EnableDBMSOutput: true,
		MaxCursorRows:    100,
	})
	if err != nil || execRes.Error != "" {
		t.Fatalf("ExecuteTest failed: err=%v execErr=%q res=%+v", err, execRes.Error, execRes)
	}
	if !execRes.DirtyTx {
		t.Fatalf("expected DirtyTx=true after DML inside PL/SQL test block")
	}

	// Check OUT / IN OUT values + SYS_REFCURSOR
	bindMap := map[string]services.BindVariable{}
	for _, b := range execRes.Binds {
		bindMap[strings.ToUpper(b.Name)] = b
	}
	if bindMap["P_NOTE"].Value != "Tiếng Việt_DONE" {
		t.Fatalf("expected IN OUT P_NOTE='Tiếng Việt_DONE', got %+v", bindMap["P_NOTE"])
	}
	if !strings.Contains(bindMap["P_OUT_C"].Value, "CLOB_INPUT_PAYLOAD_ECHO") {
		t.Fatalf("expected OUT CLOB P_OUT_C to contain echo, got %+v", bindMap["P_OUT_C"])
	}
	curRS, ok := execRes.Cursors["p_cur"]
	if !ok || len(curRS.Rows) != 1 || curRS.Rows[0][0].Text != "7" || curRS.Rows[0][1].Text != "Tiếng Việt [VN]" {
		t.Fatalf("unexpected SYS_REFCURSOR result: ok=%v rs=%+v all=%+v", ok, curRS, execRes.Cursors)
	}
	if len(execRes.DBMSOutput) != 1 || execRes.DBMSOutput[0] != "ROW_INSERTED=7" {
		t.Fatalf("unexpected TestWindow DBMS_OUTPUT: %+v", execRes.DBMSOutput)
	}

	// 2. Verify SQL Window QueryService DBMS_OUTPUT toggle too
	qRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:            "tw-live",
		SQL:              "BEGIN DBMS_OUTPUT.PUT_LINE('SQL_WIN_LINE_1'); DBMS_OUTPUT.PUT_LINE('SQL_WIN_LINE_2'); END;",
		EnableDBMSOutput: true,
	})
	if err != nil || qRes.Results[0].Error != "" {
		t.Fatalf("SQL Window DBMS_OUTPUT execute failed: err=%v res=%+v", err, qRes)
	}
	if len(qRes.DBMSOutput) != 2 || qRes.DBMSOutput[0] != "SQL_WIN_LINE_1" || qRes.DBMSOutput[1] != "SQL_WIN_LINE_2" {
		t.Fatalf("unexpected SQL Window DBMS_OUTPUT: %+v", qRes.DBMSOutput)
	}

	// 3. Verify persisted bind values load cleanly
	loadedBinds, err := ts.LoadBindValues(gen.ScriptKey)
	if err != nil || len(loadedBinds) != 5 {
		t.Fatalf("LoadBindValues mismatch: len=%d err=%v", len(loadedBinds), err)
	}
	_, _ = sm.RollbackTab("tw-live")
}

func TestLiveOracle_G04_ExplainPlanAndSnapshots(t *testing.T) {
	cfg := liveOracleConfig(t)
	tbl := "AZUR_TEST_PLAN_" + uniqueSuffix()
	cleanupOracleObjects(t, cfg, fmt.Sprintf("DROP TABLE %s PURGE", tbl))

	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "plan_live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	trepo := storage.NewTestRepo(db)

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "plan-live", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect plan-live: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	ps := services.NewPlanService(sm, trepo)

	if r, e := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "plan-live",
		SQL:   fmt.Sprintf("CREATE TABLE %s (ID NUMBER PRIMARY KEY, STATUS VARCHAR2(20), NOTE VARCHAR2(100))", tbl),
	}); e != nil || r.Results[0].Error != "" {
		t.Fatalf("create plan table failed: e=%v r=%+v", e, r.Results)
	}

	planSQL := fmt.Sprintf("SELECT id, note FROM %s WHERE status = 'NEW' ORDER BY id", tbl)
	planRes, err := ps.Explain(ctx, "plan-live", planSQL)
	if err != nil {
		t.Fatalf("Explain failed: %v", err)
	}
	if len(planRes.Nodes) < 2 {
		t.Fatalf("expected >= 2 plan nodes, got %+v", planRes)
	}
	if !strings.Contains(planRes.RawText, tbl) {
		t.Fatalf("expected DBMS_XPLAN RawText to contain %s, got:\n%s", tbl, planRes.RawText)
	}
	foundFTS := false
	for _, n := range planRes.Nodes {
		if n.FullTableScan && n.ObjectName == tbl {
			foundFTS = true
		}
	}
	if !foundFTS || len(planRes.Warnings) == 0 {
		t.Fatalf("expected TABLE ACCESS FULL warning on %s, got nodes=%+v warnings=%+v", tbl, planRes.Nodes, planRes.Warnings)
	}

	snap, err := ps.SaveSnapshot("Before Index", planSQL, planRes)
	if err != nil || snap.ID == 0 {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}
	snaps, err := ps.ListSnapshots(10)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("ListSnapshots mismatch: %+v err=%v", snaps, err)
	}
}

func TestLiveOracle_G05_ParallelQuickSearchAndCancel(t *testing.T) {
	cfg := liveOracleConfig(t)
	suf := uniqueSuffix()
	tblData := "AZUR_TEST_SRCH_" + suf + "_DATA"
	tblLog := "AZUR_TEST_SRCH_" + suf + "_LOG"
	tblTemp := "AZUR_TEST_SRCH_" + suf + "_TEMP"
	cleanupOracleObjects(t, cfg,
		fmt.Sprintf("DROP TABLE %s PURGE", tblData),
		fmt.Sprintf("DROP TABLE %s PURGE", tblLog),
		fmt.Sprintf("DROP TABLE %s PURGE", tblTemp),
	)

	drv := oracle.NewGoOraDriver()
	sm := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "srch-live", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect srch-live: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})

	for _, tbl := range []string{tblData, tblLog, tblTemp} {
		if r, e := qs.Execute(ctx, services.ExecuteRequest{
			TabID: "srch-live",
			SQL:   fmt.Sprintf("CREATE TABLE %s (ID NUMBER PRIMARY KEY, CODE VARCHAR2(64), NOTE NVARCHAR2(100))", tbl),
		}); e != nil || r.Results[0].Error != "" {
			t.Fatalf("create %s failed: e=%v r=%+v", tbl, e, r.Results)
		}
		if r, e := qs.Execute(ctx, services.ExecuteRequest{
			TabID: "srch-live",
			SQL: fmt.Sprintf(`
BEGIN
  INSERT INTO %s VALUES (1, 'AZUR_NEEDLE_9981', 'Dòng mẫu số 1');
  INSERT INTO %s VALUES (2, 'AZUR_NEEDLE_9981_TWO', 'Khác');
  INSERT INTO %s VALUES (3, 'OTHER', 'AZUR_NEEDLE_9981');
  COMMIT;
END;`, tbl, tbl, tbl),
		}); e != nil || r.Results[0].Error != "" {
			t.Fatalf("seed %s failed: e=%v r=%+v", tbl, e, r.Results)
		}
	}

	ss := services.NewSearchService(drv, sm, oracle.NoopEmitter{})
	summary, err := ss.StartQuickSearch(ctx, services.QuickSearchRequest{
		TabID:           "srch-live",
		Owner:           strings.ToUpper(cfg.Username),
		SearchValue:     "AZUR_NEEDLE_9981",
		ExactMatch:      false,
		TableFilter:     "AZUR_TEST_SRCH_" + suf + "_%",
		SkipPatterns:    []string{"*_LOG", "*TEMP*"},
		MaxRows:         2000000,
		Workers:         3,
		SlowThresholdMs: 5000,
	})
	if err != nil || summary.Error != "" {
		t.Fatalf("StartQuickSearch failed: err=%v summary=%+v", err, summary)
	}
	// Only _DATA should be scanned (_LOG and _TEMP skipped) and both CODE (2 rows) + NOTE (1 row) matched
	if summary.TotalTables != 1 || summary.ScannedTables != 1 || summary.MatchedTables != 1 || summary.TotalHits != 2 {
		t.Fatalf("unexpected QuickSearch summary: %+v", summary)
	}
	hitMap := map[string]int64{}
	for _, h := range summary.Hits {
		if h.TableName != tblData {
			t.Fatalf("unexpected hit from skipped table %s: %+v", h.TableName, h)
		}
		hitMap[h.ColumnName] = h.MatchCount
	}
	if hitMap["CODE"] != 2 || hitMap["NOTE"] != 1 {
		t.Fatalf("unexpected hit counts: %+v", hitMap)
	}
}

func TestLiveOracle_G05_SessionMonitorAndHistory(t *testing.T) {
	cfg := liveOracleConfig(t)
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "g05_hist.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tr := storage.NewToolsRepo(db)

	drv := oracle.NewGoOraDriver()
	sm := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "mon-live", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect mon-live: %v", err)
	}

	ms := services.NewMonitorService(sm)
	sessRes, err := ms.ListSessions(ctx, "mon-live", "", "", "ALL")
	if err != nil {
		t.Fatalf("ListSessions returned fatal error instead of graceful response: %v", err)
	}
	if !sessRes.PermissionDenied && len(sessRes.Sessions) == 0 {
		t.Fatalf("expected either live sessions or graceful PermissionDenied")
	}
	lockRes, err := ms.ListLocks(ctx, "mon-live")
	if err != nil {
		t.Fatalf("ListLocks returned fatal error: %v", err)
	}
	_ = lockRes

	// QueryService -> FTS5 history recorder + recovery round-trip
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	qs.SetHistoryRecorder(func(profileID int64, profileName, username, dbName, sqlText string, elapsedMs int64, status, errMsg, rowsInfo string) {
		_, _ = tr.AddHistoryEntry(storage.QueryHistoryEntry{
			ProfileID:    profileID,
			ProfileName:  profileName,
			Username:     username,
			DatabaseName: dbName,
			SQLText:      sqlText,
			ElapsedMs:    elapsedMs,
			Status:       status,
			ErrorMsg:     errMsg,
			RowsInfo:     rowsInfo,
		})
	})

	qRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "mon-live",
		SQL:   "SELECT 'AZUR_HISTORY_TOKEN' AS TAG FROM DUAL;",
	})
	if err != nil || qRes.Results[0].Error != "" {
		t.Fatalf("Execute failed: err=%v res=%+v", err, qRes)
	}
	hits, err := tr.SearchHistory("AZUR_HISTORY_TOKEN", 10)
	if err != nil || len(hits) != 1 || hits[0].Status != "OK" {
		t.Fatalf("FTS5 history lookup failed: hits=%+v err=%v", hits, err)
	}
}

func TestLiveOracle_G06_MultiTabAndLargeCursor(t *testing.T) {
	cfg := liveOracleConfig(t)
	drv := oracle.NewGoOraDriver()
	sm := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	baseG := runtime.NumGoroutine()
	const tabs = 8
	for i := 0; i < tabs; i++ {
		tabID := fmt.Sprintf("g06-tab-%d", i)
		if _, err := sm.ConnectTab(ctx, tabID, 1, "Dev", "DEV", cfg); err != nil {
			t.Fatalf("connect %s: %v", tabID, err)
		}
	}

	// Stream 25,000 rows from DUAL on tab 0 -> Export full stream to CSV
	res0, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:    "g06-tab-0",
		SQL:      "SELECT LEVEL AS ID, RPAD('X', 64, 'A') AS PAYLOAD FROM DUAL CONNECT BY LEVEL <= 25000",
		PageSize: 100,
	})
	if err != nil || len(res0.Results) != 1 || res0.Results[0].Error != "" || !res0.Results[0].HasMore {
		t.Fatalf("25k cursor open failed: err=%v res=%+v", err, res0)
	}
	csvPath := filepath.Join(t.TempDir(), "live_25k.csv")
	sum, err := qs.ExportResult(ctx, services.ExportRequest{
		FilePath:  csvPath,
		Format:    "csv",
		ResultID:  res0.Results[0].ResultID,
		StreamAll: true,
		Columns:   res0.Results[0].Columns,
		Rows:      res0.Results[0].Rows,
	})
	if err != nil || sum.RowCount != 25000 {
		t.Fatalf("25k live CSV stream failed: err=%v sum=%+v", err, sum)
	}

	// Open lazy cursors on tabs 1..7 then close all cleanly
	for i := 1; i < tabs; i++ {
		tabID := fmt.Sprintf("g06-tab-%d", i)
		r, e := qs.Execute(ctx, services.ExecuteRequest{
			TabID:    tabID,
			SQL:      "SELECT LEVEL AS N FROM DUAL CONNECT BY LEVEL <= 500",
			PageSize: 50,
		})
		if e != nil || r.Results[0].Error != "" || !r.Results[0].HasMore {
			t.Fatalf("lazy open on %s failed: e=%v r=%+v", tabID, e, r)
		}
	}

	for i := 0; i < tabs; i++ {
		tabID := fmt.Sprintf("g06-tab-%d", i)
		qs.CloseTabCursors(tabID)
		_ = sm.DisconnectTab(tabID)
	}
	sm.Stop()

	if qs.ActiveCursorCount() != 0 {
		t.Fatalf("expected 0 active cursors after closing all live tabs, got %d", qs.ActiveCursorCount())
	}
	runtime.GC()
	time.Sleep(30 * time.Millisecond)
	if afterG := runtime.NumGoroutine(); afterG > baseG+6 {
		t.Fatalf("goroutine leak on live Oracle multi-tab test: base=%d after=%d", baseG, afterG)
	}
}

func TestLiveOracle_G09_ForUpdateAutoRowIDAndInlineDML(t *testing.T) {
	cfg := liveOracleConfig(t)
	drv := oracle.NewGoOraDriver()
	sm := oracle.NewSessionManager(drv, oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	if _, err := sm.ConnectTab(ctx, "g09-forupd", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect failed: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})

	// Setup clean test table
	_, _ = qs.Execute(ctx, services.ExecuteRequest{TabID: "g09-forupd", SQL: "DROP TABLE AZUR_TEST_FORUPD PURGE"})
	ddlRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "g09-forupd",
		SQL:   "CREATE TABLE AZUR_TEST_FORUPD (ID NUMBER PRIMARY KEY, NAME VARCHAR2(50), CREATED_DT DATE)",
	})
	if err != nil || ddlRes.Results[0].Error != "" {
		t.Fatalf("CREATE TABLE failed: err=%v res=%+v", err, ddlRes)
	}
	defer func() {
		_, _ = qs.Execute(context.Background(), services.ExecuteRequest{
			TabID: "g09-forupd",
			SQL:   "DROP TABLE AZUR_TEST_FORUPD PURGE",
		})
	}()

	insRes, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "g09-forupd",
		SQL: "INSERT INTO AZUR_TEST_FORUPD VALUES (1, 'Alpha', DATE '2026-01-01');\n" +
			"INSERT INTO AZUR_TEST_FORUPD VALUES (2, 'Beta', DATE '2026-01-02');\nCOMMIT;",
	})
	if err != nil || len(insRes.Results) < 3 {
		t.Fatalf("seed inserts failed: err=%v res=%+v", err, insRes)
	}

	// 1. Query with alias + FOR UPDATE WITHOUT manual ROWID
	q1, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "g09-forupd",
		SQL:   "SELECT * FROM AZUR_TEST_FORUPD a WHERE a.id >= 1 ORDER BY a.id FOR UPDATE",
	})
	if err != nil || len(q1.Results) != 1 || q1.Results[0].Error != "" {
		t.Fatalf("FOR UPDATE query failed: err=%v res=%+v", err, q1)
	}
	rs1 := q1.Results[0]
	if rs1.Editable == nil || !rs1.Editable.IsForUpdate {
		t.Fatalf("expected Editable.IsForUpdate=true, got %+v", rs1.Editable)
	}
	if rs1.RowIDColIndex < 0 || !rs1.Columns[rs1.RowIDColIndex].IsRowID || !rs1.Columns[rs1.RowIDColIndex].Hidden {
		t.Fatalf("expected hidden synthetic ROWID column, got idx=%d cols=%+v", rs1.RowIDColIndex, rs1.Columns)
	}
	if len(rs1.Rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rs1.Rows))
	}

	// 2. Query without alias + FOR UPDATE NOWAIT
	q2, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "g09-forupd",
		SQL:   "SELECT * FROM AZUR_TEST_FORUPD WHERE id = 1 FOR UPDATE NOWAIT",
	})
	if err != nil || q2.Results[0].Error != "" || q2.Results[0].Editable == nil || q2.Results[0].RowIDColIndex < 0 || len(q2.Results[0].Rows) != 1 {
		t.Fatalf("FOR UPDATE NOWAIT failed: err=%v res=%+v", err, q2)
	}

	// 3. Inline UPDATE (text + DATE), INSERT, DELETE using hidden synthetic ROWID -> CommitTab
	rid1 := rs1.Rows[0][rs1.RowIDColIndex].Text
	rid2 := rs1.Rows[1][rs1.RowIDColIndex].Text
	editRes, err := qs.ApplyInlineEdits(ctx, "g09-forupd", services.InlineEditRequest{
		Owner:     rs1.Editable.Owner,
		TableName: rs1.Editable.TableName,
		ColumnTypes: map[string]string{
			"NAME":       "VARCHAR2",
			"CREATED_DT": "DATE",
		},
		Updates: []services.RowUpdate{
			{
				RowID:  rid1,
				Values: map[string]string{"NAME": "AlphaUpdated", "CREATED_DT": "2026-05-20 15:40:56"},
				Nulls:  map[string]bool{},
			},
		},
		Inserts: []services.RowInsert{
			{
				Values: map[string]string{"ID": "3", "NAME": "Gamma", "CREATED_DT": "2026-06-01 08:30:00"},
				Nulls:  map[string]bool{},
			},
		},
		Deletes: []string{rid2},
	})
	if err != nil || editRes.Updated != 1 || editRes.Inserted != 1 || editRes.Deleted != 1 || !editRes.DirtyTx {
		t.Fatalf("ApplyInlineEdits mismatch: err=%v res=%+v", err, editRes)
	}
	if len(editRes.UpdatedRowIDs) != 1 || editRes.UpdatedRowIDs[0] != rid1 {
		t.Fatalf("expected UpdatedRowIDs=[%s], got %v", rid1, editRes.UpdatedRowIDs)
	}
	if len(editRes.InsertedRowIDs) != 1 || strings.TrimSpace(editRes.InsertedRowIDs[0]) == "" {
		t.Fatalf("expected 1 non-empty InsertedRowID from RETURNING ROWIDTOCHAR(ROWID), got %v", editRes.InsertedRowIDs)
	}
	insertedRID := editRes.InsertedRowIDs[0]

	// Re-query BEFORE commit (with FOR UPDATE / ROWID) and verify the returned InsertedRowID matches the row returned in this session
	qPreCommit, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "g09-forupd",
		SQL:   "SELECT * FROM AZUR_TEST_FORUPD WHERE id = 3 FOR UPDATE",
	})
	if err != nil || len(qPreCommit.Results[0].Rows) != 1 || qPreCommit.Results[0].RowIDColIndex < 0 {
		t.Fatalf("pre-commit query failed: err=%v res=%+v", err, qPreCommit)
	}
	queriedRID := qPreCommit.Results[0].Rows[0][qPreCommit.Results[0].RowIDColIndex].Text
	if queriedRID != insertedRID {
		t.Fatalf("expected pre-commit queried ROWID %q == InsertedRowID %q", queriedRID, insertedRID)
	}
	if _, err := sm.CommitTab("g09-forupd"); err != nil {
		t.Fatalf("CommitTab failed: %v", err)
	}

	// 4. Verify committed DB state and CSV export hides __AZUR_ROWID__
	q3, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "g09-forupd",
		SQL:   "SELECT * FROM AZUR_TEST_FORUPD ORDER BY id FOR UPDATE",
	})
	if err != nil || len(q3.Results[0].Rows) != 2 {
		t.Fatalf("verify query failed: err=%v res=%+v", err, q3)
	}
	csvPath := filepath.Join(t.TempDir(), "forupd.csv")
	sum, err := qs.ExportResult(ctx, services.ExportRequest{
		FilePath: csvPath,
		Format:   "csv",
		Columns:  q3.Results[0].Columns,
		Rows:     q3.Results[0].Rows,
	})
	if err != nil || sum.RowCount != 2 {
		t.Fatalf("export csv failed: err=%v sum=%+v", err, sum)
	}
	rawCSV, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	csvStr := string(rawCSV)
	if strings.Contains(csvStr, "__AZUR_ROWID__") {
		t.Fatalf("hidden ROWID leaked into CSV export:\n%s", csvStr)
	}
	if !strings.Contains(csvStr, "AlphaUpdated") || !strings.Contains(csvStr, "2026-05-20 15:40:56") || !strings.Contains(csvStr, "Gamma") {
		t.Fatalf("committed changes missing in CSV:\n%s", csvStr)
	}
}

func TestLiveOracle_G09_ForUpdateLockModes(t *testing.T) {
	cfg := liveOracleConfig(t)
	tbl := "AZUR_TEST_LOCK_" + uniqueSuffix()
	cleanupOracleObjects(t, cfg, fmt.Sprintf("DROP TABLE %s PURGE", tbl))

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if _, err := sm.ConnectTab(ctx, "tab-lock-a", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect tab-lock-a: %v", err)
	}
	if _, err := sm.ConnectTab(ctx, "tab-lock-b", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect tab-lock-b: %v", err)
	}

	qs := services.NewQueryService(sm, oracle.NoopEmitter{})

	// Setup table with 10 rows
	ddl := fmt.Sprintf("CREATE TABLE %s (ID NUMBER PRIMARY KEY, NAME VARCHAR2(50))", tbl)
	if r, err := qs.Execute(ctx, services.ExecuteRequest{TabID: "tab-lock-a", SQL: ddl}); err != nil || r.Results[0].Error != "" {
		t.Fatalf("create table failed: err=%v res=%+v", err, r)
	}
	seedSQL := fmt.Sprintf(`
BEGIN
  FOR i IN 1 .. 10 LOOP
    INSERT INTO %s (ID, NAME) VALUES (i, 'Item ' || i);
  END LOOP;
  COMMIT;
END;`, tbl)
	if r, err := qs.Execute(ctx, services.ExecuteRequest{TabID: "tab-lock-a", SQL: seedSQL}); err != nil || r.Results[0].Error != "" {
		t.Fatalf("seed failed: err=%v res=%+v", err, r)
	}
	_, _ = sm.CommitTab("tab-lock-a")

	// Case 1: Eager mode + pagination (PageSize: 5) + real Oracle row lock contention
	qs.SetForUpdateLockMode(services.ForUpdateModeEager)
	r1, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:    "tab-lock-a",
		SQL:      fmt.Sprintf("SELECT * FROM %s ORDER BY id FOR UPDATE", tbl),
		PageSize: 5,
	})
	if err != nil || len(r1.Results) != 1 || r1.Results[0].Error != "" {
		t.Fatalf("eager FOR UPDATE execute failed: err=%v res=%+v", err, r1)
	}
	rs1 := r1.Results[0]
	if !r1.DirtyTx {
		t.Fatalf("expected DirtyTx=true in eager FOR UPDATE mode")
	}
	if len(rs1.Rows) != 5 || !rs1.HasMore || rs1.Editable == nil || rs1.RowIDColIndex < 0 {
		t.Fatalf("unexpected result metadata: len=%d hasMore=%v editable=%+v rowIdIdx=%d", len(rs1.Rows), rs1.HasMore, rs1.Editable, rs1.RowIDColIndex)
	}
	if !rs1.Columns[rs1.RowIDColIndex].Hidden {
		t.Fatalf("expected synthetic __AZUR_ROWID__ column to be hidden")
	}

	// Tab B tries FOR UPDATE NOWAIT on locked row 1 -> must fail with ORA-00054 and leave DirtyTx=false
	rLockErr, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-lock-b",
		SQL:   fmt.Sprintf("SELECT * FROM %s WHERE id = 1 FOR UPDATE NOWAIT", tbl),
	})
	if err != nil || len(rLockErr.Results) != 1 {
		t.Fatalf("tab-lock-b execute unexpected top-level err=%v res=%+v", err, rLockErr)
	}
	if !strings.Contains(strings.ToUpper(rLockErr.Results[0].Error), "ORA-00054") {
		t.Fatalf("expected ORA-00054 resource busy on locked row, got err=%q", rLockErr.Results[0].Error)
	}
	if rLockErr.DirtyTx {
		t.Fatalf("expected DirtyTx=false after failed FOR UPDATE NOWAIT")
	}

	// Tab A edits row 1 via ApplyInlineEdits while cursor is open
	rid1 := rs1.Rows[0][rs1.RowIDColIndex].Text
	ed1, err := qs.ApplyInlineEdits(ctx, "tab-lock-a", services.InlineEditRequest{
		Owner:     rs1.Editable.Owner,
		TableName: rs1.Editable.TableName,
		Updates: []services.RowUpdate{
			{RowID: rid1, Values: map[string]string{"NAME": "Item 1 EagerUpdated"}},
		},
	})
	if err != nil || ed1.Updated != 1 || !ed1.DirtyTx {
		t.Fatalf("ApplyInlineEdits while eager FOR UPDATE failed: err=%v res=%+v", err, ed1)
	}
	qs.CloseTabCursors("tab-lock-a")
	infoA, err := sm.CommitTab("tab-lock-a")
	if err != nil || infoA.DirtyTx {
		t.Fatalf("CommitTab tab-lock-a failed: err=%v info=%+v", err, infoA)
	}

	// Tab B should now acquire NOWAIT lock and see updated value
	rB2, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-lock-b",
		SQL:   fmt.Sprintf("SELECT * FROM %s WHERE id = 1 FOR UPDATE NOWAIT", tbl),
	})
	if err != nil || rB2.Results[0].Error != "" || !rB2.DirtyTx || len(rB2.Results[0].Rows) != 1 {
		t.Fatalf("tab-lock-b FOR UPDATE NOWAIT after commit failed: err=%v res=%+v", err, rB2)
	}
	if rB2.Results[0].Rows[0][2].Text != "Item 1 EagerUpdated" {
		t.Fatalf("expected updated name on tab-lock-b, got %+v", rB2.Results[0].Rows[0])
	}
	qs.CloseTabCursors("tab-lock-b")
	_, _ = sm.RollbackTab("tab-lock-b")

	// Eager FOR UPDATE matching 0 rows must not stay dirty
	rEmpty, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-lock-a",
		SQL:   fmt.Sprintf("SELECT * FROM %s WHERE id = -999 FOR UPDATE", tbl),
	})
	if err != nil || rEmpty.Results[0].Error != "" || len(rEmpty.Results[0].Rows) != 0 {
		t.Fatalf("empty FOR UPDATE failed: err=%v res=%+v", err, rEmpty)
	}
	if rEmpty.DirtyTx {
		t.Fatalf("expected DirtyTx=false when eager FOR UPDATE returns 0 rows")
	}

	// Case 2: Optimistic mode -> no lock until Post
	qs.SetForUpdateLockMode(services.ForUpdateModeOptimistic)
	rOpt, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-lock-a",
		SQL:   fmt.Sprintf("SELECT * FROM %s WHERE id = 2 FOR UPDATE", tbl),
	})
	if err != nil || rOpt.Results[0].Error != "" || rOpt.Results[0].Editable == nil {
		t.Fatalf("optimistic FOR UPDATE failed: err=%v res=%+v", err, rOpt)
	}
	if rOpt.DirtyTx {
		t.Fatalf("expected DirtyTx=false in optimistic mode before Post")
	}

	// Tab B in eager mode can lock id = 2 with NOWAIT because Tab A didn't lock it prematurely
	qsEagerB := services.NewQueryService(sm, oracle.NoopEmitter{})
	qsEagerB.SetForUpdateLockMode(services.ForUpdateModeEager)
	rBCheck, err := qsEagerB.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-lock-b",
		SQL:   fmt.Sprintf("SELECT * FROM %s WHERE id = 2 FOR UPDATE NOWAIT", tbl),
	})
	if err != nil || rBCheck.Results[0].Error != "" || !rBCheck.DirtyTx {
		t.Fatalf("expected tab-lock-b NOWAIT to succeed while tab-lock-a is in optimistic mode: err=%v res=%+v", err, rBCheck)
	}
	qsEagerB.CloseTabCursors("tab-lock-b")
	_, _ = sm.RollbackTab("tab-lock-b")

	// Tab A edits row 2 via ApplyInlineEdits -> DirtyTx becomes true -> Commit
	rsOpt := rOpt.Results[0]
	rid2 := rsOpt.Rows[0][rsOpt.RowIDColIndex].Text
	ed2, err := qs.ApplyInlineEdits(ctx, "tab-lock-a", services.InlineEditRequest{
		Owner:     rsOpt.Editable.Owner,
		TableName: rsOpt.Editable.TableName,
		Updates: []services.RowUpdate{
			{RowID: rid2, Values: map[string]string{"NAME": "Item 2 OptUpdated"}},
		},
	})
	if err != nil || ed2.Updated != 1 || !ed2.DirtyTx {
		t.Fatalf("optimistic ApplyInlineEdits failed: err=%v res=%+v", err, ed2)
	}
	if _, err := sm.CommitTab("tab-lock-a"); err != nil {
		t.Fatalf("CommitTab optimistic failed: %v", err)
	}

	// Verify persisted value for id = 2
	rVer, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-lock-a",
		SQL:   fmt.Sprintf("SELECT name FROM %s WHERE id = 2", tbl),
	})
	if err != nil || rVer.Results[0].Error != "" || rVer.Results[0].Rows[0][0].Text != "Item 2 OptUpdated" {
		t.Fatalf("verify optimistic update failed: err=%v res=%+v", err, rVer)
	}
}

func TestLiveOracle_G10_PreferencesFeatures(t *testing.T) {
	cfg := liveOracleConfig(t)

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	sm.SetSessionInitSQL("ALTER SESSION SET NLS_DATE_FORMAT = 'YYYY/MM/DD'")
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	if _, err := sm.ConnectTab(ctx, "tab-g10", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect tab-g10: %v", err)
	}

	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	bs := services.NewBrowserService(sm)

	// 1. Verify SessionInitSQL ran on new session
	rInit, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-g10",
		SQL:   "SELECT TO_CHAR(DATE '2026-12-17') FROM DUAL",
	})
	if err != nil || rInit.Results[0].Error != "" || len(rInit.Results[0].Rows) != 1 {
		t.Fatalf("SessionInitSQL verify query failed: err=%v res=%+v", err, rInit)
	}
	if got := rInit.Results[0].Rows[0][0].Text; got != "2026/12/17" {
		t.Fatalf("expected NLS_DATE_FORMAT YYYY/MM/DD from SessionInitSQL, got %q", got)
	}

	// 2. Verify EnableDBMSOutput + SetDBMSOutputBufferSize(10000)
	qs.SetDBMSOutputBufferSize(10000)
	rDbms, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID:            "tab-g10",
		SQL:              "BEGIN DBMS_OUTPUT.PUT_LINE('G10_BUF_OK'); END;",
		EnableDBMSOutput: true,
	})
	if err != nil || rDbms.Results[0].Error != "" {
		t.Fatalf("DBMS_OUTPUT with 10000 buffer failed: err=%v res=%+v", err, rDbms)
	}
	if len(rDbms.DBMSOutput) == 0 || rDbms.DBMSOutput[0] != "G10_BUF_OK" {
		t.Fatalf("expected DBMS_OUTPUT line G10_BUF_OK, got %+v", rDbms.DBMSOutput)
	}

	// 3. Verify BrowserService UseDBAViews with seamless fallback on ORA-00942
	bs.SetUseDBAViews(true)
	owners, err := bs.ListOwners(ctx, "tab-g10")
	if err != nil || len(owners) == 0 {
		t.Fatalf("ListOwners with UseDBAViews=true failed: err=%v owners=%v", err, owners)
	}
	objs, err := bs.ListObjects(ctx, "tab-g10", "ALL", "TABLES", "")
	if err != nil {
		t.Fatalf("ListObjects ALL TABLES with UseDBAViews=true failed: %v", err)
	}
	_ = objs

	// 4. Verify QueryTimeoutSeconds cancels slow query cleanly and leaves session usable
	qs.SetQueryTimeoutSeconds(1)
	rSlow, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-g10",
		SQL:   "SELECT COUNT(*) FROM (SELECT LEVEL n FROM DUAL CONNECT BY LEVEL <= 15000) a, (SELECT LEVEL m FROM DUAL CONNECT BY LEVEL <= 15000) b",
	})
	if err != nil {
		t.Fatalf("expected statement error rather than top-level err: %v", err)
	}
	if len(rSlow.Results) == 0 || rSlow.Results[0].Error == "" {
		t.Fatalf("expected timeout cancel error on slow query, got %+v", rSlow)
	}
	qs.SetQueryTimeoutSeconds(0)

	// Session must still work after timeout cancellation
	rPing, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-g10",
		SQL:   "SELECT 'ALIVE' FROM DUAL",
	})
	if err != nil || rPing.Results[0].Error != "" || rPing.Results[0].Rows[0][0].Text != "ALIVE" {
		t.Fatalf("session broken after timeout cancel: err=%v res=%+v", err, rPing)
	}
}

func TestLiveOracle_G11_ColumnMetadataAndObjectResolve(t *testing.T) {
	cfg := liveOracleConfig(t)
	sfx := uniqueSuffix()
	tbl := "AZUR_TEST_G11_" + sfx
	syn := "AZUR_TEST_SYN_" + sfx
	cleanupOracleObjects(t, cfg,
		"DROP SYNONYM "+syn,
		"DROP TABLE "+tbl+" PURGE",
	)

	tmpDir := t.TempDir()
	db, err := storage.Open(filepath.Join(tmpDir, "g11.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()
	mrepo := storage.NewMetadataRepo(db)

	sm := oracle.NewSessionManager(oracle.NewGoOraDriver(), oracle.NoopEmitter{})
	sm.SetMode(oracle.ModeMulti)
	defer sm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := sm.ConnectTab(ctx, "tab-g11", 1, "Dev", "DEV", cfg); err != nil {
		t.Fatalf("connect tab-g11: %v", err)
	}
	qs := services.NewQueryService(sm, oracle.NoopEmitter{})
	bs := services.NewBrowserService(sm)
	ms := services.NewMetadataService(sm, mrepo)
	ownerUpper := strings.ToUpper(cfg.Username)

	// 1. Create table with PK, NOT NULL, DEFAULT, table comment, column comments, and synonym
	setupStmts := []string{
		fmt.Sprintf(`CREATE TABLE %s (
			ITEM_ID   NUMBER(10,0) PRIMARY KEY,
			ITEM_CODE VARCHAR2(50) DEFAULT 'N' NOT NULL,
			NOTE      VARCHAR2(200)
		)`, tbl),
		fmt.Sprintf(`COMMENT ON TABLE %s IS 'G11 Table Comment'`, tbl),
		fmt.Sprintf(`COMMENT ON COLUMN %s.ITEM_CODE IS 'Item code comment'`, tbl),
		fmt.Sprintf(`CREATE SYNONYM %s FOR %s`, syn, tbl),
	}
	if _, err := bs.ExecuteDDLStatements(ctx, "tab-g11", setupStmts); err != nil {
		t.Fatalf("ExecuteDDLStatements setup failed: %v", err)
	}

	// 2. QueryService.Execute populates SourceOwner / SourceTable / ColumnMeta
	res, err := qs.Execute(ctx, services.ExecuteRequest{
		TabID: "tab-g11",
		SQL:   fmt.Sprintf("SELECT * FROM %s.%s", ownerUpper, tbl),
	})
	if err != nil || len(res.Results) != 1 || res.Results[0].Error != "" {
		t.Fatalf("Execute failed: err=%v res=%+v", err, res)
	}
	rs := res.Results[0]
	if rs.SourceOwner != ownerUpper || rs.SourceTable != tbl {
		t.Fatalf("expected SourceOwner=%s SourceTable=%s, got %s.%s", ownerUpper, tbl, rs.SourceOwner, rs.SourceTable)
	}
	if len(rs.Columns) != 3 || !strings.Contains(strings.ToUpper(rs.Columns[1].DatabaseType), "CHAR") || !strings.Contains(rs.Columns[0].DatabaseType, "NUMBER") {
		t.Fatalf("unexpected ColumnMeta: %+v", rs.Columns)
	}

	// 3. BrowserService.ListTableColumns, GetTableComment, and MetadataService.GetTableColumns
	cols, err := bs.ListTableColumns(ctx, "tab-g11", ownerUpper, tbl)
	if err != nil || len(cols) != 3 {
		t.Fatalf("ListTableColumns failed: err=%v cols=%+v", err, cols)
	}
	if !cols[0].IsPK || cols[0].Nullable {
		t.Fatalf("expected ITEM_ID PK not null, got %+v", cols[0])
	}
	if cols[1].ColumnName != "ITEM_CODE" || cols[1].Nullable || !strings.Contains(cols[1].DataDefault, "'N'") || cols[1].Comments != "Item code comment" {
		t.Fatalf("unexpected ITEM_CODE detail: %+v", cols[1])
	}
	tCmt, err := bs.GetTableComment(ctx, "tab-g11", ownerUpper, tbl)
	if err != nil || tCmt != "G11 Table Comment" {
		t.Fatalf("GetTableComment mismatch: cmt=%q err=%v", tCmt, err)
	}

	hints, err := ms.GetTableColumns(ctx, "tab-g11", "prof_g11", ownerUpper, tbl)
	if err != nil || len(hints) != 3 {
		t.Fatalf("MetadataService.GetTableColumns failed: err=%v hints=%+v", err, hints)
	}
	if hints[0].ColumnID != 1 || hints[0].Owner != ownerUpper || hints[0].TableName != tbl || !hints[0].IsPK {
		t.Fatalf("unexpected enriched PK hint[0]: %+v", hints[0])
	}
	if hints[1].Comments != "Item code comment" || !strings.Contains(hints[1].DataDefault, "'N'") {
		t.Fatalf("unexpected MetadataService ColumnHint: %+v", hints[1])
	}

	// 3b. Empty owner direct table AND synonym lookups (unqualified AND owner-qualified) return metadata
	directNoOwner, err := ms.GetTableColumns(ctx, "tab-g11", "prof_g11_noowner", "", tbl)
	if err != nil || len(directNoOwner) != 3 || directNoOwner[0].Owner != ownerUpper || directNoOwner[0].TableName != tbl {
		t.Fatalf("GetTableColumns(owner='', table) failed: err=%v cols=%+v", err, directNoOwner)
	}
	synCols, err := ms.GetTableColumns(ctx, "tab-g11", "prof_g11_syn", "", syn)
	if err != nil || len(synCols) != 3 || synCols[0].Owner != ownerUpper || synCols[0].TableName != tbl || synCols[1].Comments != "Item code comment" {
		t.Fatalf("GetTableColumns(owner='', synonym) failed: err=%v cols=%+v", err, synCols)
	}
	synWithOwner, err := ms.GetTableColumns(ctx, "tab-g11", "prof_g11_syn_with_owner", ownerUpper, syn)
	if err != nil || len(synWithOwner) != 3 || synWithOwner[0].Owner != ownerUpper || synWithOwner[0].TableName != tbl || !strings.Contains(synWithOwner[1].DataDefault, "'N'") || synWithOwner[1].Comments != "Item code comment" {
		t.Fatalf("GetTableColumns(owner=%q, synonym=%q) failed: err=%v cols=%+v", ownerUpper, syn, err, synWithOwner)
	}

	// 3c. QueryService.Execute with GROUP BY and subquery JOIN detects SourceTable
	grpSQL := fmt.Sprintf("SELECT ITEM_CODE, COUNT(*) AS CNT FROM %s.%s t WHERE EXISTS (SELECT 1 FROM DUAL d1 JOIN DUAL d2 ON d1.DUMMY = d2.DUMMY) GROUP BY ITEM_CODE", ownerUpper, tbl)
	grpRes, err := qs.Execute(ctx, services.ExecuteRequest{TabID: "tab-g11", SQL: grpSQL})
	if err != nil || len(grpRes.Results) != 1 || grpRes.Results[0].Error != "" {
		t.Fatalf("GROUP BY Execute failed: err=%v res=%+v", err, grpRes)
	}
	if grpRes.Results[0].SourceOwner != ownerUpper || grpRes.Results[0].SourceTable != tbl {
		t.Fatalf("GROUP BY query expected SourceOwner=%s SourceTable=%s, got %s.%s", ownerUpper, tbl, grpRes.Results[0].SourceOwner, grpRes.Results[0].SourceTable)
	}

	// 4. ResolveObject resolves direct table AND unwraps synonym to underlying TABLE
	directObj, err := bs.ResolveObject(ctx, "tab-g11", "", tbl)
	if err != nil || directObj.ObjectType != "TABLE" || directObj.ObjectName != tbl {
		t.Fatalf("ResolveObject direct failed: obj=%+v err=%v", directObj, err)
	}
	synTarget, err := bs.ResolveObject(ctx, "tab-g11", ownerUpper, syn)
	if err != nil || synTarget.ObjectType != "TABLE" || synTarget.ObjectName != tbl || synTarget.Owner != ownerUpper {
		t.Fatalf("ResolveObject synonym unwrap failed: obj=%+v err=%v", synTarget, err)
	}

	// 5. ExecuteDDLStatements ALTER TABLE ADD + COMMENT ON COLUMN updates dictionary metadata
	alterStmts := []string{
		fmt.Sprintf(`ALTER TABLE %s.%s ADD (STATUS VARCHAR2(20) DEFAULT 'NEW' NOT NULL)`, ownerUpper, tbl),
		fmt.Sprintf(`COMMENT ON COLUMN %s.%s.STATUS IS 'Row status'`, ownerUpper, tbl),
	}
	execed, err := bs.ExecuteDDLStatements(ctx, "tab-g11", alterStmts)
	if err != nil || len(execed) != 2 {
		t.Fatalf("ExecuteDDLStatements alter failed: execed=%v err=%v", execed, err)
	}
	colsAfter, err := bs.ListTableColumns(ctx, "tab-g11", ownerUpper, tbl)
	if err != nil || len(colsAfter) != 4 {
		t.Fatalf("ListTableColumns after ALTER failed: err=%v cols=%+v", err, colsAfter)
	}
	if colsAfter[3].ColumnName != "STATUS" || colsAfter[3].Nullable || colsAfter[3].Comments != "Row status" {
		t.Fatalf("unexpected STATUS column after ALTER: %+v", colsAfter[3])
	}
}

