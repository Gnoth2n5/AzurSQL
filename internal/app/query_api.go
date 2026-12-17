package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"azursql/internal/services"
	"azursql/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// QueryAPI exposes SQL/PLSQL execution, lazy cursor pagination, inline ROWID edits,
// and native export dialogs to the Wails frontend.
type QueryAPI struct {
	ctx   context.Context
	query *services.QueryService
	repo  *storage.ConnectionRepo
}

func NewQueryAPI(query *services.QueryService, repo *storage.ConnectionRepo) *QueryAPI {
	return &QueryAPI{query: query, repo: repo}
}

func (a *QueryAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *QueryAPI) ExecuteSQL(req services.ExecuteRequest) (services.ExecuteBatchResponse, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.query.Execute(ctx, req)
}

func (a *QueryAPI) FetchNextPage(resultID string, pageSize int) (services.FetchPageResponse, error) {
	return a.query.FetchNextPage(resultID, pageSize)
}

func (a *QueryAPI) FetchAll(resultID string, maxRows int) (services.FetchPageResponse, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.query.FetchAll(ctx, resultID, maxRows)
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
	return a.query.ApplyInlineEdits(ctx, tabID, req)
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
	return runtime.SaveFileDialog(a.ctx, opts)
}

func (a *QueryAPI) ExportResult(req services.ExportRequest) (services.ExportSummary, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.query.ExportResult(ctx, req)
}
