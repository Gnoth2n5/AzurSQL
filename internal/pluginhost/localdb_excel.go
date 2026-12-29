package pluginhost

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"azursql/internal/applog"

	"github.com/xuri/excelize/v2"
)

const (
	ldbMaxImportBytes = 50 << 20 // 50 MB max xlsx/csv upload
	ldbThumbMaxW      = 160
	ldbThumbMaxH      = 120
)

var (
	reISODate        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	reBadFileChars   = regexp.MustCompile(`[\\/:*?"<>|]+`)
	reBadSheetChars  = regexp.MustCompile(`[\\/?*\[\]:]+`)
	reHexColor       = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	defaultTagColors = []string{"#C93B3B", "#B86B00", "#11769C", "#5E8F22", "#6D4C9C", "#475569"}
)

// makeThumbnailJPEG decodes a JPEG/PNG/GIF image and produces a <=160x120 JPEG thumbnail.
func makeThumbnailJPEG(raw []byte) ([]byte, int, int, error) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, err
	}
	b := src.Bounds()
	origW, origH := b.Dx(), b.Dy()
	if origW <= 0 || origH <= 0 {
		return nil, 0, 0, errors.New("empty image dimensions")
	}
	tw, th := origW, origH
	if tw > ldbThumbMaxW {
		th = th * ldbThumbMaxW / tw
		tw = ldbThumbMaxW
	}
	if th > ldbThumbMaxH {
		tw = tw * ldbThumbMaxH / th
		th = ldbThumbMaxH
	}
	if tw < 1 {
		tw = 1
	}
	if th < 1 {
		th = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	for y := 0; y < th; y++ {
		sy := b.Min.Y + y*origH/th
		for x := 0; x < tw; x++ {
			sx := b.Min.X + x*origW/tw
			c := src.At(sx, sy)
			r, g, bl, a := c.RGBA()
			if a == 0 {
				continue
			}
			// Alpha composite over white background.
			af := float64(a) / 65535.0
			rf := uint8((float64(r>>8))*af + 255*(1-af))
			gf := uint8((float64(g>>8))*af + 255*(1-af))
			bf := uint8((float64(bl>>8))*af + 255*(1-af))
			dst.SetRGBA(x, y, color.RGBA{R: rf, G: gf, B: bf, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 78}); err != nil {
		return nil, origW, origH, err
	}
	return buf.Bytes(), origW, origH, nil
}

func readUploadFile(r *http.Request) (raw []byte, filename string, err error) {
	if err := r.ParseMultipartForm(ldbMaxImportBytes + (2 << 20)); err != nil {
		return nil, "", errors.New("invalid or oversized upload (max 50 MB)")
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return nil, "", errors.New("missing upload field 'file'")
	}
	defer f.Close()
	raw, err = io.ReadAll(io.LimitReader(f, ldbMaxImportBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) == 0 || len(raw) > ldbMaxImportBytes {
		return nil, "", errors.New("file must be between 1 byte and 50 MB")
	}
	if hdr != nil {
		filename = hdr.Filename
	}
	return raw, filename, nil
}

func inferColumnDefs(headers []string, sampleRows [][]string, picColCount map[int]int) []LocalDBColumn {
	used := make(map[string]bool)
	cols := make([]LocalDBColumn, 0, len(headers))
	for idx, h := range headers {
		disp := strings.TrimSpace(h)
		if disp == "" {
			disp = fmt.Sprintf("Column %d", idx+1)
		}
		name := uniqueIdent(sanitizeIdent(disp, fmt.Sprintf("col_%d", idx+1)), used)
		typ := "text"
		if picColCount[idx] > 0 {
			typ = "image"
		} else {
			nonEmpty := 0
			allNum := true
			allDate := true
			limit := min(len(sampleRows), 50)
			for r := 0; r < limit; r++ {
				if idx >= len(sampleRows[r]) {
					continue
				}
				v := strings.TrimSpace(sampleRows[r][idx])
				if v == "" {
					continue
				}
				nonEmpty++
				if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64); err != nil {
					allNum = false
				}
				if !reISODate.MatchString(v) {
					allDate = false
				}
			}
			if nonEmpty > 0 {
				if allDate {
					typ = "date"
				} else if allNum {
					typ = "number"
				}
			}
		}
		cols = append(cols, LocalDBColumn{
			Name:        name,
			DisplayName: disp,
			Type:        typ,
			Options:     []SelectOption{},
			Width:       defaultColWidth(typ),
			SortOrder:   idx,
		})
	}
	return cols
}

func parseSpreadsheetRows(raw []byte, filename, wantedSheet string) (fileType string, sheets []string, activeSheet string, headers []string, dataRows [][]string, picCells map[string]int, picByRowCol map[int]map[int][]string, xl *excelize.File, err error) {
	ext := strings.ToLower(filepath.Ext(filename))
	picCells = make(map[string]int)
	picByRowCol = make(map[int]map[int][]string)
	if ext == ".csv" || ext == ".txt" {
		fileType = "csv"
		clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		rd := csv.NewReader(bytes.NewReader(clean))
		rd.FieldsPerRecord = -1
		rd.LazyQuotes = true
		all, rerr := rd.ReadAll()
		if rerr != nil {
			err = fmt.Errorf("parse csv: %w", rerr)
			return
		}
		sheets = []string{"CSV"}
		activeSheet = "CSV"
		if len(all) > 0 {
			headers = all[0]
			dataRows = all[1:]
		}
		return
	}
	fileType = "xlsx"
	xl, err = excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		err = fmt.Errorf("open excel: %w", err)
		return
	}
	sheets = xl.GetSheetList()
	if len(sheets) == 0 {
		err = errors.New("workbook has no sheets")
		return
	}
	activeSheet = sheets[0]
	for _, sh := range sheets {
		if sh == wantedSheet {
			activeSheet = sh
			break
		}
	}
	all, rerr := xl.GetRows(activeSheet)
	if rerr != nil {
		err = fmt.Errorf("read sheet %q: %w", activeSheet, rerr)
		return
	}
	maxCols := 0
	if len(all) > 0 {
		headers = all[0]
		dataRows = all[1:]
		maxCols = len(headers)
		for _, row := range dataRows {
			if len(row) > maxCols {
				maxCols = len(row)
			}
		}
	}
	// Scan embedded picture cells so columns with pictures are detected as image columns.
	if cells, perr := xl.GetPictureCells(activeSheet); perr == nil {
		for _, cell := range cells {
			col1, row1, cerr := excelize.CellNameToCoordinates(cell)
			if cerr != nil || row1 < 2 {
				continue
			}
			cIdx := col1 - 1
			rIdx := row1 - 2 // index into dataRows (0-based after header row)
			if cIdx+1 > maxCols {
				maxCols = cIdx + 1
			}
			picCells[cell]++
			if picByRowCol[rIdx] == nil {
				picByRowCol[rIdx] = make(map[int][]string)
			}
			picByRowCol[rIdx][cIdx] = append(picByRowCol[rIdx][cIdx], cell)
		}
	}
	for len(headers) < maxCols {
		headers = append(headers, fmt.Sprintf("Column %d", len(headers)+1))
	}
	return
}

func (s *localDBService) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	raw, filename, err := readUploadFile(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	wantedSheet := r.FormValue("sheet")
	fileType, sheets, activeSheet, headers, dataRows, picCells, picByRowCol, xl, err := parseSpreadsheetRows(raw, filename, wantedSheet)
	if xl != nil {
		defer xl.Close()
	}
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	picColCount := make(map[int]int)
	for _, colMap := range picByRowCol {
		for cIdx, cellList := range colMap {
			picColCount[cIdx] += len(cellList)
		}
	}
	cols := inferColumnDefs(headers, dataRows, picColCount)
	previewLimit := min(len(dataRows), 10)
	preview := make([][]string, 0, previewLimit)
	for i := 0; i < previewLimit; i++ {
		row := make([]string, len(cols))
		for c := 0; c < len(cols); c++ {
			if c < len(dataRows[i]) {
				row[c] = dataRows[i][c]
			}
			if picByRowCol[i] != nil && len(picByRowCol[i][c]) > 0 {
				row[c] = fmt.Sprintf("[%d image(s)]", len(picByRowCol[i][c]))
			}
		}
		preview = append(preview, row)
	}
	writeJSON(w, map[string]any{
		"fileName":           filepath.Base(filename),
		"fileType":           fileType,
		"sheets":             sheets,
		"activeSheet":        activeSheet,
		"columns":            cols,
		"previewRows":        preview,
		"totalRows":          len(dataRows),
		"embeddedImageCount": len(picCells),
	})
}

func (s *localDBService) handleImportExecute(w http.ResponseWriter, r *http.Request, dbName string) {
	start := time.Now()
	db, err := s.openExistingDB(dbName)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	raw, filename, err := readUploadFile(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	wantedSheet := r.FormValue("sheet")
	mode := strings.ToLower(strings.TrimSpace(r.FormValue("mode")))
	if mode == "" {
		mode = "create"
	}
	importImages := r.FormValue("importImages") != "false" && r.FormValue("importImages") != "0"

	_, _, activeSheet, headers, dataRows, _, picByRowCol, xl, err := parseSpreadsheetRows(raw, filename, wantedSheet)
	if xl != nil {
		defer xl.Close()
	}
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(headers) == 0 {
		writeJSONError(w, http.StatusBadRequest, "file has no header row")
		return
	}

	picColCount := make(map[int]int)
	for _, colMap := range picByRowCol {
		for cIdx, cellList := range colMap {
			picColCount[cIdx] += len(cellList)
		}
	}
	type importColSpec struct {
		LocalDBColumn
		Skip        bool `json:"skip"`
		SourceIndex *int `json:"sourceIndex"`
	}
	var cols []LocalDBColumn
	var srcIdxByOutCol []int
	if cj := strings.TrimSpace(r.FormValue("columnsJson")); cj != "" {
		var specs []importColSpec
		if err := json.Unmarshal([]byte(cj), &specs); err == nil && len(specs) > 0 {
			selectedCols := make([]LocalDBColumn, 0, len(specs))
			srcIdxByOutCol = make([]int, 0, len(specs))
			for i, sp := range specs {
				if sp.Skip {
					continue
				}
				srcIdx := i
				if sp.SourceIndex != nil && *sp.SourceIndex >= 0 {
					srcIdx = *sp.SourceIndex
				}
				c := sp.LocalDBColumn
				c.Type = normalizeColType(c.Type)
				if c.Options == nil {
					c.Options = []SelectOption{}
				}
				c.SortOrder = len(selectedCols)
				selectedCols = append(selectedCols, c)
				srcIdxByOutCol = append(srcIdxByOutCol, srcIdx)
			}
			if len(selectedCols) == 0 {
				writeJSONError(w, http.StatusBadRequest, "select at least one column to import")
				return
			}
			cols = selectedCols
		}
	}
	if len(cols) == 0 {
		cols = inferColumnDefs(headers, dataRows, picColCount)
		srcIdxByOutCol = make([]int, len(cols))
		for i := range cols {
			srcIdxByOutCol[i] = i
		}
	}
	for i := range cols {
		cols[i].Type = normalizeColType(cols[i].Type)
		if cols[i].Options == nil {
			cols[i].Options = []SelectOption{}
		}
	}

	tx, err := db.Begin()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var tableName string
	if mode == "append" {
		tableName = strings.TrimSpace(r.FormValue("tableName"))
		var exists int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM _ldb_tables WHERE name = ?`, tableName).Scan(&exists)
		if !isSafeSQLIdent(tableName) || exists == 0 {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusBadRequest, "target table not found for append")
			return
		}
		existingCols, _ := loadTableColumnsTx(tx, tableName)
		if len(existingCols) > 0 {
			cols = existingCols
			srcIdxByOutCol = make([]int, len(cols))
			for i := range cols {
				srcIdxByOutCol[i] = i
			}
		}
		if err := ensureTableRowOrderTx(tx, tableName); err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		disp := strings.TrimSpace(r.FormValue("displayName"))
		if disp == "" {
			base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
			if activeSheet != "" && activeSheet != "CSV" && activeSheet != "Sheet1" {
				disp = activeSheet
			} else if base != "" {
				disp = base
			} else {
				disp = "Imported"
			}
		}
		baseIdent := sanitizeIdent(disp, "imported")
		tableName = baseIdent
		for i := 2; i < 200; i++ {
			var n int
			_ = tx.QueryRow(`SELECT COUNT(*) FROM _ldb_tables WHERE name = ?`, tableName).Scan(&n)
			if n == 0 {
				break
			}
			tableName = fmt.Sprintf("%s_%d", baseIdent, i)
		}
		cols, err = createTableTx(tx, tableName, disp, cols)
		if err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	qt := quoteIdent(tableName)
	var maxOrd float64
	_ = tx.QueryRow("SELECT COALESCE(MAX(_row_order), 0) FROM " + qt).Scan(&maxOrd)
	colIdents := []string{"_row_order", "_created_at", "_updated_at"}
	ph := []string{"?", "?", "?"}
	for _, c := range cols {
		colIdents = append(colIdents, quoteIdent(c.Name))
		ph = append(ph, "?")
	}
	insStmt, err := tx.Prepare(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qt, strings.Join(colIdents, ", "), strings.Join(ph, ", ")))
	if err != nil {
		_ = tx.Rollback()
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer insStmt.Close()

	srcToOut := make(map[int]int, len(srcIdxByOutCol))
	for outIdx, srcIdx := range srcIdxByOutCol {
		srcToOut[srcIdx] = outIdx
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	rowsImported := 0
	imagesImported := 0
	totalDataRows := len(dataRows)
	for rIdx := range picByRowCol {
		if rIdx+1 > totalDataRows {
			totalDataRows = rIdx + 1
		}
	}
	for rIdx := 0; rIdx < totalDataRows; rIdx++ {
		var rowSlice []string
		if rIdx < len(dataRows) {
			rowSlice = dataRows[rIdx]
		}
		args := make([]any, 0, len(colIdents))
		args = append(args, maxOrd+float64(rIdx+1)*1000.0, now, now)
		for cIdx, c := range cols {
			if c.Type == "image" {
				args = append(args, "[]")
				continue
			}
			srcIdx := cIdx
			if cIdx < len(srcIdxByOutCol) {
				srcIdx = srcIdxByOutCol[cIdx]
			}
			rawVal := ""
			if srcIdx >= 0 && srcIdx < len(rowSlice) {
				rawVal = rowSlice[srcIdx]
			}
			args = append(args, coerceCellValue(c.Type, rawVal))
		}
		res, err := insStmt.Exec(args...)
		if err != nil {
			_ = tx.Rollback()
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rowID, _ := res.LastInsertId()
		rowsImported++

		if xl != nil && importImages && picByRowCol[rIdx] != nil {
			for srcColIdx, cells := range picByRowCol[rIdx] {
				outIdx, ok := srcToOut[srcColIdx]
				if !ok || outIdx >= len(cols) || cols[outIdx].Type != "image" {
					continue
				}
				attIDs := make([]string, 0)
				for _, cellRef := range cells {
					pics, perr := xl.GetPictures(activeSheet, cellRef)
					if perr != nil {
						continue
					}
					for _, pic := range pics {
						if len(pic.File) == 0 {
							continue
						}
						mimeType := detectImageMime(pic.File, "img"+pic.Extension)
						if mimeType == "" {
							continue
						}
						thumb, wImg, hImg, terr := makeThumbnailJPEG(pic.File)
						if terr != nil {
							thumb = pic.File
						}
						attID := randomHexID()
						fname := fmt.Sprintf("excel_%s%s", strings.ToLower(cellRef), mimeToExt(mimeType))
						if _, err := tx.Exec(`
							INSERT INTO _ldb_attachments(id, table_name, row_id, col_name, filename, mime, width, height, size_bytes, thumb_blob, data_blob, created_at)
							VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
						`, attID, tableName, rowID, cols[outIdx].Name, fname, mimeType, wImg, hImg, len(pic.File), thumb, pic.File, now); err == nil {
							attIDs = append(attIDs, attID)
							imagesImported++
						}
					}
				}
				if len(attIDs) > 0 {
					idsJSON, _ := json.Marshal(attIDs)
					_, _ = tx.Exec(fmt.Sprintf("UPDATE %s SET %s = ? WHERE _id = ?", qt, quoteIdent(cols[outIdx].Name)), string(idsJSON), rowID)
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	applog.Info("LOCALDB", "Imported %s into %s.%s rows=%d images=%d elapsedMs=%d",
		filepath.Base(filename), dbName, tableName, rowsImported, imagesImported, time.Since(start).Milliseconds())
	writeJSON(w, map[string]any{
		"tableName":      tableName,
		"rowsImported":   rowsImported,
		"imagesImported": imagesImported,
		"elapsedMs":      time.Since(start).Milliseconds(),
	})
}

func loadTableColumnsTx(tx *sql.Tx, tableName string) ([]LocalDBColumn, error) {
	rows, err := tx.Query(`
		SELECT col_name, display_name, col_type, options_json, width, sort_order
		FROM _ldb_columns WHERE table_name = ? ORDER BY sort_order ASC, rowid ASC
	`, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make([]LocalDBColumn, 0)
	for rows.Next() {
		var c LocalDBColumn
		var oj string
		if err := rows.Scan(&c.Name, &c.DisplayName, &c.Type, &oj, &c.Width, &c.SortOrder); err != nil {
			return nil, err
		}
		c.Options = []SelectOption{}
		if oj != "" {
			_ = json.Unmarshal([]byte(oj), &c.Options)
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func sanitizeExportFileName(raw, format string) string {
	ext := ".xlsx"
	if format == "csv" {
		ext = ".csv"
	}
	name := strings.TrimSpace(raw)
	name = reBadFileChars.ReplaceAllString(name, "_")
	name = strings.Trim(name, ". ")
	if name == "" {
		name = "report_" + time.Now().Format("20060102_150405")
	}
	low := strings.ToLower(name)
	if strings.HasSuffix(low, ".xlsx") || strings.HasSuffix(low, ".csv") {
		name = name[:len(name)-len(filepath.Ext(name))]
	}
	return name + ext
}

func sanitizeSheetTitle(raw string) string {
	s := strings.TrimSpace(reBadSheetChars.ReplaceAllString(raw, " "))
	if s == "" {
		s = "Report"
	}
	r := []rune(s)
	if len(r) > 31 {
		s = string(r[:31])
	}
	return s
}

func tintHexColor(hexColor string) string {
	if !reHexColor.MatchString(hexColor) {
		return "#F1F5F9"
	}
	r, _ := strconv.ParseInt(hexColor[1:3], 16, 64)
	g, _ := strconv.ParseInt(hexColor[3:5], 16, 64)
	b, _ := strconv.ParseInt(hexColor[5:7], 16, 64)
	// Blend 16% color over white for soft Excel badge tint.
	lr := int(float64(r)*0.16 + 255*0.84)
	lg := int(float64(g)*0.16 + 255*0.84)
	lb := int(float64(b)*0.16 + 255*0.84)
	return fmt.Sprintf("#%02X%02X%02X", lr, lg, lb)
}

func (s *localDBService) handleExportReport(w http.ResponseWriter, r *http.Request, db *sql.DB, tableName string) {
	start := time.Now()
	var req struct {
		Format      string          `json:"format"` // xlsx | csv
		Dir         string          `json:"dir"`
		FileName    string          `json:"fileName"`
		Scope       string          `json:"scope"` // filtered | all
		Query       localDBQueryReq `json:"query"`
		EmbedImages *bool           `json:"embedImages"`
		OpenAfter   bool            `json:"openAfter"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format != "csv" {
		format = "xlsx"
	}
	embedImages := true
	if req.EmbedImages != nil {
		embedImages = *req.EmbedImages
	}
	dir := strings.TrimSpace(req.Dir)
	if dir == "" {
		dir = s.exportDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("cannot create export directory: %v", err))
		return
	}
	outPath := filepath.Join(dir, sanitizeExportFileName(req.FileName, format))

	var dispName string
	_ = db.QueryRow(`SELECT display_name FROM _ldb_tables WHERE name = ?`, tableName).Scan(&dispName)
	if dispName == "" {
		dispName = tableName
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

	qReq := req.Query
	if strings.EqualFold(req.Scope, "all") {
		qReq.Search = ""
		qReq.Filters = nil
	}
	whereSQL, args, orderSQL := buildQueryClause(cols, qReq)
	selCols := make([]string, 0, len(cols))
	for _, c := range cols {
		selCols = append(selCols, quoteIdent(c.Name))
	}
	rows, err := db.Query(fmt.Sprintf("SELECT %s FROM %s%s%s", strings.Join(selCols, ", "), quoteIdent(tableName), whereSQL, orderSQL), args...)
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

	imagesExported := 0
	if format == "csv" {
		if err := exportLocalDBCSV(outPath, cols, data); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		imagesExported, err = exportLocalDBXLSX(db, outPath, dispName, cols, data, embedImages)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	var sizeBytes int64
	if fi, serr := os.Stat(outPath); serr == nil {
		sizeBytes = fi.Size()
	}
	if req.OpenAfter {
		_ = openLocalPath(outPath)
	}
	applog.Info("LOCALDB", "Exported %s rows=%d images=%d size=%d elapsedMs=%d",
		outPath, len(data), imagesExported, sizeBytes, time.Since(start).Milliseconds())
	writeJSON(w, map[string]any{
		"filePath":       outPath,
		"rowsExported":   len(data),
		"imagesExported": imagesExported,
		"sizeBytes":      sizeBytes,
		"elapsedMs":      time.Since(start).Milliseconds(),
	})
}

func exportLocalDBCSV(outPath string, cols []LocalDBColumn, data []map[string]any) error {
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	// UTF-8 BOM for clean Vietnamese display in Excel.
	_, _ = f.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(f)
	hdr := make([]string, len(cols))
	for i, c := range cols {
		hdr[i] = c.DisplayName
	}
	if err := cw.Write(hdr); err != nil {
		return err
	}
	for _, row := range data {
		rec := make([]string, len(cols))
		for i, c := range cols {
			v := row[c.Name]
			if c.Type == "image" {
				ids := parseAttachmentIDs(v)
				if len(ids) > 0 {
					rec[i] = fmt.Sprintf("[%d image(s)]", len(ids))
				}
			} else if c.Type == "checkbox" {
				if fmt.Sprint(v) == "1" {
					rec[i] = "Yes"
				} else {
					rec[i] = "No"
				}
			} else if v != nil {
				rec[i] = fmt.Sprint(v)
			}
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func exportLocalDBXLSX(db *sql.DB, outPath, displayName string, cols []LocalDBColumn, data []map[string]any, embedImages bool) (int, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := sanitizeSheetTitle(displayName)
	defaultSheet := f.GetSheetName(0)
	if sheet != defaultSheet {
		_ = f.SetSheetName(defaultSheet, sheet)
	}

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Family: "Segoe UI", Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1F3033"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "left", WrapText: false},
		Border: []excelize.Border{
			{Type: "bottom", Color: "#11769C", Style: 2},
		},
	})
	bodyNoWrap, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Segoe UI", Size: 10, Color: "#1F3033"},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: false},
		Border: []excelize.Border{
			{Type: "bottom", Color: "#E2E8F0", Style: 1},
			{Type: "right", Color: "#E2E8F0", Style: 1},
		},
	})
	zebraNoWrap, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Segoe UI", Size: 10, Color: "#1F3033"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F8FAFC"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: false},
		Border: []excelize.Border{
			{Type: "bottom", Color: "#E2E8F0", Style: 1},
			{Type: "right", Color: "#E2E8F0", Style: 1},
		},
	})
	bodyWrap, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Segoe UI", Size: 10, Color: "#1F3033"},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "bottom", Color: "#E2E8F0", Style: 1},
			{Type: "right", Color: "#E2E8F0", Style: 1},
		},
	})
	zebraWrap, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Segoe UI", Size: 10, Color: "#1F3033"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F8FAFC"}, Pattern: 1},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "bottom", Color: "#E2E8F0", Style: 1},
			{Type: "right", Color: "#E2E8F0", Style: 1},
		},
	})

	tagStyles := make(map[string]map[string]int)
	for _, c := range cols {
		if c.Type != "select" || len(c.Options) == 0 {
			continue
		}
		m := make(map[string]int, len(c.Options))
		for _, opt := range c.Options {
			colHex := opt.Color
			if !reHexColor.MatchString(colHex) {
				colHex = defaultTagColors[len(m)%len(defaultTagColors)]
			}
			sid, _ := f.NewStyle(&excelize.Style{
				Font:      &excelize.Font{Family: "Segoe UI", Size: 10, Bold: true, Color: colHex},
				Fill:      excelize.Fill{Type: "pattern", Color: []string{tintHexColor(colHex)}, Pattern: 1},
				Alignment: &excelize.Alignment{Vertical: "center", Horizontal: "center", WrapText: false},
				Border: []excelize.Border{
					{Type: "bottom", Color: "#E2E8F0", Style: 1},
					{Type: "right", Color: "#E2E8F0", Style: 1},
				},
			})
			m[opt.Label] = sid
		}
		tagStyles[c.Name] = m
	}

	// Pre-scan column widths, max images per cell, and selective WrapText.
	displayWidth := func(s string) float64 {
		var w float64
		for _, r := range s {
			if r > 0x2E7F {
				w += 2
			} else {
				w += 1
			}
		}
		return w
	}
	colWidths := make([]float64, len(cols))
	colNeedsWrap := make([]bool, len(cols))
	maxImgsPerCol := make([]int, len(cols))
	for cIdx, c := range cols {
		maxLineW := displayWidth(c.DisplayName)
		for _, row := range data {
			val := row[c.Name]
			if c.Type == "image" {
				if n := len(parseAttachmentIDs(val)); n > maxImgsPerCol[cIdx] {
					maxImgsPerCol[cIdx] = n
				}
				continue
			}
			if val == nil {
				continue
			}
			str := fmt.Sprint(val)
			if c.Type == "text" && (strings.Contains(str, "\n") || utf8.RuneCountInString(str) > 40) {
				colNeedsWrap[cIdx] = true
			}
			for _, line := range strings.Split(str, "\n") {
				if lw := displayWidth(line); lw > maxLineW {
					maxLineW = lw
				}
			}
		}
		switch c.Type {
		case "image":
			if maxImgsPerCol[cIdx] >= 3 {
				colWidths[cIdx] = 62
			} else if maxImgsPerCol[cIdx] == 2 {
				colWidths[cIdx] = 48
			} else {
				colWidths[cIdx] = 32
			}
		case "checkbox":
			colWidths[cIdx] = 10
		case "date":
			colWidths[cIdx] = 14
		default:
			w := maxLineW + 4
			if w < 10 {
				w = 10
			} else if w > 44 {
				w = 44
			}
			colWidths[cIdx] = w
		}
	}

	for cIdx, c := range cols {
		colName, _ := excelize.ColumnNumberToName(cIdx + 1)
		cell := colName + "1"
		_ = f.SetCellValue(sheet, cell, c.DisplayName)
		_ = f.SetCellStyle(sheet, cell, cell, headerStyle)
		_ = f.SetColWidth(sheet, colName, colName, colWidths[cIdx])
	}
	_ = f.SetRowHeight(sheet, 1, 24)
	if len(cols) > 0 {
		lastCol, _ := excelize.ColumnNumberToName(len(cols))
		lastRow := len(data) + 1
		if lastRow < 1 {
			lastRow = 1
		}
		_ = f.AutoFilter(sheet, fmt.Sprintf("A1:%s%d", lastCol, lastRow), nil)
	}
	_ = f.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		Split:       false,
		XSplit:      0,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
	})

	imagesExported := 0
	for rIdx, row := range data {
		xlRow := rIdx + 2
		// Set row height BEFORE AddPictureFromBytes so excelize AutoFit sees the real height!
		rowHasImg := false
		if embedImages {
			for _, c := range cols {
				if c.Type == "image" && len(parseAttachmentIDs(row[c.Name])) > 0 {
					rowHasImg = true
					break
				}
			}
		}
		if rowHasImg {
			_ = f.SetRowHeight(sheet, xlRow, 96)
		} else {
			_ = f.SetRowHeight(sheet, xlRow, 20)
		}

		for cIdx, c := range cols {
			colName, _ := excelize.ColumnNumberToName(cIdx + 1)
			cell := fmt.Sprintf("%s%d", colName, xlRow)
			val := row[c.Name]
			baseStyle := bodyNoWrap
			if rIdx%2 == 1 {
				if colNeedsWrap[cIdx] {
					baseStyle = zebraWrap
				} else {
					baseStyle = zebraNoWrap
				}
			} else if colNeedsWrap[cIdx] {
				baseStyle = bodyWrap
			}

			if c.Type == "image" {
				_ = f.SetCellStyle(sheet, cell, cell, baseStyle)
				ids := parseAttachmentIDs(val)
				if embedImages && len(ids) > 0 {
					type imgItem struct {
						ext  string
						blob []byte
					}
					loaded := make([]imgItem, 0, len(ids))
					for _, attID := range ids {
						var mimeType string
						var blob []byte
						if qerr := db.QueryRow(`SELECT mime, data_blob FROM _ldb_attachments WHERE id = ?`, attID).Scan(&mimeType, &blob); qerr != nil || len(blob) == 0 {
							continue
						}
						loaded = append(loaded, imgItem{ext: mimeToExt(mimeType), blob: blob})
					}
					insertedInCell := 0
					if len(loaded) == 1 {
						if err := f.AddPictureFromBytes(sheet, cell, &excelize.Picture{
							Extension: loaded[0].ext,
							File:      loaded[0].blob,
							Format: &excelize.GraphicOptions{
								AutoFit:         true,
								LockAspectRatio: true,
								ScaleX:          0.94,
								ScaleY:          0.94,
								Positioning:     "oneCell",
								OffsetX:         4,
								OffsetY:         4,
							},
						}); err == nil {
							imagesExported++
							insertedInCell++
						}
					} else if len(loaded) > 1 {
						cellW := int(colWidths[cIdx] * 7.2)
						cellH := 120
						slotW := (cellW - 8) / len(loaded)
						for imgIdx, im := range loaded {
							scale := 0.25
							if cfg, _, cerr := image.DecodeConfig(bytes.NewReader(im.blob)); cerr == nil && cfg.Width > 0 && cfg.Height > 0 {
								sw := float64(slotW-4) / float64(cfg.Width)
								sh := float64(cellH-8) / float64(cfg.Height)
								scale = min(sw, sh)
								if scale > 1.0 {
									scale = 1.0
								} else if scale < 0.02 {
									scale = 0.02
								}
							}
							if err := f.AddPictureFromBytes(sheet, cell, &excelize.Picture{
								Extension: im.ext,
								File:      im.blob,
								Format: &excelize.GraphicOptions{
									AutoFit:         false,
									LockAspectRatio: true,
									ScaleX:          scale,
									ScaleY:          scale,
									Positioning:     "oneCell",
									OffsetX:         4 + imgIdx*slotW,
									OffsetY:         4,
								},
							}); err == nil {
								imagesExported++
								insertedInCell++
							}
						}
					}
					if insertedInCell == 0 {
						_ = f.SetCellValue(sheet, cell, fmt.Sprintf("[%d image(s)]", len(ids)))
					}
				} else if len(ids) > 0 {
					_ = f.SetCellValue(sheet, cell, fmt.Sprintf("[%d image(s)]", len(ids)))
				}
				continue
			}
			if c.Type == "checkbox" {
				if fmt.Sprint(val) == "1" {
					_ = f.SetCellValue(sheet, cell, "Yes")
				} else {
					_ = f.SetCellValue(sheet, cell, "No")
				}
				_ = f.SetCellStyle(sheet, cell, cell, baseStyle)
				continue
			}
			if val != nil {
				_ = f.SetCellValue(sheet, cell, val)
			}
			styleToUse := baseStyle
			if c.Type == "select" {
				if sm, ok := tagStyles[c.Name]; ok {
					if sid, found := sm[fmt.Sprint(val)]; found {
						styleToUse = sid
					}
				}
			}
			_ = f.SetCellStyle(sheet, cell, cell, styleToUse)
		}
	}

	if err := f.SaveAs(outPath); err != nil {
		return imagesExported, err
	}
	return imagesExported, nil
}

func (s *localDBService) handleExportSQLResult(w http.ResponseWriter, r *http.Request, dbName string) {
	start := time.Now()
	db, err := s.openExistingDB(dbName)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err.Error())
		return
	}
	var req struct {
		SQL       string            `json:"sql"`
		Format    string            `json:"format"`
		Dir       string            `json:"dir"`
		FileName  string            `json:"fileName"`
		HeaderMap map[string]string `json:"headerMap"`
		OpenAfter bool              `json:"openAfter"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	stmt := strings.TrimSpace(req.SQL)
	if stmt == "" {
		writeJSONError(w, http.StatusBadRequest, "SQL statement is empty")
		return
	}
	firstWord := strings.ToUpper(strings.Fields(stmt)[0])
	if firstWord != "SELECT" && firstWord != "WITH" && firstWord != "PRAGMA" && firstWord != "EXPLAIN" {
		writeJSONError(w, http.StatusBadRequest, "Only query statements (SELECT / WITH / PRAGMA / EXPLAIN) can be exported")
		return
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format != "csv" {
		format = "xlsx"
	}
	dir := strings.TrimSpace(req.Dir)
	if dir == "" {
		dir = s.exportDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("cannot create export directory: %v", err))
		return
	}
	fileName := strings.TrimSpace(req.FileName)
	if fileName == "" {
		fileName = "query_" + time.Now().Format("20060102_150405")
	}
	outPath := filepath.Join(dir, sanitizeExportFileName(fileName, format))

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
	for rows.Next() {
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
	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	cols := make([]LocalDBColumn, len(colNames))
	for i, name := range colNames {
		disp := name
		if mapped := strings.TrimSpace(req.HeaderMap[name]); mapped != "" {
			disp = mapped
		}
		cols[i] = LocalDBColumn{
			Name:        name,
			DisplayName: disp,
			Type:        "text",
			Width:       160,
			SortOrder:   i,
		}
	}

	if format == "csv" {
		if err := exportLocalDBCSV(outPath, cols, data); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		if _, err := exportLocalDBXLSX(db, outPath, "Query Result", cols, data, false); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	var sizeBytes int64
	if fi, serr := os.Stat(outPath); serr == nil {
		sizeBytes = fi.Size()
	}
	if req.OpenAfter {
		_ = openLocalPath(outPath)
	}
	applog.Info("LOCALDB", "Exported SQL %s rows=%d size=%d elapsedMs=%d",
		outPath, len(data), sizeBytes, time.Since(start).Milliseconds())
	writeJSON(w, map[string]any{
		"filePath":     outPath,
		"rowsExported": len(data),
		"sizeBytes":    sizeBytes,
		"elapsedMs":    time.Since(start).Milliseconds(),
	})
}
