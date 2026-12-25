package services

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/xuri/excelize/v2"
)

type ExportRequest struct {
	FilePath  string       `json:"filePath"`
	Format    string       `json:"format"` // xlsx | csv | sql
	TableName string       `json:"tableName"`
	ResultID  string       `json:"resultId"`
	StreamAll bool         `json:"streamAll"`
	Columns   []ColumnMeta `json:"columns"`
	Rows      [][]CellValue `json:"rows"`
}

type ExportSummary struct {
	FilePath string `json:"filePath"`
	Format   string `json:"format"`
	RowCount int    `json:"rowCount"`
}

// StreamResultRows iterates through loaded rows and optionally streams any remaining cursor rows.
func (q *QueryService) StreamResultRows(ctx context.Context, resultID string, streamAll bool, loadedRows [][]CellValue, emit func([]CellValue) error) (int, error) {
	var ac *activeCursor
	if streamAll && resultID != "" {
		if c, err := q.getCursor(resultID); err == nil {
			ac = c
		}
	}
	count := 0
	for _, r := range loadedRows {
		if ctx.Err() != nil {
			return count, ctx.Err()
		}
		if err := emit(r); err != nil {
			return count, err
		}
		count++
	}
	if ac != nil {
		for {
			if ctx.Err() != nil {
				return count, ctx.Err()
			}
			chunk, more, err := readCursorRows(ac, 1000)
			if err != nil {
				return count, err
			}
			for _, r := range chunk {
				if err := emit(r); err != nil {
					return count, err
				}
				count++
			}
			if !more {
				q.removeCursor(ac.resultID)
				break
			}
		}
	}
	return count, nil
}

// ExportResult exports the loaded rows (and optionally streams any remaining cursor rows)
// directly to Excel (.xlsx), CSV (UTF-8 BOM), or SQL INSERT script.
func (q *QueryService) ExportResult(ctx context.Context, req ExportRequest) (ExportSummary, error) {
	if strings.TrimSpace(req.FilePath) == "" {
		return ExportSummary{}, errors.New("filePath is required")
	}
	if len(req.Columns) == 0 {
		return ExportSummary{}, errors.New("no columns to export")
	}
	fmtLower := strings.ToLower(strings.TrimSpace(req.Format))
	if fmtLower == "" {
		fmtLower = "xlsx"
	}

	iterRows := func(emit func([]CellValue) error) (int, error) {
		return q.StreamResultRows(ctx, req.ResultID, req.StreamAll, req.Rows, emit)
	}

	switch fmtLower {
	case "xlsx":
		n, err := exportXLSX(req.FilePath, req.Columns, iterRows)
		return ExportSummary{FilePath: req.FilePath, Format: "xlsx", RowCount: n}, err
	case "csv":
		n, err := exportCSV(req.FilePath, req.Columns, iterRows)
		return ExportSummary{FilePath: req.FilePath, Format: "csv", RowCount: n}, err
	case "sql":
		tbl := strings.TrimSpace(req.TableName)
		if tbl == "" {
			tbl = "EXPORT_TABLE"
		}
		n, err := exportSQLInserts(req.FilePath, tbl, req.Columns, iterRows)
		return ExportSummary{FilePath: req.FilePath, Format: "sql", RowCount: n}, err
	default:
		return ExportSummary{}, fmt.Errorf("unsupported export format %q", req.Format)
	}
}

func exportXLSX(path string, cols []ColumnMeta, iter func(func([]CellValue) error) (int, error)) (int, error) {
	f := excelize.NewFile()
	defer f.Close()

	sheet := f.GetSheetName(0)
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return 0, err
	}

	exportIdx := make([]int, 0, len(cols))
	headers := make([]any, 0, len(cols))
	for i, c := range cols {
		if c.Hidden {
			continue
		}
		exportIdx = append(exportIdx, i)
		headers = append(headers, c.Name)
	}
	if err := sw.SetRow("A1", headers); err != nil {
		return 0, err
	}

	rowIdx := 2
	count, err := iter(func(row []CellValue) error {
		vals := make([]any, len(exportIdx))
		for outIdx, ci := range exportIdx {
			if ci >= len(row) || row[ci].IsNull {
				vals[outIdx] = nil
			} else {
				vals[outIdx] = row[ci].Text
			}
		}
		cell, _ := excelize.CoordinatesToCellName(1, rowIdx)
		rowIdx++
		return sw.SetRow(cell, vals)
	})
	if err != nil {
		return count, err
	}
	if err := sw.Flush(); err != nil {
		return count, err
	}
	if err := f.SaveAs(path); err != nil {
		return count, err
	}
	return count, nil
}

func exportCSV(path string, cols []ColumnMeta, iter func(func([]CellValue) error) (int, error)) (int, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	// Write UTF-8 BOM for clean Vietnamese display in Excel on Windows.
	if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return 0, err
	}
	w := csv.NewWriter(f)
	exportIdx := make([]int, 0, len(cols))
	headers := make([]string, 0, len(cols))
	for i, c := range cols {
		if c.Hidden {
			continue
		}
		exportIdx = append(exportIdx, i)
		headers = append(headers, c.Name)
	}
	if err := w.Write(headers); err != nil {
		return 0, err
	}

	count, err := iter(func(row []CellValue) error {
		rec := make([]string, len(exportIdx))
		for outIdx, ci := range exportIdx {
			if ci < len(row) && !row[ci].IsNull {
				rec[outIdx] = row[ci].Text
			}
		}
		return w.Write(rec)
	})
	if err != nil {
		return count, err
	}
	w.Flush()
	return count, w.Error()
}

func buildSQLInsertPrefix(tableName string, cols []ColumnMeta) (string, []int) {
	// Exclude synthetic ROWID and hidden columns from INSERT statements.
	exportIdx := make([]int, 0, len(cols))
	colNames := make([]string, 0, len(cols))
	for i, c := range cols {
		if c.IsRowID || c.Hidden {
			continue
		}
		exportIdx = append(exportIdx, i)
		colNames = append(colNames, `"`+strings.ReplaceAll(c.Name, `"`, `""`)+`"`)
	}
	prefix := fmt.Sprintf(`INSERT INTO %s (%s) VALUES (`, tableName, strings.Join(colNames, ", "))
	return prefix, exportIdx
}

func formatSQLInsertValue(col ColumnMeta, cell CellValue) string {
	if cell.IsNull || col.IsBinary {
		return "NULL"
	}
	dbT := strings.ToUpper(col.DatabaseType)
	txt := cell.Text
	switch {
	case strings.Contains(dbT, "DATE") || strings.Contains(dbT, "TIME"):
		esc := strings.ReplaceAll(txt, "'", "''")
		trimmed := strings.TrimSpace(txt)
		switch {
		case reISOTimestampTZFrac.MatchString(trimmed):
			return fmt.Sprintf("TO_TIMESTAMP_TZ('%s', 'YYYY-MM-DD HH24:MI:SS.FF TZH:TZM')", esc)
		case reISOTimestampTZ.MatchString(trimmed):
			return fmt.Sprintf("TO_TIMESTAMP_TZ('%s', 'YYYY-MM-DD HH24:MI:SS TZH:TZM')", esc)
		case reISOTimestampFrac.MatchString(trimmed):
			return fmt.Sprintf("TO_TIMESTAMP('%s', 'YYYY-MM-DD HH24:MI:SS.FF')", esc)
		default:
			return fmt.Sprintf("TO_DATE('%s', 'YYYY-MM-DD HH24:MI:SS')", esc)
		}
	case strings.Contains(dbT, "NUM") || strings.Contains(dbT, "INT") || strings.Contains(dbT, "FLOAT"):
		return txt
	default:
		return "'" + strings.ReplaceAll(txt, "'", "''") + "'"
	}
}

func exportSQLInserts(path string, tableName string, cols []ColumnMeta, iter func(func([]CellValue) error) (int, error)) (int, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	bw := bufio.NewWriter(f)
	prefix, exportIdx := buildSQLInsertPrefix(tableName, cols)

	count, err := iter(func(row []CellValue) error {
		vals := make([]string, 0, len(exportIdx))
		for _, ci := range exportIdx {
			if ci >= len(row) {
				vals = append(vals, "NULL")
				continue
			}
			vals = append(vals, formatSQLInsertValue(cols[ci], row[ci]))
		}
		_, werr := fmt.Fprintf(bw, "%s%s);\n", prefix, strings.Join(vals, ", "))
		return werr
	})
	if err != nil {
		return count, err
	}
	if _, err := bw.WriteString("COMMIT;\n"); err != nil {
		return count, err
	}
	return count, bw.Flush()
}
