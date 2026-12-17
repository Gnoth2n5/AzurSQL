package oracle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRawSession struct {
	mu      sync.Mutex
	sid     string
	inTx    bool
	pingErr error
	closed  bool
	commits int
	rollbks int
	blockCh <-chan struct{}
}

func (f *fakeRawSession) Ping(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return errors.New("ORA-03114: not connected to ORACLE")
	}
	return f.pingErr
}

func (f *fakeRawSession) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, nil
}
func (f *fakeRawSession) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, nil
}
func (f *fakeRawSession) BeginTx(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inTx = true
	return nil
}
func (f *fakeRawSession) Commit() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inTx = false
	f.commits++
	return nil
}
func (f *fakeRawSession) Rollback() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inTx = false
	f.rollbks++
	return nil
}
func (f *fakeRawSession) InTx() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inTx
}
func (f *fakeRawSession) SessionID(context.Context) (string, error) {
	return f.sid, nil
}
func (f *fakeRawSession) Close() error {
	if f.blockCh != nil {
		<-f.blockCh
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

type fakeDriver struct {
	nextSID atomic.Int64
	mu      sync.Mutex
	created []*fakeRawSession
}

func (d *fakeDriver) Open(_ context.Context, _ ConnConfig) (RawSession, error) {
	id := d.nextSID.Add(1)
	s := &fakeRawSession{sid: fmt.Sprintf("SID-%d", id)}
	d.mu.Lock()
	d.created = append(d.created, s)
	d.mu.Unlock()
	return s, nil
}

type recordingEmitter struct {
	mu     sync.Mutex
	events []string
}

func (e *recordingEmitter) Emit(name string, _ ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, name)
}

func (e *recordingEmitter) count(name string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := 0
	for _, ev := range e.events {
		if ev == name {
			c++
		}
	}
	return c
}

func TestSessionModesAndIsolation(t *testing.T) {
	drv := &fakeDriver{}
	em := &recordingEmitter{}
	mgr := NewSessionManager(drv, em)
	ctx := context.Background()
	cfg := ConnConfig{ConnType: "tns", TNSAlias: "WVN_QAS", Username: "LMS"}

	// Multi mode opens separate physical sessions per tab.
	mgr.SetMode(ModeMulti)
	i1, err := mgr.ConnectTab(ctx, "tab-1", 1, "QAS", "QAS", cfg)
	if err != nil {
		t.Fatal(err)
	}
	i2, err := mgr.ConnectTab(ctx, "tab-2", 1, "QAS", "QAS", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if i1.SID == i2.SID {
		t.Fatalf("multi mode must assign distinct SIDs, got %s and %s", i1.SID, i2.SID)
	}

	// Dual mode shares SQL/Test tabs while keeping __browser__ isolated.
	mgr.SetMode(ModeDual)
	b1, _ := mgr.ConnectTab(ctx, "__browser__", 1, "QAS", "QAS", cfg)
	w1, _ := mgr.ConnectTab(ctx, "sql-1", 1, "QAS", "QAS", cfg)
	w2, _ := mgr.ConnectTab(ctx, "sql-2", 1, "QAS", "QAS", cfg)
	if w1.SID != w2.SID || b1.SID == w1.SID {
		t.Fatalf("dual mode sharing mismatch: browser=%s w1=%s w2=%s", b1.SID, w1.SID, w2.SID)
	}
	mgr.Stop()
}

func TestTransactionTrackingAndDisconnectRecovery(t *testing.T) {
	drv := &fakeDriver{}
	em := &recordingEmitter{}
	mgr := NewSessionManager(drv, em)
	ctx := context.Background()
	cfg := ConnConfig{ConnType: "tns", TNSAlias: "WVN_QAS", Username: "LMS"}

	info, err := mgr.ConnectTab(ctx, "tab-1", 1, "QAS", "QAS", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if info.DirtyTx {
		t.Fatalf("new session must start clean")
	}

	if err := mgr.MarkDirty(ctx, "tab-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CommitTab("tab-1"); err != nil {
		t.Fatal(err)
	}
	if err := mgr.MarkDirty(ctx, "tab-1"); err != nil {
		t.Fatal(err)
	}
	rbInfo, err := mgr.RollbackTab("tab-1")
	if err != nil || rbInfo.DirtyTx {
		t.Fatalf("rollback failed: info=%+v err=%v", rbInfo, err)
	}

	// Simulate ORA-03114 network drop.
	raw, _ := mgr.GetSession("tab-1")
	raw.(*fakeRawSession).pingErr = errors.New("ORA-03114: not connected to ORACLE")
	mgr.pingIdleSessions()

	if em.count("session:disconnected") != 1 {
		t.Fatalf("expected session:disconnected event, got %d", em.count("session:disconnected"))
	}
	if _, err := mgr.GetSession("tab-1"); err == nil {
		t.Fatalf("GetSession must return error while disconnected")
	}

	// Recover via ReconnectTab.
	reconn, err := mgr.ReconnectTab(ctx, "tab-1")
	if err != nil {
		t.Fatalf("ReconnectTab failed: %v", err)
	}
	if reconn.Status != StatusConnected || reconn.SID == info.SID {
		t.Fatalf("expected new connected SID after reconnect, got %+v", reconn)
	}
	if em.count("session:reconnected") != 1 {
		t.Fatalf("expected session:reconnected event")
	}

	// Concurrent keep-alive start/stop race safety.
	mgr.SetKeepAlive(10 * time.Millisecond)
	mgr.Start()
	time.Sleep(25 * time.Millisecond)
	mgr.Stop()
}

func TestStopReturnsPromptlyWhenCloseBlocks(t *testing.T) {
	unblock := make(chan struct{})
	defer close(unblock)

	drv := &fakeDriver{}
	mgr := NewSessionManager(drv, nil)
	cfg := ConnConfig{ConnType: "tns", TNSAlias: "WVN_QAS", Username: "LMS"}
	if _, err := mgr.ConnectTab(context.Background(), "tab-hang", 1, "QAS", "QAS", cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := mgr.GetSession("tab-hang")
	if err != nil {
		t.Fatal(err)
	}
	raw.(*fakeRawSession).blockCh = unblock

	start := time.Now()
	mgr.Stop()
	elapsed := time.Since(start)
	if elapsed < 1800*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("expected bounded shutdown near 2s when Close blocks, took %v", elapsed)
	}
	if len(mgr.ListTabSessions()) != 0 {
		t.Fatalf("expected all tab bindings cleared after Stop()")
	}
}
