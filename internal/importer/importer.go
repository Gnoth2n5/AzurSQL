package importer

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xuri/excelize/v2"
)

var (
	reNumberLiteral    = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	reOracleIdent      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_$#]*$`)
	reOracleTableName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_$#]*(\.[A-Za-z][A-Za-z0-9_$#]*)?$`)
	reSanitizeColChars = regexp.MustCompile(`[^A-Za-z0-9_$#]+`)
	reDateISOFull      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}$`)
	reDateISO          = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	reDateYMDFull      = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}$`)
	reDateYMD          = regexp.MustCompile(`^\d{4}/\d{2}/\d{2}$`)
	reDateMDYAmPm      = regexp.MustCompile(`^\d{1,2}/\d{1,2}/\d{4} \d{1,2}:\d{2}:\d{2}\s*[AaPp][Mm]$`)
	reDateMDYFull      = regexp.MustCompile(`^\d{1,2}/\d{1,2}/\d{4} \d{1,2}:\d{2}:\d{2}$`)
	reDateMDY          = regexp.MustCompile(`^\d{1,2}/\d{1,2}/\d{4}$`)
)

// ColumnMap maps a source Excel/CSV column to an Oracle column or extracted parameter.
type ColumnMap struct {
	SourceIndex  int    `json:"sourceIndex"`
	SourceName   string `json:"sourceName"`
	TargetColumn string `json:"targetColumn"`
	DataType     string `json:"dataType"` // VARCHAR2 | NUMBER | DATE
	SqlExpr      string `json:"sqlExpr,omitempty"`
	Include      bool   `json:"include"`
	IsKey        bool   `json:"isKey,omitempty"`
}

// PreviewRequest configures a bounded preview read (default 10 rows) of an Excel/CSV file.
type PreviewRequest struct {
	FilePath       string `json:"filePath"`
	SheetName      string `json:"sheetName,omitempty"`
	Delimiter      string `json:"delimiter,omitempty"`
	HasHeader      bool   `json:"hasHeader"`
	SkipEmptyLines bool   `json:"skipEmptyLines,omitempty"`
	MaxRows        int    `json:"maxRows,omitempty"`
}

// PreviewResult returns sheet metadata, headers, sample rows, and inferred column mappings.
type PreviewResult struct {
	FilePath         string      `json:"filePath"`
	FileType         string      `json:"fileType"` // xlsx | csv
	Sheets           []string    `json:"sheets,omitempty"`
	ActiveSheet      string      `json:"activeSheet,omitempty"`
	Headers          []string    `json:"headers"`
	Rows             [][]string  `json:"rows"`
	TotalRows        int         `json:"totalRows"`
	SuggestedColumns []ColumnMap `json:"suggestedColumns"`
}

// BuildRequest builds Oracle INSERT batches or extracts a deduplicated CSV parameter list.
type BuildRequest struct {
	FilePath       string      `json:"filePath"`
	SheetName      string      `json:"sheetName,omitempty"`
	Delimiter      string      `json:"delimiter,omitempty"`
	HasHeader      bool        `json:"hasHeader"`
	TrimValues     bool        `json:"trimValues"`
	SkipEmptyLines bool        `json:"skipEmptyLines,omitempty"`
	StartRow       int         `json:"startRow,omitempty"` // 1-indexed data row
	EndRow         int         `json:"endRow,omitempty"`   // 1-indexed inclusive
	TargetMode     string      `json:"targetMode"`         // table | param
	TargetOwner    string      `json:"targetOwner,omitempty"`
	TargetTable    string      `json:"targetTable,omitempty"`
	DuplicateMode  string      `json:"duplicateMode,omitempty"` // normal | overwrite | ignore
	BatchSize      int         `json:"batchSize,omitempty"`
	Columns        []ColumnMap `json:"columns"`
}

// BuildResult holds generated SQL batches (table mode) or extracted unique values (param mode).
type BuildResult struct {
	TargetMode      string   `json:"targetMode"`
	TotalRows       int      `json:"totalRows"`
	Batches         []string `json:"batches,omitempty"`
	ExtractedValues string   `json:"extractedValues,omitempty"`
	ExtractedCount  int      `json:"extractedCount,omitempty"`
}

type rawTableData struct {
	fileType    string
	sheets      []string
	activeSheet string
	headers     []string
	rows        [][]string
	totalRows   int
}

func quoteSQLString(val string) string {
	return "'" + strings.ReplaceAll(val, "'", "''") + "'"
}

func parseDelimiter(raw string) rune {
	switch raw {
	case ";":
		return ';'
	case `\t`, "\t":
		return '\t'
	case "|":
		return '|'
	default:
		return ','
	}
}

func isRawRowEmpty(row []string) bool {
	for _, v := range row {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func readTabularFile(filePath, sheetName, delimiter string, hasHeader, skipEmpty bool, maxRows int) (rawTableData, error) {
	cleanPath := strings.TrimSpace(filePath)
	if cleanPath == "" {
		return rawTableData{}, errors.New("import file path is required")
	}
	ext := strings.ToLower(filepath.Ext(cleanPath))

	var allRows [][]string
	var td rawTableData

	switch ext {
	case ".xlsx", ".xlsm":
		td.fileType = "xlsx"
		f, err := excelize.OpenFile(cleanPath)
		if err != nil {
			return rawTableData{}, fmt.Errorf("open Excel file: %w", err)
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return rawTableData{}, errors.New("Excel workbook contains no sheets")
		}
		td.sheets = sheets
		active := strings.TrimSpace(sheetName)
		if active == "" {
			active = sheets[0]
		} else {
			found := false
			for _, s := range sheets {
				if s == active {
					found = true
					break
				}
			}
			if !found {
				return rawTableData{}, fmt.Errorf("sheet %q not found in workbook", active)
			}
		}
		td.activeSheet = active
		rows, err := f.GetRows(active)
		if err != nil {
			return rawTableData{}, fmt.Errorf("read sheet %q: %w", active, err)
		}
		allRows = rows
	case ".csv", ".txt", ".tsv":
		td.fileType = "csv"
		data, err := os.ReadFile(cleanPath)
		if err != nil {
			return rawTableData{}, fmt.Errorf("read CSV file: %w", err)
		}
		// Strip UTF-8 BOM so the first column header stays clean.
		data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
		r := csv.NewReader(bytes.NewReader(data))
		if ext == ".tsv" && delimiter == "" {
			r.Comma = '\t'
		} else {
			r.Comma = parseDelimiter(delimiter)
		}
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		rows, err := r.ReadAll()
		if err != nil {
			return rawTableData{}, fmt.Errorf("parse CSV file: %w", err)
		}
		allRows = rows
	default:
		return rawTableData{}, fmt.Errorf("unsupported import file type %q (expected .xlsx, .csv, .tsv, or .txt)", ext)
	}

	if len(allRows) == 0 {
		return td, nil
	}

	maxCols := 0
	for _, row := range allRows {
		if len(row) > maxCols {
			maxCols = len(row)
		}
	}

	startRow := 0
	if hasHeader {
		hdr := make([]string, maxCols)
		for i := 0; i < maxCols; i++ {
			val := ""
			if i < len(allRows[0]) {
				val = strings.TrimSpace(allRows[0][i])
			}
			if val == "" {
				val = fmt.Sprintf("COL_%d", i+1)
			}
			hdr[i] = val
		}
		td.headers = hdr
		startRow = 1
	} else {
		hdr := make([]string, maxCols)
		for i := 0; i < maxCols; i++ {
			hdr[i] = fmt.Sprintf("COL_%d", i+1)
		}
		td.headers = hdr
	}

	rawData := allRows[startRow:]
	dataRows := rawData
	if skipEmpty {
		filtered := make([][]string, 0, len(rawData))
		for _, row := range rawData {
			if !isRawRowEmpty(row) {
				filtered = append(filtered, row)
			}
		}
		dataRows = filtered
	}

	td.totalRows = len(dataRows)

	limit := len(dataRows)
	if maxRows > 0 && maxRows < limit {
		limit = maxRows
	}
	td.rows = make([][]string, limit)
	for i := 0; i < limit; i++ {
		padded := make([]string, maxCols)
		copy(padded, dataRows[i])
		td.rows[i] = padded
	}
	return td, nil
}

func sanitizeColumnName(raw string, idx int) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = reSanitizeColChars.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		return fmt.Sprintf("COL_%d", idx+1)
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "C_" + s
	}
	if len(s) > 30 {
		s = s[:30]
	}
	return s
}

func inferColumnType(rows [][]string, colIdx int) string {
	nonEmpty := 0
	allNum := true
	for _, r := range rows {
		if colIdx >= len(r) {
			continue
		}
		v := strings.TrimSpace(r[colIdx])
		if v == "" {
			continue
		}
		nonEmpty++
		if !reNumberLiteral.MatchString(v) {
			allNum = false
			break
		}
	}
	if nonEmpty > 0 && allNum {
		return "NUMBER"
	}
	return "VARCHAR2"
}

// PreviewImportFile reads up to MaxRows (default 10, clamped 1..50) and returns headers,
// sample rows, sheet names (for Excel), and inferred column mappings.
func PreviewImportFile(req PreviewRequest) (PreviewResult, error) {
	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = 10
	} else if maxRows > 50 {
		maxRows = 50
	}

	td, err := readTabularFile(req.FilePath, req.SheetName, req.Delimiter, req.HasHeader, req.SkipEmptyLines, maxRows)
	if err != nil {
		return PreviewResult{}, err
	}

	suggested := make([]ColumnMap, len(td.headers))
	for i, h := range td.headers {
		suggested[i] = ColumnMap{
			SourceIndex:  i,
			SourceName:   h,
			TargetColumn: sanitizeColumnName(h, i),
			DataType:     inferColumnType(td.rows, i),
			Include:      true,
		}
	}

	return PreviewResult{
		FilePath:         req.FilePath,
		FileType:         td.fileType,
		Sheets:           td.sheets,
		ActiveSheet:      td.activeSheet,
		Headers:          td.headers,
		Rows:             td.rows,
		TotalRows:        td.totalRows,
		SuggestedColumns: suggested,
	}, nil
}

func isSelectedColsEmpty(row []string, cols []ColumnMap, trim bool) bool {
	for _, c := range cols {
		if c.SourceIndex < 0 || c.SourceIndex >= len(row) {
			continue
		}
		v := row[c.SourceIndex]
		if trim {
			v = strings.TrimSpace(v)
		}
		if v != "" {
			return false
		}
	}
	return true
}

func resolveFullTableName(owner, table string) (string, error) {
	tbl := strings.TrimSpace(table)
	own := strings.TrimSpace(owner)
	if tbl == "" {
		return "", errors.New("target table name is required")
	}
	if own != "" && !strings.Contains(tbl, ".") {
		tbl = own + "." + tbl
	}
	if !reOracleTableName.MatchString(tbl) {
		return "", fmt.Errorf("invalid target table name %q (use TABLE or OWNER.TABLE)", tbl)
	}
	return strings.ToUpper(tbl), nil
}

func formatDateExpr(raw string) string {
	s := strings.TrimSpace(raw)
	switch {
	case reDateISOFull.MatchString(s):
		s = strings.Replace(s, "T", " ", 1)
		return fmt.Sprintf("TO_DATE(%s, 'YYYY-MM-DD HH24:MI:SS')", quoteSQLString(s))
	case reDateISO.MatchString(s):
		return fmt.Sprintf("TO_DATE(%s, 'YYYY-MM-DD')", quoteSQLString(s))
	case reDateYMDFull.MatchString(s):
		return fmt.Sprintf("TO_DATE(%s, 'YYYY/MM/DD HH24:MI:SS')", quoteSQLString(s))
	case reDateYMD.MatchString(s):
		return fmt.Sprintf("TO_DATE(%s, 'YYYY/MM/DD')", quoteSQLString(s))
	case reDateMDYAmPm.MatchString(s):
		return fmt.Sprintf("TO_DATE(%s, 'MM/DD/YYYY HH:MI:SS AM')", quoteSQLString(s))
	case reDateMDYFull.MatchString(s):
		return fmt.Sprintf("TO_DATE(%s, 'MM/DD/YYYY HH24:MI:SS')", quoteSQLString(s))
	case reDateMDY.MatchString(s):
		return fmt.Sprintf("TO_DATE(%s, 'MM/DD/YYYY')", quoteSQLString(s))
	default:
		// Fall back to Oracle session NLS_DATE_FORMAT; per-column SQL Expr can override explicitly.
		return quoteSQLString(s)
	}
}

func formatCellExpr(c ColumnMap, raw string, rowIdx int, colName string) (string, error) {
	sqlExpr := strings.TrimSpace(c.SqlExpr)
	if raw == "" {
		if sqlExpr != "" {
			return strings.ReplaceAll(sqlExpr, "#", "NULL"), nil
		}
		return "NULL", nil
	}

	var expr string
	switch strings.ToUpper(strings.TrimSpace(c.DataType)) {
	case "NUMBER":
		numStr := strings.TrimSpace(raw)
		if !reNumberLiteral.MatchString(numStr) {
			return "", fmt.Errorf("row %d column %s: %q is not a valid NUMBER", rowIdx+1, colName, raw)
		}
		expr = numStr
	case "DATE":
		// When user supplies a custom SQL Expr (e.g. TO_DATE(#, 'DD/MM/YYYY')), pass the raw quoted
		// literal into # so we never double-wrap with TO_DATE.
		if sqlExpr != "" {
			expr = quoteSQLString(strings.TrimSpace(raw))
		} else {
			expr = formatDateExpr(raw)
		}
	default:
		expr = quoteSQLString(raw)
	}
	if sqlExpr != "" {
		expr = strings.ReplaceAll(sqlExpr, "#", expr)
	}
	return expr, nil
}

// BuildImportBatches converts an Excel/CSV file into either Oracle INSERT/INSERT ALL batches
// (normal), MERGE batches (overwrite/ignore duplicates), or a deduplicated CSV parameter list (param).
func BuildImportBatches(req BuildRequest) (BuildResult, error) {
	included := make([]ColumnMap, 0, len(req.Columns))
	for _, c := range req.Columns {
		if c.Include {
			included = append(included, c)
		}
	}
	if len(included) == 0 {
		return BuildResult{}, errors.New("select at least one column to import")
	}

	td, err := readTabularFile(req.FilePath, req.SheetName, req.Delimiter, req.HasHeader, req.SkipEmptyLines, 0)
	if err != nil {
		return BuildResult{}, err
	}

	// Optional 1-indexed data row range.
	rows := td.rows
	if req.StartRow > 1 {
		startIdx := req.StartRow - 1
		if startIdx >= len(rows) {
			rows = nil
		} else {
			rows = rows[startIdx:]
		}
	}
	if req.EndRow > 0 {
		offset := 0
		if req.StartRow > 1 {
			offset = req.StartRow - 1
		}
		maxLen := req.EndRow - offset
		if maxLen <= 0 {
			rows = nil
		} else if maxLen < len(rows) {
			rows = rows[:maxLen]
		}
	}

	mode := strings.ToLower(strings.TrimSpace(req.TargetMode))
	if mode == "" {
		mode = "table"
	}

	// Mode 1: Extract distinct values from the first selected column into a parameter list.
	if mode == "param" {
		srcIdx := included[0].SourceIndex
		seen := make(map[string]struct{})
		vals := make([]string, 0)
		nonEmptyRows := 0
		for _, row := range rows {
			if srcIdx < 0 || srcIdx >= len(row) {
				continue
			}
			v := row[srcIdx]
			if req.TrimValues {
				v = strings.TrimSpace(v)
			}
			if v == "" {
				continue
			}
			nonEmptyRows++
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				vals = append(vals, v)
			}
		}
		return BuildResult{
			TargetMode:      "param",
			TotalRows:       nonEmptyRows,
			ExtractedValues: strings.Join(vals, ", "),
			ExtractedCount:  len(vals),
		}, nil
	}

	// Mode 2: Build Oracle INSERT / MERGE batches.
	if mode != "table" {
		return BuildResult{}, fmt.Errorf("unsupported import targetMode %q", req.TargetMode)
	}
	targetTable, err := resolveFullTableName(req.TargetOwner, req.TargetTable)
	if err != nil {
		return BuildResult{}, err
	}

	colNames := make([]string, len(included))
	keyIndices := make([]int, 0)
	nonKeyIndices := make([]int, 0)
	for i, c := range included {
		name := strings.TrimSpace(c.TargetColumn)
		if !reOracleIdent.MatchString(name) {
			return BuildResult{}, fmt.Errorf("invalid target column name %q", c.TargetColumn)
		}
		colNames[i] = strings.ToUpper(name)
		if c.IsKey {
			keyIndices = append(keyIndices, i)
		} else {
			nonKeyIndices = append(nonKeyIndices, i)
		}
	}
	colList := strings.Join(colNames, ", ")

	dupMode := strings.ToLower(strings.TrimSpace(req.DuplicateMode))
	if dupMode == "" {
		dupMode = "normal"
	}
	if dupMode != "normal" && dupMode != "overwrite" && dupMode != "ignore" {
		return BuildResult{}, fmt.Errorf("unsupported duplicateMode %q", req.DuplicateMode)
	}
	if (dupMode == "overwrite" || dupMode == "ignore") && len(keyIndices) == 0 {
		return BuildResult{}, errors.New("select at least one Key column (or click Load Columns) when using Overwrite or Ignore duplicates")
	}

	batchSize := req.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	} else if batchSize > 500 {
		batchSize = 500
	}

	formattedRows := make([][]string, 0, len(rows))
	keyPos := make(map[string]int)
	for rowIdx, row := range rows {
		if isSelectedColsEmpty(row, included, req.TrimValues) {
			continue
		}
		parts := make([]string, len(included))
		for i, c := range included {
			raw := ""
			if c.SourceIndex >= 0 && c.SourceIndex < len(row) {
				raw = row[c.SourceIndex]
			}
			if req.TrimValues {
				raw = strings.TrimSpace(raw)
			}
			expr, fErr := formatCellExpr(c, raw, rowIdx, colNames[i])
			if fErr != nil {
				return BuildResult{}, fErr
			}
			parts[i] = expr
		}

		// Deduplicate duplicate keys inside the payload so Oracle MERGE never hits ORA-30926.
		if dupMode == "overwrite" || dupMode == "ignore" {
			var kb strings.Builder
			for _, ki := range keyIndices {
				kb.WriteString(parts[ki])
				kb.WriteByte('\x00')
			}
			k := kb.String()
			if existingIdx, seen := keyPos[k]; seen {
				if dupMode == "overwrite" {
					formattedRows[existingIdx] = parts
				}
				continue
			}
			keyPos[k] = len(formattedRows)
		}
		formattedRows = append(formattedRows, parts)
	}

	if len(formattedRows) == 0 {
		return BuildResult{TargetMode: "table", TotalRows: 0}, nil
	}

	batches := make([]string, 0, (len(formattedRows)+batchSize-1)/batchSize)
	for start := 0; start < len(formattedRows); start += batchSize {
		end := start + batchSize
		if end > len(formattedRows) {
			end = len(formattedRows)
		}
		chunk := formattedRows[start:end]

		if dupMode == "overwrite" || dupMode == "ignore" {
			var sb strings.Builder
			sb.WriteString("MERGE INTO ")
			sb.WriteString(targetTable)
			sb.WriteString(" t\nUSING (\n")
			for ri, parts := range chunk {
				if ri > 0 {
					sb.WriteString("\n  UNION ALL\n")
				}
				sb.WriteString("  SELECT ")
				for ci, expr := range parts {
					if ci > 0 {
						sb.WriteString(", ")
					}
					sb.WriteString(expr)
					sb.WriteString(` AS "C`)
					sb.WriteString(fmt.Sprint(ci))
					sb.WriteByte('"')
				}
				sb.WriteString(" FROM DUAL")
			}
			sb.WriteString("\n) s\nON (")
			for i, ki := range keyIndices {
				if i > 0 {
					sb.WriteString(" AND ")
				}
				sb.WriteString(fmt.Sprintf(`t.%s = s."C%d"`, colNames[ki], ki))
			}
			sb.WriteString(")\n")
			if dupMode == "overwrite" && len(nonKeyIndices) > 0 {
				sb.WriteString("WHEN MATCHED THEN UPDATE SET ")
				for i, ni := range nonKeyIndices {
					if i > 0 {
						sb.WriteString(", ")
					}
					sb.WriteString(fmt.Sprintf(`t.%s = s."C%d"`, colNames[ni], ni))
				}
				sb.WriteByte('\n')
			}
			sb.WriteString("WHEN NOT MATCHED THEN INSERT (")
			sb.WriteString(colList)
			sb.WriteString(") VALUES (")
			for ci := range included {
				if ci > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString(fmt.Sprintf(`s."C%d"`, ci))
			}
			sb.WriteByte(')')
			batches = append(batches, sb.String())
			continue
		}

		if len(chunk) == 1 {
			batches = append(batches, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", targetTable, colList, strings.Join(chunk[0], ", ")))
			continue
		}
		var sb strings.Builder
		sb.WriteString("INSERT ALL\n")
		for _, parts := range chunk {
			sb.WriteString("  INTO ")
			sb.WriteString(targetTable)
			sb.WriteString(" (")
			sb.WriteString(colList)
			sb.WriteString(") VALUES (")
			sb.WriteString(strings.Join(parts, ", "))
			sb.WriteString(")\n")
		}
		sb.WriteString("SELECT 1 FROM DUAL")
		batches = append(batches, sb.String())
	}

	return BuildResult{
		TargetMode: "table",
		TotalRows:  len(formattedRows),
		Batches:    batches,
	}, nil
}
