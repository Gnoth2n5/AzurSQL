package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestCSVPreviewAndTableBatches(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "items.csv")
	var sb strings.Builder
	sb.WriteString("\xEF\xBB\xBFPN,QTY,NOTE\n")
	sb.WriteString("   ,  ,  \n")
	for i := 1; i <= 12; i++ {
		sb.WriteString("item_" + string(rune('a'+i-1)) + ",10.5,hello 'world'\n")
	}
	if err := os.WriteFile(csvPath, []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	prev, err := PreviewImportFile(PreviewRequest{
		FilePath:       csvPath,
		HasHeader:      true,
		SkipEmptyLines: true,
		MaxRows:        10,
	})
	if err != nil {
		t.Fatalf("PreviewImportFile failed: %v", err)
	}
	if prev.TotalRows != 12 || len(prev.Rows) != 10 {
		t.Fatalf("expected total=12 preview=10, got total=%d preview=%d", prev.TotalRows, len(prev.Rows))
	}
	if prev.Headers[0] != "PN" || prev.SuggestedColumns[1].DataType != "NUMBER" {
		t.Fatalf("unexpected headers/inference: %+v", prev.SuggestedColumns)
	}

	cols := []ColumnMap{
		{SourceIndex: 0, SourceName: "PN", TargetColumn: "ITEM_CODE", DataType: "VARCHAR2", SqlExpr: "UPPER(#)", Include: true},
		{SourceIndex: 1, SourceName: "QTY", TargetColumn: "QTY", DataType: "NUMBER", Include: true},
		{SourceIndex: 2, SourceName: "NOTE", TargetColumn: "NOTE", DataType: "VARCHAR2", Include: false},
	}

	res, err := BuildImportBatches(BuildRequest{
		FilePath:       csvPath,
		HasHeader:      true,
		TrimValues:     true,
		SkipEmptyLines: true,
		StartRow:       2,
		EndRow:         6,
		TargetMode:     "table",
		TargetOwner:    "lms6g1",
		TargetTable:    "temp_items",
		BatchSize:      3,
		Columns:        cols,
	})
	if err != nil {
		t.Fatalf("BuildImportBatches table failed: %v", err)
	}
	if res.TotalRows != 5 || len(res.Batches) != 2 {
		t.Fatalf("expected 5 rows / 2 batches, got %d / %d", res.TotalRows, len(res.Batches))
	}
	if !strings.Contains(res.Batches[0], "LMS6G1.TEMP_ITEMS") || !strings.Contains(res.Batches[0], "UPPER('item_b')") {
		t.Fatalf("unexpected batch SQL:\n%s", res.Batches[0])
	}

	// Param mode extraction
	paramRes, err := BuildImportBatches(BuildRequest{
		FilePath:       csvPath,
		HasHeader:      true,
		TrimValues:     true,
		SkipEmptyLines: true,
		TargetMode:     "param",
		Columns:        cols,
	})
	if err != nil {
		t.Fatalf("BuildImportBatches param failed: %v", err)
	}
	if paramRes.ExtractedCount != 12 || !strings.HasPrefix(paramRes.ExtractedValues, "item_a, item_b") {
		t.Fatalf("unexpected extracted params: %+v", paramRes)
	}

	// SQL injection rejection
	if _, err := BuildImportBatches(BuildRequest{
		FilePath:    csvPath,
		HasHeader:   true,
		TargetMode:  "table",
		TargetTable: "t; DROP TABLE x",
		Columns:     cols,
	}); err == nil {
		t.Fatal("expected invalid table name to fail")
	}
}

func TestXLSXPreviewAndSheetDetection(t *testing.T) {
	dir := t.TempDir()
	xlsxPath := filepath.Join(dir, "sample.xlsx")
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetRow(sheet, "A1", &[]any{"PLANT", "WEIGHT"})
	_ = f.SetSheetRow(sheet, "A2", &[]any{"F6G3", "0.45"})
	_ = f.SetSheetRow(sheet, "A3", &[]any{"F7V1", "1.20"})
	if err := f.SaveAs(xlsxPath); err != nil {
		t.Fatalf("save xlsx: %v", err)
	}

	prev, err := PreviewImportFile(PreviewRequest{
		FilePath:  xlsxPath,
		HasHeader: true,
		MaxRows:   10,
	})
	if err != nil {
		t.Fatalf("PreviewImportFile xlsx failed: %v", err)
	}
	if prev.FileType != "xlsx" || len(prev.Sheets) != 1 || prev.TotalRows != 2 {
		t.Fatalf("unexpected xlsx preview: %+v", prev)
	}
	if prev.SuggestedColumns[1].DataType != "NUMBER" {
		t.Fatalf("expected NUMBER inference for WEIGHT, got %+v", prev.SuggestedColumns[1])
	}
}

func TestAutoDateAndMergeDuplicates(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "merge.csv")
	content := "KEY_ID,QTY,DT_ISO,DT_US,DT_CUSTOM\n" +
		"K1,10,2026-12-22,12/22/2026 11:30:05 AM,22-12-2026\n" +
		"K1,99,2026-12-23,12/23/2026 01:00:00 PM,23-12-2026\n" +
		"K2,5,2026-12-24 08:15:00,12/24/2026,24-12-2026\n"
	if err := os.WriteFile(csvPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write merge.csv: %v", err)
	}

	cols := []ColumnMap{
		{SourceIndex: 0, SourceName: "KEY_ID", TargetColumn: "KEY_ID", DataType: "VARCHAR2", Include: true, IsKey: true},
		{SourceIndex: 1, SourceName: "QTY", TargetColumn: "QTY", DataType: "NUMBER", Include: true},
		{SourceIndex: 2, SourceName: "DT_ISO", TargetColumn: "DT_ISO", DataType: "DATE", Include: true},
		{SourceIndex: 3, SourceName: "DT_US", TargetColumn: "DT_US", DataType: "DATE", Include: true},
		{SourceIndex: 4, SourceName: "DT_CUSTOM", TargetColumn: "DT_CUSTOM", DataType: "DATE", SqlExpr: "TO_DATE(#, 'DD-MM-YYYY')", Include: true},
	}

	// Overwrite duplicates keeps last row for K1 (QTY=99) and emits WHEN MATCHED THEN UPDATE.
	ov, err := BuildImportBatches(BuildRequest{
		FilePath:      csvPath,
		HasHeader:     true,
		TrimValues:    true,
		TargetMode:    "table",
		TargetOwner:   "LMS",
		TargetTable:   "MY_TBL",
		DuplicateMode: "overwrite",
		Columns:       cols,
	})
	if err != nil {
		t.Fatalf("overwrite build failed: %v", err)
	}
	if ov.TotalRows != 2 {
		t.Fatalf("expected 2 deduplicated rows, got %d", ov.TotalRows)
	}
	sql := ov.Batches[0]
	for _, want := range []string{
		"MERGE INTO LMS.MY_TBL t",
		"WHEN MATCHED THEN UPDATE SET",
		"WHEN NOT MATCHED THEN INSERT",
		"99 AS \"C1\"",
		"TO_DATE('2026-12-23', 'YYYY-MM-DD')",
		"TO_DATE('12/23/2026 01:00:00 PM', 'MM/DD/YYYY HH:MI:SS AM')",
		"TO_DATE('23-12-2026', 'DD-MM-YYYY')",
		"TO_DATE('2026-12-24 08:15:00', 'YYYY-MM-DD HH24:MI:SS')",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("expected MERGE SQL to contain %q\ngot:\n%s", want, sql)
		}
	}

	// Ignore duplicates keeps first row for K1 (QTY=10) and omits WHEN MATCHED.
	ig, err := BuildImportBatches(BuildRequest{
		FilePath:      csvPath,
		HasHeader:     true,
		TrimValues:    true,
		TargetMode:    "table",
		TargetTable:   "MY_TBL",
		DuplicateMode: "ignore",
		Columns:       cols,
	})
	if err != nil {
		t.Fatalf("ignore build failed: %v", err)
	}
	if strings.Contains(ig.Batches[0], "WHEN MATCHED") || !strings.Contains(ig.Batches[0], `10 AS "C1"`) {
		t.Fatalf("unexpected ignore MERGE SQL:\n%s", ig.Batches[0])
	}

	// Missing Key column must fail cleanly.
	noKeyCols := []ColumnMap{{SourceIndex: 0, SourceName: "KEY_ID", TargetColumn: "KEY_ID", DataType: "VARCHAR2", Include: true}}
	if _, err := BuildImportBatches(BuildRequest{
		FilePath:      csvPath,
		HasHeader:     true,
		TargetMode:    "table",
		TargetTable:   "MY_TBL",
		DuplicateMode: "overwrite",
		Columns:       noKeyCols,
	}); err == nil {
		t.Fatal("expected missing key column error for overwrite mode")
	}
}

func TestPrepareBulkInsert(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "bulk.csv")
	content := "NAME,QTY,DT_KNOWN,DT_CUSTOM,DT_NLS,RAW_ID\n" +
		"Alice,12.50,2026-12-24 08:30:00,24-12-2026,2026-12-24,A1\n" +
		"Bob,,12/25/2026 02:15:00 PM,,25-DEC-26,B2\n" +
		"Carol,-0.005,2026/12/26,26-12-2026,,C3\n"
	if err := os.WriteFile(csvPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write bulk.csv: %v", err)
	}

	cols := []ColumnMap{
		{SourceIndex: 0, SourceName: "NAME", TargetColumn: "NAME", DataType: "VARCHAR2", Include: true},
		{SourceIndex: 1, SourceName: "QTY", TargetColumn: "QTY", DataType: "NUMBER", Include: true},
		{SourceIndex: 2, SourceName: "DT_KNOWN", TargetColumn: "DT_KNOWN", DataType: "DATE", Include: true},
		{SourceIndex: 3, SourceName: "DT_CUSTOM", TargetColumn: "DT_CUSTOM", DataType: "DATE", SqlExpr: "TO_DATE(#, 'DD-MM-YYYY')", Include: true},
		{SourceIndex: 4, SourceName: "DT_NLS", TargetColumn: "DT_NLS", DataType: "DATE", Include: true},
		{SourceIndex: 5, SourceName: "RAW_ID", TargetColumn: "COMBO", DataType: "VARCHAR2", SqlExpr: "# || '-' || #", Include: true},
		{SourceIndex: 0, SourceName: "STATIC", TargetColumn: "SRC", DataType: "VARCHAR2", SqlExpr: "'EXCEL'", Include: true},
	}

	plan, err := PrepareBulkInsert(BuildRequest{
		FilePath:      csvPath,
		HasHeader:     true,
		TrimValues:    true,
		TargetMode:    "table",
		TargetOwner:   "LMS",
		TargetTable:   "BULK_TBL",
		DuplicateMode: "normal",
		BatchSize:     2,
		Columns:       cols,
	})
	if err != nil {
		t.Fatalf("PrepareBulkInsert failed: %v", err)
	}
	wantSQL := "INSERT INTO LMS.BULK_TBL (NAME, QTY, DT_KNOWN, DT_CUSTOM, DT_NLS, COMBO, SRC) VALUES (:1, :2, :3, TO_DATE(:4, 'DD-MM-YYYY'), :5, :6 || '-' || :7, 'EXCEL')"
	if plan.SQL != wantSQL {
		t.Fatalf("unexpected SQL:\n got: %s\nwant: %s", plan.SQL, wantSQL)
	}
	if plan.TotalRows != 3 || plan.BatchSize != 2 {
		t.Fatalf("unexpected plan counts: rows=%d batchSize=%d", plan.TotalRows, plan.BatchSize)
	}
	if len(plan.BindCols) != 7 || plan.BindCols[5] != 5 || plan.BindCols[6] != 5 {
		t.Fatalf("unexpected BindCols: %+v", plan.BindCols)
	}
	if plan.Columns[0].Kind != BulkColString || plan.Columns[1].Kind != BulkColNumber || plan.Columns[2].Kind != BulkColTimestamp {
		t.Fatalf("unexpected column kinds: %v %v %v", plan.Columns[0].Kind, plan.Columns[1].Kind, plan.Columns[2].Kind)
	}
	if plan.Columns[3].Kind != BulkColString || plan.Columns[4].Kind != BulkColString {
		t.Fatalf("expected custom SqlExpr and unknown NLS date column to fall back to string, got %v / %v", plan.Columns[3].Kind, plan.Columns[4].Kind)
	}
	if plan.Columns[1].Strings[1].Valid || plan.Columns[1].Strings[2].String != "-0.005" {
		t.Fatalf("unexpected NUMBER column values: %+v", plan.Columns[1].Strings)
	}
	if !plan.Columns[2].Timestamps[1].Valid || plan.Columns[2].Timestamps[1].Time.Hour() != 14 {
		t.Fatalf("unexpected parsed PM timestamp: %+v", plan.Columns[2].Timestamps[1])
	}

	// Row range subset (data rows 2..3).
	sub, err := PrepareBulkInsert(BuildRequest{
		FilePath:    csvPath,
		HasHeader:   true,
		TrimValues:  true,
		StartRow:    2,
		EndRow:      3,
		TargetTable: "BULK_TBL",
		Columns:     cols[:1],
	})
	if err != nil {
		t.Fatalf("PrepareBulkInsert range failed: %v", err)
	}
	if sub.TotalRows != 2 || sub.Columns[0].Strings[0].String != "Bob" || sub.Columns[0].Strings[1].String != "Carol" {
		t.Fatalf("unexpected row range result: %+v", sub.Columns[0].Strings)
	}

	// Invalid NUMBER must fail clearly.
	badCSV := filepath.Join(dir, "bad.csv")
	if err := os.WriteFile(badCSV, []byte("QTY\nabc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareBulkInsert(BuildRequest{
		FilePath:    badCSV,
		HasHeader:   true,
		TargetTable: "BULK_TBL",
		Columns:     []ColumnMap{{SourceIndex: 0, TargetColumn: "QTY", DataType: "NUMBER", Include: true}},
	}); err == nil {
		t.Fatal("expected invalid NUMBER error")
	}

	// Reject non-normal duplicate mode.
	if _, err := PrepareBulkInsert(BuildRequest{
		FilePath:      csvPath,
		HasHeader:     true,
		TargetTable:   "BULK_TBL",
		DuplicateMode: "overwrite",
		Columns:       cols[:1],
	}); err == nil {
		t.Fatal("expected error for overwrite duplicateMode")
	}
}
