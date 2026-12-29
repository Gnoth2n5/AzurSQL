package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderSQLSkipsLiteralsCommentsAndTimeMasks(t *testing.T) {
	params := []ParamDef{
		{Key: "PLANT", Kind: ParamString, DefaultValue: "F6G3"},
		{Key: "PN_LIST", Kind: ParamCSVStrings, DefaultValue: "A, B"},
		{Key: "NEW_VAL", Kind: ParamNumber, DefaultValue: "1"},
		{Key: "EXTRA", Kind: ParamRaw, DefaultValue: "ORDER BY 1"},
	}
	sql := `-- comment with :PLANT
SELECT TO_CHAR(SYSDATE, 'YYYY-MM-DD HH24:MI:SS'), ':NEW_VAL', /* :PN_LIST */
       plant, pn
FROM my_table
WHERE plant = :PLANT
  AND pn IN (:PN_LIST)
  AND qty = :NEW_VAL
  AND note != :UNDECLARED
  :EXTRA`

	vals := map[string]string{
		"PLANT":   "O'BRIEN",
		"PN_LIST": "360.0JJ, 340.0GF ,  ",
		"NEW_VAL": "0.4500",
	}

	got, err := RenderSQL(sql, params, vals)
	if err != nil {
		t.Fatalf("RenderSQL failed: %v", err)
	}
	for _, want := range []string{
		"-- comment with :PLANT",
		"TO_CHAR(SYSDATE, 'YYYY-MM-DD HH24:MI:SS')",
		"':NEW_VAL'",
		"/* :PN_LIST */",
		"plant = 'O''BRIEN'",
		"pn IN ('360.0JJ', '340.0GF')",
		"qty = 0.4500",
		"note != :UNDECLARED",
		"ORDER BY 1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected output to contain %q\ngot:\n%s", want, got)
		}
	}
}

func TestRenderSQLRejectsInvalidNumberAndEmptyCSV(t *testing.T) {
	if _, err := RenderSQL("SELECT :N FROM dual", []ParamDef{{Key: "N", Kind: ParamNumber}}, map[string]string{"N": "abc"}); err == nil {
		t.Fatal("expected error for invalid number")
	}
	if _, err := RenderSQL("SELECT :L FROM dual", []ParamDef{{Key: "L", Kind: ParamCSVStrings}}, map[string]string{"L": " , , "}); err == nil {
		t.Fatal("expected error for empty csv list")
	}
}

func TestRenderExportPath(t *testing.T) {
	now := time.Date(2026, 12, 22, 15, 4, 5, 0, time.UTC)

	got, err := RenderExportPath(`{{TICKET}}/{{date}}_{{time}}.xlsx`, `/tmp/exports`, map[string]string{"TICKET": `CR:2026\1042?`}, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(`/tmp/exports`, `CR_2026_1042_/20261222_150405.xlsx`)
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	absGot, err := RenderExportPath(`D:\Backups\{{TICKET}}_{{datetime}}.xlsx`, `/tmp/exports`, map[string]string{"TICKET": "CR-1"}, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if absGot != `D:\Backups\CR-1_20261222_150405.xlsx` {
		t.Fatalf("unexpected windows abs path: %q", absGot)
	}

	tsGot, err := RenderExportPath(`${env}_{{conn}}_{{schema}}_{{db}}_{{timestamp}}.xlsx`, `/tmp/exports`, map[string]string{
		"ENV":    "PRD",
		"CONN":   "F7V1",
		"SCHEMA": "TIBCOEAI",
		"DB":     "ORCL",
	}, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantTs := filepath.Join(`/tmp/exports`, `PRD_F7V1_TIBCOEAI_ORCL_20261222_150405.xlsx`)
	if tsGot != wantTs {
		t.Fatalf("got %q, want %q", tsGot, wantTs)
	}

	dollarGot, err := RenderExportPath(`EXP_${timestamp}.csv`, `/tmp/exports`, nil, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantDollar := filepath.Join(`/tmp/exports`, `EXP_20261222_150405.csv`)
	if dollarGot != wantDollar {
		t.Fatalf("got %q, want %q", dollarGot, wantDollar)
	}
}

func TestCheckUnsafeDMLAndReadOnly(t *testing.T) {
	if res := CheckUnsafeDML("UPDATE t SET a = 1"); !res.Unsafe {
		t.Fatal("expected unscoped UPDATE to be flagged unsafe")
	}
	if res := CheckUnsafeDML("DELETE FROM t -- WHERE id = 1"); !res.Unsafe {
		t.Fatal("expected commented WHERE to still be flagged unsafe")
	}
	if res := CheckUnsafeDML("UPDATE t SET a = 1 WHERE id = 5"); res.Unsafe {
		t.Fatalf("expected scoped UPDATE to be safe, got %+v", res)
	}
	if !IsReadOnlySQL("SELECT * FROM dual;") {
		t.Fatal("expected SELECT to be read-only")
	}
	if !IsReadOnlySQL("WITH x AS (SELECT 1 FROM dual) SELECT * FROM x") {
		t.Fatal("expected WITH SELECT to be read-only")
	}
	if IsReadOnlySQL("UPDATE t SET a = 1 WHERE id = 1") {
		t.Fatal("expected UPDATE not to be read-only")
	}
	if IsReadOnlySQL("SELECT 1 FROM dual; DELETE FROM t") {
		t.Fatal("expected multi-statement SQL not to be read-only")
	}
}

func TestStoreCRUDAndCorruptResilience(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pipelines")
	store := NewStore(dir)

	// Empty directory must return 0 pipelines (no auto-seeded template).
	list, err := store.List()
	if err != nil {
		t.Fatalf("List empty failed: %v", err)
	}
	if len(list.Pipelines) != 0 {
		t.Fatalf("expected 0 pipelines in empty dir, got %+v", list.Pipelines)
	}

	// Save custom pipeline.
	saved, err := store.Save(Definition{Name: "My Custom CR", Params: []ParamDef{{Key: "P", Kind: ParamString}}})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if saved.ID != "my-custom-cr" {
		t.Fatalf("unexpected slug id: %q", saved.ID)
	}

	// Drop a malformed JSON file; List must skip it with a warning.
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("write broken.json: %v", err)
	}
	list2, err := store.List()
	if err != nil {
		t.Fatalf("List with broken file failed: %v", err)
	}
	if len(list2.Pipelines) != 1 {
		t.Fatalf("expected 1 valid pipeline, got %d", len(list2.Pipelines))
	}
	if len(list2.Warnings) != 1 || !strings.Contains(list2.Warnings[0], "broken.json") {
		t.Fatalf("expected warning mentioning broken.json, got %+v", list2.Warnings)
	}

	// Reject path traversal on Delete.
	if err := store.Delete("../azursql"); err == nil {
		t.Fatal("expected path traversal delete to fail")
	}

	// Delete valid pipeline.
	if err := store.Delete(saved.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
}

func TestEvaluateCondition(t *testing.T) {
	cases := []struct {
		actual, op, exp string
		want            bool
	}{
		{"5", ">", "0", true},
		{"0", ">", "0", false},
		{"10", ">=", "10", true},
		{"3", "<", "2", false},
		{"OK", "==", "ok", true},
		{"1.0", "==", "1", true},
		{"ERR", "!=", "OK", true},
		{"Oracle Ready", "contains", "ready", true},
		{"  ", "is_empty", "", true},
		{"x", "is_empty", "", false},
	}
	for _, tc := range cases {
		got, err := EvaluateCondition(tc.actual, tc.op, tc.exp)
		if err != nil || got != tc.want {
			t.Errorf("EvaluateCondition(%q, %q, %q) = (%v, %v), want %v", tc.actual, tc.op, tc.exp, got, err, tc.want)
		}
	}
}
