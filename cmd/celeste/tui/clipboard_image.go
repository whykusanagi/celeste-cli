package tui

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// The image reader handles /attach --clipboard and Ctrl+V without text.
// Never use a shell configured by a project or write screenshots to disk.
const macImageScript = `
ObjC.import('AppKit')
function copyImage(board) {
  var png = board.dataForType($.NSPasteboardTypePNG)
  if (!png || png.isNil()) {
    var tiff = board.dataForType($.NSPasteboardTypeTIFF)
    if (!tiff || tiff.isNil() || tiff.length > 50000000) throw Error('missing image')
    var rep = $.NSBitmapImageRep.imageRepWithData(tiff)
    if (rep.pixelsWide * rep.pixelsHigh > 12000000) throw Error('too large')
    png = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $({}))
  }
  if (png.length > 12582912) throw Error('too large')
  $.NSFileHandle.fileHandleWithStandardOutput.writeData(png)
}
`

const windowsImageScript = `
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$im = [Windows.Forms.Clipboard]::GetImage()
if ($null -eq $im) { exit 1 }
try {
    if ([long]$im.Width * $im.Height -gt 12000000) { exit 1 }
    $buffer = [IO.MemoryStream]::new()
    $im.Save($buffer, [Drawing.Imaging.ImageFormat]::Png)
    if ($buffer.Length -gt 12582912) { exit 1 }
    $buffer.WriteTo([Console]::OpenStandardOutput())
} finally {
    $im.Dispose()
}
`

func imageClipboardCommand(ctx context.Context) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", macImageScript+"copyImage($.NSPasteboard.generalPasteboard)")
		cmd.Dir = "/"
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME")}
		return cmd
	case "windows":
		root := os.Getenv("SystemRoot")
		if !filepath.IsAbs(root) {
			return nil
		}
		system := filepath.Join(root, "System32")
		ps := filepath.Join(system, "WindowsPowerShell", "v1.0")
		cmd := exec.CommandContext(ctx, filepath.Join(ps, "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-Command", windowsImageScript)
		cmd.Dir = system
		cmd.Env = []string{"SystemRoot=" + root, "WINDIR=" + root, "PATH=" + system + ";" + ps, "PSModulePath=" + filepath.Join(ps, "Modules"), "TEMP=" + os.Getenv("TEMP"), "TMP=" + os.Getenv("TMP"), "USERPROFILE=" + os.Getenv("USERPROFILE")}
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

var (
	errClipboardImage   = errors.New("cannot read screenshot · copy an image or use /attach <path>")
	errClipboardTimeout = errors.New("clipboard timed out · retry or use /attach <path>")
)

func clipboardImageTimeout(host string) time.Duration {
	// A cold Windows PowerShell startup can exceed ten seconds before
	// WinForms loads. The read is asynchronous and Esc still cancels it.
	if host == "windows" {
		return 20 * time.Second
	}
	return 5 * time.Second
}

func readClipboardImage(cmd *exec.Cmd) (UserImage, error) {
	if cmd == nil {
		return UserImage{}, errClipboardImage
	}
	r, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return UserImage{}, errClipboardImage
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxImageBytes+1))
	if err != nil || len(raw) > maxImageBytes {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return UserImage{}, errClipboardImage
	}
	if cmd.Wait() != nil || len(raw) == 0 {
		return UserImage{}, errClipboardImage
	}
	return decodeUserImage("Clipboard", raw)
}

func clipboardAttachment(target string) (*imageRead, func() imageLoaded) {
	return clipboardAttachmentWithTimeout(target, clipboardImageTimeout(runtime.GOOS))
}

func clipboardAttachmentWithTimeout(target string, timeout time.Duration) (*imageRead, func() imageLoaded) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	req := &imageRead{target: target, cancel: cancel}
	return req, func() imageLoaded {
		defer cancel()
		im, err := readClipboardImage(imageClipboardCommand(ctx))
		if err != nil && ctx.Err() == context.DeadlineExceeded {
			err = errClipboardTimeout
		}
		return imageLoaded{req, im, err}
	}
}
