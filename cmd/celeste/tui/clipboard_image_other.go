//go:build !windows

package tui

import (
	"context"
	"os"
	"os/exec"
	"runtime"
)

func platformClipboardImage(ctx context.Context) (UserImage, error) {
	return readClipboardImage(imageClipboardCommand(ctx))
}

func imageClipboardCommand(ctx context.Context) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", macImageScript+"copyImage($.NSPasteboard.generalPasteboard)")
		cmd.Dir = "/"
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME")}
		return cmd
	case "linux":
		var cmd *exec.Cmd
		switch {
		case os.Getenv("WAYLAND_DISPLAY") != "":
			cmd = exec.CommandContext(ctx, "/usr/bin/wl-paste", "--no-newline", "--type", "image/png")
		case os.Getenv("DISPLAY") != "":
			cmd = exec.CommandContext(ctx, "/usr/bin/xclip", "-selection", "clipboard", "-out", "-target", "image/png")
		default:
			return nil
		}
		cmd.Dir = "/"
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		for _, k := range []string{"HOME", "XAUTHORITY", "XDG_RUNTIME_DIR", "WAYLAND_DISPLAY", "DISPLAY"} {
			if value, ok := os.LookupEnv(k); ok {
				cmd.Env = append(cmd.Env, k+"="+value)
			}
		}
		return cmd
	}
	return nil
}
