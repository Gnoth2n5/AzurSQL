package sqlparse

import (
	"strings"
	"testing"
)

func TestSplitQuotesCommentsAndMultipleStatements(t *testing.T) {
	src := `
-- Comment with ; and BEGIN
SELECT 'a;b''c', q'[hello;world]', "COL;X" FROM DUAL;
/* Block comment
   with ; and END; */
SELECT 2 FROM DUAL;
`
	stmts := Split(src)
	if len(stmts) != 2 {
		t.Fatalf("expected 2 statements, got %d: %+v", len(stmts), stmts)
	}
	if stmts[0].Kind != KindQuery || !strings.Contains(stmts[0].Trimmed, "q'[hello;world]'") {
		t.Fatalf("unexpected stmt[0]: %+v", stmts[0])
	}
	if stmts[1].Trimmed != "SELECT 2 FROM DUAL" {
		t.Fatalf("unexpected stmt[1]: %q", stmts[1].Trimmed)
	}
}

func TestSplitNestedPLSQLAndSlashTerminator(t *testing.T) {
	src := `
DECLARE
  v_x NUMBER := 0;
BEGIN
  IF v_x = 0 THEN
    FOR r IN (SELECT 1 n FROM DUAL) LOOP
      v_x := r.n;
    END LOOP;
  END IF;
END;
/

CREATE OR REPLACE PACKAGE BODY pkg_test AS
  PROCEDURE p1 IS
  BEGIN
    NULL;
  END p1;
END pkg_test;
/

UPDATE emp SET sal = sal + 1 WHERE empno = 1;
`
	stmts := Split(src)
	if len(stmts) != 3 {
		t.Fatalf("expected 3 statements, got %d: %+v", len(stmts), stmts)
	}
	if stmts[0].Kind != KindPLSQL || !strings.HasSuffix(stmts[0].Trimmed, "END;") {
		t.Fatalf("stmt[0] should be full DECLARE..END; block, got: %+v", stmts[0])
	}
	if stmts[1].Kind != KindPLSQL || !strings.Contains(stmts[1].Trimmed, "PROCEDURE p1") {
		t.Fatalf("stmt[1] should be full PACKAGE BODY, got: %+v", stmts[1])
	}
	if stmts[2].Kind != KindDML {
		t.Fatalf("stmt[2] should be DML, got %s", stmts[2].Kind)
	}
}

func TestStatementAtCursorF8(t *testing.T) {
	src := "SELECT 1 FROM DUAL;\n\nSELECT 2\n  FROM DUAL;\n"
	st1, ok := StatementAtCursor(src, 1, 8)
	if !ok || st1.Trimmed != "SELECT 1 FROM DUAL" {
		t.Fatalf("expected stmt 1 at line 1 col 8, got %+v", st1)
	}
	// Trailing after ';' on line 1 should still select stmt 1
	st1Trail, ok := StatementAtCursor(src, 1, 20)
	if !ok || st1Trail.Trimmed != "SELECT 1 FROM DUAL" {
		t.Fatalf("expected stmt 1 at end of line 1, got %+v", st1Trail)
	}
	// Inside line 4 should select stmt 2
	st2, ok := StatementAtCursor(src, 4, 5)
	if !ok || !strings.Contains(st2.Trimmed, "SELECT 2") {
		t.Fatalf("expected stmt 2 at line 4, got %+v", st2)
	}
}

func TestDetectEditableTable(t *testing.T) {
	et, ok := DetectEditableTable("SELECT t.*, t.rowid FROM lms6v1.ppsfcdata t WHERE ROWNUM <= 10")
	if !ok || et.Owner != "LMS6V1" || et.TableName != "PPSFCDATA" || !et.HasRowID {
		t.Fatalf("expected editable target, got ok=%v %+v", ok, et)
	}
	if _, ok := DetectEditableTable("SELECT a.rowid FROM a JOIN b ON a.id = b.id"); ok {
		t.Fatalf("JOIN query must not be editable")
	}
	if _, ok := DetectEditableTable("SELECT * FROM emp"); ok {
		t.Fatalf("query without ROWID or FOR UPDATE must not be editable")
	}
	if _, ok := DetectEditableTable("SELECT * FROM emp WHERE note = 'for update' -- for update"); ok {
		t.Fatalf("comment or string literal mentioning FOR UPDATE must not mark editable")
	}
}

func TestRewriteForUpdate(t *testing.T) {
	cases := []struct {
		name         string
		sql          string
		wantInjected bool
		wantContain  []string
		wantAbsent   []string
	}{
		{
			name:         "alias_and_star",
			sql:          "SELECT * FROM lmitemmaster a WHERE a.pn = '93%' FOR UPDATE",
			wantInjected: true,
			wantContain:  []string{`ROWIDTOCHAR(a.ROWID) AS "__AZUR_ROWID__"`, `a.*`, `WHERE a.pn = '93%'`},
			wantAbsent:   []string{"FOR UPDATE"},
		},
		{
			name:         "no_alias_nowait",
			sql:          "SELECT * FROM lmitemmaster WHERE pn = '123' FOR UPDATE NOWAIT",
			wantInjected: true,
			wantContain:  []string{`ROWIDTOCHAR(lmitemmaster.ROWID) AS "__AZUR_ROWID__"`, `lmitemmaster.*`},
			wantAbsent:   []string{"FOR UPDATE", "NOWAIT"},
		},
		{
			name:         "schema_qualified_wait",
			sql:          "SELECT * FROM lms.lmitemmaster WHERE pn = '123' FOR UPDATE WAIT 5",
			wantInjected: true,
			wantContain:  []string{`ROWIDTOCHAR(lms.lmitemmaster.ROWID) AS "__AZUR_ROWID__"`, `lms.lmitemmaster.*`},
			wantAbsent:   []string{"FOR UPDATE", "WAIT 5"},
		},
		{
			name:         "hint_and_already_qualified_star",
			sql:          "SELECT /*+ INDEX(a idx) */ a.* FROM lmitemmaster a FOR UPDATE SKIP LOCKED",
			wantInjected: true,
			wantContain:  []string{`SELECT /*+ INDEX(a idx) */ ROWIDTOCHAR(a.ROWID) AS "__AZUR_ROWID__", a.* FROM lmitemmaster a`},
			wantAbsent:   []string{"a.a.*", "SKIP LOCKED"},
		},
		{
			name:         "arithmetic_star_untouched",
			sql:          "SELECT a.pn, a.qty * 2 total FROM lmitemmaster a FOR UPDATE",
			wantInjected: true,
			wantContain:  []string{`ROWIDTOCHAR(a.ROWID) AS "__AZUR_ROWID__"`, `a.qty * 2 total`},
			wantAbsent:   []string{"a.*", "FOR UPDATE"},
		},
		{
			name:         "explicit_rowid_only_strips_for_update",
			sql:          "SELECT a.rowid, a.* FROM lmitemmaster a FOR UPDATE",
			wantInjected: false,
			wantContain:  []string{"SELECT a.rowid, a.* FROM lmitemmaster a"},
			wantAbsent:   []string{"__AZUR_ROWID__", "FOR UPDATE"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			et, ok := DetectEditableTable(tc.sql)
			if !ok || !et.IsForUpdate {
				t.Fatalf("expected FOR UPDATE editable target, got ok=%v et=%+v", ok, et)
			}
			got, injected := RewriteForUpdate(tc.sql, et, false)
			if injected != tc.wantInjected {
				t.Fatalf("injected mismatch: got %v want %v (sql=%s)", injected, tc.wantInjected, got)
			}
			for _, sub := range tc.wantContain {
				if !strings.Contains(got, sub) {
					t.Fatalf("expected %q in rewritten SQL: %s", sub, got)
				}
			}
			for _, bad := range tc.wantAbsent {
				if strings.Contains(strings.ToUpper(got), strings.ToUpper(bad)) {
					t.Fatalf("did not expect %q in rewritten SQL: %s", bad, got)
				}
			}
		})
	}
}

func TestHasForUpdateClause(t *testing.T) {
	cases := []struct {
		sql  string
		want bool
	}{
		{"SELECT * FROM emp FOR UPDATE", true},
		{"SELECT * FROM emp FOR UPDATE NOWAIT", true},
		{"SELECT a.* FROM a JOIN b ON a.id = b.id FOR UPDATE OF a.id", true},
		{"SELECT * FROM emp WHERE note = 'for update' -- for update", false},
		{"SELECT * FROM (SELECT * FROM emp FOR UPDATE) t", false},
	}
	for _, tc := range cases {
		if got := HasForUpdateClause(tc.sql); got != tc.want {
			t.Errorf("HasForUpdateClause(%q) = %v, want %v", tc.sql, got, tc.want)
		}
	}
}

func TestRewriteForUpdateKeepClause(t *testing.T) {
	cases := []struct {
		name         string
		sql          string
		wantInjected bool
		wantContain  []string
		wantAbsent   []string
	}{
		{
			name:         "alias_and_star_keep_for_update",
			sql:          "SELECT * FROM lmitemmaster a WHERE a.pn = '93%' FOR UPDATE",
			wantInjected: true,
			wantContain:  []string{`ROWIDTOCHAR(a.ROWID) AS "__AZUR_ROWID__"`, `a.*`, `WHERE a.pn = '93%' FOR UPDATE`},
		},
		{
			name:         "no_alias_nowait_kept",
			sql:          "SELECT * FROM lmitemmaster WHERE pn = '123' FOR UPDATE NOWAIT",
			wantInjected: true,
			wantContain:  []string{`ROWIDTOCHAR(lmitemmaster.ROWID) AS "__AZUR_ROWID__"`, `lmitemmaster.*`, `FOR UPDATE NOWAIT`},
		},
		{
			name:         "hint_and_skip_locked_kept",
			sql:          "SELECT /*+ INDEX(a idx) */ a.* FROM lmitemmaster a FOR UPDATE SKIP LOCKED",
			wantInjected: true,
			wantContain:  []string{`SELECT /*+ INDEX(a idx) */ ROWIDTOCHAR(a.ROWID) AS "__AZUR_ROWID__", a.* FROM lmitemmaster a FOR UPDATE SKIP LOCKED`},
			wantAbsent:   []string{"a.a.*"},
		},
		{
			name:         "explicit_rowid_keeps_wait_5",
			sql:          "SELECT a.rowid, a.* FROM lmitemmaster a FOR UPDATE WAIT 5",
			wantInjected: false,
			wantContain:  []string{"SELECT a.rowid, a.* FROM lmitemmaster a FOR UPDATE WAIT 5"},
			wantAbsent:   []string{"__AZUR_ROWID__"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			et, ok := DetectEditableTable(tc.sql)
			if !ok || !et.IsForUpdate {
				t.Fatalf("expected FOR UPDATE editable target, got ok=%v et=%+v", ok, et)
			}
			got, injected := RewriteForUpdate(tc.sql, et, true)
			if injected != tc.wantInjected {
				t.Fatalf("injected mismatch: got %v want %v (sql=%s)", injected, tc.wantInjected, got)
			}
			for _, sub := range tc.wantContain {
				if !strings.Contains(got, sub) {
					t.Fatalf("expected %q in rewritten SQL: %s", sub, got)
				}
			}
			for _, bad := range tc.wantAbsent {
				if strings.Contains(strings.ToUpper(got), strings.ToUpper(bad)) {
					t.Fatalf("did not expect %q in rewritten SQL: %s", bad, got)
				}
			}
		})
	}
}

func TestDetectPrimaryTable(t *testing.T) {
	cases := []struct {
		name      string
		sql       string
		wantOK    bool
		wantOwner string
		wantTable string
	}{
		{
			name:      "simple_where",
			sql:       "SELECT * FROM emp WHERE sal > 100",
			wantOK:    true,
			wantOwner: "",
			wantTable: "EMP",
		},
		{
			name:      "owner_alias_order",
			sql:       "SELECT a.id FROM lms.lmlog a ORDER BY a.id DESC",
			wantOK:    true,
			wantOwner: "LMS",
			wantTable: "LMLOG",
		},
		{
			name:      "subquery_join_inside_exists",
			sql:       "SELECT * FROM orders o WHERE EXISTS (SELECT 1 FROM items i JOIN skus s ON i.sku = s.sku WHERE i.order_id = o.id)",
			wantOK:    true,
			wantOwner: "",
			wantTable: "ORDERS",
		},
		{
			name:      "group_by_having_offset_fetch",
			sql:       "SELECT deptno, COUNT(*) FROM app.emp e WHERE e.active = 1 GROUP BY deptno HAVING COUNT(*) > 2 ORDER BY deptno OFFSET 10 ROWS FETCH NEXT 20 ROWS ONLY",
			wantOK:    true,
			wantOwner: "APP",
			wantTable: "EMP",
		},
		{
			name:      "quoted_identifiers",
			sql:       `SELECT * FROM "MySchema"."MyTable" "m"`,
			wantOK:    true,
			wantOwner: "MySchema",
			wantTable: "MyTable",
		},
		{
			name:      "with_cte_outer_single_table",
			sql:       "WITH active_ids AS (SELECT id FROM tmp_ids) SELECT t.* FROM lms.asninfo t WHERE t.id IN (SELECT id FROM active_ids)",
			wantOK:    true,
			wantOwner: "LMS",
			wantTable: "ASNINFO",
		},
		{
			name:   "top_level_join_rejected",
			sql:    "SELECT a.id FROM emp a JOIN dept d ON a.deptno = d.deptno",
			wantOK: false,
		},
		{
			name:   "comma_join_rejected",
			sql:    "SELECT * FROM emp a, dept d WHERE a.deptno = d.deptno",
			wantOK: false,
		},
		{
			name:   "top_level_union_rejected",
			sql:    "SELECT id FROM emp UNION ALL SELECT id FROM emp_arc",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o, tbl, ok := DetectPrimaryTable(tc.sql)
			if ok != tc.wantOK || o != tc.wantOwner || tbl != tc.wantTable {
				t.Fatalf("DetectPrimaryTable(%q) = (owner=%q, table=%q, ok=%v), want (owner=%q, table=%q, ok=%v)",
					tc.sql, o, tbl, ok, tc.wantOwner, tc.wantTable, tc.wantOK)
			}
		})
	}
}

func TestSplitSkipsSQLPlusClientDirectives(t *testing.T) {
	plsqlExport := `
prompt Importing table tibcoeai.tmpps021_n...
set feedback off
set define off

insert into tibcoeai.tmpps021_n (NCMP, PINO)
values ('F7V1', 8705909714);

prompt Done.
`
	stmts := Split(plsqlExport)
	if len(stmts) != 1 || stmts[0].Kind != KindDML {
		t.Fatalf("expected 1 INSERT statement, got %d: %+v", len(stmts), stmts)
	}
	if !strings.HasPrefix(strings.ToLower(stmts[0].Trimmed), "insert into tibcoeai.tmpps021_n") {
		t.Fatalf("unexpected statement: %q", stmts[0].Trimmed)
	}

	inline := Split("SET DEFINE OFF; SELECT 1 FROM dual;")
	if len(inline) != 1 || inline[0].Trimmed != "SELECT 1 FROM dual" {
		t.Fatalf("expected inline SELECT only, got %+v", inline)
	}

	realOracle := Split("SET TRANSACTION READ ONLY;\nSET ROLE ALL;\nUPDATE t\nSET define = 'x' WHERE id = 1;")
	if len(realOracle) != 3 {
		t.Fatalf("expected 3 real Oracle statements preserved, got %d: %+v", len(realOracle), realOracle)
	}
	if !strings.HasPrefix(realOracle[0].Trimmed, "SET TRANSACTION") ||
		!strings.HasPrefix(realOracle[1].Trimmed, "SET ROLE") ||
		!strings.HasPrefix(realOracle[2].Trimmed, "UPDATE t") {
		t.Fatalf("unexpected real Oracle statements: %+v", realOracle)
	}
}
