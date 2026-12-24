package app

import (
	"context"
	"errors"

	"azursql/internal/applog"
	"azursql/internal/importer"
	"azursql/internal/services"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// ImportAPI exposes the standalone, reusable Excel/CSV Data Import module to the Wails frontend.
type ImportAPI struct {
	ctx context.Context
	svc *services.ImportService
}

func NewImportAPI(svc *services.ImportService) *ImportAPI {
	return &ImportAPI{svc: svc}
}

func (a *ImportAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *ImportAPI) ChooseImportFile() (path string, err error) {
	defer recoverErr("ChooseImportFile", &err)
	if a.ctx == nil {
		return "", errors.New("wails context unavailable")
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Excel or CSV File to Import",
		Filters: []runtime.FileFilter{
			{DisplayName: "Excel & CSV (*.xlsx;*.xlsm;*.csv;*.tsv;*.txt)", Pattern: "*.xlsx;*.xlsm;*.csv;*.tsv;*.txt"},
			{DisplayName: "Excel Files (*.xlsx;*.xlsm)", Pattern: "*.xlsx;*.xlsm"},
			{DisplayName: "CSV / Text (*.csv;*.tsv;*.txt)", Pattern: "*.csv;*.tsv;*.txt"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
}

func (a *ImportAPI) PreviewImportFile(req importer.PreviewRequest) (res importer.PreviewResult, err error) {
	defer recoverErr("PreviewImportFile", &err)
	res, err = importer.PreviewImportFile(req)
	if err != nil {
		applog.Error("IMPORT", "PreviewImportFile failed file=%q err=%v", req.FilePath, err)
		return res, err
	}
	applog.Info("IMPORT", "Preview file=%q type=%s sheet=%q totalRows=%d previewRows=%d cols=%d",
		req.FilePath, res.FileType, res.ActiveSheet, res.TotalRows, len(res.Rows), len(res.Headers))
	return res, nil
}

func (a *ImportAPI) BuildImportBatches(req importer.BuildRequest) (res importer.BuildResult, err error) {
	defer recoverErr("BuildImportBatches", &err)
	res, err = importer.BuildImportBatches(req)
	if err != nil {
		applog.Error("IMPORT", "BuildImportBatches failed file=%q mode=%q dupMode=%q err=%v", req.FilePath, req.TargetMode, req.DuplicateMode, err)
		return res, err
	}
	applog.Info("IMPORT", "Build batches file=%q mode=%s target=%s.%s dupMode=%s rows=%d batches=%d",
		req.FilePath, res.TargetMode, req.TargetOwner, req.TargetTable, req.DuplicateMode, res.TotalRows, len(res.Batches))
	return res, nil
}

func (a *ImportAPI) ExecuteBulkImport(req services.BulkImportRequest) (res services.BulkImportResult, err error) {
	defer recoverErr("ExecuteBulkImport", &err)
	if a.svc == nil {
		return res, errors.New("import service unavailable")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	res, err = a.svc.ExecuteBulkImport(ctx, req)
	if err != nil {
		applog.Error("IMPORT", "ExecuteBulkImport failed tab=%s file=%q err=%v", req.TabID, req.Build.FilePath, err)
		return res, err
	}
	return res, nil
}

func (a *ImportAPI) CancelTab(tabID string) {
	if a.svc != nil {
		a.svc.CancelTab(tabID)
	}
}
