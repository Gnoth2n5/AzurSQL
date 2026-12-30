package pluginhost

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	stdruntime "runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"azursql/internal/applog"

	_ "modernc.org/sqlite"
)

const (
	ldbMaxUploadBytes = 15 << 20 // 15 MB per image
	ldbMaxSQLRows     = 1000
	ldbDefaultPageSz  = 500
	ldbMaxPageSz      = 2000
)

var (
	reSafeDBName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	reSafeSQLIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	reNonIdent     = regexp.MustCompile(`[^a-zA-Z0-9]+`)
)

// SelectOption represents a colored tag option for a select column.
type SelectOption struct {
	Label string `json:"label"`
	Color string `json:"color"`
}

// LocalDBColumn describes column metadata stored in _ldb_columns.
type LocalDBColumn struct {
	Name        string         `json:"name"`
	DisplayName string         `json:"displayName"`
	Type        string         `json:"type"` // text | number | date | select | image | checkbox
	Options     []SelectOption `json:"options"`
	Width       int            `json:"width"`
	SortOrder   int            `json:"sortOrder"`
}

// LocalDBTable describes a user sheet table stored in _ldb_tables.
type LocalDBTable struct {
	Name        string          `json:"name"`
	DisplayName string          `json:"displayName"`
	SortOrder   int             `json:"sortOrder"`
	RowCount    int64           `json:"rowCount"`
	CreatedAt   string          `json:"createdAt"`
	Columns     []LocalDBColumn `json:"columns"`
}

// LocalDBInfo describes a SQLite workbook file under <dataDir>/local-db/.
type LocalDBInfo struct {
	Name            string `json:"name"`
	SizeBytes       int64  `json:"sizeBytes"`
	TableCount      int    `json:"tableCount"`
	AttachmentCount int64  `json:"attachmentCount"`
	ModifiedAt      string `json:"modifiedAt"`
}

type localDBFilter struct {
	Col    string   `json:"col"`
	Op     string   `json:"op"` // eq | in | contains | gte | lte | not_empty | empty
	Value  string   `json:"value"`
	Values []string `json:"values"`
}

type localDBQueryReq struct {
	Search   string          `json:"search"`
	Filters  []localDBFilter `json:"filters"`
	SortCol  string          `json:"sortCol"`
	SortDir  string          `json:"sortDir"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
}

type localDBService struct {
	rootDir   string
	exportDir string

	mu  sync.Mutex
	dbs map[string]*sql.DB
}

func newLocalDBService(rootDir, exportDir string) *localDBService {
	return &localDBService{
		rootDir:   rootDir,
		exportDir: exportDir,
		dbs:       make(map[string]*sql.DB),
	}
}

func isSafeDBName(name string) bool {
	return reSafeDBName.MatchString(name)
}

func isReservedColName(name string) bool {
	low := strings.ToLower(name)
	return low == "_id" || low == "_row_order" || low == "_created_at" || low == "_updated_at" || strings.HasPrefix(low, "_ldb_")
}

func isSafeSQLIdent(name string) bool {
	return reSafeSQLIdent.MatchString(name) && !isReservedColName(name)
}

func sanitizeIdent(raw, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = reNonIdent.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		s = fallback
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "c_" + s
	}
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "_")
	}
	if isReservedColName(s) {
		s = "u_" + s
	}
	if !reSafeSQLIdent.MatchString(s) {
		return fallback
	}
	return s
}

func uniqueIdent(base string, used map[string]bool) string {
	if !used[strings.ToLower(base)] {
		used[strings.ToLower(base)] = true
		return base
	}
	for i := 2; i < 999; i++ {
		cand := fmt.Sprintf("%s_%d", base, i)
		if !used[strings.ToLower(cand)] {
			used[strings.ToLower(cand)] = true
			return cand
		}
	}
	cand := base + "_" + randomHexID()[:6]
	used[strings.ToLower(cand)] = true
	return cand
}

func quoteIdent(id string) string {
	return `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
}

func randomHexID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func normalizeColType(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "number", "num", "real", "int", "integer", "float":
		return "number"
	case "date", "datetime":
		return "date"
	case "select", "tag", "status":
		return "select"
	case "image", "img", "photo", "screenshot":
		return "image"
	case "checkbox", "bool", "boolean":
		return "checkbox"
	default:
		return "text"
	}
}

func sqlStorageType(colType string) string {
	switch colType {
	case "number":
		return "REAL"
	case "checkbox":
		return "INTEGER"
	default:
		return "TEXT"
	}
}

func defaultColWidth(colType string) int {
	switch colType {
	case "number":
		return 100
	case "date":
		return 115
	case "select":
		return 120
	case "image":
		return 170
	case "checkbox":
		return 80
	default:
		return 180
	}
}

func issuesTemplateColumns() []LocalDBColumn {
	return []LocalDBColumn{
		{Name: "issue_no", DisplayName: "Issue No", Type: "text", Options: []SelectOption{}, Width: 110, SortOrder: 0},
		{Name: "issue_date", DisplayName: "Date", Type: "date", Options: []SelectOption{}, Width: 110, SortOrder: 1},
		{Name: "plant", DisplayName: "Plant / Module", Type: "text", Options: []SelectOption{}, Width: 120, SortOrder: 2},
		{Name: "title", DisplayName: "Title", Type: "text", Options: []SelectOption{}, Width: 240, SortOrder: 3},
		{
			Name:        "status",
			DisplayName: "Status",
			Type:        "select",
			Options: []SelectOption{
				{Label: "Open", Color: "#C93B3B"},
				{Label: "In Progress", Color: "#B86B00"},
				{Label: "Resolved", Color: "#11769C"},
				{Label: "Closed", Color: "#5E8F22"},
			},
			Width:     115,
			SortOrder: 4,
		},
		{
			Name:        "priority",
			DisplayName: "Priority",
			Type:        "select",
			Options: []SelectOption{
				{Label: "High", Color: "#C93B3B"},
				{Label: "Medium", Color: "#B86B00"},
				{Label: "Low", Color: "#5E8F22"},
			},
			Width:     95,
			SortOrder: 5,
		},
		{Name: "description", DisplayName: "Description", Type: "text", Options: []SelectOption{}, Width: 280, SortOrder: 6},
		{Name: "screenshots", DisplayName: "Screenshots", Type: "image", Options: []SelectOption{}, Width: 170, SortOrder: 7},
		{Name: "resolution", DisplayName: "Resolution", Type: "text", Options: []SelectOption{}, Width: 240, SortOrder: 8},
	}
}

func (s *localDBService) dbPath(name string) string {
	return filepath.Join(s.rootDir, name+".db")
}

func ensureMetaSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS _ldb_tables (
			name         TEXT PRIMARY KEY,
			display_name TEXT NOT NULL,
			sort_order   INTEGER NOT NULL DEFAULT 0,
			created_at   TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS _ldb_columns (
			table_name   TEXT NOT NULL,
			col_name     TEXT NOT NULL,
			display_name TEXT NOT NULL,
			col_type     TEXT NOT NULL,
			options_json TEXT NOT NULL DEFAULT '[]',
			width        INTEGER NOT NULL DEFAULT 150,
			sort_order   INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (table_name, col_name),
			FOREIGN KEY (table_name) REFERENCES _ldb_tables(name) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS _ldb_attachments (
			id           TEXT PRIMARY KEY,
			table_name   TEXT NOT NULL,
			row_id       INTEGER NOT NULL,
			col_name     TEXT NOT NULL,
			filename     TEXT NOT NULL DEFAULT '',
			mime         TEXT NOT NULL,
			width        INTEGER NOT NULL DEFAULT 0,
			height       INTEGER NOT NULL DEFAULT 0,
			size_bytes   INTEGER NOT NULL DEFAULT 0,
			thumb_blob   BLOB NOT NULL,
			data_blob    BLOB NOT NULL,
			created_at   TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ldb_att_ref ON _ldb_attachments(table_name, row_id, col_name);`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("init localdb schema: %w", err)
		}
	}
	return nil
}

func (s *localDBService) openDB(name string) (*sql.DB, error) {
	if !isSafeDBName(name) {
		return nil, fmt.Errorf("invalid database name %q", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if db, ok := s.dbs[name]; ok {
		return db, nil
	}
	if err := os.MkdirAll(s.rootDir, 0o755); err != nil {
		return nil, err
	}
	full := s.dbPath(name)
	db, err := sql.Open("sqlite", full)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, p := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	} {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite %s: %w", p, err)
		}
	}
	if err := ensureMetaSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.dbs[name] = db
	return db, nil
}

func (s *localDBService) openExistingDB(name string) (*sql.DB, error) {
	if !isSafeDBName(name) {
		return nil, fmt.Errorf("invalid database name %q", name)
	}
	if _, err := os.Stat(s.dbPath(name)); err != nil {
		return nil, fmt.Errorf("database %q not found", name)
	}
	return s.openDB(name)
}

func (s *localDBService) closeOneLocked(name string) {
	if db, ok := s.dbs[name]; ok {
		_, _ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE);")
		_ = db.Close()
		delete(s.dbs, name)
	}
}

func (s *localDBService) closeOne(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeOneLocked(name)
}

func (s *localDBService) CloseAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name := range s.dbs {
		s.closeOneLocked(name)
	}
}

func (s *localDBService) dbStats(db *sql.DB, name string) (sizeBytes int64, tableCount int, attCount int64) {
	if fi, err := os.Stat(s.dbPath(name)); err == nil {
		sizeBytes = fi.Size()
	}
	if fi, err := os.Stat(s.dbPath(name) + "-wal"); err == nil {
		sizeBytes += fi.Size()
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM _ldb_tables`).Scan(&tableCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM _ldb_attachments`).Scan(&attCount)
	return
}

func (s *localDBService) listDBs() ([]LocalDBInfo, error) {
	if err := os.MkdirAll(s.rootDir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.rootDir)
	if err != nil {
		return nil, err
	}
	out := make([]LocalDBInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".db") {
			continue
		}
		base := e.Name()[:len(e.Name())-3]
		if !isSafeDBName(base) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		info := LocalDBInfo{
			Name:       base,
			SizeBytes:  fi.Size(),
			ModifiedAt: fi.ModTime().Format(time.RFC3339),
		}
		if db, oerr := s.openDB(base); oerr == nil {
			info.SizeBytes, info.TableCount, info.AttachmentCount = s.dbStats(db, base)
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func loadTableColumns(db *sql.DB, tableName string) ([]LocalDBColumn, error) {
	rows, err := db.Query(`
		SELECT col_name, display_name, col_type, options_json, width, sort_order
		FROM _ldb_columns
		WHERE table_name = ?
		ORDER BY sort_order ASC, rowid ASC
	`, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make([]LocalDBColumn, 0)
	for rows.Next() {
		var c LocalDBColumn
		var optsJSON string
		if err := rows.Scan(&c.Name, &c.DisplayName, &c.Type, &optsJSON, &c.Width, &c.SortOrder); err != nil {
			return nil, err
		}
		c.Options = []SelectOption{}
		if optsJSON != "" {
			_ = json.Unmarshal([]byte(optsJSON), &c.Options)
		}
		if c.Width <= 0 {
			c.Width = defaultColWidth(c.Type)
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func tableExists(db *sql.DB, tableName string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM _ldb_tables WHERE name = ?`, tableName).Scan(&n)
	return n > 0, err
}

func listTables(db *sql.DB) ([]LocalDBTable, error) {
	rows, err := db.Query(`
		SELECT name, display_name, sort_order, created_at
		FROM _ldb_tables
		ORDER BY sort_order ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables := make([]LocalDBTable, 0)
	for rows.Next() {
		var t LocalDBTable
		if err := rows.Scan(&t.Name, &t.DisplayName, &t.SortOrder, &t.CreatedAt); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range tables {
		cols, err := loadTableColumns(db, tables[i].Name)
		if err != nil {
			return nil, err
		}
		tables[i].Columns = cols
		_ = db.QueryRow(`SELECT COUNT(*) FROM ` + quoteIdent(tables[i].Name)).Scan(&tables[i].RowCount)
	}
	return tables, nil
}

func createTableTx(tx *sql.Tx, tableName, displayName string, cols []LocalDBColumn) ([]LocalDBColumn, error) {
	if !isSafeSQLIdent(tableName) {
		return nil, fmt.Errorf("invalid table name %q", tableName)
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = tableName
	}
	used := make(map[string]bool)
	cleanCols := make([]LocalDBColumn, 0, len(cols))
	colDefs := []string{
		`_id INTEGER PRIMARY KEY AUTOINCREMENT`,
		`_row_order REAL NOT NULL DEFAULT 0`,
		`_created_at TEXT NOT NULL DEFAULT ''`,
		`_updated_at TEXT NOT NULL DEFAULT ''`,
	}
	for i, c := range cols {
		colName := strings.TrimSpace(c.Name)
		if colName == "" || !isSafeSQLIdent(colName) {
			colName = sanitizeIdent(c.DisplayName, fmt.Sprintf("col_%d", i+1))
		}
		colName = uniqueIdent(colName, used)
		disp := strings.TrimSpace(c.DisplayName)
		if disp == "" {
			disp = colName
		}
		typ := normalizeColType(c.Type)
		w := c.Width
		if w <= 0 {
			w = defaultColWidth(typ)
		}
		opts := c.Options
		if opts == nil {
			opts = []SelectOption{}
		}
		clean := LocalDBColumn{
			Name:        colName,
			DisplayName: disp,
			Type:        typ,
			Options:     opts,
			Width:       w,
			SortOrder:   i,
		}
		cleanCols = append(cleanCols, clean)
		colDefs = append(colDefs, fmt.Sprintf("%s %s", quoteIdent(colName), sqlStorageType(typ)))
	}
	createSQL := fmt.Sprintf("CREATE TABLE %s (%s);", quoteIdent(tableName), strings.Join(colDefs, ", "))
	if _, err := tx.Exec(createSQL); err != nil {
		return nil, err
	}
	var nextOrder int
	_ = tx.QueryRow(`SELECT COALESCE(MAX(sort_order), -1) + 1 FROM _ldb_tables`).Scan(&nextOrder)
	now := time.Now().Format(time.RFC3339)
	if _, err := tx.Exec(`INSERT INTO _ldb_tables(name, display_name, sort_order, created_at) VALUES (?, ?, ?, ?)`,
		tableName, displayName, nextOrder, now); err != nil {
		return nil, err
	}
	for _, c := range cleanCols {
		optsBytes, _ := json.Marshal(c.Options)
		if _, err := tx.Exec(`
			INSERT INTO _ldb_columns(table_name, col_name, display_name, col_type, options_json, width, sort_order)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, tableName, c.Name, c.DisplayName, c.Type, string(optsBytes), c.Width, c.SortOrder); err != nil {
			return nil, err
		}
	}
	return cleanCols, nil
}

func buildQueryClause(cols []LocalDBColumn, req localDBQueryReq) (whereSQL string, args []any, orderSQL string) {
	colMap := make(map[string]LocalDBColumn, len(cols))
	for _, c := range cols {
		colMap[c.Name] = c
	}
	conds := make([]string, 0)
	if q := strings.TrimSpace(req.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		orParts := make([]string, 0, len(cols))
		for _, c := range cols {
			if c.Type == "image" {
				continue
			}
			orParts = append(orParts, fmt.Sprintf("LOWER(COALESCE(CAST(%s AS TEXT), '')) LIKE ?", quoteIdent(c.Name)))
			args = append(args, like)
		}
		if len(orParts) > 0 {
			conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
		}
	}
	for _, f := range req.Filters {
		c, ok := colMap[f.Col]
		if !ok {
			continue
		}
		qc := quoteIdent(c.Name)
		switch strings.ToLower(strings.TrimSpace(f.Op)) {
		case "eq":
			conds = append(conds, fmt.Sprintf("%s = ?", qc))
			args = append(args, coerceFilterValue(c.Type, f.Value))
		case "in":
			vals := f.Values
			if len(vals) == 0 && f.Value != "" {
				vals = []string{f.Value}
			}
			if len(vals) > 0 {
				hasBlank := slices.Contains(vals, "")
				ph := make([]string, len(vals))
				if hasBlank || c.Type != "number" {
					for i, v := range vals {
						ph[i] = "?"
						args = append(args, v)
					}
					conds = append(conds, fmt.Sprintf("COALESCE(CAST(%s AS TEXT), '') IN (%s)", qc, strings.Join(ph, ",")))
				} else {
					for i, v := range vals {
						ph[i] = "?"
						args = append(args, coerceFilterValue(c.Type, v))
					}
					conds = append(conds, fmt.Sprintf("%s IN (%s)", qc, strings.Join(ph, ",")))
				}
			}
		case "contains":
			if v := strings.TrimSpace(f.Value); v != "" {
				conds = append(conds, fmt.Sprintf("LOWER(COALESCE(CAST(%s AS TEXT), '')) LIKE ?", qc))
				args = append(args, "%"+strings.ToLower(v)+"%")
			}
		case "gte":
			if v := strings.TrimSpace(f.Value); v != "" {
				conds = append(conds, fmt.Sprintf("%s >= ?", qc))
				args = append(args, coerceFilterValue(c.Type, v))
			}
		case "lte":
			if v := strings.TrimSpace(f.Value); v != "" {
				conds = append(conds, fmt.Sprintf("%s <= ?", qc))
				args = append(args, coerceFilterValue(c.Type, v))
			}
		case "not_empty":
			conds = append(conds, fmt.Sprintf("COALESCE(CAST(%s AS TEXT), '') NOT IN ('', '[]')", qc))
		case "empty":
			conds = append(conds, fmt.Sprintf("COALESCE(CAST(%s AS TEXT), '') IN ('', '[]')", qc))
		}
	}
	if len(conds) > 0 {
		whereSQL = " WHERE " + strings.Join(conds, " AND ")
	}
	dir := "ASC"
	if strings.EqualFold(req.SortDir, "desc") {
		dir = "DESC"
	}
	sc := strings.TrimSpace(req.SortCol)
	if sc == "_id" || sc == "_row_order" || sc == "_created_at" || sc == "_updated_at" {
		orderSQL = fmt.Sprintf(" ORDER BY %s %s, _id ASC", quoteIdent(sc), dir)
	} else if _, ok := colMap[sc]; ok {
		orderSQL = fmt.Sprintf(" ORDER BY %s %s, _row_order ASC, _id ASC", quoteIdent(sc), dir)
	} else {
		orderSQL = " ORDER BY _row_order ASC, _id ASC"
	}
	return whereSQL, args, orderSQL
}

func coerceFilterValue(colType, raw string) any {
	if colType == "number" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil {
			return f
		}
	}
	if colType == "checkbox" {
		if raw == "1" || strings.EqualFold(raw, "true") || strings.EqualFold(raw, "yes") {
			return 1
		}
		return 0
	}
	return raw
}

func coerceCellValue(colType string, val any) any {
	if val == nil {
		if colType == "checkbox" {
			return 0
		}
		return ""
	}
	switch colType {
	case "number":
		switch v := val.(type) {
		case float64:
			return v
		case int:
			return float64(v)
		case int64:
			return float64(v)
		case string:
			t := strings.TrimSpace(strings.ReplaceAll(v, ",", ""))
			if t == "" {
				return nil
			}
			if f, err := strconv.ParseFloat(t, 64); err == nil {
				return f
			}
			return t
		default:
			return fmt.Sprint(val)
		}
	case "checkbox":
		switch v := val.(type) {
		case bool:
			if v {
				return 1
			}
			return 0
		case float64:
			if v != 0 {
				return 1
			}
			return 0
		case string:
			low := strings.ToLower(strings.TrimSpace(v))
			if low == "1" || low == "true" || low == "yes" || low == "y" || low == "x" {
				return 1
			}
			return 0
		default:
			return 0
		}
	case "image":
		switch v := val.(type) {
		case string:
			return v
		case []any:
			ids := make([]string, 0, len(v))
			for _, item := range v {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					ids = append(ids, strings.TrimSpace(s))
				}
			}
			b, _ := json.Marshal(ids)
			return string(b)
		case []string:
			b, _ := json.Marshal(v)
			return string(b)
		default:
			return "[]"
		}
	default:
		if s, ok := val.(string); ok {
			return s
		}
		return fmt.Sprint(val)
	}
}

func parseAttachmentIDs(raw any) []string {
	if raw == nil {
		return []string{}
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	if s == "" || s == "[]" {
		return []string{}
	}
	var ids []string
	if err := json.Unmarshal([]byte(s), &ids); err != nil {
		return []string{}
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

func scanRowsToMaps(rows *sql.Rows) ([]string, []map[string]any, error) {
	colNames, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	out := make([]map[string]any, 0)
	for rows.Next() {
		vals := make([]any, len(colNames))
		ptrs := make([]any, len(colNames))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		rec := make(map[string]any, len(colNames))
		for i, name := range colNames {
			switch v := vals[i].(type) {
			case []byte:
				rec[name] = string(v)
			default:
				rec[name] = v
			}
		}
		out = append(out, rec)
	}
	return colNames, out, rows.Err()
}

func openLocalPath(target string) error {
	switch stdruntime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", target).Start()
	case "darwin":
		return exec.Command("open", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (m *Manager) handleLocalDB(w http.ResponseWriter, r *http.Request) {
	if !m.authorizeQueryOrHeader(r) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	s := m.localDB
	rel := strings.TrimPrefix(r.URL.Path, "/api/localdb/")
	rel = strings.Trim(rel, "/")
	parts := strings.Split(rel, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}

	// /api/localdb/open-folder
	if parts[0] == "open-folder" && r.Method == http.MethodPost {
		var req struct {
			Path string `json:"path"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req)
		target := strings.TrimSpace(req.Path)
		if target == "" {
			target = s.rootDir
			_ = os.MkdirAll(target, 0o755)
		}
		if err := openLocalPath(target); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
		return
	}

	// /api/localdb/import/preview
	if len(parts) == 2 && parts[0] == "import" && parts[1] == "preview" && r.Method == http.MethodPost {
		s.handleImportPreview(w, r)
		return
	}

	if parts[0] != "dbs" {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}

	// GET/POST /api/localdb/dbs
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			list, err := s.listDBs()
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, map[string]any{
				"dbs":              list,
				"dbDir":            s.rootDir,
				"defaultExportDir": s.exportDir,
			})
		case http.MethodPost:
			var req struct {
				Name     string `json:"name"`
				Template string `json:"template"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			name := strings.TrimSpace(req.Name)
			if !isSafeDBName(name) {
				writeJSONError(w, http.StatusBadRequest, "Database name must use letters, digits, '-' or '_' (max 64 chars)")
				return
			}
			if _, err := os.Stat(s.dbPath(name)); err == nil {
				writeJSONError(w, http.StatusConflict, fmt.Sprintf("Database %q already exists", name))
				return
			}
			db, err := s.openDB(name)
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if strings.EqualFold(req.Template, "issues") {
				tx, err := db.Begin()
				if err == nil {
					if _, cerr := createTableTx(tx, "issues", "Issues", issuesTemplateColumns()); cerr == nil {
						_ = tx.Commit()
					} else {
						_ = tx.Rollback()
					}
				}
			}
			sz, tc, ac := s.dbStats(db, name)
			applog.Info("LOCALDB", "Created database name=%s template=%s", name, req.Template)
			writeJSON(w, LocalDBInfo{
				Name:            name,
				SizeBytes:       sz,
				TableCount:      tc,
				AttachmentCount: ac,
				ModifiedAt:      time.Now().Format(time.RFC3339),
			})
		default:
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	dbName, err := url.PathUnescape(parts[1])
	if err != nil || !isSafeDBName(dbName) {
		writeJSONError(w, http.StatusBadRequest, "invalid database name")
		return
	}

	// DELETE /api/localdb/dbs/{db}
	if len(parts) == 2 && r.Method == http.MethodDelete {
		s.closeOne(dbName)
		_ = os.Remove(s.dbPath(dbName) + "-wal")
		_ = os.Remove(s.dbPath(dbName) + "-shm")
		if err := os.Remove(s.dbPath(dbName)); err != nil && !errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		applog.Info("LOCALDB", "Deleted database name=%s", dbName)
		writeJSON(w, map[string]bool{"ok": true})
		return
	}

	if len(parts) >= 3 {
		switch parts[2] {
		case "rename":
			if len(parts) == 3 && r.Method == http.MethodPost {
				var req struct {
					NewName string `json:"newName"`
				}
				if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req); err != nil {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				newName := strings.TrimSpace(req.NewName)
				if !isSafeDBName(newName) {
					writeJSONError(w, http.StatusBadRequest, "Invalid new database name")
					return
				}
				if _, err := os.Stat(s.dbPath(dbName)); err != nil {
					writeJSONError(w, http.StatusNotFound, "database not found")
					return
				}
				if _, err := os.Stat(s.dbPath(newName)); err == nil {
					writeJSONError(w, http.StatusConflict, "target database name already exists")
					return
				}
				s.closeOne(dbName)
				_ = os.Remove(s.dbPath(dbName) + "-wal")
				_ = os.Remove(s.dbPath(dbName) + "-shm")
				if err := os.Rename(s.dbPath(dbName), s.dbPath(newName)); err != nil {
					writeJSONError(w, http.StatusInternalServerError, err.Error())
					return
				}
				applog.Info("LOCALDB", "Renamed database %s -> %s", dbName, newName)
				writeJSON(w, map[string]any{"ok": true, "name": newName})
				return
			}

		case "compact":
			if len(parts) == 3 && r.Method == http.MethodPost {
				db, err := s.openExistingDB(dbName)
				if err != nil {
					writeJSONError(w, http.StatusNotFound, err.Error())
					return
				}
				before, _, _ := s.dbStats(db, dbName)
				_, _ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE);")
				if _, err := db.Exec("VACUUM;"); err != nil {
					writeJSONError(w, http.StatusInternalServerError, err.Error())
					return
				}
				_, _ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE);")
				after, tc, ac := s.dbStats(db, dbName)
				applog.Info("LOCALDB", "Compacted %s before=%d after=%d", dbName, before, after)
				writeJSON(w, map[string]any{
					"beforeBytes":     before,
					"afterBytes":      after,
					"tableCount":      tc,
					"attachmentCount": ac,
				})
				return
			}

		case "import":
			if len(parts) == 3 && r.Method == http.MethodPost {
				s.handleImportExecute(w, r, dbName)
				return
			}

		case "sql":
			if len(parts) == 3 && r.Method == http.MethodPost {
				s.handleSQLConsole(w, r, dbName)
				return
			}
			if len(parts) == 4 && parts[3] == "export" && r.Method == http.MethodPost {
				s.handleExportSQLResult(w, r, dbName)
				return
			}

		case "attachments":
			if len(parts) == 4 {
				attID := parts[3]
				if r.Method == http.MethodGet {
					s.handleGetAttachment(w, r, dbName, attID)
					return
				}
				if r.Method == http.MethodDelete {
					s.handleDeleteAttachment(w, r, dbName, attID)
					return
				}
			}

		case "tables":
			s.handleTablesRoute(w, r, dbName, parts[3:])
			return
		}
	}

	writeJSONError(w, http.StatusNotFound, "not found")
}

func (s *localDBService) handleTablesRoute(w http.ResponseWriter, r *http.Request, dbName string, rest []string) {
	db, err := s.openExistingDB(dbName)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}

	// GET/POST /tables
	if len(rest) == 0 {
		switch r.Method {
		case http.MethodGet:
			tables, err := listTables(db)
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			sz, tc, ac := s.dbStats(db, dbName)
			writeJSON(w, map[string]any{
				"tables":          tables,
				"sizeBytes":       sz,
				"tableCount":      tc,
				"attachmentCount": ac,
			})
		case http.MethodPost:
			var req struct {
				Name        string          `json:"name"`
				DisplayName string          `json:"displayName"`
				Template    string          `json:"template"`
				Columns     []LocalDBColumn `json:"columns"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			displayName := strings.TrimSpace(req.DisplayName)
			if displayName == "" && req.Template == "issues" {
				displayName = "Issues"
			}
			if displayName == "" {
				displayName = "Sheet"
			}
			baseIdent := strings.TrimSpace(req.Name)
			if baseIdent == "" {
				baseIdent = sanitizeIdent(displayName, "sheet")
			}
			if !isSafeSQLIdent(baseIdent) {
				baseIdent = sanitizeIdent(baseIdent, "sheet")
			}
			tblName := baseIdent
			for i := 2; i < 200; i++ {
				exists, _ := tableExists(db, tblName)
				if !exists {
					break
				}
				tblName = fmt.Sprintf("%s_%d", baseIdent, i)
			}
			cols := req.Columns
			if strings.EqualFold(req.Template, "issues") {
				cols = issuesTemplateColumns()
			} else if len(cols) == 0 {
				cols = []LocalDBColumn{
					{Name: "title", DisplayName: "Title", Type: "text", Width: 220},
					{Name: "notes", DisplayName: "Notes", Type: "text", Width: 280},
				}
			}
			tx, err := db.Begin()
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			cleanCols, err := createTableTx(tx, tblName, displayName, cols)
			if err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			if err := tx.Commit(); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, LocalDBTable{
				Name:        tblName,
				DisplayName: displayName,
				RowCount:    0,
				CreatedAt:   time.Now().Format(time.RFC3339),
				Columns:     cleanCols,
			})
		default:
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	tableName := rest[0]
	if !isSafeSQLIdent(tableName) {
		writeJSONError(w, http.StatusBadRequest, "invalid table name")
		return
	}
	exists, err := tableExists(db, tableName)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !exists {
		writeJSONError(w, http.StatusNotFound, "table not found")
		return
	}

	// PATCH/DELETE /tables/{table}
	if len(rest) == 1 {
		switch r.Method {
		case http.MethodPatch:
			var req struct {
				DisplayName *string         `json:"displayName"`
				Columns     []LocalDBColumn `json:"columns"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			tx, err := db.Begin()
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if req.DisplayName != nil {
				dn := strings.TrimSpace(*req.DisplayName)
				if dn != "" {
					if _, err := tx.Exec(`UPDATE _ldb_tables SET display_name = ? WHERE name = ?`, dn, tableName); err != nil {
						_ = tx.Rollback()
						writeJSONError(w, http.StatusInternalServerError, err.Error())
						return
					}
				}
			}
			for idx, c := range req.Columns {
				if !isSafeSQLIdent(c.Name) {
					continue
				}
				opts := c.Options
				if opts == nil {
					opts = []SelectOption{}
				}
				optsBytes, _ := json.Marshal(opts)
				wVal := c.Width
				if wVal <= 0 {
					wVal = defaultColWidth(normalizeColType(c.Type))
				}
				sortOrd := c.SortOrder
				if sortOrd == 0 && idx > 0 {
					sortOrd = idx
				}
				if _, err := tx.Exec(`
					UPDATE _ldb_columns
					SET display_name = ?, col_type = ?, options_json = ?, width = ?, sort_order = ?
					WHERE table_name = ? AND col_name = ?
				`, strings.TrimSpace(c.DisplayName), normalizeColType(c.Type), string(optsBytes), wVal, sortOrd, tableName, c.Name); err != nil {
					_ = tx.Rollback()
					writeJSONError(w, http.StatusInternalServerError, err.Error())
					return
				}
			}
			if err := tx.Commit(); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			cols, _ := loadTableColumns(db, tableName)
			writeJSON(w, map[string]any{"ok": true, "columns": cols})

		case http.MethodDelete:
			tx, err := db.Begin()
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if _, err := tx.Exec(`DELETE FROM _ldb_attachments WHERE table_name = ?`, tableName); err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if _, err := tx.Exec(`DELETE FROM _ldb_tables WHERE name = ?`, tableName); err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if _, err := tx.Exec(`DROP TABLE IF EXISTS ` + quoteIdent(tableName)); err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if err := tx.Commit(); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, map[string]bool{"ok": true})
		default:
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	sub := rest[1]
	switch sub {
	case "columns":
		s.handleColumnsRoute(w, r, db, tableName, rest[2:])
	case "query":
		if len(rest) == 2 && r.Method == http.MethodPost {
			s.handleQueryRows(w, r, db, tableName)
			return
		}
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	case "distinct":
		if len(rest) == 3 && r.Method == http.MethodGet {
			s.handleDistinctValues(w, r, db, tableName, rest[2])
			return
		}
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	case "rows":
		s.handleRowsRoute(w, r, db, dbName, tableName, rest[2:])
	case "export":
		if len(rest) == 2 && r.Method == http.MethodPost {
			s.handleExportReport(w, r, db, tableName)
			return
		}
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	default:
		writeJSONError(w, http.StatusNotFound, "not found")
	}
}

func hasRowOrderCol(rows *sql.Rows) (bool, error) {
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, "_row_order") {
			return true, nil
		}
	}
	return false, rows.Err()
}

func ensureTableRowOrder(db *sql.DB, tableName string) error {
	rows, err := db.Query("PRAGMA table_info(" + quoteIdent(tableName) + ")")
	if err != nil {
		return err
	}
	ok, err := hasRowOrderCol(rows)
	if err != nil || ok {
		return err
	}
	qt := quoteIdent(tableName)
	if _, err := db.Exec("ALTER TABLE " + qt + " ADD COLUMN _row_order REAL NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	_, err = db.Exec("UPDATE " + qt + " SET _row_order = _id * 1000.0 WHERE _row_order = 0")
	return err
}

func ensureTableRowOrderTx(tx *sql.Tx, tableName string) error {
	rows, err := tx.Query("PRAGMA table_info(" + quoteIdent(tableName) + ")")
	if err != nil {
		return err
	}
	ok, err := hasRowOrderCol(rows)
	if err != nil || ok {
		return err
	}
	qt := quoteIdent(tableName)
	if _, err := tx.Exec("ALTER TABLE " + qt + " ADD COLUMN _row_order REAL NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE " + qt + " SET _row_order = _id * 1000.0 WHERE _row_order = 0")
	return err
}

func rebalanceRowOrderTx(tx *sql.Tx, tableName string) error {
	qt := quoteIdent(tableName)
	rows, err := tx.Query("SELECT _id FROM " + qt + " ORDER BY _row_order ASC, _id ASC")
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	stmt, err := tx.Prepare("UPDATE " + qt + " SET _row_order = ? WHERE _id = ?")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, id := range ids {
		if _, err := stmt.Exec(float64(i+1)*1000.0, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *localDBService) handleColumnsRoute(w http.ResponseWriter, r *http.Request, db *sql.DB, tableName string, rest []string) {
	if len(rest) == 0 && r.Method == http.MethodPost {
		var req struct {
			LocalDBColumn
			InsertAt *int `json:"insertAt"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		existing, err := loadTableColumns(db, tableName)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		used := make(map[string]bool, len(existing))
		for _, c := range existing {
			used[strings.ToLower(c.Name)] = true
		}
		base := strings.TrimSpace(req.Name)
		if base == "" || !isSafeSQLIdent(base) {
			base = sanitizeIdent(req.DisplayName, fmt.Sprintf("col_%d", len(existing)+1))
		}
		colName := uniqueIdent(base, used)
		disp := strings.TrimSpace(req.DisplayName)
		if disp == "" {
			disp = colName
		}
		typ := normalizeColType(req.Type)
		wVal := req.Width
		if wVal <= 0 {
			wVal = defaultColWidth(typ)
		}
		opts := req.Options
		if opts == nil {
			opts = []SelectOption{}
		}
		optsBytes, _ := json.Marshal(opts)
		tx, err := db.Begin()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		alterSQL := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", quoteIdent(tableName), quoteIdent(colName), sqlStorageType(typ))
		if _, err := tx.Exec(alterSQL); err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		nextOrd := len(existing)
		if req.InsertAt != nil && *req.InsertAt >= 0 && *req.InsertAt <= len(existing) {
			nextOrd = *req.InsertAt
			if _, err := tx.Exec(`UPDATE _ldb_columns SET sort_order = sort_order + 1 WHERE table_name = ? AND sort_order >= ?`, tableName, nextOrd); err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
		if _, err := tx.Exec(`
			INSERT INTO _ldb_columns(table_name, col_name, display_name, col_type, options_json, width, sort_order)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, tableName, colName, disp, typ, string(optsBytes), wVal, nextOrd); err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, LocalDBColumn{
			Name:        colName,
			DisplayName: disp,
			Type:        typ,
			Options:     opts,
			Width:       wVal,
			SortOrder:   nextOrd,
		})
		return
	}

	if len(rest) == 1 && r.Method == http.MethodDelete {
		colName := rest[0]
		if !isSafeSQLIdent(colName) {
			writeJSONError(w, http.StatusBadRequest, "invalid column name")
			return
		}
		cols, err := loadTableColumns(db, tableName)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(cols) <= 1 {
			writeJSONError(w, http.StatusBadRequest, "cannot delete the last column of a table")
			return
		}
		tx, err := db.Begin()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if _, err := tx.Exec(`DELETE FROM _ldb_attachments WHERE table_name = ? AND col_name = ?`, tableName, colName); err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if _, err := tx.Exec(`DELETE FROM _ldb_columns WHERE table_name = ? AND col_name = ?`, tableName, colName); err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		dropSQL := fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s", quoteIdent(tableName), quoteIdent(colName))
		if _, err := tx.Exec(dropSQL); err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func (s *localDBService) handleQueryRows(w http.ResponseWriter, r *http.Request, db *sql.DB, tableName string) {
	start := time.Now()
	var req localDBQueryReq
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 128*1024)).Decode(&req)
	}
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = ldbDefaultPageSz
	}
	if req.PageSize > ldbMaxPageSz {
		req.PageSize = ldbMaxPageSz
	}
	if err := ensureTableRowOrder(db, tableName); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cols, err := loadTableColumns(db, tableName)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	whereSQL, args, orderSQL := buildQueryClause(cols, req)
	qt := quoteIdent(tableName)
	var total int64
	if err := db.QueryRow("SELECT COUNT(*) FROM "+qt+whereSQL, args...).Scan(&total); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	selCols := []string{"_id", "_row_order", "_created_at", "_updated_at"}
	for _, c := range cols {
		selCols = append(selCols, quoteIdent(c.Name))
	}
	offset := (req.Page - 1) * req.PageSize
	queryArgs := append(append([]any{}, args...), req.PageSize, offset)
	qSQL := fmt.Sprintf("SELECT %s FROM %s%s%s LIMIT ? OFFSET ?", strings.Join(selCols, ", "), qt, whereSQL, orderSQL)
	rows, err := db.Query(qSQL, queryArgs...)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	_, data, err := scanRowsToMaps(rows)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{
		"total":     total,
		"page":      req.Page,
		"pageSize":  req.PageSize,
		"columns":   cols,
		"rows":      data,
		"elapsedMs": time.Since(start).Milliseconds(),
	})
}

func (s *localDBService) handleDistinctValues(w http.ResponseWriter, r *http.Request, db *sql.DB, tableName, colName string) {
	if !isSafeSQLIdent(colName) {
		writeJSONError(w, http.StatusBadRequest, "invalid column name")
		return
	}
	cols, err := loadTableColumns(db, tableName)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	found := false
	for _, c := range cols {
		if c.Name == colName {
			found = true
			break
		}
	}
	if !found {
		writeJSONError(w, http.StatusNotFound, "column not found")
		return
	}
	qc := quoteIdent(colName)
	qt := quoteIdent(tableName)
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	whereSQL := ""
	var args []any
	if search != "" {
		whereSQL = fmt.Sprintf(" WHERE LOWER(COALESCE(CAST(%s AS TEXT), '')) LIKE ?", qc)
		args = append(args, "%"+strings.ToLower(search)+"%")
	}
	qSQL := fmt.Sprintf("SELECT COALESCE(CAST(%s AS TEXT), '') AS val, COUNT(*) AS cnt FROM %s%s GROUP BY val ORDER BY cnt DESC, val ASC LIMIT 301", qc, qt, whereSQL)
	rows, err := db.Query(qSQL, args...)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	type distinctItem struct {
		Value string `json:"value"`
		Count int64  `json:"count"`
	}
	items := make([]distinctItem, 0)
	hasMore := false
	for rows.Next() {
		var it distinctItem
		if err := rows.Scan(&it.Value, &it.Count); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(items) >= 300 {
			hasMore = true
			break
		}
		items = append(items, it)
	}
	writeJSON(w, map[string]any{
		"column":  colName,
		"items":   items,
		"hasMore": hasMore,
	})
}

func (s *localDBService) handleRowsRoute(w http.ResponseWriter, r *http.Request, db *sql.DB, dbName, tableName string, rest []string) {
	if err := ensureTableRowOrder(db, tableName); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cols, err := loadTableColumns(db, tableName)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	colMap := make(map[string]LocalDBColumn, len(cols))
	for _, c := range cols {
		colMap[c.Name] = c
	}
	qt := quoteIdent(tableName)

	// POST /rows or DELETE /rows
	if len(rest) == 0 {
		switch r.Method {
		case http.MethodPost:
			var req struct {
				Values          map[string]any `json:"values"`
				Position        string         `json:"position"` // end | above | below
				AnchorID        int64          `json:"anchorId"`
				DuplicateFromID int64          `json:"duplicateFromId"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req)
			tx, err := db.Begin()
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			baseVals := make(map[string]any)
			if req.DuplicateFromID > 0 {
				var nonImgCols []string
				for _, c := range cols {
					if c.Type != "image" {
						nonImgCols = append(nonImgCols, quoteIdent(c.Name))
					}
				}
				if len(nonImgCols) > 0 {
					rows, qerr := tx.Query(fmt.Sprintf("SELECT %s FROM %s WHERE _id = ?", strings.Join(nonImgCols, ", "), qt), req.DuplicateFromID)
					if qerr == nil {
						_, dupData, serr := scanRowsToMaps(rows)
						_ = rows.Close()
						if serr == nil && len(dupData) > 0 {
							baseVals = dupData[0]
						}
					}
				}
			}
			for k, v := range req.Values {
				baseVals[k] = v
			}

			var newOrder float64
			pos := strings.ToLower(strings.TrimSpace(req.Position))
			if (pos == "above" || pos == "below") && req.AnchorID > 0 {
				var anchorOrder float64
				if err := tx.QueryRow("SELECT _row_order FROM "+qt+" WHERE _id = ?", req.AnchorID).Scan(&anchorOrder); err != nil {
					pos = "end"
				} else if pos == "above" {
					var prev sql.NullFloat64
					_ = tx.QueryRow("SELECT MAX(_row_order) FROM "+qt+" WHERE _row_order < ?", anchorOrder).Scan(&prev)
					if !prev.Valid {
						newOrder = anchorOrder - 1000.0
					} else if anchorOrder-prev.Float64 < 1e-6 {
						_ = rebalanceRowOrderTx(tx, tableName)
						_ = tx.QueryRow("SELECT _row_order FROM "+qt+" WHERE _id = ?", req.AnchorID).Scan(&anchorOrder)
						_ = tx.QueryRow("SELECT MAX(_row_order) FROM "+qt+" WHERE _row_order < ?", anchorOrder).Scan(&prev)
						if !prev.Valid {
							newOrder = anchorOrder - 1000.0
						} else {
							newOrder = (prev.Float64 + anchorOrder) / 2.0
						}
					} else {
						newOrder = (prev.Float64 + anchorOrder) / 2.0
					}
				} else {
					var next sql.NullFloat64
					_ = tx.QueryRow("SELECT MIN(_row_order) FROM "+qt+" WHERE _row_order > ?", anchorOrder).Scan(&next)
					if !next.Valid {
						newOrder = anchorOrder + 1000.0
					} else if next.Float64-anchorOrder < 1e-6 {
						_ = rebalanceRowOrderTx(tx, tableName)
						_ = tx.QueryRow("SELECT _row_order FROM "+qt+" WHERE _id = ?", req.AnchorID).Scan(&anchorOrder)
						_ = tx.QueryRow("SELECT MIN(_row_order) FROM "+qt+" WHERE _row_order > ?", anchorOrder).Scan(&next)
						if !next.Valid {
							newOrder = anchorOrder + 1000.0
						} else {
							newOrder = (anchorOrder + next.Float64) / 2.0
						}
					} else {
						newOrder = (anchorOrder + next.Float64) / 2.0
					}
				}
			}
			if pos != "above" && pos != "below" {
				var maxOrd float64
				_ = tx.QueryRow("SELECT COALESCE(MAX(_row_order), 0) FROM " + qt).Scan(&maxOrd)
				newOrder = maxOrd + 1000.0
			}

			now := time.Now().Format("2006-01-02 15:04:05")
			names := []string{"_row_order", "_created_at", "_updated_at"}
			ph := []string{"?", "?", "?"}
			args := []any{newOrder, now, now}
			for _, c := range cols {
				if v, ok := baseVals[c.Name]; ok {
					names = append(names, quoteIdent(c.Name))
					ph = append(ph, "?")
					args = append(args, coerceCellValue(c.Type, v))
				}
			}
			res, err := tx.Exec(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qt, strings.Join(names, ", "), strings.Join(ph, ", ")), args...)
			if err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			id, _ := res.LastInsertId()
			if err := tx.Commit(); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			row, _ := fetchSingleRow(db, tableName, cols, id)
			writeJSON(w, map[string]any{"id": id, "row": row})

		case http.MethodDelete:
			var req struct {
				IDs []int64 `json:"ids"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			if len(req.IDs) == 0 {
				writeJSON(w, map[string]any{"deleted": 0})
				return
			}
			ph := make([]string, len(req.IDs))
			args := make([]any, len(req.IDs))
			for i, id := range req.IDs {
				ph[i] = "?"
				args[i] = id
			}
			tx, err := db.Begin()
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			attArgs := append([]any{tableName}, args...)
			if _, err := tx.Exec(fmt.Sprintf("DELETE FROM _ldb_attachments WHERE table_name = ? AND row_id IN (%s)", strings.Join(ph, ",")), attArgs...); err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			res, err := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE _id IN (%s)", qt, strings.Join(ph, ",")), args...)
			if err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if err := tx.Commit(); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			n, _ := res.RowsAffected()
			writeJSON(w, map[string]any{"deleted": n})
		default:
			writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	// POST /rows/bulk
	if len(rest) == 1 && rest[0] == "bulk" && r.Method == http.MethodPost {
		var req struct {
			Rows []map[string]any `json:"rows"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(req.Rows) == 0 {
			writeJSON(w, map[string]any{"inserted": 0})
			return
		}
		now := time.Now().Format("2006-01-02 15:04:05")
		colNames := []string{"_row_order", "_created_at", "_updated_at"}
		ph := []string{"?", "?", "?"}
		for _, c := range cols {
			if c.Type == "image" {
				continue
			}
			colNames = append(colNames, quoteIdent(c.Name))
			ph = append(ph, "?")
		}
		insSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qt, strings.Join(colNames, ", "), strings.Join(ph, ", "))
		tx, err := db.Begin()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var maxOrd float64
		_ = tx.QueryRow("SELECT COALESCE(MAX(_row_order), 0) FROM " + qt).Scan(&maxOrd)
		stmt, err := tx.Prepare(insSQL)
		if err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		defer stmt.Close()
		inserted := 0
		for i, rec := range req.Rows {
			args := make([]any, 0, len(colNames))
			args = append(args, maxOrd+float64(i+1)*1000.0, now, now)
			for _, c := range cols {
				if c.Type == "image" {
					continue
				}
				args = append(args, coerceCellValue(c.Type, rec[c.Name]))
			}
			if _, err := stmt.Exec(args...); err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			inserted++
		}
		if err := tx.Commit(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]any{"inserted": inserted})
		return
	}

	// PATCH /rows/bulk — atomic batch update + optional append inserts + deletes (Excel smart paste / undo-redo)
	if len(rest) == 1 && rest[0] == "bulk" && r.Method == http.MethodPatch {
		var req struct {
			Updates []struct {
				ID     int64          `json:"id"`
				Values map[string]any `json:"values"`
			} `json:"updates"`
			Inserts []map[string]any `json:"inserts"`
			Deletes []int64          `json:"deletes"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(req.Updates) == 0 && len(req.Inserts) == 0 && len(req.Deletes) == 0 {
			writeJSON(w, map[string]any{"updated": 0, "inserted": 0, "deleted": 0, "insertedIds": []int64{}})
			return
		}
		now := time.Now().Format("2006-01-02 15:04:05")
		tx, err := db.Begin()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		updated := 0
		for _, upd := range req.Updates {
			if upd.ID <= 0 || len(upd.Values) == 0 {
				continue
			}
			sets := []string{"_updated_at = ?"}
			args := []any{now}
			hasCol := false
			for k, v := range upd.Values {
				c, ok := colMap[k]
				if !ok || c.Type == "image" {
					continue
				}
				sets = append(sets, fmt.Sprintf("%s = ?", quoteIdent(c.Name)))
				args = append(args, coerceCellValue(c.Type, v))
				hasCol = true
			}
			if !hasCol {
				continue
			}
			args = append(args, upd.ID)
			res, err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s WHERE _id = ?", qt, strings.Join(sets, ", ")), args...)
			if err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if aff, _ := res.RowsAffected(); aff > 0 {
				updated++
			}
		}

		inserted := 0
		insertedIDs := make([]int64, 0, len(req.Inserts))
		if len(req.Inserts) > 0 {
			colNames := []string{"_row_order", "_created_at", "_updated_at"}
			ph := []string{"?", "?", "?"}
			for _, c := range cols {
				if c.Type == "image" {
					continue
				}
				colNames = append(colNames, quoteIdent(c.Name))
				ph = append(ph, "?")
			}
			var maxOrd float64
			_ = tx.QueryRow("SELECT COALESCE(MAX(_row_order), 0) FROM " + qt).Scan(&maxOrd)
			insSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qt, strings.Join(colNames, ", "), strings.Join(ph, ", "))
			stmt, err := tx.Prepare(insSQL)
			if err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			defer stmt.Close()
			for i, rec := range req.Inserts {
				args := make([]any, 0, len(colNames))
				args = append(args, maxOrd+float64(i+1)*1000.0, now, now)
				for _, c := range cols {
					if c.Type == "image" {
						continue
					}
					args = append(args, coerceCellValue(c.Type, rec[c.Name]))
				}
				res, err := stmt.Exec(args...)
				if err != nil {
					_ = tx.Rollback()
					writeJSONError(w, http.StatusInternalServerError, err.Error())
					return
				}
				lid, _ := res.LastInsertId()
				insertedIDs = append(insertedIDs, lid)
				inserted++
			}
		}

		deleted := int64(0)
		if len(req.Deletes) > 0 {
			ph := make([]string, len(req.Deletes))
			delArgs := make([]any, len(req.Deletes))
			for i, id := range req.Deletes {
				ph[i] = "?"
				delArgs[i] = id
			}
			attArgs := append([]any{tableName}, delArgs...)
			if _, err := tx.Exec(fmt.Sprintf("DELETE FROM _ldb_attachments WHERE table_name = ? AND row_id IN (%s)", strings.Join(ph, ",")), attArgs...); err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			res, err := tx.Exec(fmt.Sprintf("DELETE FROM %s WHERE _id IN (%s)", qt, strings.Join(ph, ",")), delArgs...)
			if err != nil {
				_ = tx.Rollback()
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			deleted, _ = res.RowsAffected()
		}

		if err := tx.Commit(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, map[string]any{"updated": updated, "inserted": inserted, "deleted": deleted, "insertedIds": insertedIDs})
		return
	}

	rowID, err := strconv.ParseInt(rest[0], 10, 64)
	if err != nil || rowID <= 0 {
		writeJSONError(w, http.StatusBadRequest, "invalid row id")
		return
	}

	// PATCH /rows/{id}
	if len(rest) == 1 && r.Method == http.MethodPatch {
		var req struct {
			Values map[string]any `json:"values"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		tx, err := db.Begin()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		sets := []string{"_updated_at = ?"}
		args := []any{time.Now().Format("2006-01-02 15:04:05")}
		for k, v := range req.Values {
			c, ok := colMap[k]
			if !ok {
				continue
			}
			coerced := coerceCellValue(c.Type, v)
			if c.Type == "image" {
				var oldRaw sql.NullString
				_ = tx.QueryRow(fmt.Sprintf("SELECT %s FROM %s WHERE _id = ?", quoteIdent(c.Name), qt), rowID).Scan(&oldRaw)
				oldIDs := parseAttachmentIDs(oldRaw.String)
				newIDs := parseAttachmentIDs(coerced)
				for _, oid := range oldIDs {
					if !slices.Contains(newIDs, oid) {
						_, _ = tx.Exec(`DELETE FROM _ldb_attachments WHERE id = ? AND table_name = ? AND row_id = ?`, oid, tableName, rowID)
					}
				}
			}
			sets = append(sets, fmt.Sprintf("%s = ?", quoteIdent(c.Name)))
			args = append(args, coerced)
		}
		args = append(args, rowID)
		res, err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s WHERE _id = ?", qt, strings.Join(sets, ", ")), args...)
		if err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusNotFound, "row not found")
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		row, _ := fetchSingleRow(db, tableName, cols, rowID)
		writeJSON(w, map[string]any{"ok": true, "row": row})
		return
	}

	// POST /rows/{id}/attachments
	if len(rest) == 2 && rest[1] == "attachments" && r.Method == http.MethodPost {
		s.handleUploadAttachment(w, r, db, dbName, tableName, cols, rowID)
		return
	}
	writeJSONError(w, http.StatusNotFound, "not found")
}

func fetchSingleRow(db *sql.DB, tableName string, cols []LocalDBColumn, rowID int64) (map[string]any, error) {
	selCols := []string{"_id", "_row_order", "_created_at", "_updated_at"}
	for _, c := range cols {
		selCols = append(selCols, quoteIdent(c.Name))
	}
	rows, err := db.Query(fmt.Sprintf("SELECT %s FROM %s WHERE _id = ?", strings.Join(selCols, ", "), quoteIdent(tableName)), rowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	_, data, err := scanRowsToMaps(rows)
	if err != nil || len(data) == 0 {
		return nil, err
	}
	return data[0], nil
}

func detectImageMime(data []byte, fallback string) string {
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png", "image/gif":
		return ct
	}
	low := strings.ToLower(fallback)
	switch {
	case strings.HasSuffix(low, ".jpg"), strings.HasSuffix(low, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(low, ".png"):
		return "image/png"
	case strings.HasSuffix(low, ".gif"):
		return "image/gif"
	}
	return ""
}

func (s *localDBService) handleUploadAttachment(w http.ResponseWriter, r *http.Request, db *sql.DB, dbName, tableName string, cols []LocalDBColumn, rowID int64) {
	if err := r.ParseMultipartForm(ldbMaxUploadBytes + (2 << 20)); err != nil {
		writeJSONError(w, http.StatusBadRequest, "upload too large or invalid multipart form")
		return
	}
	colName := strings.TrimSpace(r.FormValue("col"))
	var colOK bool
	for _, c := range cols {
		if c.Name == colName && c.Type == "image" {
			colOK = true
			break
		}
	}
	if !colOK {
		writeJSONError(w, http.StatusBadRequest, "target column is not an image column")
		return
	}
	file, hdr, err := r.FormFile("data")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "missing image file field 'data'")
		return
	}
	defer file.Close()
	dataBytes, err := io.ReadAll(io.LimitReader(file, ldbMaxUploadBytes+1))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(dataBytes) == 0 || len(dataBytes) > ldbMaxUploadBytes {
		writeJSONError(w, http.StatusBadRequest, "image must be between 1 byte and 15 MB")
		return
	}
	filename := strings.TrimSpace(r.FormValue("filename"))
	if filename == "" && hdr != nil {
		filename = filepath.Base(hdr.Filename)
	}
	mimeType := detectImageMime(dataBytes, filename)
	if mimeType == "" {
		writeJSONError(w, http.StatusBadRequest, "unsupported image format (use JPEG, PNG, or GIF)")
		return
	}

	var thumbBytes []byte
	width, _ := strconv.Atoi(r.FormValue("width"))
	height, _ := strconv.Atoi(r.FormValue("height"))
	if tf, _, terr := r.FormFile("thumb"); terr == nil {
		defer tf.Close()
		thumbBytes, _ = io.ReadAll(io.LimitReader(tf, 512*1024))
	}
	if len(thumbBytes) == 0 {
		if tb, wImg, hImg, terr := makeThumbnailJPEG(dataBytes); terr == nil {
			thumbBytes = tb
			if width == 0 {
				width = wImg
			}
			if height == 0 {
				height = hImg
			}
		} else {
			thumbBytes = dataBytes
		}
	}

	attID := randomHexID()
	tx, err := db.Begin()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	qt := quoteIdent(tableName)
	qc := quoteIdent(colName)
	var curRaw sql.NullString
	if err := tx.QueryRow(fmt.Sprintf("SELECT %s FROM %s WHERE _id = ?", qc, qt), rowID).Scan(&curRaw); err != nil {
		_ = tx.Rollback()
		writeJSONError(w, http.StatusNotFound, "row not found")
		return
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	if _, err := tx.Exec(`
		INSERT INTO _ldb_attachments(id, table_name, row_id, col_name, filename, mime, width, height, size_bytes, thumb_blob, data_blob, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, attID, tableName, rowID, colName, filename, mimeType, width, height, len(dataBytes), thumbBytes, dataBytes, now); err != nil {
		_ = tx.Rollback()
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ids := parseAttachmentIDs(curRaw.String)
	ids = append(ids, attID)
	idsJSON, _ := json.Marshal(ids)
	if _, err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s = ?, _updated_at = ? WHERE _id = ?", qt, qc), string(idsJSON), now, rowID); err != nil {
		_ = tx.Rollback()
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{
		"id":        attID,
		"db":        dbName,
		"mime":      mimeType,
		"width":     width,
		"height":    height,
		"sizeBytes": len(dataBytes),
		"ids":       ids,
	})
}

func (s *localDBService) handleGetAttachment(w http.ResponseWriter, r *http.Request, dbName, attID string) {
	db, err := s.openExistingDB(dbName)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	wantThumb := r.URL.Query().Get("thumb") == "1"
	var mimeType, filename string
	var blob []byte
	if wantThumb {
		err = db.QueryRow(`SELECT mime, filename, thumb_blob FROM _ldb_attachments WHERE id = ?`, attID).Scan(&mimeType, &filename, &blob)
		if err == nil && bytes.HasPrefix(blob, []byte{0xFF, 0xD8}) {
			mimeType = "image/jpeg"
		}
	} else {
		err = db.QueryRow(`SELECT mime, filename, data_blob FROM _ldb_attachments WHERE id = ?`, attID).Scan(&mimeType, &filename, &blob)
	}
	if err != nil || len(blob) == 0 {
		http.NotFound(w, r)
		return
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if r.URL.Query().Get("download") == "1" {
		if filename == "" {
			filename = attID + mimeToExt(mimeType)
		}
		safeName := strings.ReplaceAll(strings.ReplaceAll(filename, `"`, ""), "\n", "")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	}
	_, _ = w.Write(blob)
}

func (s *localDBService) handleDeleteAttachment(w http.ResponseWriter, r *http.Request, dbName, attID string) {
	db, err := s.openExistingDB(dbName)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	tx, err := db.Begin()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var tableName, colName string
	var rowID int64
	if err := tx.QueryRow(`SELECT table_name, row_id, col_name FROM _ldb_attachments WHERE id = ?`, attID).Scan(&tableName, &rowID, &colName); err != nil {
		_ = tx.Rollback()
		writeJSONError(w, http.StatusNotFound, "attachment not found")
		return
	}
	if _, err := tx.Exec(`DELETE FROM _ldb_attachments WHERE id = ?`, attID); err != nil {
		_ = tx.Rollback()
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var updatedIDs []string
	if isSafeSQLIdent(tableName) && isSafeSQLIdent(colName) {
		var curRaw sql.NullString
		if err := tx.QueryRow(fmt.Sprintf("SELECT %s FROM %s WHERE _id = ?", quoteIdent(colName), quoteIdent(tableName)), rowID).Scan(&curRaw); err == nil {
			for _, id := range parseAttachmentIDs(curRaw.String) {
				if id != attID {
					updatedIDs = append(updatedIDs, id)
				}
			}
			idsJSON, _ := json.Marshal(updatedIDs)
			_, _ = tx.Exec(fmt.Sprintf("UPDATE %s SET %s = ?, _updated_at = ? WHERE _id = ?", quoteIdent(tableName), quoteIdent(colName)),
				string(idsJSON), time.Now().Format("2006-01-02 15:04:05"), rowID)
		}
	}
	if err := tx.Commit(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if updatedIDs == nil {
		updatedIDs = []string{}
	}
	writeJSON(w, map[string]any{"ok": true, "ids": updatedIDs})
}

func (s *localDBService) handleSQLConsole(w http.ResponseWriter, r *http.Request, dbName string) {
	start := time.Now()
	db, err := s.openExistingDB(dbName)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	var req struct {
		SQL string `json:"sql"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	stmt := strings.TrimSpace(req.SQL)
	if stmt == "" {
		writeJSONError(w, http.StatusBadRequest, "SQL statement is empty")
		return
	}
	firstWord := strings.ToUpper(strings.Fields(stmt)[0])
	isQuery := firstWord == "SELECT" || firstWord == "WITH" || firstWord == "PRAGMA" || firstWord == "EXPLAIN"
	if isQuery {
		rows, err := db.Query(stmt)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		defer rows.Close()
		colNames, err := rows.Columns()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		data := make([]map[string]any, 0)
		truncated := false
		for rows.Next() {
			if len(data) >= ldbMaxSQLRows {
				truncated = true
				break
			}
			vals := make([]any, len(colNames))
			ptrs := make([]any, len(colNames))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			rec := make(map[string]any, len(colNames))
			for i, name := range colNames {
				switch v := vals[i].(type) {
				case []byte:
					if strings.Contains(strings.ToLower(name), "blob") {
						rec[name] = fmt.Sprintf("<BLOB %d bytes>", len(v))
					} else {
						rec[name] = string(v)
					}
				default:
					rec[name] = v
				}
			}
			data = append(data, rec)
		}
		writeJSON(w, map[string]any{
			"isQuery":   true,
			"columns":   colNames,
			"rows":      data,
			"truncated": truncated,
			"elapsedMs": time.Since(start).Milliseconds(),
		})
		return
	}
	res, err := db.Exec(stmt)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	aff, _ := res.RowsAffected()
	writeJSON(w, map[string]any{
		"isQuery":      false,
		"rowsAffected": aff,
		"elapsedMs":    time.Since(start).Milliseconds(),
	})
}

// LocalDBBulkImportSpec configures streaming import of external rows into a Local DB sheet.
type LocalDBBulkImportSpec struct {
	DBName      string          `json:"dbName"`
	TableName   string          `json:"tableName"`
	DisplayName string          `json:"displayName"`
	Mode        string          `json:"mode"` // create | append
	Columns     []LocalDBColumn `json:"columns"`
}

// LocalDBImportResult summarizes an external bulk import into Local DB.
type LocalDBImportResult struct {
	DBName       string `json:"dbName"`
	TableName    string `json:"tableName"`
	DisplayName  string `json:"displayName"`
	RowsImported int    `json:"rowsImported"`
	ElapsedMs    int64  `json:"elapsedMs"`
}

func (s *localDBService) importExternalRows(req LocalDBBulkImportSpec, stream func(emit func([]string) error) (int, error)) (LocalDBImportResult, error) {
	start := time.Now()
	dbName := strings.TrimSpace(strings.TrimSuffix(req.DBName, ".db"))
	if !isSafeDBName(dbName) {
		return LocalDBImportResult{}, errors.New("database name must use letters, digits, '-' or '_' (max 64 chars)")
	}
	db, err := s.openDB(dbName)
	if err != nil {
		return LocalDBImportResult{}, err
	}
	tx, err := db.Begin()
	if err != nil {
		return LocalDBImportResult{}, err
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "create"
	}
	var tableName, displayName string
	var cols []LocalDBColumn
	if mode == "append" {
		tableName = strings.TrimSpace(req.TableName)
		var exists int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM _ldb_tables WHERE name = ?`, tableName).Scan(&exists)
		if !isSafeSQLIdent(tableName) || exists == 0 {
			_ = tx.Rollback()
			return LocalDBImportResult{}, fmt.Errorf("target sheet %q not found", tableName)
		}
		_ = tx.QueryRow(`SELECT display_name FROM _ldb_tables WHERE name = ?`, tableName).Scan(&displayName)
		if err := ensureTableRowOrderTx(tx, tableName); err != nil {
			_ = tx.Rollback()
			return LocalDBImportResult{}, err
		}
		cols, err = loadTableColumnsTx(tx, tableName)
		if err != nil {
			_ = tx.Rollback()
			return LocalDBImportResult{}, err
		}
	} else {
		if len(req.Columns) == 0 {
			_ = tx.Rollback()
			return LocalDBImportResult{}, errors.New("no columns to save")
		}
		displayName = strings.TrimSpace(req.DisplayName)
		if displayName == "" {
			displayName = "Oracle_Result"
		}
		baseIdent := sanitizeIdent(displayName, "oracle_result")
		tableName = baseIdent
		for i := 2; i < 200; i++ {
			var n int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM _ldb_tables WHERE name = ?`, tableName).Scan(&n)
			if n == 0 {
				break
			}
			tableName = fmt.Sprintf("%s_%d", baseIdent, i)
		}
		cols, err = createTableTx(tx, tableName, displayName, req.Columns)
		if err != nil {
			_ = tx.Rollback()
			return LocalDBImportResult{}, err
		}
	}

	qt := quoteIdent(tableName)
	var maxOrd float64
	_ = tx.QueryRow("SELECT COALESCE(MAX(_row_order), 0) FROM " + qt).Scan(&maxOrd)
	colIdents := []string{"_row_order", "_created_at", "_updated_at"}
	ph := []string{"?", "?", "?"}
	for _, c := range cols {
		if c.Type == "image" {
			continue
		}
		colIdents = append(colIdents, quoteIdent(c.Name))
		ph = append(ph, "?")
	}
	insStmt, err := tx.Prepare(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qt, strings.Join(colIdents, ", "), strings.Join(ph, ", ")))
	if err != nil {
		_ = tx.Rollback()
		return LocalDBImportResult{}, err
	}
	defer insStmt.Close()

	now := time.Now().Format("2006-01-02 15:04:05")
	rowIdx := 0
	_, err = stream(func(vals []string) error {
		args := make([]any, 0, len(colIdents))
		args = append(args, maxOrd+float64(rowIdx+1)*1000.0, now, now)
		srcIdx := 0
		for _, c := range cols {
			if c.Type == "image" {
				continue
			}
			rawVal := ""
			if srcIdx < len(vals) {
				rawVal = vals[srcIdx]
			}
			args = append(args, coerceCellValue(c.Type, rawVal))
			srcIdx++
		}
		if _, eerr := insStmt.Exec(args...); eerr != nil {
			return eerr
		}
		rowIdx++
		return nil
	})
	if err != nil {
		_ = tx.Rollback()
		return LocalDBImportResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return LocalDBImportResult{}, err
	}
	applog.Info("LOCALDB", "Saved external query into %s.%s rows=%d elapsedMs=%d", dbName, tableName, rowIdx, time.Since(start).Milliseconds())
	return LocalDBImportResult{
		DBName:       dbName,
		TableName:    tableName,
		DisplayName:  displayName,
		RowsImported: rowIdx,
		ElapsedMs:    time.Since(start).Milliseconds(),
	}, nil
}

func mimeToExt(mimeType string) string {
	switch strings.ToLower(mimeType) {
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	default:
		return ".jpg"
	}
}
