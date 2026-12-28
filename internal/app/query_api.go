package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"azursql/internal/applog"
	"azursql/internal/services"
	"azursql/internal/storage"
)

// ExportTargetInfo describes the validated target path for an in-app export.
type ExportTargetInfo struct {
	Dir      string `json:"dir"`
	FileName string `json:"fileName"`
	FullPath string `json:"fullPath"`
	Exists   bool   `json:"exists"`
}

var invalidFileNameChars = strings.NewReplacer(
	"<", "_",
	">", "_",
	":", "_",
	"\"", "_",
	"/", "_",
	"\\", "_",
	"|", "_",
	"?", "_",
	"*", "_",
)

// QueryAPI exposes SQL/PLSQL execution, lazy cursor pagination, inline ROWID edits,
// and fast in-app export helpers to the Wails frontend.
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
		if r.Cancelled {
			applog.Warn("QUERY", "Statement cancelled tab=%s idx=%d elapsedMs=%d sql=%s",
				req.TabID, idx, r.ElapsedMs, applog.TruncateSQL(r.Statement, 240))
		} else if r.Error != "" {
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
		if errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "ORA-01013") || strings.Contains(strings.ToLower(err.Error()), "context canceled") {
			applog.Warn("QUERY", "FetchAll cancelled resultId=%s err=%v", resultID, err)
		} else {
			applog.Error("QUERY", "FetchAll failed resultId=%s err=%v", resultID, err)
		}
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

func (a *QueryAPI) ResolveExportTarget(dir, fileName, format string) (ExportTargetInfo, error) {
	ext := strings.ToLower(strings.TrimSpace(format))
	switch ext {
	case "xlsx", "csv", "sql":
	default:
		ext = "xlsx"
	}

	targetDir := strings.TrimSpace(dir)
	if targetDir == "" && a.repo != nil {
		if st, sErr := a.repo.GetSettings(); sErr == nil {
			targetDir = strings.TrimSpace(st.DefaultExportDir)
		}
	}
	if targetDir == "" && a.dataDir != "" {
		targetDir = filepath.Join(a.dataDir, "export")
	}
	if targetDir == "" {
		return ExportTargetInfo{}, errors.New("export directory is required")
	}

	cleanName := invalidFileNameChars.Replace(strings.TrimSpace(fileName))
	cleanName = strings.Trim(cleanName, ". ")
	if cleanName == "" {
		cleanName = "query_result"
	}
	if !strings.HasSuffix(strings.ToLower(cleanName), "."+ext) {
		cleanName += "." + ext
	}

	fullPath := filepath.Join(targetDir, cleanName)
	_, statErr := os.Stat(fullPath)
	return ExportTargetInfo{
		Dir:      targetDir,
		FileName: cleanName,
		FullPath: fullPath,
		Exists:   statErr == nil,
	}, nil
}

func (a *QueryAPI) ExportResult(req services.ExportRequest) (services.ExportSummary, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if parent := filepath.Dir(strings.TrimSpace(req.FilePath)); parent != "" && parent != "." {
		if mkErr := os.MkdirAll(parent, 0o755); mkErr != nil {
			applog.Error("EXPORT", "ExportResult mkdir failed path=%s err=%v", req.FilePath, mkErr)
			return services.ExportSummary{}, mkErr
		}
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

func (a *QueryAPI) ExecuteBatchExport(req services.BatchExportRequest) (services.BatchExportResult, error) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	applog.Info("BATCH_EXPORT", "Started tab=%s format=%s fileMode=%s continueOnError=%t skipEmpty=%t basePath=%s",
		req.TabID, req.Format, req.FileMode, req.ContinueOnError, req.SkipEmpty, req.BasePath)
	res, err := a.query.ExecuteBatchExport(ctx, req)
	if err != nil {
		applog.Error("BATCH_EXPORT", "Failed tab=%s basePath=%s err=%v", req.TabID, req.BasePath, err)
		return res, err
	}
	applog.Info("BATCH_EXPORT", "Finished tab=%s total=%d ok=%d empty=%d err=%d rows=%d elapsedMs=%d cancelled=%t",
		req.TabID, res.TotalQueries, res.SuccessCount, res.EmptyCount, res.ErrorCount, res.TotalRows, res.TotalElapsedMs, res.Cancelled)
	return res, nil
}
