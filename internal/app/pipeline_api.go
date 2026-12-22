package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"time"

	"azursql/internal/applog"
	"azursql/internal/pipeline"
	"azursql/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// PipelineAPI exposes isolated JSON-backed Task Pipeline management, parameter rendering,
// safety checks, and native import/export dialogs to the Wails frontend.
type PipelineAPI struct {
	ctx     context.Context
	store   *pipeline.Store
	repo    *storage.ConnectionRepo
	dataDir string
}

func NewPipelineAPI(store *pipeline.Store, repo *storage.ConnectionRepo, dataDir string) *PipelineAPI {
	return &PipelineAPI{store: store, repo: repo, dataDir: dataDir}
}

func (a *PipelineAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

// recoverErr traps panics inside PipelineAPI so a bug in Task Pipeline never crashes AzurSQL.
func recoverErr(op string, errp *error) {
	if r := recover(); r != nil {
		applog.Error("PIPELINE", "panic in %s: %v", op, r)
		if errp != nil && *errp == nil {
			*errp = fmt.Errorf("pipeline error in %s: %v", op, r)
		}
	}
}

func (a *PipelineAPI) ListPipelines() (res pipeline.ListResult, err error) {
	defer recoverErr("ListPipelines", &err)
	if a.store == nil {
		return pipeline.ListResult{}, errors.New("pipeline store unavailable")
	}
	res, err = a.store.List()
	if err != nil {
		applog.Error("PIPELINE", "ListPipelines failed: %v", err)
		return res, err
	}
	for _, w := range res.Warnings {
		applog.Warn("PIPELINE", "%s", w)
	}
	return res, nil
}

func (a *PipelineAPI) SavePipeline(def pipeline.Definition) (saved pipeline.Definition, err error) {
	defer recoverErr("SavePipeline", &err)
	if a.store == nil {
		return pipeline.Definition{}, errors.New("pipeline store unavailable")
	}
	saved, err = a.store.Save(def)
	if err != nil {
		applog.Error("PIPELINE", "SavePipeline failed name=%q err=%v", def.Name, err)
	}
	return saved, err
}

func (a *PipelineAPI) DeletePipeline(id string) (err error) {
	defer recoverErr("DeletePipeline", &err)
	if a.store == nil {
		return errors.New("pipeline store unavailable")
	}
	if err = a.store.Delete(id); err != nil {
		applog.Error("PIPELINE", "DeletePipeline failed id=%q err=%v", id, err)
	}
	return err
}

func (a *PipelineAPI) RenderPipelineSQL(sqlText string, params []pipeline.ParamDef, values map[string]string) (out string, err error) {
	defer recoverErr("RenderPipelineSQL", &err)
	return pipeline.RenderSQL(sqlText, params, values)
}

func (a *PipelineAPI) ValidateQuickCheckSQL(sqlText string) (err error) {
	defer recoverErr("ValidateQuickCheckSQL", &err)
	if !pipeline.IsReadOnlySQL(sqlText) {
		return errors.New("Quick Check SQL only allows a single read-only SELECT or WITH statement.")
	}
	return nil
}

func (a *PipelineAPI) CheckPipelineUnsafeDML(sqlText string) (res pipeline.UnsafeCheckResult, err error) {
	defer recoverErr("CheckPipelineUnsafeDML", &err)
	return pipeline.CheckUnsafeDML(sqlText), nil
}

func (a *PipelineAPI) GetDefaultExportDir() (dir string, err error) {
	defer recoverErr("GetDefaultExportDir", &err)
	dir = filepath.Join(a.dataDir, "export")
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create export directory %s: %w", dir, err)
	}
	return dir, nil
}

func (a *PipelineAPI) PrepareExportPath(tpl string, exportDir string, values map[string]string) (outPath string, err error) {
	defer recoverErr("PrepareExportPath", &err)
	baseDir := strings.TrimSpace(exportDir)
	if baseDir == "" {
		baseDir = filepath.Join(a.dataDir, "export")
	}
	outPath, err = pipeline.RenderExportPath(tpl, baseDir, values, time.Now())
	if err != nil {
		return "", err
	}
	if parent := filepath.Dir(outPath); parent != "" && parent != "." {
		if mkErr := os.MkdirAll(parent, 0o755); mkErr != nil {
			return "", fmt.Errorf("create export directory %s: %w", parent, mkErr)
		}
	}
	return outPath, nil
}

func (a *PipelineAPI) ImportPipelineJSON() (def pipeline.Definition, err error) {
	defer recoverErr("ImportPipelineJSON", &err)
	if a.ctx == nil {
		return pipeline.Definition{}, errors.New("wails context unavailable")
	}
	if a.store == nil {
		return pipeline.Definition{}, errors.New("pipeline store unavailable")
	}
	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Import Task Pipeline JSON",
		Filters: []runtime.FileFilter{
			{DisplayName: "Pipeline JSON (*.json)", Pattern: "*.json"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil || selected == "" {
		return pipeline.Definition{}, err
	}
	data, err := os.ReadFile(selected)
	if err != nil {
		return pipeline.Definition{}, fmt.Errorf("read pipeline file: %w", err)
	}
	if err := json.Unmarshal(data, &def); err != nil {
		return pipeline.Definition{}, fmt.Errorf("invalid pipeline JSON: %w", err)
	}
	if strings.TrimSpace(def.Name) == "" {
		base := strings.TrimSuffix(filepath.Base(selected), filepath.Ext(selected))
		def.Name = base
	}
	return a.store.Save(def)
}

func (a *PipelineAPI) ExportPipelineJSON(def pipeline.Definition) (path string, err error) {
	defer recoverErr("ExportPipelineJSON", &err)
	if a.ctx == nil {
		return "", errors.New("wails context unavailable")
	}
	defaultName := pipeline.SanitizeID(def.ID)
	if defaultName == "" {
		defaultName = pipeline.SanitizeID(def.Name)
	}
	if defaultName == "" {
		defaultName = "task-pipeline"
	}
	selected, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Export Task Pipeline JSON",
		DefaultFilename: defaultName + ".json",
		Filters: []runtime.FileFilter{
			{DisplayName: "Pipeline JSON (*.json)", Pattern: "*.json"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil || selected == "" {
		return "", err
	}
	payload, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal pipeline JSON: %w", err)
	}
	if err := os.WriteFile(selected, payload, 0o644); err != nil {
		return "", fmt.Errorf("write pipeline JSON: %w", err)
	}
	return selected, nil
}

func openWithOS(target string) error {
	switch stdruntime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", target).Start()
	case "darwin":
		return exec.Command("open", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}

func (a *PipelineAPI) OpenLocalFile(filePath string) (err error) {
	defer recoverErr("OpenLocalFile", &err)
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return errors.New("file path is empty")
	}
	return openWithOS(clean)
}

func (a *PipelineAPI) OpenPipelinesFolder() (err error) {
	defer recoverErr("OpenPipelinesFolder", &err)
	if a.store == nil {
		return errors.New("pipeline store unavailable")
	}
	dir := a.store.Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return openWithOS(dir)
}

func (a *PipelineAPI) GetStarterTemplate() (def pipeline.Definition, err error) {
	defer recoverErr("GetStarterTemplate", &err)
	return pipeline.DefaultStarterDefinition(), nil
}

func (a *PipelineAPI) EvaluateCondition(actual, op, expected string) (passed bool, err error) {
	defer recoverErr("EvaluateCondition", &err)
	return pipeline.EvaluateCondition(actual, op, expected)
}
