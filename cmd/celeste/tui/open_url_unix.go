//go:build !windows

package tui

import (
	"os/exec"
	"runtime"
)

func openBrowserURL(target string) error {
	launcher := "/usr/bin/xdg-open"
	if runtime.GOOS == "darwin" {
		launcher = "/usr/bin/open"
	}
	cmd := exec.Command(launcher, target)
	cmd.Dir = "/"
	return cmd.Run()
}
