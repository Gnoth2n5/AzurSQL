package services

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"azursql/internal/config"
	"azursql/internal/oracle"
	"azursql/internal/sqlparse"

	"github.com/xuri/excelize/v2"
)

type BatchExportRequest struct {
	TabID           string `json:"tabId"`
	SQL             string `json:"sql"`
	Format          string `json:"format"`   // xlsx | sql | both
	FileMode        string `json:"fileMode"` // combined | per_query
	BasePath        string `json:"basePath"`
	ContinueOnError bool   `json:"continueOnError"`
	SkipEmpty       bool   `json:"skipEmpty"`
}

type BatchExportItemResult struct {
	Index     int      `json:"index"`
	Name      string   `json:"name"`
	TableName string   `json:"tableName"`
	Status    string   `json:"status"` // ok | empty | error | cancelled
	RowCount  int      `json:"rowCount"`
	ElapsedMs int64    `json:"elapsedMs"`
	Error     string   `json:"error,omitempty"`
	SQL       string   `json:"sql,omitempty"`
	Files     []string `json:"files,omitempty"`
}

type BatchExportResult struct {
	OutputDir      string                  `json:"outputDir"`
	PrimaryFiles   []string                `json:"primaryFiles"`
	Items          []BatchExportItemResult `json:"items"`
	TotalQueries   int                     `json:"totalQueries"`
	SuccessCount   int                     `json:"successCount"`
	EmptyCount     int                     `json:"emptyCount"`
	ErrorCount     int                     `json:"errorCount"`
	TotalRows      int                     `json:"totalRows"`
	TotalElapsedMs int64                   `json:"totalElapsedMs"`
	Cancelled      bool                    `json:"cancelled"`
}

type BatchExportProgressEvent struct {
	TabID   string `json:"tabId"`
	Current int    `json:"current"`
	Total   int    `json:"total"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Rows    int    `json:"rows"`
}

var (
	reBatchSheetDir   = regexp.MustCompile(`(?im)^\s*--\s*@(?:sheet|name)\s*:\s*(.+?)\s*$`)
	reBatchTableDir   = regexp.MustCompile(`(?im)^\s*--\s*@table\s*:\s*(.+?)\s*$`)
	invalidSheetChars = strings.NewReplacer(
		`\`, "_",
		`/`, "_",
		`?`, "_",
		`*`, "_",
		`[`, "_",
		`]`, "_",
		`:`, "_",
		`<`, "_",
		`>`, "_",
		`"`, "_",
		`|`, "_",
	)
)

const batchSummarySheet = "_SUMMARY"

func parseBatchDirectives(stmt string) (sheetHint, tableHint string) {
	if m := reBatchSheetDir.FindStringSubmatch(stmt); len(m) >= 2 {
		sheetHint = strings.TrimSpace(m[1])
	}
	if m := reBatchTableDir.FindStringSubmatch(stmt); len(m) >= 2 {
		tableHint = strings.TrimSpace(m[1])
	}
	return sheetHint, tableHint
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= maxRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func uniqueExcelSheetName(raw string, used map[string]int) string {
	s := invalidSheetChars.Replace(strings.TrimSpace(raw))
	s = strings.Trim(s, "'\" .")
	if s == "" {
		s = "QUERY"
	}
	if strings.EqualFold(s, batchSummarySheet) {
		s = "SUMMARY_DATA"
	}
	base := truncateRunes(s, 31)
	key := strings.ToUpper(base)
	if used[key] == 0 {
		used[key] = 1
		return base
	}
	for n := used[key] + 1; ; n++ {
		suffix := fmt.Sprintf("_%d", n)
		cand := truncateRunes(s, 31-len(suffix)) + suffix
		ck := strings.ToUpper(cand)
		if used[ck] == 0 {
			used[key] = n
			used[ck] = 1
			return cand
		}
	}
}

func sanitizeFileStem(raw string) string {
	s := strings.Trim(strings.TrimSpace(raw), `'"`)
	s = strings.ReplaceAll(config.SanitizeFilename(s, "QUERY", 64), " ", "_")
	s = strings.Trim(s, "'\" .")
	if s == "" {
		return "QUERY"
	}
	return s
}

func stripExportExt(p string) string {
	clean := strings.TrimSpace(p)
	low := strings.ToLower(clean)
	for _, ext := range []string{".xlsx", ".sql", ".csv"} {
		if strings.HasSuffix(low, ext) {
			return clean[:len(clean)-len(ext)]
		}
	}
	return clean
}

func writeSummarySheet(f *excelize.File, items []BatchExportItemResult) error {
	headers := []any{"#", "Sheet / File", "Target Table", "Status", "Rows", "Elapsed (ms)", "Error"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellValue(batchSummarySheet, cell, h); err != nil {
			return err
		}
	}
	for idx, it := range items {
		r := idx + 2
		vals := []any{it.Index, it.Name, it.TableName, strings.ToUpper(it.Status), it.RowCount, it.ElapsedMs, it.Error}
		for c, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(c+1, r)
			if err := f.SetCellValue(batchSummarySheet, cell, v); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeSummaryText(path string, res BatchExportResult) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Batch Export Summary (%d queries: %d OK, %d empty, %d errors, %d rows, %dms)\n",
		res.TotalQueries, res.SuccessCount, res.EmptyCount, res.ErrorCount, res.TotalRows, res.TotalElapsedMs)
	b.WriteString(strings.Repeat("-", 96) + "\n")
	for _, it := range res.Items {
		fmt.Fprintf(&b, "%02d | %-8s | %-30s | rows=%-7d | %5dms | %s",
			it.Index, strings.ToUpper(it.Status), it.Name, it.RowCount, it.ElapsedMs, it.TableName)
		if it.Error != "" {
			fmt.Fprintf(&b, " | ERR: %s", it.Error)
		}
		b.WriteByte('\n')
		if it.Status == "error" && it.SQL != "" {
			fmt.Fprintf(&b, "    SQL: %s\n", sqlCommentSafe(it.SQL))
		}
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func sqlCommentSafe(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(strings.TrimSpace(s))
}

// ExecuteBatchExport runs multiple SELECT/WITH statements sequentially on the tab's session
// and streams results into combined or per-query .xlsx and/or .sql INSERT outputs.
func (q *QueryService) ExecuteBatchExport(ctx context.Context, req BatchExportRequest) (BatchExportResult, error) {
	if strings.TrimSpace(req.BasePath) == "" {
		return BatchExportResult{}, errors.New("output basePath is required")
	}
	sess, err := q.sessions.GetSession(req.TabID)
	if err != nil {
		return BatchExportResult{}, err
	}
	stmts := sqlparse.Split(req.SQL)
	if len(stmts) == 0 {
		return BatchExportResult{}, errors.New("no SQL statements found in Batch Export")
	}

	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "sql" && format != "both" {
		return BatchExportResult{}, fmt.Errorf("unsupported batch export format %q", req.Format)
	}
	wantXLSX := format == "xlsx" || format == "both"
	wantSQL := format == "sql" || format == "both"

	fileMode := strings.ToLower(strings.TrimSpace(req.FileMode))
	if fileMode == "" {
		fileMode = "combined"
	}
	if fileMode != "combined" && fileMode != "per_query" {
		return BatchExportResult{}, fmt.Errorf("unsupported batch fileMode %q", req.FileMode)
	}
	isPerQuery := fileMode == "per_query"

	stem := stripExportExt(req.BasePath)
	outDir := filepath.Dir(stem)
	if isPerQuery {
		outDir = stem
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return BatchExportResult{}, fmt.Errorf("create output directory %s: %w", outDir, err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	q.setTabCancel(req.TabID, cancel)
	defer func() {
		q.clearTabCancel(req.TabID)
		cancel()
	}()

	var (
		combinedXL   *excelize.File
		combinedSQL  *os.File
		combinedBW   *bufio.Writer
		combinedXLP  string
		combinedSQLP string
	)
	if !isPerQuery && wantXLSX {
		combinedXL = excelize.NewFile()
		defer combinedXL.Close()
		defaultSheet := combinedXL.GetSheetName(0)
		if err := combinedXL.SetSheetName(defaultSheet, batchSummarySheet); err != nil {
			return BatchExportResult{}, err
		}
		combinedXLP = stem + ".xlsx"
	}
	if !isPerQuery && wantSQL {
		combinedSQLP = stem + ".sql"
		combinedSQL, err = os.Create(combinedSQLP)
		if err != nil {
			return BatchExportResult{}, fmt.Errorf("create SQL export file: %w", err)
		}
		defer combinedSQL.Close()
		combinedBW = bufio.NewWriter(combinedSQL)
		_, _ = fmt.Fprintf(combinedBW, "-- AzurSQL Batch Export (%d statements)\n\n", len(stmts))
	}

	started := time.Now()
	result := BatchExportResult{
		OutputDir:    outDir,
		PrimaryFiles: []string{},
		Items:        make([]BatchExportItemResult, 0, len(stmts)),
		TotalQueries: len(stmts),
	}
	usedSheets := make(map[string]int, len(stmts))
	perQueryDigits := 2
	if len(stmts) >= 100 {
		perQueryDigits = 3
	}
	perQueryTimeoutSec := q.queryTimeout.Load()

	prevEnd := 0
	for i, st := range stmts {
		if runCtx.Err() != nil {
			result.Cancelled = true
			break
		}

		itemStart := time.Now()
		directiveWindow := st.Text
		if prevEnd >= 0 && prevEnd < st.EndOffset && st.EndOffset <= len(req.SQL) {
			directiveWindow = req.SQL[prevEnd:st.EndOffset]
		}
		prevEnd = st.EndOffset
		sheetHint, tableHint := parseBatchDirectives(directiveWindow)
		owner, tbl, hasTable := sqlparse.DetectPrimaryTable(st.Text)

		sqlTableName := tableHint
		if sqlTableName == "" && hasTable {
			if owner != "" {
				sqlTableName = owner + "." + tbl
			} else {
				sqlTableName = tbl
			}
		}
		if sqlTableName == "" {
			sqlTableName = fmt.Sprintf("QUERY_%d", i+1)
		}

		baseLabel := sheetHint
		if baseLabel == "" && hasTable {
			baseLabel = tbl
		}
		if baseLabel == "" {
			baseLabel = fmt.Sprintf("QUERY_%d", i+1)
		}
		sheetName := uniqueExcelSheetName(baseLabel, usedSheets)

		item := BatchExportItemResult{
			Index:     i + 1,
			Name:      sheetName,
			TableName: sqlTableName,
			SQL:       strings.TrimSpace(st.Text),
		}
		q.emitter.Emit("batch-export:progress", BatchExportProgressEvent{
			TabID:   req.TabID,
			Current: i + 1,
			Total:   len(stmts),
			Name:    sheetName,
			Status:  "running",
		})

		if st.Kind != sqlparse.KindQuery {
			item.Status = "error"
			item.Error = "only SELECT/WITH statements are allowed in Batch Export"
			item.ElapsedMs = time.Since(itemStart).Milliseconds()
			result.Items = append(result.Items, item)
			result.ErrorCount++
			if combinedBW != nil {
				_, _ = fmt.Fprintf(combinedBW, "-- [ERROR %02d] %s: %s\n\n", item.Index, item.TableName, sqlCommentSafe(item.Error))
			}
			q.emitter.Emit("batch-export:progress", BatchExportProgressEvent{
				TabID: req.TabID, Current: i + 1, Total: len(stmts), Name: sheetName, Status: "error",
			})
			if !req.ContinueOnError {
				break
			}
			continue
		}

		stmtCtx := runCtx
		var stmtCancel context.CancelFunc
		if perQueryTimeoutSec > 0 {
			stmtCtx, stmtCancel = context.WithTimeout(runCtx, time.Duration(perQueryTimeoutSec)*time.Second)
		}
		rows, qErr := sess.QueryContext(stmtCtx, st.Text)
		if qErr != nil {
			if stmtCancel != nil {
				stmtCancel()
			}
			if runCtx.Err() != nil {
				item.Status = "cancelled"
				item.Error = "cancelled"
				item.ElapsedMs = time.Since(itemStart).Milliseconds()
				result.Items = append(result.Items, item)
				result.Cancelled = true
				break
			}
			item.Status = "error"
			item.Error = qErr.Error()
			item.ElapsedMs = time.Since(itemStart).Milliseconds()
			result.Items = append(result.Items, item)
			result.ErrorCount++
			if combinedBW != nil {
				_, _ = fmt.Fprintf(combinedBW, "-- [ERROR %02d] %s: %s\n\n", item.Index, item.TableName, sqlCommentSafe(item.Error))
			}
			q.emitter.Emit("batch-export:progress", BatchExportProgressEvent{
				TabID: req.TabID, Current: i + 1, Total: len(stmts), Name: sheetName, Status: "error",
			})
			if oracle.IsDisconnectError(qErr) || !req.ContinueOnError {
				break
			}
			continue
		}

		cols, _, colErr := inspectColumns(rows)
		if colErr != nil {
			_ = rows.Close()
			if stmtCancel != nil {
				stmtCancel()
			}
			item.Status = "error"
			item.Error = colErr.Error()
			item.ElapsedMs = time.Since(itemStart).Milliseconds()
			result.Items = append(result.Items, item)
			result.ErrorCount++
			if !req.ContinueOnError {
				break
			}
			continue
		}

		dest := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for ci := range dest {
			ptrs[ci] = &dest[ci]
		}

		hasFirst := rows.Next()
		var firstErr error
		if !hasFirst {
			firstErr = rows.Err()
		}
		if firstErr != nil {
			_ = rows.Close()
			if stmtCancel != nil {
				stmtCancel()
			}
			if runCtx.Err() != nil {
				item.Status = "cancelled"
				item.Error = "cancelled"
				item.ElapsedMs = time.Since(itemStart).Milliseconds()
				result.Items = append(result.Items, item)
				result.Cancelled = true
				break
			}
			item.Status = "error"
			item.Error = firstErr.Error()
			item.ElapsedMs = time.Since(itemStart).Milliseconds()
			result.Items = append(result.Items, item)
			result.ErrorCount++
			if combinedBW != nil {
				_, _ = fmt.Fprintf(combinedBW, "-- [ERROR %02d] %s: %s\n\n", item.Index, item.TableName, sqlCommentSafe(item.Error))
			}
			if oracle.IsDisconnectError(firstErr) || !req.ContinueOnError {
				break
			}
			continue
		}

		if !hasFirst && req.SkipEmpty {
			_ = rows.Close()
			if stmtCancel != nil {
				stmtCancel()
			}
			item.Status = "empty"
			item.ElapsedMs = time.Since(itemStart).Milliseconds()
			result.Items = append(result.Items, item)
			result.EmptyCount++
			if combinedBW != nil {
				_, _ = fmt.Fprintf(combinedBW, "-- [EMPTY %02d] %s (0 rows)\n\n", item.Index, item.TableName)
			}
			q.emitter.Emit("batch-export:progress", BatchExportProgressEvent{
				TabID: req.TabID, Current: i + 1, Total: len(stmts), Name: sheetName, Status: "empty",
			})
			continue
		}

		// Open sheet/file writers for this statement.
		var (
			xlFile      *excelize.File
			xlSW        *excelize.StreamWriter
			xlOutPath   string
			sqlFile     *os.File
			sqlBW       *bufio.Writer
			sqlOutPath  string
			exportIdx   []int
			insertPref  string
			insertCols  []int
			writeErr    error
			xlRowNum    = 2
			rowCount    = 0
		)

		filePrefix := fmt.Sprintf("%0*d_%s", perQueryDigits, i+1, sanitizeFileStem(sheetName))
		if wantXLSX {
			if isPerQuery {
				xlFile = excelize.NewFile()
				xlSheet := xlFile.GetSheetName(0)
				_ = xlFile.SetSheetName(xlSheet, sheetName)
				xlOutPath = filepath.Join(outDir, filePrefix+".xlsx")
				xlSW, writeErr = xlFile.NewStreamWriter(sheetName)
			} else {
				if _, err := combinedXL.NewSheet(sheetName); err != nil {
					writeErr = err
				} else {
					xlSW, writeErr = combinedXL.NewStreamWriter(sheetName)
				}
			}
			if writeErr == nil {
				exportIdx = make([]int, 0, len(cols))
				headers := make([]any, 0, len(cols))
				for ci, c := range cols {
					if c.Hidden {
						continue
					}
					exportIdx = append(exportIdx, ci)
					headers = append(headers, c.Name)
				}
				writeErr = xlSW.SetRow("A1", headers)
			}
		}

		if writeErr == nil && wantSQL {
			insertPref, insertCols = buildSQLInsertPrefix(sqlTableName, cols)
			if isPerQuery {
				sqlOutPath = filepath.Join(outDir, filePrefix+".sql")
				sqlFile, writeErr = os.Create(sqlOutPath)
				if writeErr == nil {
					sqlBW = bufio.NewWriter(sqlFile)
					_, writeErr = fmt.Fprintf(sqlBW, "-- Table: %s\n\n", sqlTableName)
				}
			} else {
				sqlBW = combinedBW
				_, writeErr = fmt.Fprintf(sqlBW, "-- [%02d] %s (sheet: %s)\n", item.Index, sqlTableName, sheetName)
			}
		}

		emitCurrentRow := func() error {
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			row := make([]CellValue, len(cols))
			for ci, raw := range dest {
				row[ci] = formatCellValue(raw, cols[ci])
			}
			if xlSW != nil {
				vals := make([]any, len(exportIdx))
				for outIdx, ci := range exportIdx {
					if row[ci].IsNull {
						vals[outIdx] = nil
					} else {
						vals[outIdx] = row[ci].Text
					}
				}
				cell, _ := excelize.CoordinatesToCellName(1, xlRowNum)
				xlRowNum++
				if err := xlSW.SetRow(cell, vals); err != nil {
					return err
				}
			}
			if sqlBW != nil {
				vals := make([]string, 0, len(insertCols))
				for _, ci := range insertCols {
					vals = append(vals, formatSQLInsertValue(cols[ci], row[ci]))
				}
				if _, err := fmt.Fprintf(sqlBW, "%s%s);\n", insertPref, strings.Join(vals, ", ")); err != nil {
					return err
				}
			}
			rowCount++
			return nil
		}

		if writeErr == nil && hasFirst {
			writeErr = emitCurrentRow()
			for writeErr == nil && rows.Next() {
				if runCtx.Err() != nil {
					writeErr = runCtx.Err()
					break
				}
				writeErr = emitCurrentRow()
			}
			if writeErr == nil {
				writeErr = rows.Err()
			}
		}

		_ = rows.Close()
		if stmtCancel != nil {
			stmtCancel()
		}

		if xlSW != nil {
			if fErr := xlSW.Flush(); writeErr == nil {
				writeErr = fErr
			}
		}
		if xlFile != nil {
			if writeErr == nil {
				writeErr = xlFile.SaveAs(xlOutPath)
				if writeErr == nil {
					item.Files = append(item.Files, xlOutPath)
				}
			}
			_ = xlFile.Close()
		} else if !isPerQuery && wantXLSX && writeErr == nil {
			item.Files = append(item.Files, combinedXLP)
		}

		if sqlBW != nil {
			if isPerQuery && sqlFile != nil {
				if writeErr == nil {
					_, writeErr = sqlBW.WriteString("COMMIT;\n")
					if fErr := sqlBW.Flush(); writeErr == nil {
						writeErr = fErr
					}
				}
				_ = sqlFile.Close()
				if writeErr == nil {
					item.Files = append(item.Files, sqlOutPath)
				}
			} else if !isPerQuery && wantSQL {
				_, _ = sqlBW.WriteString("\n")
				if writeErr == nil {
					item.Files = append(item.Files, combinedSQLP)
				}
			}
		}

		item.RowCount = rowCount
		item.ElapsedMs = time.Since(itemStart).Milliseconds()

		if writeErr != nil {
			if runCtx.Err() != nil {
				item.Status = "cancelled"
				item.Error = "cancelled"
				result.Items = append(result.Items, item)
				result.Cancelled = true
				break
			}
			item.Status = "error"
			item.Error = writeErr.Error()
			result.Items = append(result.Items, item)
			result.ErrorCount++
			if !req.ContinueOnError {
				break
			}
			continue
		}

		if rowCount == 0 {
			item.Status = "empty"
			result.EmptyCount++
		} else {
			item.Status = "ok"
			result.SuccessCount++
		}
		result.TotalRows += rowCount
		result.Items = append(result.Items, item)
		q.emitter.Emit("batch-export:progress", BatchExportProgressEvent{
			TabID: req.TabID, Current: i + 1, Total: len(stmts), Name: sheetName, Status: item.Status, Rows: rowCount,
		})
	}

	result.TotalElapsedMs = time.Since(started).Milliseconds()

	if !isPerQuery && wantXLSX && combinedXL != nil {
		if err := writeSummarySheet(combinedXL, result.Items); err != nil {
			return result, err
		}
		if err := combinedXL.SaveAs(combinedXLP); err != nil {
			return result, err
		}
		result.PrimaryFiles = append(result.PrimaryFiles, combinedXLP)
	}
	if !isPerQuery && wantSQL && combinedBW != nil {
		_, _ = fmt.Fprintf(combinedBW, "-- Summary: %d OK, %d empty, %d errors, %d rows\nCOMMIT;\n",
			result.SuccessCount, result.EmptyCount, result.ErrorCount, result.TotalRows)
		if err := combinedBW.Flush(); err != nil {
			return result, err
		}
		result.PrimaryFiles = append(result.PrimaryFiles, combinedSQLP)
	}
	if isPerQuery {
		if wantXLSX {
			sumXL := excelize.NewFile()
			_ = sumXL.SetSheetName(sumXL.GetSheetName(0), batchSummarySheet)
			sumPath := filepath.Join(outDir, "_SUMMARY.xlsx")
			if err := writeSummarySheet(sumXL, result.Items); err == nil {
				if err := sumXL.SaveAs(sumPath); err == nil {
					result.PrimaryFiles = append(result.PrimaryFiles, sumPath)
				}
			}
			_ = sumXL.Close()
		} else {
			sumPath := filepath.Join(outDir, "_SUMMARY.txt")
			if err := writeSummaryText(sumPath, result); err == nil {
				result.PrimaryFiles = append(result.PrimaryFiles, sumPath)
			}
		}
		if len(result.PrimaryFiles) == 0 {
			result.PrimaryFiles = []string{outDir}
		}
	}

	return result, nil
}
