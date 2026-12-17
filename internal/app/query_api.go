package app

import (
	"context"
	"fmt"

	"azursql/internal/services"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// QueryAPI exposes SQL/PLSQL execution, lazy cursor pagination, inline ROWID edits,
// and native export dialogs to the Wails frontend.
type QueryAPI struct {
	ctx   context.Context
	query *services.QueryService
}

func NewQueryAPI(query *services.QueryService) *QueryAPI {
	return &QueryAPI{query: query}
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
	return runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Export Query Results",
		DefaultFilename: defaultName + "." + ext,
		Filters: []runtime.FileFilter{
			{DisplayName: "Export File (*." + ext + ")", Pattern: "*." + ext},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
}

func (a *QueryAPI) ExportResult(req services.ExportRequest) (services.ExportSummary, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.query.ExportResult(ctx, req)
}
