package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"azursql/internal/applog"
	"azursql/internal/services"
	"azursql/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// QueryAPI exposes SQL/PLSQL execution, lazy cursor pagination, inline ROWID edits,
// and native export dialogs to the Wails frontend.
type QueryAPI struct {
	ctx     context.Context
	query   *services.QueryService
	repo    *storage.ConnectionRepo
	dataDir string
}

func NewQueryAPI(query *services.QueryService, repo *storage.ConnectionRepo, dataDir string) *QueryAPI {
	return &QueryAPI{query: query, repo: repo, dataDir: dataDir}
}

func (a *QueryAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *QueryAPI) ExecuteSQL(req services.ExecuteRequest) (services.ExecuteBatchResponse, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	resp, err := a.query.Execute(ctx, req)
	if err != nil {
		applog.Error("QUERY", "ExecuteSQL failed tab=%s err=%v sql=%s", req.TabID, err, applog.TruncateSQL(req.SQL, 240))
		return resp, err
	}
	for idx, r := range resp.Results {
		if r.Error != "" {
			applog.Error("QUERY", "Statement error tab=%s idx=%d elapsedMs=%d err=%s sql=%s",
				req.TabID, idx, r.ElapsedMs, r.Error, applog.TruncateSQL(r.Statement, 240))
		}
	}
	return resp, nil
}

func (a *QueryAPI) FetchNextPage(resultID string, pageSize int) (services.FetchPageResponse, error) {
	resp, err := a.query.FetchNextPage(resultID, pageSize)
	if err != nil {
		applog.Error("QUERY", "FetchNextPage failed resultId=%s err=%v", resultID, err)
	}
	return resp, err
}

func (a *QueryAPI) FetchAll(resultID string, maxRows int) (services.FetchPageResponse, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	resp, err := a.query.FetchAll(ctx, resultID, maxRows)
	if err != nil {
		applog.Error("QUERY", "FetchAll failed resultId=%s err=%v", resultID, err)
	}
	return resp, err
}

func (a *QueryAPI) CancelTab(tabID string) {
	a.query.CancelTab(tabID)
}

func (a *QueryAPI) CloseTabCursors(tabID string) {
	a.query.CloseTabCursors(tabID)
}

func (a *QueryAPI) ApplyInlineEdits(tabID string, req services.InlineEditRequest) (services.InlineEditResult, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	res, err := a.query.ApplyInlineEdits(ctx, tabID, req)
	if err != nil {
		applog.Error("QUERY", "ApplyInlineEdits failed tab=%s table=%s.%s err=%v", tabID, req.Owner, req.TableName, err)
	}
	return res, err
}

func (a *QueryAPI) ChooseExportPath(defaultName, format string) (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("wails context unavailable")
	}
	ext := format
	if ext == "" {
		ext = "xlsx"
	}
	opts := runtime.SaveDialogOptions{
		Title:           "Export Query Results",
		DefaultFilename: defaultName + "." + ext,
		Filters: []runtime.FileFilter{
			{DisplayName: "Export File (*." + ext + ")", Pattern: "*." + ext},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	}
	if a.repo != nil {
		if st, sErr := a.repo.GetSettings(); sErr == nil {
			if dir := strings.TrimSpace(st.DefaultExportDir); dir != "" {
				if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
					opts.DefaultDirectory = dir
				}
			}
		}
	}
	if opts.DefaultDirectory == "" && a.dataDir != "" {
		fallbackDir := filepath.Join(a.dataDir, "export")
		if mkErr := os.MkdirAll(fallbackDir, 0o755); mkErr == nil {
			opts.DefaultDirectory = fallbackDir
		}
	}
	start := time.Now()
	path, err := runtime.SaveFileDialog(a.ctx, opts)
	elapsedMs := time.Since(start).Milliseconds()
	if err != nil {
		applog.Error("EXPORT", "ChooseExportPath failed format=%s dir=%q elapsedMs=%d err=%v", ext, opts.DefaultDirectory, elapsedMs, err)
		return "", err
	}
	applog.Info("EXPORT", "ChooseExportPath format=%s dir=%q cancelled=%t elapsedMs=%d", ext, opts.DefaultDirectory, path == "", elapsedMs)
	return path, nil
}

func (a *QueryAPI) ExportResult(req services.ExportRequest) (services.ExportSummary, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	sum, err := a.query.ExportResult(ctx, req)
	elapsedMs := time.Since(start).Milliseconds()
	if err != nil {
		applog.Error("EXPORT", "ExportResult failed format=%s rowsIn=%d streamAll=%t elapsedMs=%d path=%s err=%v",
			req.Format, len(req.Rows), req.StreamAll, elapsedMs, req.FilePath, err)
		return sum, err
	}
	applog.Info("EXPORT", "ExportResult ok format=%s rowsIn=%d rowsOut=%d streamAll=%t elapsedMs=%d path=%s",
		sum.Format, len(req.Rows), sum.RowCount, req.StreamAll, elapsedMs, sum.FilePath)
	return sum, nil
}
