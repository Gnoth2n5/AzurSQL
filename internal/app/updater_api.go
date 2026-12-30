package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"azursql/internal/applog"
	"azursql/internal/config"
	"azursql/internal/storage"
	"azursql/internal/updater"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// UpdaterAPI exposes local update channel checks and safe atomic self-update to Wails.
type UpdaterAPI struct {
	baseAPI
	paths       config.Paths
	repo        *storage.ConnectionRepo
	exePath     string
	beforeApply func()
	restarting  atomic.Bool
}

func (a *UpdaterAPI) SetBeforeApply(fn func()) {
	a.beforeApply = fn
}

func NewUpdaterAPI(paths config.Paths, repo *storage.ConnectionRepo) *UpdaterAPI {
	exePath, _ := os.Executable()
	return &UpdaterAPI{
		paths:   paths,
		repo:    repo,
		exePath: exePath,
	}
}

func (a *UpdaterAPI) IsRestarting() bool {
	return a.restarting.Load()
}

func recoverUpdaterErr(op string, errp *error) {
	if r := recover(); r != nil {
		applog.Error("UPDATE", "panic in %s: %v", op, r)
		if errp != nil && *errp == nil {
			*errp = fmt.Errorf("update error in %s: %v", op, r)
		}
	}
}

func (a *UpdaterAPI) loadPrefs() (channelURL string, syncPlugins bool) {
	st := config.DefaultSettings()
	if a.repo != nil {
		if loaded, err := a.repo.GetSettings(); err == nil {
			st = loaded
		}
	}
	return strings.TrimSpace(st.UpdateChannelURL), st.SyncPluginsOnUpdate
}

func (a *UpdaterAPI) CheckForUpdate(silent bool) (res updater.CheckResult, err error) {
	defer recoverUpdaterErr("CheckForUpdate", &err)
	channelURL, syncPlugins := a.loadPrefs()
	if channelURL == "" {
		return updater.CheckResult{
			Available: false,
			Summary:   "Update channel URL is not configured.",
		}, nil
	}
	if a.exePath == "" {
		exe, e := os.Executable()
		if e != nil {
			return updater.CheckResult{}, fmt.Errorf("resolve executable path: %w", e)
		}
		a.exePath = exe
	}

	timeout := 4 * time.Second
	if silent {
		timeout = 1500 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	res, err = updater.Check(ctx, channelURL, a.exePath, a.paths.PluginsDir, syncPlugins)
	if err != nil {
		if !silent {
			applog.Warn("UPDATE", "Check failed url=%s err=%v", channelURL, err)
		}
		return updater.CheckResult{}, err
	}
	if res.Available {
		applog.Info("UPDATE", "%s (remoteSha=%s)", res.Summary, res.RemoteSHA256[:min(12, len(res.RemoteSHA256))])
	}
	return res, nil
}

func (a *UpdaterAPI) ApplyUpdateAndRestart() (res updater.ApplyResult, err error) {
	defer recoverUpdaterErr("ApplyUpdateAndRestart", &err)
	channelURL, syncPlugins := a.loadPrefs()
	if channelURL == "" {
		return updater.ApplyResult{}, fmt.Errorf("update channel URL is not configured")
	}
	if a.exePath == "" {
		exe, e := os.Executable()
		if e != nil {
			return updater.ApplyResult{}, fmt.Errorf("resolve executable path: %w", e)
		}
		a.exePath = exe
	}

	if a.beforeApply != nil {
		a.beforeApply()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	stagedExe, updatedPlugins, manifest, err := updater.DownloadAndStage(ctx, channelURL, a.exePath, a.paths.PluginsDir, syncPlugins)
	if err != nil {
		applog.Error("UPDATE", "DownloadAndStage failed url=%s err=%v", channelURL, err)
		return updater.ApplyResult{}, err
	}
	if stagedExe == "" && !updatedPlugins {
		return updater.ApplyResult{
			Message: "AzurSQL is already up to date.",
		}, nil
	}

	if stagedExe != "" {
		if err := updater.SwapExecutable(a.exePath, stagedExe); err != nil {
			applog.Error("UPDATE", "SwapExecutable failed: %v", err)
			return updater.ApplyResult{}, err
		}
		applog.Info("UPDATE", "Swapped %s -> version=%s sha=%s plugins=%v; restarting",
			a.exePath, manifest.Version, manifest.ExeSHA256[:min(12, len(manifest.ExeSHA256))], updatedPlugins)

		a.restarting.Store(true)
		cmd := exec.Command(a.exePath)
		cmd.Dir = filepath.Dir(a.exePath)
		if startErr := cmd.Start(); startErr != nil {
			a.restarting.Store(false)
			applog.Error("UPDATE", "Relaunch failed: %v", startErr)
			return updater.ApplyResult{
				UpdatedExe:      true,
				UpdatedPlugins:  updatedPlugins,
				RestartRequired: true,
				Message:         "Update installed, please relaunch AzurSQL manually.",
			}, nil
		}

		go func() {
			time.Sleep(300 * time.Millisecond)
			if a.ctx != nil {
				runtime.Quit(a.ctx)
			} else {
				os.Exit(0)
			}
		}()

		return updater.ApplyResult{
			UpdatedExe:      true,
			UpdatedPlugins:  updatedPlugins,
			RestartRequired: true,
			Message:         "Update installed — restarting AzurSQL...",
		}, nil
	}

	applog.Info("UPDATE", "Plugins synchronized (no exe restart needed)")
	return updater.ApplyResult{
		UpdatedExe:      false,
		UpdatedPlugins:  true,
		RestartRequired: false,
		Message:         "Plugins synchronized successfully.",
	}, nil
}
