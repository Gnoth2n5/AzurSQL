package importer

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// BulkColumnKind identifies the driver-agnostic typed storage for a column in BulkInsertPlan.
type BulkColumnKind string

const (
	BulkColString    BulkColumnKind = "string"
	BulkColNumber    BulkColumnKind = "number"
	BulkColTimestamp BulkColumnKind = "timestamp"
)

// BulkColumn holds columnar values ready for Oracle Array Bind execution.
type BulkColumn struct {
	Name       string
	Kind       BulkColumnKind
	Strings    []sql.NullString
	Timestamps []sql.NullTime
}

// BulkInsertPlan is a driver-agnostic INSERT plan with positional binds (:1, :2, ...).
type BulkInsertPlan struct {
	TargetTable string
	SQL         string
	BindCols    []int // maps each positional bind :1..:N to Columns[idx]
	Columns     []BulkColumn
	TotalRows   int
	BatchSize   int
}

type dateLayout struct {
	re     interface{ MatchString(string) bool }
	layout string
}

var knownDateLayouts = []dateLayout{
	{reDateISOFull, "2006-01-02 15:04:05"},
	{reDateISO, "2006-01-02"},
	{reDateYMDFull, "2006/01/02 15:04:05"},
	{reDateYMD, "2006/01/02"},
	{reDateMDYAmPm, "1/2/2006 3:04:05 PM"},
	{reDateMDYFull, "1/2/2006 15:04:05"},
	{reDateMDY, "1/2/2006"},
}

func parseKnownDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if reDateISOFull.MatchString(s) {
		s = strings.Replace(s, "T", " ", 1)
	}
	for _, dl := range knownDateLayouts {
		if !dl.re.MatchString(s) {
			continue
		}
		candidate := s
		if dl.layout == "1/2/2006 3:04:05 PM" {
			candidate = strings.ToUpper(candidate)
		}
		t, err := time.Parse(dl.layout, candidate)
		if err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// PrepareBulkInsert converts an Excel/CSV file into a positional INSERT plan suitable for
// native Oracle Array Bind execution (normal table insert mode only).
func PrepareBulkInsert(req BuildRequest) (BulkInsertPlan, error) {
	mode := strings.ToLower(strings.TrimSpace(req.TargetMode))
	if mode == "" {
		mode = "table"
	}
	if mode != "table" {
		return BulkInsertPlan{}, fmt.Errorf("bulk insert requires targetMode=table, got %q", req.TargetMode)
	}
	dupMode := strings.ToLower(strings.TrimSpace(req.DuplicateMode))
	if dupMode == "" {
		dupMode = "normal"
	}
	if dupMode != "normal" {
		return BulkInsertPlan{}, fmt.Errorf("bulk insert only supports duplicateMode=normal, got %q", req.DuplicateMode)
	}

	included := make([]ColumnMap, 0, len(req.Columns))
	for _, c := range req.Columns {
		if c.Include {
			included = append(included, c)
		}
	}
	if len(included) == 0 {
		return BulkInsertPlan{}, errors.New("select at least one column to import")
	}

	targetTable, err := resolveFullTableName(req.TargetOwner, req.TargetTable)
	if err != nil {
		return BulkInsertPlan{}, err
	}

	colNames := make([]string, len(included))
	for i, c := range included {
		name := strings.TrimSpace(c.TargetColumn)
		if !reOracleIdent.MatchString(name) {
			return BulkInsertPlan{}, fmt.Errorf("invalid target column name %q", c.TargetColumn)
		}
		colNames[i] = strings.ToUpper(name)
	}

	batchSize := req.BatchSize
	if batchSize <= 0 {
		batchSize = 500
	} else if batchSize > 5000 {
		batchSize = 5000
	}

	td, err := readTabularFile(req.FilePath, req.SheetName, req.Delimiter, req.HasHeader, req.SkipEmptyLines, 0)
	if err != nil {
		return BulkInsertPlan{}, err
	}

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

	// Build positional INSERT SQL and bind mapping.
	bindCols := make([]int, 0, len(included))
	valExprs := make([]string, len(included))
	bindIdx := 1
	for i, c := range included {
		sqlExpr := strings.TrimSpace(c.SqlExpr)
		if sqlExpr == "" {
			valExprs[i] = fmt.Sprintf(":%d", bindIdx)
			bindCols = append(bindCols, i)
			bindIdx++
			continue
		}
		if !strings.Contains(sqlExpr, "#") {
			valExprs[i] = sqlExpr
			continue
		}
		var sb strings.Builder
		for _, ch := range sqlExpr {
			if ch == '#' {
				sb.WriteString(fmt.Sprintf(":%d", bindIdx))
				bindCols = append(bindCols, i)
				bindIdx++
			} else {
				sb.WriteRune(ch)
			}
		}
		valExprs[i] = sb.String()
	}

	insertSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		targetTable,
		strings.Join(colNames, ", "),
		strings.Join(valExprs, ", "),
	)

	// Filter non-empty rows identically to BuildImportBatches.
	validRows := make([][]string, 0, len(rows))
	for _, row := range rows {
		if isSelectedColsEmpty(row, included, req.TrimValues) {
			continue
		}
		validRows = append(validRows, row)
	}
	totalRows := len(validRows)
	if totalRows == 0 {
		return BulkInsertPlan{
			TargetTable: targetTable,
			SQL:         insertSQL,
			BindCols:    bindCols,
			BatchSize:   batchSize,
		}, nil
	}

	cols := make([]BulkColumn, len(included))
	for i, c := range included {
		sqlExpr := strings.TrimSpace(c.SqlExpr)
		dt := strings.ToUpper(strings.TrimSpace(c.DataType))
		bc := BulkColumn{
			Name:    colNames[i],
			Kind:    BulkColString,
			Strings: make([]sql.NullString, totalRows),
		}
		// Columns with a literal-only SqlExpr (no '#') aren't bound at all.
		if sqlExpr != "" && !strings.Contains(sqlExpr, "#") {
			cols[i] = bc
			continue
		}

		allDatesValid := dt == "DATE" && sqlExpr == ""
		if allDatesValid {
			bc.Timestamps = make([]sql.NullTime, totalRows)
		}

		for rIdx, row := range validRows {
			raw := ""
			if c.SourceIndex >= 0 && c.SourceIndex < len(row) {
				raw = row[c.SourceIndex]
			}
			if req.TrimValues {
				raw = strings.TrimSpace(raw)
			}
			if raw == "" {
				continue
			}

			if dt == "NUMBER" {
				numStr := strings.TrimSpace(raw)
				if !reNumberLiteral.MatchString(numStr) {
					return BulkInsertPlan{}, fmt.Errorf("row %d column %s: %q is not a valid NUMBER", rIdx+1, colNames[i], raw)
				}
				bc.Strings[rIdx] = sql.NullString{String: numStr, Valid: true}
				continue
			}

			bc.Strings[rIdx] = sql.NullString{String: raw, Valid: true}
			if allDatesValid {
				if t, ok := parseKnownDate(raw); ok {
					bc.Timestamps[rIdx] = sql.NullTime{Time: t, Valid: true}
				} else {
					allDatesValid = false
					bc.Timestamps = nil
				}
			}
		}

		if sqlExpr == "" {
			if dt == "NUMBER" {
				bc.Kind = BulkColNumber
			} else if allDatesValid {
				bc.Kind = BulkColTimestamp
			}
		}
		cols[i] = bc
	}

	return BulkInsertPlan{
		TargetTable: targetTable,
		SQL:         insertSQL,
		BindCols:    bindCols,
		Columns:     cols,
		TotalRows:   totalRows,
		BatchSize:   batchSize,
	}, nil
}
