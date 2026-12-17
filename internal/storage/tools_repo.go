package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type SearchPreset struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	SkipPatterns    []string `json:"skipPatterns"`
	MaxRows         int64    `json:"maxRows"`
	WorkerCount     int      `json:"workerCount"`
	SlowThresholdMs int64    `json:"slowThresholdMs"`
	UpdatedAt       string   `json:"updatedAt"`
}

type RecoveryTab struct {
	TabID       string `json:"tabId"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	ProfileID   int64  `json:"profileId"`
	FilePath    string `json:"filePath"`
	ContentJSON string `json:"contentJson"`
	IsDirty     bool   `json:"isDirty"`
	SortOrder   int    `json:"sortOrder"`
	UpdatedAt   string `json:"updatedAt"`
}

type QueryHistoryEntry struct {
	ID           int64  `json:"id"`
	ExecutedAt   string `json:"executedAt"`
	ProfileID    int64  `json:"profileId"`
	ProfileName  string `json:"profileName"`
	Username     string `json:"username"`
	DatabaseName string `json:"databaseName"`
	SQLText      string `json:"sqlText"`
	ElapsedMs    int64  `json:"elapsedMs"`
	Status       string `json:"status"` // OK | ERROR
	ErrorMsg     string `json:"errorMsg"`
	RowsInfo     string `json:"rowsInfo"`
}

type SqlSnippet struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Shortcut  string `json:"shortcut"`
	Body      string `json:"body"`
	UpdatedAt string `json:"updatedAt"`
}

type WorkspaceRecord struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	LayoutJSON string `json:"layoutJson"`
	UpdatedAt  string `json:"updatedAt"`
}

// ToolsRepo stores Power Tool search presets, crash auto-recovery snapshots,
// FTS5 query history, SQL snippets, and named workspaces.
type ToolsRepo struct {
	db *sql.DB
}

func NewToolsRepo(db *sql.DB) *ToolsRepo {
	return &ToolsRepo{db: db}
}

// --- Search Presets ---

func (r *ToolsRepo) ListSearchPresets() ([]SearchPreset, error) {
	rows, err := r.db.Query(`
		SELECT id, name, skip_patterns_json, max_rows, worker_count, slow_threshold_ms, updated_at
		  FROM search_presets
		 ORDER BY name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SearchPreset, 0)
	for rows.Next() {
		var p SearchPreset
		var patternsJSON string
		if err := rows.Scan(&p.ID, &p.Name, &patternsJSON, &p.MaxRows, &p.WorkerCount, &p.SlowThresholdMs, &p.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(patternsJSON), &p.SkipPatterns)
		if p.SkipPatterns == nil {
			p.SkipPatterns = []string{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *ToolsRepo) SaveSearchPreset(p SearchPreset) (SearchPreset, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return SearchPreset{}, errors.New("preset name is required")
	}
	if p.MaxRows <= 0 {
		p.MaxRows = 2000000
	}
	if p.WorkerCount <= 0 {
		p.WorkerCount = 4
	}
	if p.SlowThresholdMs <= 0 {
		p.SlowThresholdMs = 2000
	}
	b, _ := json.Marshal(p.SkipPatterns)
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := r.db.Exec(`
		INSERT INTO search_presets (name, skip_patterns_json, max_rows, worker_count, slow_threshold_ms, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			skip_patterns_json = excluded.skip_patterns_json,
			max_rows = excluded.max_rows,
			worker_count = excluded.worker_count,
			slow_threshold_ms = excluded.slow_threshold_ms,
			updated_at = excluded.updated_at
	`, p.Name, string(b), p.MaxRows, p.WorkerCount, p.SlowThresholdMs, now); err != nil {
		return SearchPreset{}, err
	}
	_ = r.db.QueryRow(`SELECT id FROM search_presets WHERE name = ?`, p.Name).Scan(&p.ID)
	p.UpdatedAt = now
	return p, nil
}

func (r *ToolsRepo) DeleteSearchPreset(id int64) error {
	_, err := r.db.Exec(`DELETE FROM search_presets WHERE id = ?`, id)
	return err
}

// --- Auto-Recovery Tabs ---

func (r *ToolsRepo) SaveRecoverySnapshot(tabs []RecoveryTab) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM recovery_tabs`); err != nil {
		_ = tx.Rollback()
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	stmt, err := tx.Prepare(`
		INSERT INTO recovery_tabs (tab_id, kind, title, profile_id, file_path, content_json, is_dirty, sort_order, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for i, t := range tabs {
		if strings.TrimSpace(t.TabID) == "" {
			continue
		}
		dirty := 0
		if t.IsDirty {
			dirty = 1
		}
		if _, err := stmt.Exec(t.TabID, t.Kind, t.Title, t.ProfileID, t.FilePath, t.ContentJSON, dirty, i, now); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (r *ToolsRepo) LoadRecoverySnapshot() ([]RecoveryTab, error) {
	rows, err := r.db.Query(`
		SELECT tab_id, kind, title, profile_id, file_path, content_json, is_dirty, sort_order, updated_at
		  FROM recovery_tabs
		 ORDER BY sort_order ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RecoveryTab, 0)
	for rows.Next() {
		var t RecoveryTab
		var dirty int
		if err := rows.Scan(&t.TabID, &t.Kind, &t.Title, &t.ProfileID, &t.FilePath, &t.ContentJSON, &dirty, &t.SortOrder, &t.UpdatedAt); err != nil {
			return nil, err
		}
		t.IsDirty = dirty != 0
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *ToolsRepo) ClearRecoverySnapshot() error {
	_, err := r.db.Exec(`DELETE FROM recovery_tabs`)
	return err
}

// --- Query History (SQLite FTS5) ---

func (r *ToolsRepo) AddHistoryEntry(e QueryHistoryEntry) (QueryHistoryEntry, error) {
	if strings.TrimSpace(e.SQLText) == "" {
		return e, nil
	}
	if e.ExecutedAt == "" {
		e.ExecutedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if e.Status == "" {
		e.Status = "OK"
	}
	res, err := r.db.Exec(`
		INSERT INTO query_history (executed_at, profile_id, profile_name, username, database_name, sql_text, elapsed_ms, status, error_msg, rows_info)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, e.ExecutedAt, e.ProfileID, e.ProfileName, e.Username, e.DatabaseName, e.SQLText, e.ElapsedMs, e.Status, e.ErrorMsg, e.RowsInfo)
	if err != nil {
		return e, err
	}
	id, _ := res.LastInsertId()
	e.ID = id
	return e, nil
}

// sanitizeFTSQuery turns user input into safe FTS5 quoted prefix tokens so Oracle syntax
// characters like '.', '-', ':', '*' or SQL operators never trigger an FTS5 syntax error.
func sanitizeFTSQuery(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		clean := strings.ReplaceAll(f, `"`, `""`)
		clean = strings.TrimRight(clean, "*")
		if clean == "" {
			continue
		}
		parts = append(parts, `"`+clean+`"*`)
	}
	return strings.Join(parts, " AND ")
}

func (r *ToolsRepo) SearchHistory(query string, limit int) ([]QueryHistoryEntry, error) {
	if limit <= 0 {
		limit = 200
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return r.scanHistoryRows(r.db.Query(`
			SELECT id, executed_at, profile_id, profile_name, username, database_name, sql_text, elapsed_ms, status, error_msg, rows_info
			  FROM query_history
			 ORDER BY id DESC
			 LIMIT ?
		`, limit))
	}

	ftsQ := sanitizeFTSQuery(q)
	if ftsQ != "" {
		entries, err := r.scanHistoryRows(r.db.Query(`
			SELECT h.id, h.executed_at, h.profile_id, h.profile_name, h.username, h.database_name, h.sql_text, h.elapsed_ms, h.status, h.error_msg, h.rows_info
			  FROM query_history h
			  JOIN query_history_fts f ON f.rowid = h.id
			 WHERE query_history_fts MATCH ?
			 ORDER BY h.id DESC
			 LIMIT ?
		`, ftsQ, limit))
		if err == nil && len(entries) > 0 {
			return entries, nil
		}
	}

	like := "%" + q + "%"
	return r.scanHistoryRows(r.db.Query(`
		SELECT id, executed_at, profile_id, profile_name, username, database_name, sql_text, elapsed_ms, status, error_msg, rows_info
		  FROM query_history
		 WHERE sql_text LIKE ? OR profile_name LIKE ? OR database_name LIKE ? OR error_msg LIKE ?
		 ORDER BY id DESC
		 LIMIT ?
	`, like, like, like, like, limit))
}

func (r *ToolsRepo) scanHistoryRows(rows *sql.Rows, err error) ([]QueryHistoryEntry, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]QueryHistoryEntry, 0)
	for rows.Next() {
		var e QueryHistoryEntry
		if scanErr := rows.Scan(
			&e.ID, &e.ExecutedAt, &e.ProfileID, &e.ProfileName, &e.Username,
			&e.DatabaseName, &e.SQLText, &e.ElapsedMs, &e.Status, &e.ErrorMsg, &e.RowsInfo,
		); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *ToolsRepo) DeleteHistoryEntry(id int64) error {
	_, err := r.db.Exec(`DELETE FROM query_history WHERE id = ?`, id)
	return err
}

func (r *ToolsRepo) ClearHistory() error {
	_, err := r.db.Exec(`DELETE FROM query_history`)
	return err
}

func (r *ToolsRepo) TrimHistory(maxEntries int) error {
	if maxEntries <= 0 {
		return nil
	}
	_, err := r.db.Exec(`
		DELETE FROM query_history
		 WHERE id NOT IN (SELECT id FROM query_history ORDER BY id DESC LIMIT ?)
	`, maxEntries)
	return err
}

// --- SQL Snippets ---

func (r *ToolsRepo) ListSnippets() ([]SqlSnippet, error) {
	var cnt int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM sql_snippets`).Scan(&cnt); err == nil && cnt == 0 {
		r.seedDefaultSnippets()
	}

	rows, err := r.db.Query(`
		SELECT id, name, category, shortcut, body, updated_at
		  FROM sql_snippets
		 ORDER BY category COLLATE NOCASE ASC, name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SqlSnippet, 0)
	for rows.Next() {
		var s SqlSnippet
		if err := rows.Scan(&s.ID, &s.Name, &s.Category, &s.Shortcut, &s.Body, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *ToolsRepo) seedDefaultSnippets() {
	now := time.Now().UTC().Format(time.RFC3339)
	defaults := []SqlSnippet{
		{Name: "SELECT Top 100", Category: "Query", Shortcut: "s100", Body: "SELECT t.*, t.rowid\n  FROM ${table_name} t\n WHERE ROWNUM <= 100;"},
		{Name: "Anonymous Block + DBMS_OUTPUT", Category: "PL/SQL", Shortcut: "blk", Body: "BEGIN\n  DBMS_OUTPUT.ENABLE(NULL);\n  -- TODO\n  DBMS_OUTPUT.PUT_LINE('Done');\nEND;\n/"},
		{Name: "Search Schema Columns", Category: "Dictionary", Shortcut: "cols", Body: "SELECT table_name, column_name, data_type, nullable\n  FROM all_tab_columns\n WHERE owner = USER\n   AND column_name LIKE '%NAME%'\n ORDER BY table_name, column_id;"},
		{Name: "Active Blocking Locks", Category: "DBA", Shortcut: "locks", Body: "SELECT sid, serial#, username, blocking_session, event, seconds_in_wait, sql_id\n  FROM v$session\n WHERE blocking_session IS NOT NULL OR status = 'ACTIVE';"},
		{Name: "Date Range Filter", Category: "Query", Shortcut: "drng", Body: "CREATED_AT >= TO_DATE('2026-01-01 00:00:00', 'YYYY-MM-DD HH24:MI:SS')\n   AND CREATED_AT < TO_DATE('2026-12-31 23:59:59', 'YYYY-MM-DD HH24:MI:SS')"},
	}
	for _, d := range defaults {
		_, _ = r.db.Exec(`
			INSERT OR IGNORE INTO sql_snippets (name, category, shortcut, body, updated_at)
			VALUES (?, ?, ?, ?, ?)
		`, d.Name, d.Category, d.Shortcut, d.Body, now)
	}
}

func (r *ToolsRepo) SaveSnippet(s SqlSnippet) (SqlSnippet, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || strings.TrimSpace(s.Body) == "" {
		return SqlSnippet{}, errors.New("snippet name and body are required")
	}
	if s.Category == "" {
		s.Category = "General"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if s.ID > 0 {
		if _, err := r.db.Exec(`
			UPDATE sql_snippets SET name = ?, category = ?, shortcut = ?, body = ?, updated_at = ? WHERE id = ?
		`, s.Name, s.Category, s.Shortcut, s.Body, now, s.ID); err != nil {
			return SqlSnippet{}, err
		}
		s.UpdatedAt = now
		return s, nil
	}
	if _, err := r.db.Exec(`
		INSERT INTO sql_snippets (name, category, shortcut, body, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			category = excluded.category,
			shortcut = excluded.shortcut,
			body = excluded.body,
			updated_at = excluded.updated_at
	`, s.Name, s.Category, s.Shortcut, s.Body, now); err != nil {
		return SqlSnippet{}, err
	}
	_ = r.db.QueryRow(`SELECT id FROM sql_snippets WHERE name = ?`, s.Name).Scan(&s.ID)
	s.UpdatedAt = now
	return s, nil
}

func (r *ToolsRepo) DeleteSnippet(id int64) error {
	_, err := r.db.Exec(`DELETE FROM sql_snippets WHERE id = ?`, id)
	return err
}

// --- Workspaces ---

func (r *ToolsRepo) ListWorkspaces() ([]WorkspaceRecord, error) {
	rows, err := r.db.Query(`SELECT id, name, layout_json, updated_at FROM workspaces ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WorkspaceRecord, 0)
	for rows.Next() {
		var w WorkspaceRecord
		if err := rows.Scan(&w.ID, &w.Name, &w.LayoutJSON, &w.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *ToolsRepo) SaveWorkspace(w WorkspaceRecord) (WorkspaceRecord, error) {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" {
		return WorkspaceRecord{}, errors.New("workspace name is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := r.db.Exec(`
		INSERT INTO workspaces (name, layout_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			layout_json = excluded.layout_json,
			updated_at = excluded.updated_at
	`, w.Name, w.LayoutJSON, now); err != nil {
		return WorkspaceRecord{}, err
	}
	_ = r.db.QueryRow(`SELECT id FROM workspaces WHERE name = ?`, w.Name).Scan(&w.ID)
	w.UpdatedAt = now
	return w, nil
}

func (r *ToolsRepo) DeleteWorkspace(id int64) error {
	_, err := r.db.Exec(`DELETE FROM workspaces WHERE id = ?`, id)
	return err
}
