package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestClipboardImageRequest(t *testing.T) {
	c := &imageRecorder{ep: ActiveEndpoint{Provider: "openai", Model: "gpt-4o"}}
	app := newAuditApp(t, c, 80, 24)
	app.input = app.input.SetValue("/attach --clipboard")
	app, cmd := step(t, app, tea.KeyMsg{Type: tea.KeyEnter})
	require.NotNil(t, cmd)
	require.Empty(t, app.input.history)
	require.NotNil(t, app.imageRead)
	require.NotNil(t, app.imageRead.cancel)
	req := app.imageRead
	app, _ = step(t, app, tea.KeyMsg{Type: tea.KeyF8})
	require.Nil(t, app.imageRead)
	app, _ = step(t, app, imageLoaded{request: req, image: UserImage{Name: "Clipboard"}})
	require.Empty(t, app.images)
	require.Empty(t, c.turns)
}

func TestClipboardImageTimeout(t *testing.T) {
	require.Equal(t, 20*time.Second, clipboardImageTimeout("windows"))
	require.Equal(t, 5*time.Second, clipboardImageTimeout("darwin"))
	require.Equal(t, 5*time.Second, clipboardImageTimeout("linux"))

	// An already expired context prevents the real clipboard command
	// from starting, even on a machine with a graphical session.
	req, read := clipboardAttachmentWithTimeout("model", 0)
	result := read()
	require.ErrorIs(t, result.err, errClipboardTimeout)
	require.Empty(t, result.image.Data)
	app := checkApp()
	app.imageRead = req
	app = app.loadedImage(result)
	require.Nil(t, app.imageRead)
	require.Empty(t, app.images)
	require.Equal(t, "unsent draft", app.input.Value())
}

func TestMacPrivatePasteboard(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("AppKit")
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 32, 16))))
	for _, kind := range []string{"PNG", "TIFF", "text"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			script := macImageScript + `
var board = $.NSPasteboard.pasteboardWithUniqueName
try {
  board.clearContents
  var data = $.NSData.alloc.initWithBase64EncodedStringOptions("` + base64.StdEncoding.EncodeToString(b.Bytes()) + `",0)
  var kind = "` + kind + `"
  if(kind === "TIFF") {
    board.setDataForType($.NSBitmapImageRep.imageRepWithData(data).TIFFRepresentation,$.NSPasteboardTypeTIFF)
  } else if(kind === "PNG") {
    board.setDataForType(data,$.NSPasteboardTypePNG)
  } else {
    board.setStringForType("text only",$.NSPasteboardTypeString)
  }
  copyImage(board)
} finally {
  board.releaseGlobally
}`
			cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", script)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			im, err := readClipboardImage(cmd)
			if kind == "text" {
				require.ErrorIs(t, err, errClipboardImage)
				require.Empty(t, im.Data)
				return
			}
			require.NoError(t, err, stderr.String())
			require.Equal(t, 32, im.Width)
			require.Equal(t, 16, im.Height)
			require.Equal(t, "Clipboard", im.Name)
		})
	}
}

// Exercise the real STA/PowerShell encoder with an in-memory bitmap. This
// test never reads or replaces the Windows runner's clipboard.
func TestWindowsClipboardEncoder(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows PowerShell")
	}
	ctx, cancel := context.WithTimeout(t.Context(), clipboardImageTimeout(runtime.GOOS))
	defer cancel()
	cmd := imageClipboardCommand(ctx)
	require.NotNil(t, cmd)
	last := len(cmd.Args) - 1
	cmd.Args[last] = strings.Replace(cmd.Args[last], "[Windows.Forms.Clipboard]::GetImage()", "[Drawing.Bitmap]::new(32,16)", 1)
	require.NotContains(t, cmd.Args[last], "Clipboard")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	im, err := readClipboardImage(cmd)
	require.NoError(t, ctx.Err(), "PowerShell STA encoder deadline: %s", stderr.String())
	require.NoError(t, err, stderr.String())
	require.Equal(t, 32, im.Width)
	require.Equal(t, 16, im.Height)
	require.Equal(t, "png", im.Format)
}
