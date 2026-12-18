package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	stdruntime "runtime"
	"strings"

	"azursql/internal/applog"
	"azursql/internal/pluginhost"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type PluginLaunchInfo struct {
	Manifest pluginhost.PluginManifest `json:"manifest"`
	URL      string                    `json:"url"`
}

// PluginAPI exposes external folder plugins and extension installation to Wails.
type PluginAPI struct {
	ctx     context.Context
	manager *pluginhost.Manager
}

func NewPluginAPI(manager *pluginhost.Manager) *PluginAPI {
	return &PluginAPI{manager: manager}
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
	switch stdruntime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", dir).Start()
	case "darwin":
		return exec.Command("open", dir).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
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
