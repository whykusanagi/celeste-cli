package tui

import (
	"context"
	"errors"
	"io"
	"os/exec"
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

var (
	errClipboardImage   = errors.New("cannot read screenshot · copy an image or use /attach <path>")
	errClipboardTimeout = errors.New("clipboard timed out · retry or use /attach <path>")
)

func clipboardImageTimeout(host string) time.Duration {
	// A Windows clipboard owner may delay rendering until first read.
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
		im, err := platformClipboardImage(ctx)
		if err != nil && ctx.Err() == context.DeadlineExceeded {
			err = errClipboardTimeout
		}
		return imageLoaded{req, im, err}
	}
}
