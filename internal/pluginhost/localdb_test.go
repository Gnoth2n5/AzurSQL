package pluginhost

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func makeTestPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func doLDBReq(t *testing.T, m *Manager, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("X-Azur-Token", m.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	m.handleLocalDB(rr, req)
	return rr
}

func doLDBMultipart(t *testing.T, m *Manager, path string, fields map[string]string, fileField, fileName string, fileData []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	if fileField != "" {
		fw, err := mw.CreateFormFile(fileField, fileName)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := fw.Write(fileData); err != nil {
			t.Fatalf("write form file: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("X-Azur-Token", m.token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rr := httptest.NewRecorder()
	m.handleLocalDB(rr, req)
	return rr
}

func TestLocalDB_FullWorkflowAndExcelRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	pluginsDir := filepath.Join(tmp, "plugins")
	dataDir := filepath.Join(tmp, "data")
	exportDir := filepath.Join(tmp, "exports")
	m := NewManager(pluginsDir, dataDir)
	defer m.Close()

	// Auth check
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/localdb/dbs", nil)
	unauthRR := httptest.NewRecorder()
	m.handleLocalDB(unauthRR, unauthReq)
	if unauthRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", unauthRR.Code)
	}

	// 1. Create DB with issues template
	rr := doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs", map[string]any{
		"name":     "issues_2026",
		"template": "issues",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("create db failed: %d %s", rr.Code, rr.Body.String())
	}

	rr = doLDBReq(t, m, http.MethodGet, "/api/localdb/dbs", nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "issues_2026") {
		t.Fatalf("list dbs unexpected: %d %s", rr.Code, rr.Body.String())
	}

	// Verify tables
	rr = doLDBReq(t, m, http.MethodGet, "/api/localdb/dbs/issues_2026/tables", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list tables failed: %d %s", rr.Code, rr.Body.String())
	}
	var tblResp struct {
		Tables []LocalDBTable `json:"tables"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &tblResp); err != nil {
		t.Fatalf("unmarshal tables: %v", err)
	}
	if len(tblResp.Tables) != 1 || tblResp.Tables[0].Name != "issues" || len(tblResp.Tables[0].Columns) != 9 {
		t.Fatalf("unexpected tables: %+v", tblResp.Tables)
	}

	// 2. Add & drop custom column
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/columns", map[string]any{
		"displayName": "Owner Team",
		"type":        "text",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("add col failed: %d %s", rr.Code, rr.Body.String())
	}
	var addedCol LocalDBColumn
	_ = json.Unmarshal(rr.Body.Bytes(), &addedCol)
	if addedCol.Name != "owner_team" {
		t.Fatalf("expected col name owner_team, got %q", addedCol.Name)
	}

	rr = doLDBReq(t, m, http.MethodDelete, "/api/localdb/dbs/issues_2026/tables/issues/columns/owner_team", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("drop col failed: %d %s", rr.Code, rr.Body.String())
	}

	// 3. Insert single row & bulk rows
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/rows", map[string]any{
		"values": map[string]any{
			"issue_no":    "ISS-001",
			"issue_date":  "2026-12-20",
			"plant":       "F6",
			"title":       "Scanner timeout",
			"status":      "Open",
			"priority":    "High",
			"description": "Error ORA-03114 during batch scan",
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("insert row failed: %d %s", rr.Code, rr.Body.String())
	}
	var insResp struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &insResp)
	row1ID := insResp.ID

	rr = doLDBReq(t, m, http.MethodPatch, "/api/localdb/dbs/issues_2026/tables/issues/rows/bulk", map[string]any{
		"inserts": []map[string]any{
			{"issue_no": "ISS-002", "issue_date": "2026-12-22", "plant": "F2", "title": "Label misaligned", "status": "Closed", "priority": "Low"},
			{"issue_no": "ISS-003", "issue_date": "2026-12-24", "plant": "F6", "title": "Report blank", "status": "Open", "priority": "Medium"},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("bulk insert failed: %d %s", rr.Code, rr.Body.String())
	}

	// 4. Upload PNG image to row1 screenshots column
	pngBytes := makeTestPNG(t, 240, 120, color.RGBA{R: 17, G: 118, B: 156, A: 255})
	rr = doLDBMultipart(t, m,
		"/api/localdb/dbs/issues_2026/tables/issues/rows/"+jsonNum(row1ID)+"/attachments",
		map[string]string{"col": "screenshots", "filename": "shot.png"},
		"data", "shot.png", pngBytes,
	)
	if rr.Code != http.StatusOK {
		t.Fatalf("upload attachment failed: %d %s", rr.Code, rr.Body.String())
	}
	var attResp struct {
		ID  string   `json:"id"`
		IDs []string `json:"ids"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &attResp)
	if attResp.ID == "" || len(attResp.IDs) != 1 {
		t.Fatalf("unexpected attachment response: %s", rr.Body.String())
	}

	// Fetch thumbnail (must be JPEG) & full image (exact PNG bytes)
	rr = doLDBReq(t, m, http.MethodGet, "/api/localdb/dbs/issues_2026/attachments/"+attResp.ID+"?thumb=1", nil)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "image/jpeg" || !bytes.HasPrefix(rr.Body.Bytes(), []byte{0xFF, 0xD8}) {
		t.Fatalf("thumb fetch failed: code=%d ct=%s len=%d", rr.Code, rr.Header().Get("Content-Type"), rr.Body.Len())
	}
	rr = doLDBReq(t, m, http.MethodGet, "/api/localdb/dbs/issues_2026/attachments/"+attResp.ID, nil)
	if rr.Code != http.StatusOK || !bytes.Equal(rr.Body.Bytes(), pngBytes) || !strings.Contains(rr.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("full attachment fetch failed: code=%d cc=%q len=%d", rr.Code, rr.Header().Get("Cache-Control"), rr.Body.Len())
	}

	// 5. Filtered query (status=Open, date range, has image)
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/query", map[string]any{
		"search": "scanner",
		"filters": []map[string]any{
			{"col": "status", "op": "in", "values": []string{"Open", "In Progress"}},
			{"col": "issue_date", "op": "gte", "value": "2026-12-19"},
			{"col": "issue_date", "op": "lte", "value": "2026-12-21"},
			{"col": "screenshots", "op": "not_empty"},
		},
		"sortCol":  "issue_date",
		"sortDir":  "desc",
		"page":     1,
		"pageSize": 50,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("query failed: %d %s", rr.Code, rr.Body.String())
	}
	var qResp struct {
		Total int64            `json:"total"`
		Rows  []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &qResp)
	if qResp.Total != 1 || qResp.Rows[0]["issue_no"] != "ISS-001" {
		t.Fatalf("unexpected query result: %+v", qResp)
	}

	// 5b. Distinct endpoint check
	rr = doLDBReq(t, m, http.MethodGet, "/api/localdb/dbs/issues_2026/tables/issues/distinct/status", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("distinct failed: %d %s", rr.Code, rr.Body.String())
	}
	var distResp struct {
		Items []struct {
			Value string `json:"value"`
			Count int64  `json:"count"`
		} `json:"items"`
		HasMore bool `json:"hasMore"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &distResp)
	if distResp.HasMore || len(distResp.Items) < 2 {
		t.Fatalf("unexpected distinct response: %+v", distResp)
	}

	// 6. Export filtered XLSX with embedded image
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/export", map[string]any{
		"format":      "xlsx",
		"dir":         exportDir,
		"fileName":    "weekly_report",
		"scope":       "filtered",
		"embedImages": true,
		"query": map[string]any{
			"filters": []map[string]any{{"col": "status", "op": "eq", "value": "Open"}},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("export failed: %d %s", rr.Code, rr.Body.String())
	}
	var expResp struct {
		FilePath       string `json:"filePath"`
		RowsExported   int    `json:"rowsExported"`
		ImagesExported int    `json:"imagesExported"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &expResp)
	if expResp.RowsExported != 2 || expResp.ImagesExported != 1 {
		t.Fatalf("unexpected export result: %+v", expResp)
	}
	if _, err := os.Stat(expResp.FilePath); err != nil {
		t.Fatalf("exported file missing: %v", err)
	}
	xl, err := excelize.OpenFile(expResp.FilePath)
	if err != nil {
		t.Fatalf("open exported xlsx: %v", err)
	}
	shName := xl.GetSheetName(0)
	picCells, err := xl.GetPictureCells(shName)
	if err != nil || len(picCells) != 1 {
		_ = xl.Close()
		t.Fatalf("expected 1 embedded picture in exported xlsx, got %v (err=%v)", picCells, err)
	}
	_, picRow, _ := excelize.CellNameToCoordinates(picCells[0])
	rowH, _ := xl.GetRowHeight(shName, picRow)
	titleStyleID, _ := xl.GetCellStyle(shName, "D2")
	titleStyle, _ := xl.GetStyle(titleStyleID)
	_ = xl.Close()
	if rowH != 96 {
		t.Fatalf("expected image row %d height 96, got %v", picRow, rowH)
	}
	if titleStyle != nil && titleStyle.Alignment != nil && titleStyle.Alignment.WrapText {
		t.Fatalf("expected short column D2 to have WrapText=false")
	}

	// 7. Round-trip import preview & execute from exported XLSX
	xlsxBytes, err := os.ReadFile(expResp.FilePath)
	if err != nil {
		t.Fatalf("read exported xlsx: %v", err)
	}
	rr = doLDBMultipart(t, m, "/api/localdb/import/preview", nil, "file", "weekly_report.xlsx", xlsxBytes)
	if rr.Code != http.StatusOK {
		t.Fatalf("import preview failed: %d %s", rr.Code, rr.Body.String())
	}
	var prevResp struct {
		TotalRows          int `json:"totalRows"`
		EmbeddedImageCount int `json:"embeddedImageCount"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &prevResp)
	if prevResp.TotalRows != 2 || prevResp.EmbeddedImageCount != 1 {
		t.Fatalf("unexpected preview: %+v", prevResp)
	}

	rr = doLDBMultipart(t, m, "/api/localdb/dbs/issues_2026/import",
		map[string]string{"mode": "create", "displayName": "Reimported", "importImages": "true"},
		"file", "weekly_report.xlsx", xlsxBytes,
	)
	if rr.Code != http.StatusOK {
		t.Fatalf("import execute failed: %d %s", rr.Code, rr.Body.String())
	}
	var impResp struct {
		TableName      string `json:"tableName"`
		RowsImported   int    `json:"rowsImported"`
		ImagesImported int    `json:"imagesImported"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &impResp)
	if impResp.RowsImported != 2 || impResp.ImagesImported != 1 {
		t.Fatalf("unexpected import result: %+v", impResp)
	}

	// 8. Delete row1 & verify attachment cascade (only reimported attachment remains)
	rr = doLDBReq(t, m, http.MethodDelete, "/api/localdb/dbs/issues_2026/tables/issues/rows", map[string]any{
		"ids": []int64{row1ID},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("delete row failed: %d %s", rr.Code, rr.Body.String())
	}

	// SQL console check: BLOB masked and count == 1
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/sql", map[string]any{
		"sql": "SELECT id, table_name, data_blob FROM _ldb_attachments",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("sql console failed: %d %s", rr.Code, rr.Body.String())
	}
	var sqlResp struct {
		Rows []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &sqlResp)
	if len(sqlResp.Rows) != 1 || sqlResp.Rows[0]["table_name"] != impResp.TableName {
		t.Fatalf("expected 1 remaining attachment on %s, got %+v", impResp.TableName, sqlResp.Rows)
	}
	if !strings.HasPrefix(sqlResp.Rows[0]["data_blob"].(string), "<BLOB ") {
		t.Fatalf("expected BLOB placeholder, got %v", sqlResp.Rows[0]["data_blob"])
	}

	// SQL result export (XLSX with headerMap, CSV, and reject DML)
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/sql/export", map[string]any{
		"sql":       "SELECT issue_no, title FROM issues ORDER BY _id",
		"format":    "xlsx",
		"dir":       exportDir,
		"fileName":  "sql_out",
		"headerMap": map[string]string{"issue_no": "Issue Code"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("sql export xlsx failed: %d %s", rr.Code, rr.Body.String())
	}
	var sqlExpResp struct {
		FilePath     string `json:"filePath"`
		RowsExported int    `json:"rowsExported"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &sqlExpResp)
	if sqlExpResp.RowsExported != 2 {
		t.Fatalf("expected 2 exported sql rows, got %d", sqlExpResp.RowsExported)
	}
	xlSQL, err := excelize.OpenFile(sqlExpResp.FilePath)
	if err != nil {
		t.Fatalf("open sql export xlsx: %v", err)
	}
	hdrA1, _ := xlSQL.GetCellValue(xlSQL.GetSheetName(0), "A1")
	_ = xlSQL.Close()
	if hdrA1 != "Issue Code" {
		t.Fatalf("expected mapped header 'Issue Code', got %q", hdrA1)
	}

	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/sql/export", map[string]any{
		"sql":      "SELECT issue_no, title FROM issues",
		"format":   "csv",
		"dir":      exportDir,
		"fileName": "sql_out_csv",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("sql export csv failed: %d %s", rr.Code, rr.Body.String())
	}

	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/sql/export", map[string]any{
		"sql":    "DELETE FROM issues",
		"format": "xlsx",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting DML sql export, got %d", rr.Code)
	}

	// 8b. Insert row above/below, duplicate row, and insert column at position
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/columns", map[string]any{
		"displayName": "Mid Col",
		"type":        "text",
		"insertAt":    1,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("insert column at 1 failed: %d %s", rr.Code, rr.Body.String())
	}
	var midCol LocalDBColumn
	_ = json.Unmarshal(rr.Body.Bytes(), &midCol)
	if midCol.SortOrder != 1 {
		t.Fatalf("expected inserted col sortOrder=1, got %d", midCol.SortOrder)
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/query", map[string]any{})
	var baseQ struct {
		Rows []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &baseQ)
	if len(baseQ.Rows) != 2 {
		t.Fatalf("expected 2 remaining rows in issues, got %d", len(baseQ.Rows))
	}
	firstID := int64(baseQ.Rows[0]["_id"].(float64))
	secondID := int64(baseQ.Rows[1]["_id"].(float64))
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/rows", map[string]any{
		"position": "above",
		"anchorId": secondID,
		"values":   map[string]any{"issue_no": "ISS-MID"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("insert row above failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/rows", map[string]any{
		"position":        "below",
		"anchorId":        firstID,
		"duplicateFromId": firstID,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("duplicate row failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/tables/issues/query", map[string]any{})
	var ordQ struct {
		Rows []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &ordQ)
	if len(ordQ.Rows) != 4 || ordQ.Rows[1]["issue_no"] != ordQ.Rows[0]["issue_no"] || ordQ.Rows[2]["issue_no"] != "ISS-MID" {
		t.Fatalf("unexpected row order after insert/duplicate: %+v", ordQ.Rows)
	}

	// 9. Compact, rename, and delete DB
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/compact", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("compact failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/issues_2026/rename", map[string]any{"newName": "issues_archive"})
	if rr.Code != http.StatusOK {
		t.Fatalf("rename failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doLDBReq(t, m, http.MethodDelete, "/api/localdb/dbs/issues_archive", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("delete db failed: %d %s", rr.Code, rr.Body.String())
	}
}

func jsonNum(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestLocalDB_PluginGatedExternalImport(t *testing.T) {
	tmp := t.TempDir()
	pluginsDir := filepath.Join(tmp, "plugins")
	dataDir := filepath.Join(tmp, "data")
	m := NewManager(pluginsDir, dataDir)
	defer m.Close()

	// Without plugins/local-db/manifest.json, external helpers must refuse.
	if m.HasPlugin("local-db") {
		t.Fatalf("expected HasPlugin(local-db) to be false before installing plugin")
	}
	if _, err := m.ListLocalDBs(); err == nil {
		t.Fatalf("expected ListLocalDBs error when plugin missing")
	}

	// Install mock manifest for local-db
	ldbDir := filepath.Join(pluginsDir, "local-db")
	if err := os.MkdirAll(ldbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ldbDir, "manifest.json"), []byte(`{"id":"local-db","name":"Local DB Sheets"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !m.HasPlugin("local-db") {
		t.Fatalf("expected HasPlugin(local-db) to be true after manifest added")
	}

	res, err := m.ImportRowsToLocalDB(LocalDBBulkImportSpec{
		DBName:      "oracle_exports",
		DisplayName: "Shipments",
		Mode:        "create",
		Columns: []LocalDBColumn{
			{DisplayName: "DN", Type: "text"},
			{DisplayName: "QTY", Type: "number"},
		},
	}, func(emit func([]string) error) (int, error) {
		_ = emit([]string{"DN-1", "10"})
		_ = emit([]string{"DN-2", "20"})
		return 2, nil
	})
	if err != nil {
		t.Fatalf("create import failed: %v", err)
	}
	if res.RowsImported != 2 || res.DBName != "oracle_exports" {
		t.Fatalf("unexpected import result: %+v", res)
	}

	res2, err := m.ImportRowsToLocalDB(LocalDBBulkImportSpec{
		DBName:    "oracle_exports",
		TableName: res.TableName,
		Mode:      "append",
	}, func(emit func([]string) error) (int, error) {
		_ = emit([]string{"DN-3", "30"})
		return 1, nil
	})
	if err != nil || res2.RowsImported != 1 {
		t.Fatalf("append import failed: res=%+v err=%v", res2, err)
	}
	tables, err := m.ListLocalDBTables("oracle_exports")
	if err != nil || len(tables) != 1 || tables[0].RowCount != 3 {
		t.Fatalf("expected 3 total rows after append, got %+v (err=%v)", tables, err)
	}
}

func TestLocalDB_BulkPatchAndImportSkip(t *testing.T) {
	tmp := t.TempDir()
	m := NewManager(filepath.Join(tmp, "plugins"), filepath.Join(tmp, "data"))
	defer m.Close()

	// Create DB and a table with text + image + number columns
	rr := doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs", map[string]any{"name": "paste_db", "template": "blank"})
	if rr.Code != http.StatusOK {
		t.Fatalf("create db failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/paste_db/tables", map[string]any{
		"displayName": "Cases",
		"columns": []map[string]any{
			{"name": "code", "displayName": "Code", "type": "text"},
			{"name": "shot", "displayName": "Shot", "type": "image"},
			{"name": "note", "displayName": "Note", "type": "text"},
			{"name": "qty", "displayName": "Qty", "type": "number"},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("create table failed: %d %s", rr.Code, rr.Body.String())
	}
	var tblResp struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &tblResp)
	tbl := tblResp.Name

	// Seed 2 rows
	rr = doLDBReq(t, m, http.MethodPatch, "/api/localdb/dbs/paste_db/tables/"+tbl+"/rows/bulk", map[string]any{
		"inserts": []map[string]any{
			{"code": "TC01", "note": "old1", "qty": 1},
			{"code": "TC02", "note": "old2", "qty": 2},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("seed rows failed: %d %s", rr.Code, rr.Body.String())
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/paste_db/tables/"+tbl+"/query", map[string]any{})
	var q1 struct {
		Rows []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &q1)
	if len(q1.Rows) != 2 {
		t.Fatalf("expected 2 seeded rows, got %d", len(q1.Rows))
	}
	id1 := int64(q1.Rows[0]["_id"].(float64))
	id2 := int64(q1.Rows[1]["_id"].(float64))

	// Atomic PATCH /rows/bulk: update note (including multiline), try touching image col (must be ignored), preserve code/qty, and insert TC03
	rr = doLDBReq(t, m, http.MethodPatch, "/api/localdb/dbs/paste_db/tables/"+tbl+"/rows/bulk", map[string]any{
		"updates": []map[string]any{
			{"id": id1, "values": map[string]any{"note": "Warning", "shot": "should_ignore"}},
			{"id": id2, "values": map[string]any{"note": "Không\nwarning"}},
		},
		"inserts": []map[string]any{
			{"code": "TC03", "note": "new3", "qty": 9},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("bulk patch failed: %d %s", rr.Code, rr.Body.String())
	}
	var patchRes struct {
		Updated  int `json:"updated"`
		Inserted int `json:"inserted"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &patchRes)
	if patchRes.Updated != 2 || patchRes.Inserted != 1 {
		t.Fatalf("expected updated=2 inserted=1, got %+v", patchRes)
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/paste_db/tables/"+tbl+"/query", map[string]any{})
	var q2 struct {
		Rows []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &q2)
	if len(q2.Rows) != 3 {
		t.Fatalf("expected 3 rows after bulk patch, got %d", len(q2.Rows))
	}
	if q2.Rows[0]["code"] != "TC01" || q2.Rows[0]["note"] != "Warning" || q2.Rows[0]["shot"] != nil {
		t.Fatalf("row 0 mismatch: %+v", q2.Rows[0])
	}
	if q2.Rows[1]["code"] != "TC02" || q2.Rows[1]["note"] != "Không\nwarning" || q2.Rows[1]["qty"] != float64(2) {
		t.Fatalf("row 1 mismatch: %+v", q2.Rows[1])
	}
	if q2.Rows[2]["code"] != "TC03" || q2.Rows[2]["note"] != "new3" || q2.Rows[2]["qty"] != float64(9) {
		t.Fatalf("row 2 mismatch: %+v", q2.Rows[2])
	}

	// Import CSV skipping middle column
	csvData := []byte("Code,SkipMe,Note\nA1,DROP1,Hello\nA2,DROP2,World\n")
	colsSpec, _ := json.Marshal([]map[string]any{
		{"name": "code", "displayName": "Code", "type": "text", "sourceIndex": 0, "skip": false},
		{"name": "skipme", "displayName": "SkipMe", "type": "text", "sourceIndex": 1, "skip": true},
		{"name": "note", "displayName": "Note", "type": "text", "sourceIndex": 2, "skip": false},
	})
	rr = doLDBMultipart(t, m, "/api/localdb/dbs/paste_db/import", map[string]string{
		"mode":        "create",
		"displayName": "SkippedImport",
		"columnsJson": string(colsSpec),
	}, "file", "sample.csv", csvData)
	if rr.Code != http.StatusOK {
		t.Fatalf("import skip failed: %d %s", rr.Code, rr.Body.String())
	}
	var impRes struct {
		TableName    string `json:"tableName"`
		RowsImported int    `json:"rowsImported"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &impRes)
	if impRes.RowsImported != 2 {
		t.Fatalf("expected 2 imported rows, got %d", impRes.RowsImported)
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/paste_db/tables/"+impRes.TableName+"/query", map[string]any{})
	var impQ struct {
		Columns []LocalDBColumn  `json:"columns"`
		Rows    []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &impQ)
	if len(impQ.Columns) != 2 || impQ.Columns[0].Name != "code" || impQ.Columns[1].Name != "note" {
		t.Fatalf("expected only [code, note] columns, got %+v", impQ.Columns)
	}
	if len(impQ.Rows) != 2 || impQ.Rows[0]["code"] != "A1" || impQ.Rows[0]["note"] != "Hello" || impQ.Rows[1]["note"] != "World" {
		t.Fatalf("imported rows misaligned: %+v", impQ.Rows)
	}

	// Skipping all columns must return 400
	allSkip, _ := json.Marshal([]map[string]any{
		{"name": "code", "displayName": "Code", "type": "text", "sourceIndex": 0, "skip": true},
	})
	rr = doLDBMultipart(t, m, "/api/localdb/dbs/paste_db/import", map[string]string{
		"mode":        "create",
		"displayName": "EmptySkip",
		"columnsJson": string(allSkip),
	}, "file", "one.csv", []byte("Code\nX\n"))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when all columns skipped, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestLocalDB_BulkPatchInsertedIDsAndDeletes(t *testing.T) {
	m := NewManager(t.TempDir(), t.TempDir())
	defer m.Close()

	rr := doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs", map[string]any{"name": "undo_db"})
	if rr.Code != http.StatusOK {
		t.Fatalf("create db: %d %s", rr.Code, rr.Body.String())
	}
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/undo_db/tables", map[string]any{
		"displayName": "Items",
		"columns": []map[string]any{
			{"name": "code", "displayName": "Code", "type": "text"},
			{"name": "qty", "displayName": "Qty", "type": "number"},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("create table: %d %s", rr.Code, rr.Body.String())
	}
	var tblResp struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &tblResp)
	tbl := tblResp.Name

	rr = doLDBReq(t, m, http.MethodPatch, "/api/localdb/dbs/undo_db/tables/"+tbl+"/rows/bulk", map[string]any{
		"inserts": []map[string]any{
			{"code": "TC01", "qty": 10},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("seed rows: %d %s", rr.Code, rr.Body.String())
	}

	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/undo_db/tables/"+tbl+"/query", map[string]any{})
	var q0 struct {
		Rows []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &q0)
	if len(q0.Rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(q0.Rows))
	}
	id1 := int64(q0.Rows[0]["_id"].(float64))

	// Simulate paste: update row 1 and insert 2 new rows
	rr = doLDBReq(t, m, http.MethodPatch, "/api/localdb/dbs/undo_db/tables/"+tbl+"/rows/bulk", map[string]any{
		"updates": []map[string]any{
			{"id": id1, "values": map[string]any{"code": "TC01-MOD", "qty": 99}},
		},
		"inserts": []map[string]any{
			{"code": "TC02", "qty": 20},
			{"code": "TC03", "qty": 30},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("bulk patch paste: %d %s", rr.Code, rr.Body.String())
	}
	var pasteRes struct {
		Updated     int     `json:"updated"`
		Inserted    int     `json:"inserted"`
		Deleted     int     `json:"deleted"`
		InsertedIDs []int64 `json:"insertedIds"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &pasteRes)
	if pasteRes.Updated != 1 || pasteRes.Inserted != 2 || len(pasteRes.InsertedIDs) != 2 {
		t.Fatalf("unexpected paste res: %+v", pasteRes)
	}

	// Simulate undo: revert row 1 and delete the 2 newly inserted rows in a single transaction
	rr = doLDBReq(t, m, http.MethodPatch, "/api/localdb/dbs/undo_db/tables/"+tbl+"/rows/bulk", map[string]any{
		"updates": []map[string]any{
			{"id": id1, "values": map[string]any{"code": "TC01", "qty": 10}},
		},
		"deletes": pasteRes.InsertedIDs,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("bulk patch undo: %d %s", rr.Code, rr.Body.String())
	}
	var undoRes struct {
		Updated int   `json:"updated"`
		Deleted int64 `json:"deleted"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &undoRes)
	if undoRes.Updated != 1 || undoRes.Deleted != 2 {
		t.Fatalf("unexpected undo res: %+v", undoRes)
	}

	// Verify final state matches original
	rr = doLDBReq(t, m, http.MethodPost, "/api/localdb/dbs/undo_db/tables/"+tbl+"/query", map[string]any{})
	var qEnd struct {
		Rows []map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &qEnd)
	if len(qEnd.Rows) != 1 || qEnd.Rows[0]["code"] != "TC01" || qEnd.Rows[0]["qty"] != float64(10) {
		t.Fatalf("unexpected rows after undo: %+v", qEnd.Rows)
	}

	// Empty bulk patch returns zero counts and empty insertedIds
	rr = doLDBReq(t, m, http.MethodPatch, "/api/localdb/dbs/undo_db/tables/"+tbl+"/rows/bulk", map[string]any{})
	if rr.Code != http.StatusOK {
		t.Fatalf("empty bulk patch failed: %d %s", rr.Code, rr.Body.String())
	}
	var emptyRes struct {
		Updated     int     `json:"updated"`
		Inserted    int     `json:"inserted"`
		Deleted     int     `json:"deleted"`
		InsertedIDs []int64 `json:"insertedIds"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &emptyRes)
	if emptyRes.Updated != 0 || emptyRes.Inserted != 0 || emptyRes.Deleted != 0 || emptyRes.InsertedIDs == nil {
		t.Fatalf("unexpected empty bulk patch response: %+v", emptyRes)
	}
}
