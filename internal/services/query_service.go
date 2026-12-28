package services

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"azursql/internal/oracle"
	"azursql/internal/sqlparse"

	go_ora "github.com/sijms/go-ora/v2"
)

const (
	DefaultPageSize   = 100
	DefaultMaxFetch   = 100000
	DefaultMaxCellLen = 32768

	ForUpdateModeOptimistic = "optimistic"
	ForUpdateModeEager      = "eager"
)

type ColumnMeta struct {
	Name         string `json:"name"`
	DatabaseType string `json:"databaseType"`
	Nullable     bool   `json:"nullable"`
	IsLOB        bool   `json:"isLob"`
	IsBinary     bool   `json:"isBinary"`
	IsRowID      bool   `json:"isRowId"`
	Hidden       bool   `json:"hidden,omitempty"`
}

type CellValue struct {
	Text      string `json:"text"`
	IsNull    bool   `json:"isNull"`
	IsLOB     bool   `json:"isLob"`
	IsBinary  bool   `json:"isBinary"`
	ByteLen   int    `json:"byteLen,omitempty"`
	RawBase64 string `json:"rawBase64,omitempty"`
}

type ExecuteRequest struct {
	TabID            string `json:"tabId"`
	SQL              string `json:"sql"`
	SelectedText     string `json:"selectedText"`
	CursorLine       int    `json:"cursorLine"`
	CursorCol        int    `json:"cursorCol"`
	AutoSelect       bool   `json:"autoSelect"`
	PageSize         int    `json:"pageSize"`
	EnableDBMSOutput bool   `json:"enableDbmsOutput"`
}

type QueryResultSet struct {
	ResultID      string                   `json:"resultId"`
	Statement     string                   `json:"statement"`
	Kind          sqlparse.StatementKind   `json:"kind"`
	Columns       []ColumnMeta             `json:"columns"`
	Rows          [][]CellValue            `json:"rows"`
	HasMore       bool                     `json:"hasMore"`
	TotalFetched  int                      `json:"totalFetched"`
	RowsAffected  int64                    `json:"rowsAffected"`
	ElapsedMs     int64                    `json:"elapsedMs"`
	Message       string                   `json:"message"`
	Error         string                   `json:"error"`
	Cancelled     bool                     `json:"cancelled,omitempty"`
	Editable      *sqlparse.EditableTarget `json:"editable,omitempty"`
	RowIDColIndex int                      `json:"rowIdColIndex"` // -1 if none
	SourceOwner   string                   `json:"sourceOwner,omitempty"`
	SourceTable   string                   `json:"sourceTable,omitempty"`
}

type ExecuteBatchResponse struct {
	Results        []QueryResultSet `json:"results"`
	DBMSOutput     []string         `json:"dbmsOutput,omitempty"`
	TotalElapsedMs int64            `json:"totalElapsedMs"`
	DirtyTx        bool             `json:"dirtyTx"`
}

type FetchPageResponse struct {
	ResultID     string        `json:"resultId"`
	Rows         [][]CellValue `json:"rows"`
	HasMore      bool          `json:"hasMore"`
	TotalFetched int           `json:"totalFetched"`
	ElapsedMs    int64         `json:"elapsedMs"`
}

type RowUpdate struct {
	RowID  string            `json:"rowId"`
	Values map[string]string `json:"values"` // colName -> new text
	Nulls  map[string]bool   `json:"nulls"`  // colName -> true sets NULL
}

type RowInsert struct {
	Values map[string]string `json:"values"`
	Nulls  map[string]bool   `json:"nulls"`
}

type InlineEditRequest struct {
	Owner       string            `json:"owner"`
	TableName   string            `json:"tableName"`
	ColumnTypes map[string]string `json:"columnTypes,omitempty"`
	Updates     []RowUpdate       `json:"updates"`
	Inserts     []RowInsert       `json:"inserts"`
	Deletes     []string          `json:"deletes"` // ROWIDs
}

type InlineEditResult struct {
	Updated        int64    `json:"updated"`
	Inserted       int64    `json:"inserted"`
	Deleted        int64    `json:"deleted"`
	InsertedRowIDs []string `json:"insertedRowIds,omitempty"`
	UpdatedRowIDs  []string `json:"updatedRowIds,omitempty"`
	DirtyTx        bool     `json:"dirtyTx"`
	Message        string   `json:"message"`
}

type activeCursor struct {
	mu           sync.Mutex
	resultID     string
	tabID        string
	rows         *sql.Rows
	columns      []ColumnMeta
	cancel       context.CancelFunc
	totalFetched int
	closed       bool
}

func (ac *activeCursor) close() {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	if ac.closed {
		return
	}
	ac.closed = true
	if ac.rows != nil {
		_ = ac.rows.Close()
		ac.rows = nil
	}
	if ac.cancel != nil {
		ac.cancel()
		ac.cancel = nil
	}
}

type HistoryRecorder func(profileID int64, profileName, username, dbName, sqlText string, elapsedMs int64, status, errMsg, rowsInfo string)

// QueryService executes SQL/PLSQL batches, holds lazy streaming cursors per tab,
// supports cooperative cancellation, inline ROWID DML, and export streaming.
type QueryService struct {
	sessions        *oracle.SessionManager
	emitter         oracle.EventEmitter
	historyRecorder HistoryRecorder

	nextID atomic.Int64

	mu             sync.Mutex
	eagerForUpdate atomic.Bool
	queryTimeout   atomic.Int64 // seconds; 0 = unlimited
	dbmsBufSize    atomic.Int64 // bytes; 0 = unlimited
	cursors        map[string]*activeCursor      // resultID -> cursor
	tabCur         map[string][]string           // tabID -> []resultID
	cancels        map[string]context.CancelFunc // tabID -> active cancel func
}

func NewQueryService(sessions *oracle.SessionManager, emitter oracle.EventEmitter) *QueryService {
	if emitter == nil {
		emitter = oracle.NoopEmitter{}
	}
	return &QueryService{
		sessions: sessions,
		emitter:  emitter,
		cursors:  make(map[string]*activeCursor),
		tabCur:   make(map[string][]string),
		cancels:  make(map[string]context.CancelFunc),
	}
}

func (q *QueryService) SetForUpdateLockMode(mode string) {
	q.eagerForUpdate.Store(mode == ForUpdateModeEager)
}

func (q *QueryService) SetQueryTimeoutSeconds(sec int) {
	if sec < 0 {
		sec = 0
	}
	q.queryTimeout.Store(int64(sec))
}

func (q *QueryService) SetDBMSOutputBufferSize(bytes int) {
	if bytes < 0 {
		bytes = 0
	}
	q.dbmsBufSize.Store(int64(bytes))
}

func (q *QueryService) SetHistoryRecorder(fn HistoryRecorder) {
	q.mu.Lock()
	q.historyRecorder = fn
	q.mu.Unlock()
}

func (q *QueryService) setTabCancel(tabID string, cancel context.CancelFunc) {
	q.mu.Lock()
	if prev, ok := q.cancels[tabID]; ok && prev != nil {
		prev()
	}
	q.cancels[tabID] = cancel
	q.mu.Unlock()
}

func (q *QueryService) clearTabCancel(tabID string) {
	q.mu.Lock()
	delete(q.cancels, tabID)
	q.mu.Unlock()
}

// CancelTab cancels any active query or streaming fetch on tabID without blocking on cursor close.
func (q *QueryService) CancelTab(tabID string) {
	q.mu.Lock()
	cancel := q.cancels[tabID]
	ids := q.tabCur[tabID]
	delete(q.tabCur, tabID)
	toClose := make([]*activeCursor, 0, len(ids))
	for _, id := range ids {
		if ac, ok := q.cursors[id]; ok {
			delete(q.cursors, id)
			toClose = append(toClose, ac)
		}
	}
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if len(toClose) > 0 {
		go func() {
			for _, ac := range toClose {
				ac.close()
			}
		}()
	}
}

// CloseTabCursors closes all open streaming cursors associated with tabID.
func (q *QueryService) CloseTabCursors(tabID string) {
	q.mu.Lock()
	ids := q.tabCur[tabID]
	delete(q.tabCur, tabID)
	toClose := make([]*activeCursor, 0, len(ids))
	for _, id := range ids {
		if ac, ok := q.cursors[id]; ok {
			delete(q.cursors, id)
			toClose = append(toClose, ac)
		}
	}
	q.mu.Unlock()

	for _, ac := range toClose {
		ac.close()
	}
}

// CloseAll cancels all active queries and closes every open streaming cursor.
// Must be called on shutdown before SessionManager.Stop() so sql.DB.Close() never blocks.
func (q *QueryService) CloseAll() {
	q.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(q.cancels))
	for id, cancel := range q.cancels {
		if cancel != nil {
			cancels = append(cancels, cancel)
		}
		delete(q.cancels, id)
	}
	toClose := make([]*activeCursor, 0, len(q.cursors))
	for id, ac := range q.cursors {
		toClose = append(toClose, ac)
		delete(q.cursors, id)
	}
	q.tabCur = make(map[string][]string)
	q.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	for _, ac := range toClose {
		ac.close()
	}
}

func (q *QueryService) registerCursor(tabID string, ac *activeCursor) {
	q.mu.Lock()
	q.cursors[ac.resultID] = ac
	q.tabCur[tabID] = append(q.tabCur[tabID], ac.resultID)
	q.mu.Unlock()
}

func (q *QueryService) getCursor(resultID string) (*activeCursor, error) {
	q.mu.Lock()
	ac, ok := q.cursors[resultID]
	q.mu.Unlock()
	if !ok || ac == nil {
		return nil, fmt.Errorf("cursor %q is closed or expired", resultID)
	}
	return ac, nil
}

func (q *QueryService) removeCursor(resultID string) {
	q.mu.Lock()
	ac, ok := q.cursors[resultID]
	if ok {
		delete(q.cursors, resultID)
	}
	q.mu.Unlock()
	if ac != nil {
		ac.close()
	}
}

// ActiveCursorCount returns the number of currently open streaming cursors across all tabs.
func (q *QueryService) ActiveCursorCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.cursors)
}

func (q *QueryService) Execute(ctx context.Context, req ExecuteRequest) (ExecuteBatchResponse, error) {
	if req.TabID == "" {
		return ExecuteBatchResponse{}, errors.New("tabId is required")
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}

	sess, err := q.sessions.GetSession(req.TabID)
	if err != nil {
		return ExecuteBatchResponse{}, err
	}

	q.CloseTabCursors(req.TabID)

	var stmts []sqlparse.Statement
	if strings.TrimSpace(req.SelectedText) != "" {
		stmts = sqlparse.Split(req.SelectedText)
	} else if req.AutoSelect {
		if st, ok := sqlparse.StatementAtCursor(req.SQL, req.CursorLine, req.CursorCol); ok {
			stmts = []sqlparse.Statement{st}
		}
	} else {
		stmts = sqlparse.Split(req.SQL)
	}

	if len(stmts) == 0 {
		return ExecuteBatchResponse{}, errors.New("no SQL statement found to execute")
	}

	runCtx, cancel := context.WithCancel(ctx)
	q.setTabCancel(req.TabID, cancel)
	var timedOut atomic.Bool
	tSec := q.queryTimeout.Load()
	var timeoutTimer *time.Timer
	if tSec > 0 {
		timeoutTimer = time.AfterFunc(time.Duration(tSec)*time.Second, func() {
			timedOut.Store(true)
			cancel()
		})
	}
	defer func() {
		if timeoutTimer != nil {
			timeoutTimer.Stop()
		}
		q.clearTabCancel(req.TabID)
		// Only cancel runCtx now if no lazy streaming cursors remain open on this tab;
		// otherwise activeCursor.close() owns canceling when paging completes or tab closes.
		q.mu.Lock()
		hasOpen := len(q.tabCur[req.TabID]) > 0
		q.mu.Unlock()
		if !hasOpen {
			cancel()
		}
	}()

	batchStart := time.Now()
	if req.EnableDBMSOutput {
		_ = EnableDBMSOutputWithSize(runCtx, sess, int(q.dbmsBufSize.Load()))
	}
	results := make([]QueryResultSet, 0, len(stmts))

	for _, st := range stmts {
		if runCtx.Err() != nil {
			break
		}
		resID := fmt.Sprintf("res-%d", q.nextID.Add(1))
		rs := q.execSingle(runCtx, cancel, &timedOut, tSec, req.TabID, sess, resID, st, pageSize)
		results = append(results, rs)
		if rs.Error != "" && oracle.IsDisconnectError(errors.New(rs.Error)) {
			break
		}
	}

	var dbmsOut []string
	if req.EnableDBMSOutput && runCtx.Err() == nil {
		if lines, dErr := DrainDBMSOutput(runCtx, sess, 50000); dErr == nil && len(lines) > 0 {
			dbmsOut = lines
		}
	}

	dirty := sess.InTx()
	q.recordExecutionHistory(req.TabID, results)
	return ExecuteBatchResponse{
		Results:        results,
		DBMSOutput:     dbmsOut,
		TotalElapsedMs: time.Since(batchStart).Milliseconds(),
		DirtyTx:        dirty,
	}, nil
}

func (q *QueryService) recordExecutionHistory(tabID string, results []QueryResultSet) {
	q.mu.Lock()
	rec := q.historyRecorder
	q.mu.Unlock()
	if rec == nil || len(results) == 0 {
		return
	}
	_, info, err := q.sessions.GetTabConnConfig(tabID)
	var profID int64
	var profName, user, dbName string
	if err == nil {
		profID = info.ProfileID
		profName = info.ProfileName
		user = info.Username
		dbName = info.Database
	}
	for _, r := range results {
		if strings.TrimSpace(r.Statement) == "" {
			continue
		}
		status := "OK"
		if r.Cancelled {
			status = "CANCELLED"
		} else if r.Error != "" {
			status = "ERROR"
		}
		rowsInfo := r.Message
		if rowsInfo == "" && len(r.Rows) > 0 {
			rowsInfo = fmt.Sprintf("%d rows", len(r.Rows))
		}
		rec(profID, profName, user, dbName, r.Statement, r.ElapsedMs, status, r.Error, rowsInfo)
	}
}

func isQueryCancelErr(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "ORA-01013") || strings.Contains(strings.ToLower(msg), "context canceled")
}

func applyExecError(ctx context.Context, timedOut *atomic.Bool, timeoutSec int64, rs *QueryResultSet, err error) {
	if err == nil {
		return
	}
	if isQueryCancelErr(ctx, err) {
		if timedOut != nil && timedOut.Load() {
			rs.Error = fmt.Sprintf("Query timed out after %ds (ORA-01013)", timeoutSec)
			return
		}
		rs.Cancelled = true
		rs.Error = "ORA-01013: query cancelled by user"
		return
	}
	rs.Error = err.Error()
}

func (q *QueryService) execSingle(
	ctx context.Context,
	cursorCancel context.CancelFunc,
	timedOut *atomic.Bool,
	timeoutSec int64,
	tabID string,
	sess oracle.RawSession,
	resID string,
	st sqlparse.Statement,
	pageSize int,
) QueryResultSet {
	t0 := time.Now()
	rs := QueryResultSet{
		ResultID:      resID,
		Statement:     st.Trimmed,
		Kind:          st.Kind,
		RowIDColIndex: -1,
		Editable:      st.EditableTarget,
	}

	switch st.Kind {
	case sqlparse.KindQuery:
		execSQL := st.Trimmed
		injectedRowID := false
		isForUpdateStmt := (st.EditableTarget != nil && st.EditableTarget.IsForUpdate) || sqlparse.HasForUpdateClause(st.Trimmed)
		eagerLock := isForUpdateStmt && q.eagerForUpdate.Load()
		wasInTx := sess.InTx()
		rollbackIfFreshTx := func() {
			if eagerLock && !wasInTx && sess.InTx() {
				_, _ = q.sessions.RollbackTab(tabID)
			}
		}

		if eagerLock {
			// Begin an explicit non-autocommit transaction before FOR UPDATE so row locks
			// survive statement execution and Commit/Rollback stays active like PL/SQL Developer.
			if err := q.sessions.MarkDirty(context.Background(), tabID); err != nil {
				rs.Error = err.Error()
				rs.ElapsedMs = time.Since(t0).Milliseconds()
				return rs
			}
		}
		if st.EditableTarget != nil && st.EditableTarget.IsForUpdate {
			execSQL, injectedRowID = sqlparse.RewriteForUpdate(st.Trimmed, st.EditableTarget, eagerLock)
		}

		rows, err := sess.QueryContext(ctx, execSQL)
		if err != nil && injectedRowID && isRowIDRewriteFallbackErr(err) {
			rows, err = sess.QueryContext(ctx, st.Trimmed)
			rs.Editable = nil
			injectedRowID = false
		}
		if err != nil {
			q.sessions.HandleError(tabID, err)
			rollbackIfFreshTx()
			applyExecError(ctx, timedOut, timeoutSec, &rs, err)
			rs.ElapsedMs = time.Since(t0).Milliseconds()
			return rs
		}

		cols, rowIDIdx, err := inspectColumns(rows)
		if err != nil {
			_ = rows.Close()
			rollbackIfFreshTx()
			rs.Error = err.Error()
			rs.ElapsedMs = time.Since(t0).Milliseconds()
			return rs
		}
		rs.Columns = cols
		rs.RowIDColIndex = rowIDIdx
		if rs.Editable != nil {
			if rowIDIdx < 0 {
				// Require visible ROWID column to support safe ROWID-backed inline editing.
				rs.Editable = nil
			}
		}
		if st.EditableTarget != nil {
			rs.SourceOwner = st.EditableTarget.Owner
			rs.SourceTable = st.EditableTarget.TableName
		} else if so, stbl, ok := sqlparse.DetectPrimaryTable(st.Trimmed); ok {
			rs.SourceOwner = so
			rs.SourceTable = stbl
		}

		ac := &activeCursor{
			resultID: resID,
			tabID:    tabID,
			rows:     rows,
			columns:  cols,
			cancel:   cursorCancel,
		}
		fetched, hasMore, scanErr := readCursorRows(ac, pageSize)
		if scanErr != nil {
			q.sessions.HandleError(tabID, scanErr)
			_ = rows.Close()
			ac.rows = nil
			rollbackIfFreshTx()
			applyExecError(ctx, timedOut, timeoutSec, &rs, scanErr)
			rs.ElapsedMs = time.Since(t0).Milliseconds()
			return rs
		}
		rs.Rows = fetched
		rs.HasMore = hasMore
		rs.TotalFetched = ac.totalFetched
		rs.ElapsedMs = time.Since(t0).Milliseconds()
		if hasMore {
			rs.Message = fmt.Sprintf("Fetched first %d rows (more available)", len(fetched))
			q.registerCursor(tabID, ac)
		} else {
			if len(fetched) == 0 {
				rollbackIfFreshTx()
			}
			rs.Message = fmt.Sprintf("%d rows selected", len(fetched))
			_ = rows.Close()
			ac.rows = nil
		}
		return rs

	case sqlparse.KindTxControl:
		up := strings.ToUpper(st.Trimmed)
		if strings.HasPrefix(up, "COMMIT") {
			if _, err := q.sessions.CommitTab(tabID); err != nil {
				rs.Error = err.Error()
			} else {
				rs.Message = "Commit complete."
			}
		} else {
			if _, err := q.sessions.RollbackTab(tabID); err != nil {
				rs.Error = err.Error()
			} else {
				rs.Message = "Rollback complete."
			}
		}
		rs.ElapsedMs = time.Since(t0).Milliseconds()
		return rs

	case sqlparse.KindDDL:
		if _, err := sess.ExecContext(ctx, st.Trimmed); err != nil {
			q.sessions.HandleError(tabID, err)
			applyExecError(ctx, timedOut, timeoutSec, &rs, err)
		} else {
			// Oracle DDL implicitly commits any open transaction.
			_, _ = q.sessions.CommitTab(tabID)
			rs.Message = "DDL executed."
		}
		rs.ElapsedMs = time.Since(t0).Milliseconds()
		return rs

	default: // KindDML, KindPLSQL, KindOther
		if st.Kind == sqlparse.KindDML || st.Kind == sqlparse.KindPLSQL {
			// Pass Background context so manual tx stays alive after Execute returns (until F10/Shift+F10).
			if err := q.sessions.MarkDirty(context.Background(), tabID); err != nil {
				rs.Error = err.Error()
				rs.ElapsedMs = time.Since(t0).Milliseconds()
				return rs
			}
		}
		execRes, err := sess.ExecContext(ctx, st.Trimmed)
		if err != nil {
			q.sessions.HandleError(tabID, err)
			applyExecError(ctx, timedOut, timeoutSec, &rs, err)
			rs.ElapsedMs = time.Since(t0).Milliseconds()
			return rs
		}
		var affected int64
		if execRes != nil {
			if ra, raErr := execRes.RowsAffected(); raErr == nil {
				affected = ra
			}
		}
		rs.RowsAffected = affected
		if st.Kind == sqlparse.KindPLSQL {
			rs.Message = "PL/SQL block executed."
		} else {
			rs.Message = fmt.Sprintf("%d row(s) affected.", affected)
		}
		rs.ElapsedMs = time.Since(t0).Milliseconds()
		return rs
	}
}

func (q *QueryService) FetchNextPage(resultID string, pageSize int) (FetchPageResponse, error) {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	ac, err := q.getCursor(resultID)
	if err != nil {
		return FetchPageResponse{}, err
	}
	t0 := time.Now()
	rows, hasMore, err := readCursorRows(ac, pageSize)
	if err != nil {
		q.sessions.HandleError(ac.tabID, err)
		q.removeCursor(resultID)
		return FetchPageResponse{}, err
	}
	total := ac.totalFetched
	if !hasMore {
		q.removeCursor(resultID)
	}
	return FetchPageResponse{
		ResultID:     resultID,
		Rows:         rows,
		HasMore:      hasMore,
		TotalFetched: total,
		ElapsedMs:    time.Since(t0).Milliseconds(),
	}, nil
}

func (q *QueryService) FetchAll(ctx context.Context, resultID string, maxRows int) (FetchPageResponse, error) {
	if maxRows <= 0 {
		maxRows = DefaultMaxFetch
	}
	ac, err := q.getCursor(resultID)
	if err != nil {
		return FetchPageResponse{}, err
	}

	runCtx, cancel := context.WithCancel(ctx)
	q.setTabCancel(ac.tabID, cancel)
	defer func() {
		cancel()
		q.clearTabCancel(ac.tabID)
	}()

	t0 := time.Now()
	allNew := make([][]CellValue, 0, 1024)
	hasMore := true
	for hasMore {
		if runCtx.Err() != nil {
			return FetchPageResponse{
				ResultID:     resultID,
				Rows:         allNew,
				HasMore:      true,
				TotalFetched: ac.totalFetched,
				ElapsedMs:    time.Since(t0).Milliseconds(),
			}, runCtx.Err()
		}
		remaining := maxRows - ac.totalFetched
		if remaining <= 0 {
			hasMore = true
			break
		}
		chunkSize := 1000
		if remaining < chunkSize {
			chunkSize = remaining
		}
		batch, more, err := readCursorRows(ac, chunkSize)
		if err != nil {
			q.sessions.HandleError(ac.tabID, err)
			q.removeCursor(resultID)
			return FetchPageResponse{}, err
		}
		allNew = append(allNew, batch...)
		hasMore = more
		q.emitter.Emit("query:progress", map[string]any{
			"tabId":        ac.tabID,
			"resultId":     resultID,
			"totalFetched": ac.totalFetched,
		})
	}
	if !hasMore {
		q.removeCursor(resultID)
	}
	return FetchPageResponse{
		ResultID:     resultID,
		Rows:         allNew,
		HasMore:      hasMore,
		TotalFetched: ac.totalFetched,
		ElapsedMs:    time.Since(t0).Milliseconds(),
	}, nil
}

func (q *QueryService) ApplyInlineEdits(ctx context.Context, tabID string, req InlineEditRequest) (InlineEditResult, error) {
	if strings.TrimSpace(req.TableName) == "" {
		return InlineEditResult{}, errors.New("tableName is required for inline editing")
	}
	sess, err := q.sessions.GetSession(tabID)
	if err != nil {
		return InlineEditResult{}, err
	}
	if err := q.sessions.MarkDirty(context.Background(), tabID); err != nil {
		return InlineEditResult{}, err
	}

	target := quoteQualifiedIdent(req.Owner, req.TableName)
	var out InlineEditResult

	// 1. Deletes
	for _, rid := range req.Deletes {
		if strings.TrimSpace(rid) == "" {
			continue
		}
		sqlStr := fmt.Sprintf("DELETE FROM %s WHERE ROWID = CHARTOROWID(:1)", target)
		if _, err := sess.ExecContext(ctx, sqlStr, rid); err != nil {
			q.sessions.HandleError(tabID, err)
			return out, fmt.Errorf("delete rowid %s: %w", rid, err)
		}
		out.Deleted++
	}

	// 2. Updates
	for _, upd := range req.Updates {
		if strings.TrimSpace(upd.RowID) == "" {
			continue
		}
		setClauses := make([]string, 0)
		args := make([]any, 0)
		idx := 1

		for col, isNull := range upd.Nulls {
			if !isNull {
				continue
			}
			if !isSafeIdent(col) || strings.EqualFold(col, "ROWID") || strings.EqualFold(col, sqlparse.SyntheticRowIDAlias) {
				continue
			}
			setClauses = append(setClauses, fmt.Sprintf(`"%s" = NULL`, col))
		}
		for col, val := range upd.Values {
			if upd.Nulls[col] {
				continue
			}
			if !isSafeIdent(col) || strings.EqualFold(col, "ROWID") || strings.EqualFold(col, sqlparse.SyntheticRowIDAlias) {
				continue
			}
			phExpr, phArg := formatEditPlaceholder(col, val, req.ColumnTypes, idx)
			setClauses = append(setClauses, fmt.Sprintf(`"%s" = %s`, col, phExpr))
			args = append(args, phArg)
			idx++
		}
		if len(setClauses) == 0 {
			continue
		}
		args = append(args, upd.RowID)
		sqlStr := fmt.Sprintf("UPDATE %s SET %s WHERE ROWID = CHARTOROWID(:%d)",
			target, strings.Join(setClauses, ", "), idx)
		if _, err := sess.ExecContext(ctx, sqlStr, args...); err != nil {
			q.sessions.HandleError(tabID, err)
			return out, fmt.Errorf("update rowid %s: %w", upd.RowID, err)
		}
		if ridTrim := strings.TrimSpace(upd.RowID); ridTrim != "" {
			out.UpdatedRowIDs = append(out.UpdatedRowIDs, ridTrim)
		}
		out.Updated++
	}

	// 3. Inserts
	for _, ins := range req.Inserts {
		cols := make([]string, 0)
		phs := make([]string, 0)
		args := make([]any, 0)
		idx := 1

		for col, isNull := range ins.Nulls {
			if !isNull || !isSafeIdent(col) || strings.EqualFold(col, "ROWID") || strings.EqualFold(col, sqlparse.SyntheticRowIDAlias) {
				continue
			}
			cols = append(cols, fmt.Sprintf(`"%s"`, col))
			phs = append(phs, "NULL")
		}
		for col, val := range ins.Values {
			if ins.Nulls[col] || !isSafeIdent(col) || strings.EqualFold(col, "ROWID") || strings.EqualFold(col, sqlparse.SyntheticRowIDAlias) {
				continue
			}
			phExpr, phArg := formatEditPlaceholder(col, val, req.ColumnTypes, idx)
			cols = append(cols, fmt.Sprintf(`"%s"`, col))
			phs = append(phs, phExpr)
			args = append(args, phArg)
			idx++
		}
		if len(cols) == 0 {
			continue
		}
		baseSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
			target, strings.Join(cols, ", "), strings.Join(phs, ", "))
		retSQL := fmt.Sprintf("%s RETURNING ROWIDTOCHAR(ROWID) INTO :%d", baseSQL, idx)
		var ridOut string
		argsRet := append(append([]any(nil), args...), go_ora.Out{Dest: &ridOut, Size: 64})
		if _, err := sess.ExecContext(ctx, retSQL, argsRet...); err != nil {
			errUp := strings.ToUpper(err.Error())
			if strings.Contains(errUp, "ORA-22816") || strings.Contains(errUp, "ORA-01445") {
				if _, fbErr := sess.ExecContext(ctx, baseSQL, args...); fbErr != nil {
					q.sessions.HandleError(tabID, fbErr)
					return out, fmt.Errorf("insert row: %w", fbErr)
				}
			} else {
				q.sessions.HandleError(tabID, err)
				return out, fmt.Errorf("insert row: %w", err)
			}
		} else if ridTrim := strings.TrimSpace(ridOut); ridTrim != "" {
			out.InsertedRowIDs = append(out.InsertedRowIDs, ridTrim)
		}
		out.Inserted++
	}

	out.DirtyTx = true
	out.Message = fmt.Sprintf("Posted: %d updated, %d inserted, %d deleted (use F10 Commit or Shift+F10 Rollback).",
		out.Updated, out.Inserted, out.Deleted)
	return out, nil
}

func quoteQualifiedIdent(owner, name string) string {
	n := `"` + strings.ReplaceAll(strings.TrimSpace(name), `"`, `""`) + `"`
	o := strings.TrimSpace(owner)
	if o == "" {
		return n
	}
	return `"` + strings.ReplaceAll(o, `"`, `""`) + `".` + n
}

func isSafeIdent(s string) bool {
	s = strings.TrimSpace(s)
	return s != "" && !strings.ContainsAny(s, "\x00;")
}

func inspectColumns(rows *sql.Rows) ([]ColumnMeta, int, error) {
	names, err := rows.Columns()
	if err != nil {
		return nil, -1, err
	}
	types, _ := rows.ColumnTypes()
	cols := make([]ColumnMeta, len(names))
	rowIDIdx := -1

	for i, name := range names {
		dbType := ""
		nullable := true
		if i < len(types) && types[i] != nil {
			dbType = strings.ToUpper(types[i].DatabaseTypeName())
			if !strings.Contains(dbType, "(") {
				if prec, scale, hasDec := types[i].DecimalSize(); hasDec && prec > 0 && (strings.Contains(dbType, "NUM") || strings.Contains(dbType, "DEC")) {
					if scale > 0 {
						dbType = fmt.Sprintf("%s(%d,%d)", dbType, prec, scale)
					} else {
						dbType = fmt.Sprintf("%s(%d)", dbType, prec)
					}
				} else if length, hasLen := types[i].Length(); hasLen && length > 0 && length < (1<<20) &&
					(strings.Contains(dbType, "CHAR") || strings.Contains(dbType, "RAW")) {
					dbType = fmt.Sprintf("%s(%d)", dbType, length)
				}
			}
			if n, ok := types[i].Nullable(); ok {
				nullable = n
			}
		}
		upperName := strings.ToUpper(name)
		isSyntheticRowID := upperName == sqlparse.SyntheticRowIDAlias
		isRowID := isSyntheticRowID || upperName == "ROWID" || strings.Contains(dbType, "ROWID")
		if isRowID && (isSyntheticRowID || rowIDIdx < 0) {
			rowIDIdx = i
		}
		isBinary := strings.Contains(dbType, "BLOB") || strings.Contains(dbType, "RAW") || strings.Contains(dbType, "BYTE")
		isLOB := isBinary || strings.Contains(dbType, "CLOB") || strings.Contains(dbType, "LONG") || strings.Contains(dbType, "XML")
		cols[i] = ColumnMeta{
			Name:         name,
			DatabaseType: dbType,
			Nullable:     nullable,
			IsLOB:        isLOB,
			IsBinary:     isBinary,
			IsRowID:      isRowID,
			Hidden:       isSyntheticRowID,
		}
	}
	return cols, rowIDIdx, nil
}

var (
	reISOTimestampTZFrac = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}\.\d+\s+[+-]\d{2}:\d{2}$`)
	reISOTimestampTZ     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}\s+[+-]\d{2}:\d{2}$`)
	reISOTimestampFrac   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}\.\d+$`)
	reISODateTime        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}$`)
	reISODateOnly        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	reDMYDateTime        = regexp.MustCompile(`^\d{2}/\d{2}/\d{4}\s+\d{2}:\d{2}:\d{2}$`)
	reDMYDateOnly        = regexp.MustCompile(`^\d{2}/\d{2}/\d{4}$`)
)

func isRowIDRewriteFallbackErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "ORA-01445") ||
		strings.Contains(msg, "ORA-00904") ||
		strings.Contains(msg, "ORA-00923") ||
		strings.Contains(msg, "ORA-01747") ||
		strings.Contains(msg, "ORA-00936")
}

func formatEditPlaceholder(colName, val string, colTypes map[string]string, idx int) (string, any) {
	dbType := strings.ToUpper(colTypes[colName])
	if strings.Contains(dbType, "DATE") || strings.Contains(dbType, "TIME") {
		trimmed := strings.TrimSpace(val)
		switch {
		case reISOTimestampTZFrac.MatchString(trimmed):
			return fmt.Sprintf("TO_TIMESTAMP_TZ(:%d, 'YYYY-MM-DD HH24:MI:SS.FF TZH:TZM')", idx), trimmed
		case reISOTimestampTZ.MatchString(trimmed):
			return fmt.Sprintf("TO_TIMESTAMP_TZ(:%d, 'YYYY-MM-DD HH24:MI:SS TZH:TZM')", idx), trimmed
		case reISOTimestampFrac.MatchString(trimmed):
			return fmt.Sprintf("TO_TIMESTAMP(:%d, 'YYYY-MM-DD HH24:MI:SS.FF')", idx), trimmed
		case reISODateTime.MatchString(trimmed):
			return fmt.Sprintf("TO_DATE(:%d, 'YYYY-MM-DD HH24:MI:SS')", idx), trimmed
		case reISODateOnly.MatchString(trimmed):
			return fmt.Sprintf("TO_DATE(:%d, 'YYYY-MM-DD')", idx), trimmed
		case reDMYDateTime.MatchString(trimmed):
			return fmt.Sprintf("TO_DATE(:%d, 'DD/MM/YYYY HH24:MI:SS')", idx), trimmed
		case reDMYDateOnly.MatchString(trimmed):
			return fmt.Sprintf("TO_DATE(:%d, 'DD/MM/YYYY')", idx), trimmed
		}
	}
	return fmt.Sprintf(":%d", idx), val
}

func readCursorRows(ac *activeCursor, limit int) ([][]CellValue, bool, error) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	if ac.closed || ac.rows == nil {
		return nil, false, nil
	}

	colCount := len(ac.columns)
	out := make([][]CellValue, 0, min(limit, 100))

	dest := make([]any, colCount)
	ptrs := make([]any, colCount)
	for i := range dest {
		ptrs[i] = &dest[i]
	}

	for len(out) < limit {
		if !ac.rows.Next() {
			if err := ac.rows.Err(); err != nil {
				return out, false, err
			}
			return out, false, nil
		}
		if err := ac.rows.Scan(ptrs...); err != nil {
			return out, false, err
		}
		row := make([]CellValue, colCount)
		for i, raw := range dest {
			row[i] = formatCellValue(raw, ac.columns[i])
		}
		out = append(out, row)
		ac.totalFetched++
	}
	return out, true, nil
}

func formatCellValue(v any, col ColumnMeta) CellValue {
	if v == nil {
		return CellValue{IsNull: true}
	}
	switch val := v.(type) {
	case []byte:
		if col.IsBinary {
			previewLen := len(val)
			if previewLen > 24 {
				previewLen = 24
			}
			return CellValue{
				Text:      fmt.Sprintf("<BLOB %d bytes>", len(val)),
				IsLOB:     true,
				IsBinary:  true,
				ByteLen:   len(val),
				RawBase64: base64.StdEncoding.EncodeToString(val[:min(len(val), 1024*1024)]),
			}
		}
		s := string(val)
		return CellValue{
			Text:    truncateStr(s, DefaultMaxCellLen),
			IsLOB:   col.IsLOB || len(s) > 200,
			ByteLen: len(val),
		}
	case time.Time:
		return CellValue{Text: formatOracleTime(val, col.DatabaseType)}
	case string:
		return CellValue{
			Text:    truncateStr(val, DefaultMaxCellLen),
			IsLOB:   col.IsLOB || len(val) > 200,
			ByteLen: len(val),
		}
	default:
		s := fmt.Sprint(val)
		return CellValue{Text: s}
	}
}

func formatOracleTime(val time.Time, databaseType string) string {
	dbType := strings.ToUpper(databaseType)
	hasTZ := strings.Contains(dbType, "TZ") || strings.Contains(dbType, "TIME ZONE")
	if hasTZ {
		if val.Nanosecond() != 0 {
			return val.Format("2006-01-02 15:04:05.999999999 -07:00")
		}
		return val.Format("2006-01-02 15:04:05 -07:00")
	}
	if val.Nanosecond() != 0 {
		return val.Format("2006-01-02 15:04:05.999999999")
	}
	return val.Format("2006-01-02 15:04:05")
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
