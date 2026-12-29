//go:build !windows

package pluginhost

import "os/exec"

func findCurrentProcessMainHWND() uintptr {
	return 0
}

func hideProcessWindow(_ *exec.Cmd) {}
