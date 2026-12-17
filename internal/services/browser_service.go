package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"azursql/internal/oracle"
)

type ObjectItem struct {
	Owner      string `json:"owner"`
	ObjectName string `json:"objectName"`
	ObjectType string `json:"objectType"`
	Status     string `json:"status"`
}

type ColumnDetail struct {
	ColumnID   int    `json:"columnId"`
	ColumnName string `json:"columnName"`
	DataType   string `json:"dataType"`
	Nullable   bool   `json:"nullable"`
	IsPK       bool   `json:"isPk"`
	DataDefault string `json:"dataDefault"`
}

type IndexDetail struct {
	IndexName  string `json:"indexName"`
	Uniqueness string `json:"uniqueness"`
	Columns    string `json:"columns"`
	Status     string `json:"status"`
}

type ConstraintDetail struct {
	ConstraintName string `json:"constraintName"`
	ConstraintType string `json:"constraintType"`
	Columns        string `json:"columns"`
	SearchCond     string `json:"searchCond"`
	Status         string `json:"status"`
}

var allowedObjectTypes = map[string]string{
	"TABLES":         "TABLE",
	"TABLE":          "TABLE",
	"VIEWS":          "VIEW",
	"VIEW":           "VIEW",
	"PACKAGES":       "PACKAGE",
	"PACKAGE":        "PACKAGE",
	"PACKAGE BODIES": "PACKAGE BODY",
	"PACKAGE BODY":   "PACKAGE BODY",
	"PROCEDURES":     "PROCEDURE",
	"PROCEDURE":      "PROCEDURE",
	"FUNCTIONS":      "FUNCTION",
	"FUNCTION":       "FUNCTION",
	"TRIGGERS":       "TRIGGER",
	"TRIGGER":        "TRIGGER",
	"TYPES":          "TYPE",
	"TYPE":           "TYPE",
	"SEQUENCES":      "SEQUENCE",
	"SEQUENCE":       "SEQUENCE",
	"SYNONYMS":       "SYNONYM",
	"SYNONYM":        "SYNONYM",
	"INDEXES":        "INDEX",
	"INDEX":          "INDEX",
	"DB LINKS":       "DATABASE LINK",
	"DATABASE LINK":  "DATABASE LINK",
	"JOBS":           "JOB",
	"JOB":            "JOB",
}

var allowedDropTypes = map[string]bool{
	"TABLE":         true,
	"VIEW":          true,
	"PACKAGE":       true,
	"PACKAGE BODY":  true,
	"PROCEDURE":     true,
	"FUNCTION":      true,
	"TRIGGER":       true,
	"TYPE":          true,
	"SEQUENCE":      true,
	"SYNONYM":       true,
	"INDEX":         true,
	"DATABASE LINK": true,
}

var recompileSQLType = map[string]bool{
	"VIEW":         true,
	"PACKAGE":      true,
	"PACKAGE BODY": true,
	"PROCEDURE":    true,
	"FUNCTION":     true,
	"TRIGGER":      true,
	"TYPE":         true,
}

// BrowserService queries Oracle data dictionary views safely for Object Browser navigation.
type BrowserService struct {
	sessions    *oracle.SessionManager
	useDBAViews atomic.Bool
}

func NewBrowserService(sessions *oracle.SessionManager) *BrowserService {
	return &BrowserService{sessions: sessions}
}

func (b *BrowserService) SetUseDBAViews(enabled bool) {
	b.useDBAViews.Store(enabled)
}

func (b *BrowserService) queryWithDBAFallback(
	ctx context.Context,
	sess oracle.RawSession,
	dbaSQL string,
	allSQL string,
	args ...any,
) (*sql.Rows, error) {
	if b.useDBAViews.Load() {
		rows, err := sess.QueryContext(ctx, dbaSQL, args...)
		if err == nil {
			return rows, nil
		}
		if !strings.Contains(strings.ToUpper(err.Error()), "ORA-00942") {
			return nil, err
		}
	}
	return sess.QueryContext(ctx, allSQL, args...)
}

func (b *BrowserService) getSession(tabID string) (oracle.RawSession, error) {
	if tabID == "" {
		return nil, errors.New("tabId is required")
	}
	return b.sessions.GetSession(tabID)
}

func (b *BrowserService) ListOwners(ctx context.Context, tabID string) ([]string, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	rows, err := b.queryWithDBAFallback(
		ctx,
		sess,
		`SELECT username FROM dba_users ORDER BY username ASC`,
		`SELECT username FROM all_users ORDER BY username ASC`,
	)
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	owners := make([]string, 0, 32)
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		owners = append(owners, u)
	}
	return owners, rows.Err()
}

func normalizeOracleObjectType(t string) (string, bool) {
	norm, ok := allowedObjectTypes[strings.ToUpper(strings.TrimSpace(t))]
	return norm, ok
}

func (b *BrowserService) ListObjects(ctx context.Context, tabID, ownerScope, objectType, nameFilter string) ([]ObjectItem, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	normType, ok := normalizeOracleObjectType(objectType)
	if !ok {
		return nil, fmt.Errorf("unsupported object type %q", objectType)
	}

	scope := strings.ToUpper(strings.TrimSpace(ownerScope))
	if scope == "" {
		scope = "MY"
	}
	pat := buildLikePattern(nameFilter)

	var dbaQuery, allQuery string
	var args []any

	switch normType {
	case "DATABASE LINK":
		if scope == "MY" {
			allQuery = `SELECT USER AS owner, db_link AS object_name, 'DATABASE LINK' AS object_type, 'VALID' AS status
			              FROM user_db_links
			             WHERE UPPER(db_link) LIKE :1
			             ORDER BY db_link ASC`
			args = []any{pat}
		} else if scope == "ALL" {
			dbaQuery = `SELECT owner, db_link AS object_name, 'DATABASE LINK' AS object_type, 'VALID' AS status
			              FROM dba_db_links
			             WHERE UPPER(db_link) LIKE :1
			             ORDER BY owner ASC, db_link ASC`
			allQuery = `SELECT owner, db_link AS object_name, 'DATABASE LINK' AS object_type, 'VALID' AS status
			              FROM all_db_links
			             WHERE UPPER(db_link) LIKE :1
			             ORDER BY owner ASC, db_link ASC`
			args = []any{pat}
		} else {
			dbaQuery = `SELECT owner, db_link AS object_name, 'DATABASE LINK' AS object_type, 'VALID' AS status
			              FROM dba_db_links
			             WHERE owner = :1 AND UPPER(db_link) LIKE :2
			             ORDER BY db_link ASC`
			allQuery = `SELECT owner, db_link AS object_name, 'DATABASE LINK' AS object_type, 'VALID' AS status
			              FROM all_db_links
			             WHERE owner = :1 AND UPPER(db_link) LIKE :2
			             ORDER BY db_link ASC`
			args = []any{scope, pat}
		}
	case "JOB":
		if scope == "MY" {
			allQuery = `SELECT USER AS owner, job_name AS object_name, 'JOB' AS object_type, state AS status
			              FROM user_scheduler_jobs
			             WHERE UPPER(job_name) LIKE :1
			             ORDER BY job_name ASC`
			args = []any{pat}
		} else if scope == "ALL" {
			dbaQuery = `SELECT owner, job_name AS object_name, 'JOB' AS object_type, state AS status
			              FROM dba_scheduler_jobs
			             WHERE UPPER(job_name) LIKE :1
			             ORDER BY owner ASC, job_name ASC`
			allQuery = `SELECT owner, job_name AS object_name, 'JOB' AS object_type, state AS status
			              FROM all_scheduler_jobs
			             WHERE UPPER(job_name) LIKE :1
			             ORDER BY owner ASC, job_name ASC`
			args = []any{pat}
		} else {
			dbaQuery = `SELECT owner, job_name AS object_name, 'JOB' AS object_type, state AS status
			              FROM dba_scheduler_jobs
			             WHERE owner = :1 AND UPPER(job_name) LIKE :2
			             ORDER BY job_name ASC`
			allQuery = `SELECT owner, job_name AS object_name, 'JOB' AS object_type, state AS status
			              FROM all_scheduler_jobs
			             WHERE owner = :1 AND UPPER(job_name) LIKE :2
			             ORDER BY job_name ASC`
			args = []any{scope, pat}
		}
	default:
		if scope == "MY" {
			allQuery = `SELECT USER AS owner, object_name, object_type, status
			              FROM user_objects
			             WHERE object_type = :1
			               AND object_name NOT LIKE 'BIN$%'
			               AND UPPER(object_name) LIKE :2
			             ORDER BY object_name ASC`
			args = []any{normType, pat}
		} else if scope == "ALL" {
			dbaQuery = `SELECT owner, object_name, object_type, status
			              FROM dba_objects
			             WHERE object_type = :1
			               AND object_name NOT LIKE 'BIN$%'
			               AND UPPER(object_name) LIKE :2
			             ORDER BY owner ASC, object_name ASC`
			allQuery = `SELECT owner, object_name, object_type, status
			              FROM all_objects
			             WHERE object_type = :1
			               AND object_name NOT LIKE 'BIN$%'
			               AND UPPER(object_name) LIKE :2
			             ORDER BY owner ASC, object_name ASC`
			args = []any{normType, pat}
		} else {
			dbaQuery = `SELECT owner, object_name, object_type, status
			              FROM dba_objects
			             WHERE owner = :1
			               AND object_type = :2
			               AND object_name NOT LIKE 'BIN$%'
			               AND UPPER(object_name) LIKE :3
			             ORDER BY object_name ASC`
			allQuery = `SELECT owner, object_name, object_type, status
			              FROM all_objects
			             WHERE owner = :1
			               AND object_type = :2
			               AND object_name NOT LIKE 'BIN$%'
			               AND UPPER(object_name) LIKE :3
			             ORDER BY object_name ASC`
			args = []any{scope, normType, pat}
		}
	}

	var rows *sql.Rows
	if dbaQuery != "" {
		rows, err = b.queryWithDBAFallback(ctx, sess, dbaQuery, allQuery, args...)
	} else {
		rows, err = sess.QueryContext(ctx, allQuery, args...)
	}
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]ObjectItem, 0, 64)
	for rows.Next() {
		var it ObjectItem
		if err := rows.Scan(&it.Owner, &it.ObjectName, &it.ObjectType, &it.Status); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (b *BrowserService) ListTableColumns(ctx context.Context, tabID, owner, tableName string) ([]ColumnDetail, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	query := `
		SELECT c.column_id,
		       c.column_name,
		       c.data_type ||
		       CASE
		         WHEN c.data_type IN ('VARCHAR2','NVARCHAR2','CHAR','NCHAR','RAW') THEN '(' || c.char_length || ')'
		         WHEN c.data_type = 'NUMBER' AND c.data_precision IS NOT NULL THEN '(' || c.data_precision || CASE WHEN NVL(c.data_scale,0) > 0 THEN ',' || c.data_scale ELSE '' END || ')'
		         ELSE ''
		       END AS formatted_type,
		       CASE WHEN c.nullable = 'Y' THEN 1 ELSE 0 END AS is_nullable,
		       CASE WHEN EXISTS (
		         SELECT 1 FROM all_constraints ac
		         JOIN all_cons_columns acc ON ac.owner = acc.owner AND ac.constraint_name = acc.constraint_name
		         WHERE ac.owner = c.owner AND ac.table_name = c.table_name
		           AND ac.constraint_type = 'P' AND acc.column_name = c.column_name
		       ) THEN 1 ELSE 0 END AS is_pk,
		       c.data_default
		  FROM all_tab_columns c
		 WHERE c.owner = :1 AND c.table_name = :2
		 ORDER BY c.column_id ASC`
	rows, err := sess.QueryContext(ctx, query, strings.ToUpper(strings.TrimSpace(owner)), strings.ToUpper(strings.TrimSpace(tableName)))
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]ColumnDetail, 0, 32)
	for rows.Next() {
		var c ColumnDetail
		var nulInt, pkInt int
		var defNull sql.NullString
		if err := rows.Scan(&c.ColumnID, &c.ColumnName, &c.DataType, &nulInt, &pkInt, &defNull); err != nil {
			return nil, err
		}
		c.Nullable = nulInt != 0
		c.IsPK = pkInt != 0
		if defNull.Valid {
			c.DataDefault = strings.TrimSpace(defNull.String)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (b *BrowserService) ListTableIndexes(ctx context.Context, tabID, owner, tableName string) ([]IndexDetail, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	query := `
		SELECT i.index_name,
		       i.uniqueness,
		       LISTAGG(ic.column_name, ', ') WITHIN GROUP (ORDER BY ic.column_position) AS cols,
		       i.status
		  FROM all_indexes i
		  LEFT JOIN all_ind_columns ic ON i.owner = ic.index_owner AND i.index_name = ic.index_name
		 WHERE i.table_owner = :1 AND i.table_name = :2
		 GROUP BY i.index_name, i.uniqueness, i.status
		 ORDER BY i.index_name ASC`
	rows, err := sess.QueryContext(ctx, query, strings.ToUpper(strings.TrimSpace(owner)), strings.ToUpper(strings.TrimSpace(tableName)))
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]IndexDetail, 0)
	for rows.Next() {
		var d IndexDetail
		var colsNull sql.NullString
		if err := rows.Scan(&d.IndexName, &d.Uniqueness, &colsNull, &d.Status); err != nil {
			return nil, err
		}
		if colsNull.Valid {
			d.Columns = colsNull.String
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (b *BrowserService) ListTableConstraints(ctx context.Context, tabID, owner, tableName string) ([]ConstraintDetail, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	query := `
		SELECT c.constraint_name,
		       c.constraint_type,
		       LISTAGG(cc.column_name, ', ') WITHIN GROUP (ORDER BY cc.position) AS cols,
		       c.search_condition_vc,
		       c.status
		  FROM all_constraints c
		  LEFT JOIN all_cons_columns cc ON c.owner = cc.owner AND c.constraint_name = cc.constraint_name
		 WHERE c.owner = :1 AND c.table_name = :2
		 GROUP BY c.constraint_name, c.constraint_type, c.search_condition_vc, c.status
		 ORDER BY c.constraint_type ASC, c.constraint_name ASC`
	rows, err := sess.QueryContext(ctx, query, strings.ToUpper(strings.TrimSpace(owner)), strings.ToUpper(strings.TrimSpace(tableName)))
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]ConstraintDetail, 0)
	for rows.Next() {
		var d ConstraintDetail
		var colsNull, condNull sql.NullString
		if err := rows.Scan(&d.ConstraintName, &d.ConstraintType, &colsNull, &condNull, &d.Status); err != nil {
			return nil, err
		}
		if colsNull.Valid {
			d.Columns = colsNull.String
		}
		if condNull.Valid {
			d.SearchCond = condNull.String
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (b *BrowserService) ListTableTriggers(ctx context.Context, tabID, owner, tableName string) ([]ObjectItem, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	query := `
		SELECT owner, trigger_name, 'TRIGGER' AS object_type, status
		  FROM all_triggers
		 WHERE table_owner = :1 AND table_name = :2
		 ORDER BY trigger_name ASC`
	rows, err := sess.QueryContext(ctx, query, strings.ToUpper(strings.TrimSpace(owner)), strings.ToUpper(strings.TrimSpace(tableName)))
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]ObjectItem, 0)
	for rows.Next() {
		var it ObjectItem
		if err := rows.Scan(&it.Owner, &it.ObjectName, &it.ObjectType, &it.Status); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (b *BrowserService) ListReferences(ctx context.Context, tabID, owner, objectName string) ([]ObjectItem, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	query := `
		SELECT d.owner, d.name, d.type, NVL(o.status, 'VALID')
		  FROM all_dependencies d
		  LEFT JOIN all_objects o ON o.owner = d.owner AND o.object_name = d.name AND o.object_type = d.type
		 WHERE d.referenced_owner = :1 AND d.referenced_name = :2
		 ORDER BY d.type ASC, d.owner ASC, d.name ASC`
	rows, err := sess.QueryContext(ctx, query, strings.ToUpper(strings.TrimSpace(owner)), strings.ToUpper(strings.TrimSpace(objectName)))
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]ObjectItem, 0)
	for rows.Next() {
		var it ObjectItem
		if err := rows.Scan(&it.Owner, &it.ObjectName, &it.ObjectType, &it.Status); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (b *BrowserService) GetObjectDDL(ctx context.Context, tabID, owner, objectType, objectName string) (string, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return "", err
	}
	normType, ok := normalizeOracleObjectType(objectType)
	if !ok {
		return "", fmt.Errorf("unsupported object type %q", objectType)
	}
	metaType := strings.ReplaceAll(normType, " ", "_")
	if normType == "PACKAGE" {
		metaType = "PACKAGE_SPEC"
	} else if normType == "DATABASE LINK" {
		metaType = "DB_LINK"
	}

	own := strings.ToUpper(strings.TrimSpace(owner))
	name := strings.ToUpper(strings.TrimSpace(objectName))

	rows, err := sess.QueryContext(ctx, `SELECT DBMS_METADATA.GET_DDL(:1, :2, :3) FROM DUAL`, metaType, name, own)
	if err == nil {
		defer rows.Close()
		if rows.Next() {
			var ddl sql.NullString
			if scanErr := rows.Scan(&ddl); scanErr == nil && ddl.Valid && strings.TrimSpace(ddl.String) != "" {
				return strings.TrimSpace(ddl.String), nil
			}
		}
	}

	// Fallback to ALL_SOURCE for PL/SQL objects if user lacks DBMS_METADATA privileges on schema
	srcRows, srcErr := sess.QueryContext(ctx,
		`SELECT text FROM all_source WHERE owner = :1 AND type = :2 AND name = :3 ORDER BY line ASC`,
		own, normType, name)
	if srcErr != nil {
		if err != nil {
			b.sessions.HandleError(tabID, err)
			return "", err
		}
		return "", srcErr
	}
	defer srcRows.Close()

	var sb strings.Builder
	for srcRows.Next() {
		var ln string
		if err := srcRows.Scan(&ln); err != nil {
			return "", err
		}
		sb.WriteString(ln)
	}
	if sb.Len() == 0 {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("no DDL found for %s %s.%s", normType, own, name)
	}
	return "CREATE OR REPLACE " + sb.String(), srcRows.Err()
}

func (b *BrowserService) RecompileObject(ctx context.Context, tabID, owner, objectType, objectName string) (string, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return "", err
	}
	normType, ok := normalizeOracleObjectType(objectType)
	if !ok || !recompileSQLType[normType] {
		return "", fmt.Errorf("object type %q cannot be recompiled", objectType)
	}
	target := quoteQualifiedIdent(strings.ToUpper(strings.TrimSpace(owner)), strings.ToUpper(strings.TrimSpace(objectName)))

	var sqlStmt string
	if normType == "PACKAGE BODY" {
		sqlStmt = fmt.Sprintf("ALTER PACKAGE %s COMPILE BODY", target)
	} else {
		sqlStmt = fmt.Sprintf("ALTER %s %s COMPILE", normType, target)
	}
	if _, err := sess.ExecContext(ctx, sqlStmt); err != nil {
		b.sessions.HandleError(tabID, err)
		return "", err
	}
	return fmt.Sprintf("Recompiled %s %s", normType, target), nil
}

func (b *BrowserService) DropObject(ctx context.Context, tabID, owner, objectType, objectName string) error {
	sess, err := b.getSession(tabID)
	if err != nil {
		return err
	}
	normType, ok := normalizeOracleObjectType(objectType)
	if !ok || !allowedDropTypes[normType] {
		return fmt.Errorf("dropping object type %q is not allowed", objectType)
	}
	target := quoteQualifiedIdent(strings.ToUpper(strings.TrimSpace(owner)), strings.ToUpper(strings.TrimSpace(objectName)))
	stmt := fmt.Sprintf("DROP %s %s", normType, target)
	if _, err := sess.ExecContext(ctx, stmt); err != nil {
		b.sessions.HandleError(tabID, err)
		return err
	}
	return nil
}

func buildLikePattern(filter string) string {
	f := strings.ToUpper(strings.TrimSpace(filter))
	if f == "" {
		return "%"
	}
	if strings.ContainsAny(f, "%_") {
		return f
	}
	return "%" + f + "%"
}
