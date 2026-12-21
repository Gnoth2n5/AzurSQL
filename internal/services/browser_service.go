package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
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
	ColumnID    int    `json:"columnId"`
	ColumnName  string `json:"columnName"`
	DataType    string `json:"dataType"`
	Nullable    bool   `json:"nullable"`
	IsPK        bool   `json:"isPk"`
	DataDefault string `json:"dataDefault"`
	Comments    string `json:"comments,omitempty"`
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
	"VIEWS":             "VIEW",
	"VIEW":              "VIEW",
	"MATERIALIZED VIEW": "MATERIALIZED VIEW",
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
	own := strings.ToUpper(strings.TrimSpace(owner))
	tbl := strings.ToUpper(strings.TrimSpace(tableName))
	rows, err := b.queryWithDBAFallback(
		ctx, sess,
		buildTableColumnsSQL("dba", "", true), buildTableColumnsSQL("all", "", true),
		sql.NullString{String: own, Valid: own != ""}, tbl,
	)
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	out := make([]ColumnDetail, 0, 32)
	for rows.Next() {
		var c ColumnDetail
		var discardOwner, discardTable string
		var nulInt, pkInt int
		var defNull, cmtNull sql.NullString
		if err := rows.Scan(&c.ColumnID, &discardOwner, &discardTable, &c.ColumnName, &c.DataType, &nulInt, &pkInt, &cmtNull, &defNull); err != nil {
			return nil, err
		}
		c.Nullable = nulInt != 0
		c.IsPK = pkInt != 0
		if defNull.Valid {
			c.DataDefault = strings.TrimSpace(defNull.String)
		}
		if cmtNull.Valid {
			c.Comments = strings.TrimSpace(cmtNull.String)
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
	buildQuery := func(prefix string) string {
		return fmt.Sprintf(`
			SELECT i.index_name,
			       i.uniqueness,
			       LISTAGG(ic.column_name, ', ') WITHIN GROUP (ORDER BY ic.column_position) AS cols,
			       i.status
			  FROM %s_indexes i
			  LEFT JOIN %s_ind_columns ic ON i.owner = ic.index_owner AND i.index_name = ic.index_name
			 WHERE i.table_owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')) AND i.table_name = :2
			 GROUP BY i.index_name, i.uniqueness, i.status
			 ORDER BY i.index_name ASC`, prefix, prefix)
	}
	own := strings.ToUpper(strings.TrimSpace(owner))
	tbl := strings.ToUpper(strings.TrimSpace(tableName))
	rows, err := b.queryWithDBAFallback(
		ctx, sess,
		buildQuery("dba"), buildQuery("all"),
		sql.NullString{String: own, Valid: own != ""}, tbl,
	)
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
	buildQuery := func(prefix string, withSearchCond bool) string {
		condSel := "c.search_condition_vc"
		condGroup := ", c.search_condition_vc"
		if !withSearchCond {
			condSel = "'' AS search_condition_vc"
			condGroup = ""
		}
		return fmt.Sprintf(`
			SELECT c.constraint_name,
			       c.constraint_type,
			       LISTAGG(cc.column_name, ', ') WITHIN GROUP (ORDER BY cc.position) AS cols,
			       %s,
			       c.status
			  FROM %s_constraints c
			  LEFT JOIN %s_cons_columns cc ON c.owner = cc.owner AND c.constraint_name = cc.constraint_name
			 WHERE c.owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')) AND c.table_name = :2
			 GROUP BY c.constraint_name, c.constraint_type%s, c.status
			 ORDER BY c.constraint_type ASC, c.constraint_name ASC`, condSel, prefix, prefix, condGroup)
	}
	own := strings.ToUpper(strings.TrimSpace(owner))
	tbl := strings.ToUpper(strings.TrimSpace(tableName))
	ownerBind := sql.NullString{String: own, Valid: own != ""}
	rows, err := b.queryWithDBAFallback(ctx, sess, buildQuery("dba", true), buildQuery("all", true), ownerBind, tbl)
	if err != nil && strings.Contains(strings.ToUpper(err.Error()), "ORA-00904") {
		rows, err = b.queryWithDBAFallback(ctx, sess, buildQuery("dba", false), buildQuery("all", false), ownerBind, tbl)
	}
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

	configureMetadataTransform(ctx, sess, metaType)

	rows, err := sess.QueryContext(ctx, `SELECT DBMS_METADATA.GET_DDL(:1, :2, :3) FROM DUAL`, metaType, name, own)
	if err == nil {
		var ddl sql.NullString
		hasDDL := rows.Next() && rows.Scan(&ddl) == nil && ddl.Valid && strings.TrimSpace(ddl.String) != ""
		_ = rows.Close()
		if hasDDL {
			return b.appendDependentDDL(ctx, sess, own, normType, name, strings.TrimSpace(ddl.String)), nil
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

	var sb strings.Builder
	for srcRows.Next() {
		var ln string
		if scanErr := srcRows.Scan(&ln); scanErr != nil {
			_ = srcRows.Close()
			return "", scanErr
		}
		sb.WriteString(ln)
	}
	srcRowsErr := srcRows.Err()
	_ = srcRows.Close()
	if sb.Len() == 0 {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("no DDL found for %s %s.%s", normType, own, name)
	}
	if srcRowsErr != nil {
		return "", srcRowsErr
	}
	base := strings.TrimSpace("CREATE OR REPLACE " + sb.String())
	return b.appendDependentDDL(ctx, sess, own, normType, name, base), nil
}

var reSimpleOracleIdent = regexp.MustCompile(`^[A-Z][A-Z0-9_$#]*$`)

func sqlQuoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func formatOracleIdent(id string) string {
	u := strings.ToUpper(strings.TrimSpace(id))
	if u == "PUBLIC" || reSimpleOracleIdent.MatchString(u) {
		return u
	}
	return `"` + strings.ReplaceAll(strings.TrimSpace(id), `"`, `""`) + `"`
}

func configureMetadataTransform(ctx context.Context, sess oracle.RawSession, metaType string) {
	var sb strings.Builder
	sb.WriteString("BEGIN\n")
	sb.WriteString("  DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'DEFAULT');\n")
	sb.WriteString("  DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'PRETTY', TRUE);\n")
	sb.WriteString("  DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'SQLTERMINATOR', TRUE);\n")
	if metaType == "TABLE" {
		sb.WriteString("  DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'STORAGE', FALSE);\n")
		sb.WriteString("  DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'CONSTRAINTS_AS_ALTER', TRUE);\n")
	} else if metaType == "INDEX" || metaType == "MATERIALIZED_VIEW" {
		sb.WriteString("  DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'STORAGE', FALSE);\n")
	}
	sb.WriteString("END;")
	_, _ = sess.ExecContext(ctx, sb.String())
}

func isPLSQLObjectType(normType string) bool {
	switch normType {
	case "PACKAGE", "PACKAGE BODY", "PROCEDURE", "FUNCTION", "TRIGGER", "TYPE", "TYPE BODY":
		return true
	}
	return false
}

func (b *BrowserService) appendDependentDDL(
	ctx context.Context,
	sess oracle.RawSession,
	owner, normType, name, baseDDL string,
) string {
	target := quoteQualifiedIdent(owner, name)
	ownerBind := sql.NullString{String: owner, Valid: owner != ""}
	var extra strings.Builder

	// 1. Table/view and column comments (best-effort)
	if normType == "TABLE" || normType == "VIEW" || normType == "MATERIALIZED VIEW" {
		if rows, err := b.queryWithDBAFallback(
			ctx, sess,
			`SELECT comments FROM dba_tab_comments WHERE owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')) AND table_name = :2 AND comments IS NOT NULL`,
			`SELECT comments FROM all_tab_comments WHERE owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')) AND table_name = :2 AND comments IS NOT NULL`,
			ownerBind, name,
		); err == nil {
			var tblCmt sql.NullString
			if rows.Next() && rows.Scan(&tblCmt) == nil && tblCmt.Valid && tblCmt.String != "" {
				extra.WriteString("\n-- Add comments to the table\n")
				extra.WriteString("COMMENT ON TABLE ")
				extra.WriteString(target)
				extra.WriteString(" IS ")
				extra.WriteString(sqlQuoteLiteral(tblCmt.String))
				extra.WriteString(";\n")
			}
			_ = rows.Close()
		}

		if rows, err := b.queryWithDBAFallback(
			ctx, sess,
			`SELECT cc.column_name, cc.comments
			   FROM dba_col_comments cc
			   LEFT JOIN dba_tab_columns tc
			     ON tc.owner = cc.owner AND tc.table_name = cc.table_name AND tc.column_name = cc.column_name
			  WHERE cc.owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
			    AND cc.table_name = :2
			    AND cc.comments IS NOT NULL
			  ORDER BY COALESCE(tc.column_id, 999999), cc.column_name ASC`,
			`SELECT cc.column_name, cc.comments
			   FROM all_col_comments cc
			   LEFT JOIN all_tab_columns tc
			     ON tc.owner = cc.owner AND tc.table_name = cc.table_name AND tc.column_name = cc.column_name
			  WHERE cc.owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
			    AND cc.table_name = :2
			    AND cc.comments IS NOT NULL
			  ORDER BY COALESCE(tc.column_id, 999999), cc.column_name ASC`,
			ownerBind, name,
		); err == nil {
			wroteHdr := false
			for rows.Next() {
				var colName string
				var colCmt sql.NullString
				if rows.Scan(&colName, &colCmt) == nil && colCmt.Valid && colCmt.String != "" {
					if !wroteHdr {
						extra.WriteString("\n-- Add comments to the columns\n")
						wroteHdr = true
					}
					quotedCol := `"` + strings.ReplaceAll(strings.TrimSpace(colName), `"`, `""`) + `"`
					extra.WriteString("COMMENT ON COLUMN ")
					extra.WriteString(target)
					extra.WriteString(".")
					extra.WriteString(quotedCol)
					extra.WriteString(" IS ")
					extra.WriteString(sqlQuoteLiteral(colCmt.String))
					extra.WriteString(";\n")
				}
			}
			_ = rows.Close()
		}
	}

	// 1b. Standalone indexes (excluding PK/UK constraint backing indexes and LOB indexes; best-effort)
	if normType == "TABLE" || normType == "MATERIALIZED VIEW" {
		type idxCol struct {
			pos  int
			name string
			desc bool
		}
		type idxDef struct {
			owner      string
			name       string
			uniqueness string
			idxType    string
			tablespace string
			cols       []idxCol
		}
		type idxKey struct {
			owner string
			name  string
		}
		var idxOrder []idxKey
		idxMap := make(map[idxKey]*idxDef)
		hasFuncBased := false

		if rows, err := b.queryWithDBAFallback(
			ctx, sess,
			`SELECT i.owner, i.index_name, i.uniqueness, i.index_type, i.tablespace_name,
			        ic.column_name, ic.descend, ic.column_position
			   FROM dba_indexes i
			   JOIN dba_ind_columns ic
			     ON ic.index_owner = i.owner AND ic.index_name = i.index_name
			  WHERE i.table_owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
			    AND i.table_name = :2
			    AND i.index_type <> 'LOB'
			    AND NOT EXISTS (
			      SELECT 1 FROM dba_constraints c
			       WHERE c.owner = i.table_owner AND c.table_name = i.table_name
			         AND c.index_name = i.index_name AND c.constraint_type IN ('P', 'U')
			    )
			  ORDER BY i.owner ASC, i.index_name ASC, ic.column_position ASC`,
			`SELECT i.owner, i.index_name, i.uniqueness, i.index_type, i.tablespace_name,
			        ic.column_name, ic.descend, ic.column_position
			   FROM all_indexes i
			   JOIN all_ind_columns ic
			     ON ic.index_owner = i.owner AND ic.index_name = i.index_name
			  WHERE i.table_owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
			    AND i.table_name = :2
			    AND i.index_type <> 'LOB'
			    AND NOT EXISTS (
			      SELECT 1 FROM all_constraints c
			       WHERE c.owner = i.table_owner AND c.table_name = i.table_name
			         AND c.index_name = i.index_name AND c.constraint_type IN ('P', 'U')
			    )
			  ORDER BY i.owner ASC, i.index_name ASC, ic.column_position ASC`,
			ownerBind, name,
		); err == nil {
			for rows.Next() {
				var iOwn, iName, uniq, iType, colName string
				var tsNull, descNull sql.NullString
				var colPos int
				if rows.Scan(&iOwn, &iName, &uniq, &iType, &tsNull, &colName, &descNull, &colPos) != nil {
					continue
				}
				iOwn = strings.TrimSpace(iOwn)
				iName = strings.TrimSpace(iName)
				if iName == "" {
					continue
				}
				k := idxKey{owner: iOwn, name: iName}
				def, exists := idxMap[k]
				if !exists {
					def = &idxDef{
						owner:      iOwn,
						name:       iName,
						uniqueness: strings.ToUpper(strings.TrimSpace(uniq)),
						idxType:    strings.ToUpper(strings.TrimSpace(iType)),
						tablespace: strings.TrimSpace(tsNull.String),
					}
					idxMap[k] = def
					idxOrder = append(idxOrder, k)
					if strings.Contains(def.idxType, "FUNCTION-BASED") {
						hasFuncBased = true
					}
				}
				def.cols = append(def.cols, idxCol{
					pos:  colPos,
					name: strings.TrimSpace(colName),
					desc: strings.EqualFold(strings.TrimSpace(descNull.String), "DESC"),
				})
			}
			_ = rows.Close()
		}

		// Resolve function-based index expressions before emitting DDL (single-conn safe: prior rows already closed).
		if hasFuncBased {
			if expRows, err := b.queryWithDBAFallback(
				ctx, sess,
				`SELECT index_owner, index_name, column_position, column_expression
				   FROM dba_ind_expressions
				  WHERE table_owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
				    AND table_name = :2`,
				`SELECT index_owner, index_name, column_position, column_expression
				   FROM all_ind_expressions
				  WHERE table_owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
				    AND table_name = :2`,
				ownerBind, name,
			); err == nil {
				for expRows.Next() {
					var iOwn, iName string
					var colPos int
					var exprNull sql.NullString
					if expRows.Scan(&iOwn, &iName, &colPos, &exprNull) != nil || !exprNull.Valid {
						continue
					}
					expr := strings.TrimSpace(exprNull.String)
					if expr == "" {
						continue
					}
					if def, ok := idxMap[idxKey{owner: strings.TrimSpace(iOwn), name: strings.TrimSpace(iName)}]; ok {
						for ci := range def.cols {
							if def.cols[ci].pos == colPos {
								def.cols[ci].name = expr
							}
						}
					}
				}
				_ = expRows.Close()
			}
		}

		if len(idxOrder) > 0 {
			extra.WriteString("\n-- Create/Recreate indexes\n")
			for _, k := range idxOrder {
				def := idxMap[k]
				if len(def.cols) == 0 {
					continue
				}
				switch {
				case strings.Contains(def.idxType, "BITMAP"):
					extra.WriteString("CREATE BITMAP INDEX ")
				case def.uniqueness == "UNIQUE":
					extra.WriteString("CREATE UNIQUE INDEX ")
				default:
					extra.WriteString("CREATE INDEX ")
				}
				extra.WriteString(quoteQualifiedIdent(def.owner, def.name))
				extra.WriteString(" ON ")
				extra.WriteString(target)
				extra.WriteString(" (")
				for ci, c := range def.cols {
					if ci > 0 {
						extra.WriteString(", ")
					}
					extra.WriteString(formatOracleIdent(c.name))
					if c.desc {
						extra.WriteString(" DESC")
					}
				}
				extra.WriteString(")")
				if def.tablespace != "" {
					extra.WriteString(" TABLESPACE ")
					extra.WriteString(formatOracleIdent(def.tablespace))
				}
				extra.WriteString(";\n")
			}
		}
	}

	// 2. Object privileges / GRANTs (best-effort)
	if normType != "INDEX" && normType != "TRIGGER" && normType != "DATABASE LINK" {
		if rows, err := b.queryWithDBAFallback(
			ctx, sess,
			`SELECT grantee, privilege, grantable
			   FROM dba_tab_privs
			  WHERE owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
			    AND table_name = :2
			  ORDER BY grantee ASC, privilege ASC`,
			`SELECT grantee, privilege, grantable
			   FROM all_tab_privs
			  WHERE table_schema = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'))
			    AND table_name = :2
			  ORDER BY grantee ASC, privilege ASC`,
			ownerBind, name,
		); err == nil {
			type grantKey struct {
				grantee   string
				grantable bool
			}
			var order []grantKey
			grouped := make(map[grantKey][]string)
			for rows.Next() {
				var grantee, priv string
				var grantable sql.NullString
				if rows.Scan(&grantee, &priv, &grantable) == nil {
					g := strings.TrimSpace(grantee)
					p := strings.ToUpper(strings.TrimSpace(priv))
					if g == "" || p == "" {
						continue
					}
					key := grantKey{grantee: g, grantable: strings.EqualFold(strings.TrimSpace(grantable.String), "YES")}
					if _, exists := grouped[key]; !exists {
						order = append(order, key)
					}
					grouped[key] = append(grouped[key], p)
				}
			}
			_ = rows.Close()

			if len(order) > 0 {
				extra.WriteString("\n-- Grant/Revoke object privileges\n")
				for _, k := range order {
					extra.WriteString("GRANT ")
					extra.WriteString(strings.Join(grouped[k], ", "))
					extra.WriteString(" ON ")
					extra.WriteString(target)
					extra.WriteString(" TO ")
					extra.WriteString(formatOracleIdent(k.grantee))
					if k.grantable {
						extra.WriteString(" WITH GRANT OPTION")
					}
					extra.WriteString(";\n")
				}
			}
		}
	}

	if extra.Len() == 0 {
		return baseDDL
	}

	trimmed := strings.TrimRight(baseDDL, " \t\r\n")
	if isPLSQLObjectType(normType) {
		if !strings.HasSuffix(trimmed, "/") {
			trimmed += "\n/"
		}
	} else if !strings.HasSuffix(trimmed, ";") {
		trimmed += ";"
	}
	return trimmed + "\n" + strings.TrimRight(extra.String(), "\n")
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

// ResolveObject looks up an Oracle object ([owner.]name) via USER_OBJECTS / ALL_OBJECTS / ALL_SYNONYMS
// for editor Ctrl+Click navigation, returning the underlying target (unwrapping synonyms).
func (b *BrowserService) ResolveObject(ctx context.Context, tabID, owner, name string) (ObjectItem, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return ObjectItem{}, err
	}
	own := strings.ToUpper(strings.Trim(strings.TrimSpace(owner), `"`))
	obj := strings.ToUpper(strings.Trim(strings.TrimSpace(name), `"`))
	if obj == "" {
		return ObjectItem{}, errors.New("object name is required")
	}

	lookup := func(o, n string) (ObjectItem, bool) {
		const q = `SELECT owner, object_name, object_type, status
		       FROM all_objects
		      WHERE object_name = :1
		        AND owner = NVL(:2, owner)
		        AND object_type IN ('TABLE','VIEW','MATERIALIZED VIEW','PACKAGE','PACKAGE BODY','PROCEDURE','FUNCTION','TRIGGER','TYPE','TYPE BODY','SEQUENCE','SYNONYM')
		      ORDER BY
		        CASE WHEN owner = USER THEN 0 WHEN owner NOT IN ('SYS','SYSTEM','PUBLIC') THEN 1 ELSE 2 END,
		        CASE object_type
		          WHEN 'TABLE' THEN 0 WHEN 'VIEW' THEN 1 WHEN 'PACKAGE' THEN 2
		          WHEN 'PROCEDURE' THEN 3 WHEN 'FUNCTION' THEN 4 WHEN 'TRIGGER' THEN 5
		          WHEN 'TYPE' THEN 6 WHEN 'SEQUENCE' THEN 7 WHEN 'SYNONYM' THEN 9 ELSE 8
		        END,
		        owner ASC`
		rows, qErr := sess.QueryContext(ctx, q, n, sql.NullString{String: o, Valid: o != ""})
		if qErr != nil {
			return ObjectItem{}, false
		}
		defer rows.Close()
		if rows.Next() {
			var it ObjectItem
			if rows.Scan(&it.Owner, &it.ObjectName, &it.ObjectType, &it.Status) == nil {
				return it, true
			}
		}
		return ObjectItem{}, false
	}

	// Follow up to 2 synonym hops cleanly
	curOwner, curName := own, obj
	for hop := 0; hop < 3; hop++ {
		if item, found := lookup(curOwner, curName); found {
			if item.ObjectType != "SYNONYM" {
				return item, nil
			}
		}
		ownerBind := sql.NullString{String: curOwner, Valid: curOwner != ""}
		synRows, _ := sess.QueryContext(ctx, `
			SELECT table_owner, table_name
			  FROM all_synonyms
			 WHERE synonym_name = :1
			   AND (owner = :2 OR (:3 IS NULL AND owner IN (USER, 'PUBLIC')))
			 ORDER BY CASE WHEN owner = USER THEN 0 ELSE 1 END`,
			curName, ownerBind, ownerBind,
		)
		if synRows == nil {
			break
		}
		var nextOwner, nextName sql.NullString
		moved := synRows.Next() && synRows.Scan(&nextOwner, &nextName) == nil
		_ = synRows.Close()
		if !moved || strings.TrimSpace(nextName.String) == "" {
			break
		}
		curOwner = strings.ToUpper(strings.TrimSpace(nextOwner.String))
		curName = strings.ToUpper(strings.TrimSpace(nextName.String))
	}

	return ObjectItem{}, fmt.Errorf("object %s not found or inaccessible", strings.TrimPrefix(own+"."+obj, "."))
}

// GetTableComment fetches the table/view comment from ALL_TAB_COMMENTS.
func (b *BrowserService) GetTableComment(ctx context.Context, tabID, owner, tableName string) (string, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return "", err
	}
	rows, err := sess.QueryContext(ctx,
		`SELECT comments FROM all_tab_comments WHERE owner = :1 AND table_name = :2`,
		strings.ToUpper(strings.TrimSpace(owner)),
		strings.ToUpper(strings.TrimSpace(tableName)),
	)
	if err != nil {
		b.sessions.HandleError(tabID, err)
		return "", err
	}
	defer rows.Close()
	if rows.Next() {
		var cmt sql.NullString
		if err := rows.Scan(&cmt); err == nil && cmt.Valid {
			return strings.TrimSpace(cmt.String), nil
		}
	}
	return "", rows.Err()
}

// ExecuteDDLStatements executes generated table ALTER / COMMENT DDL statements sequentially.
func (b *BrowserService) ExecuteDDLStatements(ctx context.Context, tabID string, statements []string) ([]string, error) {
	sess, err := b.getSession(tabID)
	if err != nil {
		return nil, err
	}
	executed := make([]string, 0, len(statements))
	for _, raw := range statements {
		stmt := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), ";"))
		if stmt == "" {
			continue
		}
		if _, err := sess.ExecContext(ctx, stmt); err != nil {
			b.sessions.HandleError(tabID, err)
			return executed, fmt.Errorf("DDL failed on %q: %w", stmt, err)
		}
		executed = append(executed, stmt)
	}
	return executed, nil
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
