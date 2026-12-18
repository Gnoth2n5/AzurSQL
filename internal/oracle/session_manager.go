package oracle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"azursql/internal/applog"
)

type SessionMode string

const (
	ModeMulti  SessionMode = "multi"
	ModeDual   SessionMode = "dual"
	ModeSingle SessionMode = "single"
)

type SessionStatus string

const (
	StatusConnected    SessionStatus = "connected"
	StatusDisconnected SessionStatus = "disconnected"
	StatusReconnecting SessionStatus = "reconnecting"
)

type TabSessionInfo struct {
	TabID         string        `json:"tabId"`
	ProfileID     int64         `json:"profileId"`
	ProfileName   string        `json:"profileName"`
	EnvTag        string        `json:"envTag"`
	Username      string        `json:"username"`
	Database      string        `json:"database"`
	SID           string        `json:"sid"`
	ActualUser    string        `json:"actualUser,omitempty"`
	ActualDB      string        `json:"actualDb,omitempty"`
	ActualService string        `json:"actualService,omitempty"`
	Status        SessionStatus `json:"status"`
	DirtyTx       bool          `json:"dirtyTx"`
	LastError     string        `json:"lastError"`
	ConnectedAt   string        `json:"connectedAt"`
	SessionMode   SessionMode   `json:"sessionMode"`
}

type managedSession struct {
	key           string
	raw           RawSession
	sid           string
	actualUser    string
	actualDB      string
	actualService string
	refs          int
}

type tabBinding struct {
	info TabSessionInfo
	cfg  ConnConfig
	sess *managedSession
}

// SessionManager manages Oracle sessions per tab or shared across tabs (Single/Dual/Multi),
// tracks uncommitted transactions, runs idle keep-alive pings, and isolates disconnect errors
// so dropped connections never crash the application.
type SessionManager struct {
	mu      sync.RWMutex
	driver  Driver
	emitter EventEmitter
	mode    SessionMode

	keepAliveInterval time.Duration
	sessionInitSQL    string
	stopCh            chan struct{}
	wg                sync.WaitGroup
	running           bool

	tabs       map[string]*tabBinding
	sessions   map[string]*managedSession // keyed by sharing key
	connectSeq map[string]uint64          // per-tab monotonic seq for atomic switch / disconnect guards
}

func NewSessionManager(driver Driver, emitter EventEmitter) *SessionManager {
	if emitter == nil {
		emitter = NoopEmitter{}
	}
	return &SessionManager{
		driver:            driver,
		emitter:           emitter,
		mode:              ModeMulti,
		keepAliveInterval: 60 * time.Second,
		tabs:              make(map[string]*tabBinding),
		sessions:          make(map[string]*managedSession),
		connectSeq:        make(map[string]uint64),
	}
}

func (m *SessionManager) SetMode(mode SessionMode) {
	switch mode {
	case ModeMulti, ModeDual, ModeSingle:
	default:
		mode = ModeMulti
	}
	m.mu.Lock()
	m.mode = mode
	m.mu.Unlock()
}

func (m *SessionManager) Mode() SessionMode {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mode
}

func (m *SessionManager) SetKeepAlive(d time.Duration) {
	m.mu.Lock()
	m.keepAliveInterval = d
	m.mu.Unlock()
}

func (m *SessionManager) SetSessionInitSQL(sqlText string) {
	m.mu.Lock()
	m.sessionInitSQL = sqlText
	m.mu.Unlock()
}

func (m *SessionManager) runSessionInitSQL(raw RawSession, tabID string) {
	m.mu.RLock()
	initSQL := strings.TrimSpace(m.sessionInitSQL)
	m.mu.RUnlock()
	if initSQL == "" {
		return
	}
	for _, part := range strings.Split(initSQL, ";") {
		stmt := strings.TrimSpace(part)
		if stmt == "" || strings.HasPrefix(stmt, "--") {
			continue
		}
		execCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := raw.ExecContext(execCtx, stmt)
		cancel()
		if err != nil {
			m.emitter.Emit("session:init-warning", map[string]any{
				"tabId": tabID,
				"sql":   stmt,
				"error": err.Error(),
			})
		}
	}
}

// Start launches the background keep-alive worker. Calling Start multiple times is safe.
func (m *SessionManager) Start() {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	m.stopCh = make(chan struct{})
	m.running = true
	m.wg.Add(1)
	stopCh := m.stopCh
	m.mu.Unlock()

	go m.keepAliveLoop(stopCh)
}

// Stop stops the keep-alive worker and closes all open Oracle sessions cleanly within bounded time.
func (m *SessionManager) Stop() {
	m.mu.Lock()
	wasRunning := m.running
	if wasRunning {
		close(m.stopCh)
		m.running = false
	}
	m.mu.Unlock()

	if wasRunning {
		wgDone := make(chan struct{})
		go func() {
			m.wg.Wait()
			close(wgDone)
		}()
		select {
		case <-wgDone:
		case <-time.After(1500 * time.Millisecond):
		}
	}

	m.mu.Lock()
	raws := make([]RawSession, 0, len(m.sessions))
	for _, ms := range m.sessions {
		if ms.raw != nil {
			raws = append(raws, ms.raw)
		}
	}
	m.sessions = make(map[string]*managedSession)
	m.tabs = make(map[string]*tabBinding)
	m.connectSeq = make(map[string]uint64)
	m.mu.Unlock()

	if len(raws) == 0 {
		return
	}

	var closeWg sync.WaitGroup
	for _, r := range raws {
		closeWg.Add(1)
		go func(sess RawSession) {
			defer closeWg.Done()
			_ = sess.Close()
		}(r)
	}
	closeDone := make(chan struct{})
	go func() {
		closeWg.Wait()
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
	}
}

func (m *SessionManager) sharingKey(tabID string, profileID int64, cfg ConnConfig, seq uint64) string {
	targetTuple := fmt.Sprintf(
		"%d:%s:%s:%s:%s:%d:%s:%s",
		profileID,
		strings.ToUpper(strings.TrimSpace(cfg.Username)),
		strings.ToLower(strings.TrimSpace(cfg.ConnType)),
		strings.ToUpper(strings.TrimSpace(cfg.TNSAlias)),
		strings.TrimSpace(cfg.Host),
		cfg.Port,
		strings.TrimSpace(cfg.ServiceName),
		strings.TrimSpace(cfg.SID),
	)
	switch m.mode {
	case ModeSingle:
		return "single:" + targetTuple
	case ModeDual:
		// SQL/Test work shares one worker session per target while browser keeps its own.
		if tabID == "__browser__" {
			return "dual-browser:" + targetTuple
		}
		return "dual-work:" + targetTuple
	default:
		return fmt.Sprintf("multi:%s:%d", tabID, seq)
	}
}

func dbDisplayName(cfg ConnConfig) string {
	if cfg.ConnType == "tns" && cfg.TNSAlias != "" {
		return cfg.TNSAlias
	}
	if cfg.ServiceName != "" {
		return fmt.Sprintf("%s:%d/%s", cfg.Host, cfg.Port, cfg.ServiceName)
	}
	if cfg.SID != "" {
		return fmt.Sprintf("%s:%d:%s", cfg.Host, cfg.Port, cfg.SID)
	}
	return cfg.Host
}

func queryActualSessionMeta(ctx context.Context, raw RawSession) (user, dbName, service string) {
	rows, err := raw.QueryContext(ctx, `SELECT USER, SYS_CONTEXT('USERENV', 'DB_NAME'), SYS_CONTEXT('USERENV', 'SERVICE_NAME') FROM DUAL`)
	if err != nil || rows == nil {
		return "", "", ""
	}
	defer rows.Close()
	if rows.Next() {
		var u, d, s sql.NullString
		if rows.Scan(&u, &d, &s) == nil {
			return strings.TrimSpace(u.String), strings.TrimSpace(d.String), strings.TrimSpace(s.String)
		}
	}
	return "", "", ""
}

func (m *SessionManager) buildTabSessionInfo(tabID string, profileID int64, profileName, envTag string, cfg ConnConfig, ms *managedSession) TabSessionInfo {
	return TabSessionInfo{
		TabID:         tabID,
		ProfileID:     profileID,
		ProfileName:   profileName,
		EnvTag:        envTag,
		Username:      cfg.Username,
		Database:      dbDisplayName(cfg),
		SID:           ms.sid,
		ActualUser:    ms.actualUser,
		ActualDB:      ms.actualDB,
		ActualService: ms.actualService,
		Status:        StatusConnected,
		DirtyTx:       ms.raw != nil && ms.raw.InTx(),
		ConnectedAt:   time.Now().UTC().Format(time.RFC3339),
		SessionMode:   m.mode,
	}
}

// detachTabLocked removes any current binding for tabID except keepSess and returns an orphaned RawSession to close outside lock.
func (m *SessionManager) detachTabLocked(tabID string, keepSess *managedSession) RawSession {
	prev, ok := m.tabs[tabID]
	if !ok {
		return nil
	}
	delete(m.tabs, tabID)
	if prev.sess == nil {
		return nil
	}
	prev.sess.refs--
	if prev.sess.refs <= 0 && prev.sess != keepSess {
		delete(m.sessions, prev.sess.key)
		raw := prev.sess.raw
		prev.sess.raw = nil
		return raw
	}
	return nil
}

// ConnectTab opens or attaches an Oracle session for tabID atomically according to the active SessionMode.
func (m *SessionManager) ConnectTab(ctx context.Context, tabID string, profileID int64, profileName, envTag string, cfg ConnConfig) (TabSessionInfo, error) {
	if tabID == "" {
		return TabSessionInfo{}, errors.New("tabId is required")
	}

	m.mu.Lock()
	m.connectSeq[tabID]++
	mySeq := m.connectSeq[tabID]
	key := m.sharingKey(tabID, profileID, cfg, mySeq)
	if existing, reuse := m.sessions[key]; reuse && existing.raw != nil {
		oldToClose := m.detachTabLocked(tabID, existing)
		existing.refs++
		info := m.buildTabSessionInfo(tabID, profileID, profileName, envTag, cfg, existing)
		m.tabs[tabID] = &tabBinding{info: info, cfg: cfg, sess: existing}
		m.mu.Unlock()
		if oldToClose != nil {
			_ = oldToClose.Close()
		}
		m.emitter.Emit("session:state", info)
		return info, nil
	}
	m.mu.Unlock()

	raw, err := m.driver.Open(ctx, cfg)
	if err != nil {
		return TabSessionInfo{}, err
	}
	sid, _ := raw.SessionID(ctx)
	actUser, actDB, actSvc := queryActualSessionMeta(ctx, raw)
	m.runSessionInitSQL(raw, tabID)

	m.mu.Lock()
	if m.connectSeq[tabID] != mySeq {
		m.mu.Unlock()
		_ = raw.Close()
		return TabSessionInfo{}, errors.New("connection switch superseded by a newer request")
	}
	var ms *managedSession
	var dupToClose RawSession
	if existing, ok := m.sessions[key]; ok && existing.raw != nil {
		dupToClose = raw
		ms = existing
		ms.refs++
	} else {
		ms = &managedSession{
			key:           key,
			raw:           raw,
			sid:           sid,
			actualUser:    actUser,
			actualDB:      actDB,
			actualService: actSvc,
			refs:          1,
		}
		m.sessions[key] = ms
	}
	oldToClose := m.detachTabLocked(tabID, ms)
	info := m.buildTabSessionInfo(tabID, profileID, profileName, envTag, cfg, ms)
	m.tabs[tabID] = &tabBinding{info: info, cfg: cfg, sess: ms}
	m.mu.Unlock()

	if dupToClose != nil {
		_ = dupToClose.Close()
	}
	if oldToClose != nil {
		_ = oldToClose.Close()
	}
	m.emitter.Emit("session:state", info)
	return info, nil
}

// SwitchTabConnection pins/switches an existing tab to another connection profile.
func (m *SessionManager) SwitchTabConnection(ctx context.Context, tabID string, profileID int64, profileName, envTag string, cfg ConnConfig) (TabSessionInfo, error) {
	return m.ConnectTab(ctx, tabID, profileID, profileName, envTag, cfg)
}

func (m *SessionManager) DisconnectTab(tabID string) error {
	m.mu.Lock()
	m.connectSeq[tabID]++
	toClose := m.detachTabLocked(tabID, nil)
	m.mu.Unlock()

	if toClose != nil {
		return toClose.Close()
	}
	return nil
}

// ReconnectTab cleanly replaces a dropped physical session for tabID and notifies the UI.
func (m *SessionManager) ReconnectTab(ctx context.Context, tabID string) (TabSessionInfo, error) {
	m.mu.Lock()
	b, ok := m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		return TabSessionInfo{}, fmt.Errorf("tab %q has no active binding", tabID)
	}
	cfg := b.cfg
	b.info.Status = StatusReconnecting
	b.info.LastError = ""
	stateSnapshot := b.info
	oldSess := b.sess
	m.mu.Unlock()

	m.emitter.Emit("session:state", stateSnapshot)

	raw, err := m.driver.Open(ctx, cfg)
	if err != nil {
		m.mu.Lock()
		if cur, exists := m.tabs[tabID]; exists {
			cur.info.Status = StatusDisconnected
			cur.info.LastError = err.Error()
			stateSnapshot = cur.info
		}
		m.mu.Unlock()
		m.emitter.Emit("session:state", stateSnapshot)
		return TabSessionInfo{}, err
	}
	sid, _ := raw.SessionID(ctx)
	actUser, actDB, actSvc := queryActualSessionMeta(ctx, raw)
	m.runSessionInitSQL(raw, tabID)

	m.mu.Lock()
	b, ok = m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		_ = raw.Close()
		return TabSessionInfo{}, fmt.Errorf("tab %q closed during reconnect", tabID)
	}
	if oldSess != nil && oldSess.raw != nil {
		_ = oldSess.raw.Close()
	}
	key := m.sharingKey(tabID, b.info.ProfileID, cfg, m.connectSeq[tabID])
	ms := &managedSession{
		key:           key,
		raw:           raw,
		sid:           sid,
		actualUser:    actUser,
		actualDB:      actDB,
		actualService: actSvc,
		refs:          1,
	}
	// If multiple tabs pointed to oldSess, point all of them to the recovered physical session cleanly.
	count := 0
	for _, tb := range m.tabs {
		if tb.sess == oldSess {
			tb.sess = ms
			tb.info.Status = StatusConnected
			tb.info.SID = sid
			tb.info.ActualUser = actUser
			tb.info.ActualDB = actDB
			tb.info.ActualService = actSvc
			tb.info.DirtyTx = false
			tb.info.LastError = ""
			tb.info.ConnectedAt = time.Now().UTC().Format(time.RFC3339)
			count++
		}
	}
	if count > 0 {
		ms.refs = count
	}
	m.sessions[key] = ms
	out := b.info
	m.mu.Unlock()

	m.emitter.Emit("session:reconnected", out)
	m.emitter.Emit("session:state", out)
	return out, nil
}

func (m *SessionManager) GetSession(tabID string) (RawSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.tabs[tabID]
	if !ok || b.sess == nil || b.sess.raw == nil {
		return nil, fmt.Errorf("no connected session for tab %q", tabID)
	}
	if b.info.Status == StatusDisconnected {
		return nil, fmt.Errorf("session for tab %q is disconnected", tabID)
	}
	return b.sess.raw, nil
}

func (m *SessionManager) MarkDirty(ctx context.Context, tabID string) error {
	m.mu.Lock()
	b, ok := m.tabs[tabID]
	if !ok || b.sess == nil || b.sess.raw == nil {
		m.mu.Unlock()
		return fmt.Errorf("tab %q not connected", tabID)
	}
	raw := b.sess.raw
	m.mu.Unlock()

	if err := raw.BeginTx(ctx); err != nil {
		m.HandleError(tabID, err)
		return err
	}

	m.mu.Lock()
	if cur, exists := m.tabs[tabID]; exists {
		cur.info.DirtyTx = true
		info := cur.info
		m.mu.Unlock()
		m.emitter.Emit("session:state", info)
		return nil
	}
	m.mu.Unlock()
	return nil
}

func (m *SessionManager) CommitTab(tabID string) (TabSessionInfo, error) {
	m.mu.RLock()
	b, ok := m.tabs[tabID]
	if !ok || b.sess == nil || b.sess.raw == nil {
		m.mu.RUnlock()
		return TabSessionInfo{}, fmt.Errorf("tab %q not connected", tabID)
	}
	raw := b.sess.raw
	m.mu.RUnlock()

	if err := raw.Commit(); err != nil {
		m.HandleError(tabID, err)
		return TabSessionInfo{}, err
	}
	return m.setTxState(tabID, false), nil
}

func (m *SessionManager) RollbackTab(tabID string) (TabSessionInfo, error) {
	m.mu.RLock()
	b, ok := m.tabs[tabID]
	if !ok || b.sess == nil || b.sess.raw == nil {
		m.mu.RUnlock()
		return TabSessionInfo{}, fmt.Errorf("tab %q not connected", tabID)
	}
	raw := b.sess.raw
	m.mu.RUnlock()

	if err := raw.Rollback(); err != nil {
		m.HandleError(tabID, err)
		return TabSessionInfo{}, err
	}
	return m.setTxState(tabID, false), nil
}

func (m *SessionManager) setTxState(tabID string, dirty bool) TabSessionInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.tabs[tabID]
	if !ok {
		return TabSessionInfo{}
	}
	sess := b.sess
	var primary TabSessionInfo
	for _, tb := range m.tabs {
		if tb.sess == sess {
			tb.info.DirtyTx = dirty
			if tb.info.TabID == tabID {
				primary = tb.info
			}
			m.emitter.Emit("session:state", tb.info)
		}
	}
	return primary
}

// HandleError inspects an execution error and transitions affected tabs to StatusDisconnected
// if the error indicates a network/session drop, returning true when disconnect was handled.
func (m *SessionManager) HandleError(tabID string, err error) bool {
	if !IsDisconnectError(err) {
		return false
	}

	m.mu.Lock()
	b, ok := m.tabs[tabID]
	if !ok {
		m.mu.Unlock()
		return false
	}
	sess := b.sess
	affected := make([]TabSessionInfo, 0, 1)
	for _, tb := range m.tabs {
		if tb.sess == sess {
			tb.info.Status = StatusDisconnected
			tb.info.LastError = err.Error()
			affected = append(affected, tb.info)
		}
	}
	m.mu.Unlock()

	if len(affected) > 0 {
		applog.Warn("DB", "Session connection drop detected tab=%s affected=%d err=%v", tabID, len(affected), err)
	}

	for _, info := range affected {
		m.emitter.Emit("session:disconnected", map[string]any{
			"tabId":  info.TabID,
			"reason": err.Error(),
		})
		m.emitter.Emit("session:state", info)
	}
	return true
}

func (m *SessionManager) ListTabSessions() []TabSessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TabSessionInfo, 0, len(m.tabs))
	for _, b := range m.tabs {
		out = append(out, b.info)
	}
	return out
}

// GetTabConnConfig returns the active ConnConfig and TabSessionInfo for a connected tab.
func (m *SessionManager) GetTabConnConfig(tabID string) (ConnConfig, TabSessionInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.tabs[tabID]
	if !ok || b.sess == nil || b.sess.raw == nil {
		return ConnConfig{}, TabSessionInfo{}, fmt.Errorf("no connected session for tab %q", tabID)
	}
	if b.info.Status == StatusDisconnected {
		return ConnConfig{}, TabSessionInfo{}, fmt.Errorf("session for tab %q is disconnected", tabID)
	}
	return b.cfg, b.info, nil
}

// HasDirtyTransactions reports whether any open tab currently holds uncommitted DML/PLSQL changes.
func (m *SessionManager) HasDirtyTransactions() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, b := range m.tabs {
		if b.info.DirtyTx || (b.sess != nil && b.sess.raw != nil && b.sess.raw.InTx()) {
			return true
		}
	}
	return false
}

func (m *SessionManager) keepAliveLoop(stopCh <-chan struct{}) {
	defer m.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	lastPing := time.Now()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			m.mu.RLock()
			interval := m.keepAliveInterval
			m.mu.RUnlock()
			if interval <= 0 || time.Since(lastPing) < interval {
				continue
			}
			lastPing = time.Now()
			m.pingIdleSessions()
		}
	}
}

func (m *SessionManager) pingIdleSessions() {
	type target struct {
		tabID string
		raw   RawSession
	}
	m.mu.RLock()
	seen := make(map[*managedSession]bool)
	targets := make([]target, 0, len(m.tabs))
	for _, b := range m.tabs {
		if b.sess == nil || b.sess.raw == nil || seen[b.sess] {
			continue
		}
		seen[b.sess] = true
		if b.info.Status != StatusConnected || b.info.DirtyTx || b.sess.raw.InTx() {
			continue
		}
		targets = append(targets, target{tabID: b.info.TabID, raw: b.sess.raw})
	}
	m.mu.RUnlock()

	for _, t := range targets {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := t.raw.Ping(ctx)
		cancel()
		if err != nil {
			applog.Warn("DB", "Keepalive ping failed tab=%s err=%v", t.tabID, err)
			m.HandleError(t.tabID, err)
		}
	}
}
