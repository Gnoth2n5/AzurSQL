package app

import (
	"context"
	"errors"
	"os"
	"strings"

	"azursql/internal/applog"
	"azursql/internal/pluginhost"
	"azursql/internal/services"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type PluginLaunchInfo struct {
	Manifest pluginhost.PluginManifest `json:"manifest"`
	URL      string                    `json:"url"`
}

// ExportToLocalDBRequest carries an Oracle query result to persist into a Local DB workbook.
type ExportToLocalDBRequest struct {
	DBName      string                  `json:"dbName"`
	TableName   string                  `json:"tableName"`
	DisplayName string                  `json:"displayName"`
	Mode        string                  `json:"mode"` // create | append
	ResultID    string                  `json:"resultId"`
	StreamAll   bool                    `json:"streamAll"`
	Columns     []services.ColumnMeta   `json:"columns"`
	Rows        [][]services.CellValue  `json:"rows"`
}

// PluginAPI exposes external folder plugins and extension installation to Wails.
type PluginAPI struct {
	ctx     context.Context
	manager *pluginhost.Manager
	query   *services.QueryService
}

func NewPluginAPI(manager *pluginhost.Manager, query *services.QueryService) *PluginAPI {
	return &PluginAPI{manager: manager, query: query}
}

func (a *PluginAPI) ListLocalDBWorkbooks() ([]pluginhost.LocalDBInfo, error) {
	return a.manager.ListLocalDBs()
}

func (a *PluginAPI) ListLocalDBTables(dbName string) ([]pluginhost.LocalDBTable, error) {
	return a.manager.ListLocalDBTables(dbName)
}

func oracleTypeToLocalDBType(dbType string) string {
	up := strings.ToUpper(strings.TrimSpace(dbType))
	switch {
	case strings.Contains(up, "NUMBER"), strings.Contains(up, "INT"),
		strings.Contains(up, "FLOAT"), strings.Contains(up, "DOUBLE"),
		strings.Contains(up, "DECIMAL"):
		return "number"
	case strings.HasPrefix(up, "DATE"), strings.HasPrefix(up, "TIMESTAMP"):
		return "date"
	default:
		return "text"
	}
}

func (a *PluginAPI) ExportQueryToLocalDB(req ExportToLocalDBRequest) (pluginhost.LocalDBImportResult, error) {
	if !a.manager.HasPlugin("local-db") {
		return pluginhost.LocalDBImportResult{}, errors.New("local-db plug-in is not installed")
	}
	if a.query == nil {
		return pluginhost.LocalDBImportResult{}, errors.New("query service unavailable")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	cols := make([]pluginhost.LocalDBColumn, 0, len(req.Columns))
	keepIdx := make([]int, 0, len(req.Columns))
	for i, c := range req.Columns {
		if c.Hidden {
			continue
		}
		keepIdx = append(keepIdx, i)
		cols = append(cols, pluginhost.LocalDBColumn{
			DisplayName: c.Name,
			Type:        oracleTypeToLocalDBType(c.DatabaseType),
		})
	}
	spec := pluginhost.LocalDBBulkImportSpec{
		DBName:      req.DBName,
		TableName:   req.TableName,
		DisplayName: req.DisplayName,
		Mode:        req.Mode,
		Columns:     cols,
	}
	return a.manager.ImportRowsToLocalDB(spec, func(emit func([]string) error) (int, error) {
		return a.query.StreamResultRows(ctx, req.ResultID, req.StreamAll, req.Rows, func(row []services.CellValue) error {
			vals := make([]string, len(keepIdx))
			for outI, srcI := range keepIdx {
				if srcI < len(row) && !row[srcI].IsNull {
					vals[outI] = row[srcI].Text
				}
			}
			return emit(vals)
		})
	})
}

func (a *PluginAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

func (a *PluginAPI) ListPlugins() ([]pluginhost.PluginManifest, error) {
	return a.manager.ListPlugins()
}

func (a *PluginAPI) GetPluginURL(pluginID string) (PluginLaunchInfo, error) {
	pm, u, err := a.manager.PluginEntryURL(pluginID)
	if err != nil {
		applog.Error("PLUGIN", "GetPluginURL failed id=%s err=%v", pluginID, err)
		return PluginLaunchInfo{}, err
	}
	applog.Info("PLUGIN", "Opened plugin id=%s name=%s", pm.ID, pm.Name)
	return PluginLaunchInfo{Manifest: pm, URL: u}, nil
}

func openOSFolder(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return openWithOS(dir)
}

func (a *PluginAPI) OpenPluginsFolder() error {
	return openOSFolder(a.manager.PluginsDir())
}

func (a *PluginAPI) OpenPluginExtensionsFolder(pluginID string) error {
	dir := a.manager.ExtensionsDir(pluginID)
	return openOSFolder(dir)
}

func (a *PluginAPI) InstallExtensionFolder(pluginID string) (pluginhost.ExtensionInfo, error) {
	if a.ctx == nil {
		return pluginhost.ExtensionInfo{}, errors.New("wails context unavailable")
	}
	chosen, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Unpacked Chrome Extension Folder (contains manifest.json)",
	})
	if err != nil {
		return pluginhost.ExtensionInfo{}, err
	}
	if strings.TrimSpace(chosen) == "" {
		return pluginhost.ExtensionInfo{}, nil
	}
	info, err := a.manager.InstallExtensionDir(pluginID, chosen)
	if err != nil {
		applog.Error("PLUGIN", "InstallExtensionFolder failed plugin=%s src=%s err=%v", pluginID, chosen, err)
		return pluginhost.ExtensionInfo{}, err
	}
	applog.Info("PLUGIN", "Installed extension id=%s name=%s into plugin=%s", info.ID, info.Name, pluginID)
	return info, nil
}
