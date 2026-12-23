package tui

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

// CheckResult is intentionally limited to stable names and verdicts. No
// rendered text, local paths, profile data or user input belong in a report.
type CheckResult struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
}

// SelfCheck exercises the installed binary's models without Init or running
// asynchronous commands (Git, clipboard, file reads or provider calls).
func SelfCheck() []CheckResult {
	return []CheckResult{
		{"paste_bracketed", checkPaste(false)},
		{"paste_f6", checkPaste(true)},
		{"image_preview_remove", checkImageDraft()},
		{"image_paste", checkImagePaste()},
		{"held_image_escape", checkHeldImageEscape()},
		{"paste_review_keys", checkPasteReviewKeys()},
		{"selector_escape", checkSelectorEscape()},
		{"review_resize_focus", checkPanels()},
		{"approval_paste_guard", checkApproval()},
		{"shell_timeout_draft", checkShellTimeoutDraft()},
	}
}

func checkPaste(manual bool) bool {
	m := NewInputModel().Focus()
	key := func(k tea.KeyType) { m, _ = m.Update(tea.KeyMsg{Type: k}) }
	const row = "item 日本語"
	const lines = 1200
	if manual {
		key(tea.KeyF6)
		for range lines {
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(row)})
			key(tea.KeyEnter)
			key(tea.KeyCtrlJ)
		}
		key(tea.KeyF6)
	} else {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat(row+"\r\n", lines)), Paste: true})
	}
	want := strings.Repeat(row+"\n", lines)
	if len(m.history) != 0 || m.Value() != want {
		return false
	}
	// The next key represents a deliberate submit outside the paste burst.
	m.lastKeyAt = m.lastKeyAt.Add(-time.Second)
	m, send := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if send == nil || len(m.history) != 1 || m.Value() != "" {
		return false
	}
	msg, ok := send().(SendMessageMsg)
	return ok && !msg.FollowUp && msg.Content == want
}

func checkStep(m AppModel, msg tea.Msg) AppModel {
	next, _ := m.Update(msg)
	return next.(AppModel)
}
func checkApp() AppModel {
	m := checkStep(NewApp(nil), tea.WindowSizeMsg{Width: 80, Height: 24})
	m.input = m.input.SetValue("unsent draft")
	return m
}
func checkImageDraft() bool {
	var b bytes.Buffer
	if png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 8))) != nil {
		return false
	}
	im, err := decodeUserImage("sample.png", b.Bytes())
	if err != nil || im.thumbnail == nil {
		return false
	}
	m := checkApp()
	m.imageRead = &imageRead{}
	m = checkStep(m, imageLoaded{request: m.imageRead, image: im})
	if len(m.images) != 1 {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyF7})
	if m.gallery == nil || !strings.Contains(ansi.Strip(m.View()), "sample.png") {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyF8})
	return len(m.images) == 0 && m.gallery == nil && m.input.Value() == "unsent draft"
}

func checkPanels() bool {
	m := checkApp()
	m.chat = m.chat.AddPlainSystemMessage("feed-marker")
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyF2})
	for _, size := range [][2]int{{60, 16}, {80, 24}, {119, 32}, {120, 27}, {120, 28}, {160, 48}} {
		w, h := size[0], size[1]
		m = checkStep(m, tea.WindowSizeMsg{Width: w, Height: h})
		frame := ansi.Strip(m.View())
		if !strings.Contains(frame, "Managed checks") || strings.Contains(frame, "feed-marker") != (w >= 120 && h >= 28) || strings.Count(frame, "\n") >= h {
			return false
		}
		for line := range strings.SplitSeq(frame, "\n") {
			if ansi.StringWidth(line) > w {
				return false
			}
		}
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyTab})
	if !m.feedFocus {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyF3})
	if !strings.Contains(ansi.Strip(m.View()), "F3 DIFF") {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyF4})
	if !strings.Contains(ansi.Strip(m.View()), "F4 IMPACT") {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	return m.changes == nil && !m.inspector.open && m.input.Value() == "unsent draft"
}

func checkApproval() bool {
	ch := make(chan PermissionResponse, 2)
	m := checkStep(checkApp(), PermissionRequestMsg{Digest: strings.Repeat("a", 64), ToolName: "bash", Arguments: "{}", Forced: true, Response: ch})
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a"), Paste: true})
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEnter})
	if !m.permissionPrompt.Active() || len(ch) != 0 {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	return !m.permissionPrompt.Active() && len(ch) == 1 && (<-ch).Decision == "deny"
}

func checkShellTimeoutDraft() bool {
	m := checkApp().WithShell(shellrun.Selection{State: "checking"})
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!")})
	m = checkStep(m, startupShell{shellrun.Selection{State: "timeout", Dialect: "powershell", TimeoutMS: 20000, ElapsedMS: 20001}})
	return m.input.Value() == "unsent draft!" && m.shell.State == "timeout" &&
		strings.Contains(ansi.Strip(m.View()), "timed out")
}

func checkHeldImageEscape() bool {
	m := checkStep(checkApp(), tea.WindowSizeMsg{Width: 32, Height: 20})
	m.images = []UserImage{{Name: "Clipboard"}}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.images) != 1 || !strings.Contains(ansi.Strip(m.View()), "Esc remove") {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	return len(m.images) == 0 && m.input.Value() == "unsent draft" && !m.turnActive()
}

func checkPasteReviewKeys() bool {
	m := checkStep(checkApp(), tea.KeyMsg{Type: tea.KeyF6})
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\nmore"), Paste: true})
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyCtrlR})
	return !m.input.capture && m.input.Value() == "unsent draft\nmore" && len(m.input.history) == 0
}

func checkSelectorEscape() bool {
	m := checkApp()
	m.selectorActive = true
	m.selector = NewSelectorModel("Models", nil)
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEnter})
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		return false
	}
	// The picker returns a local cancellation message.
	m = checkStep(next.(AppModel), cmd())
	return !m.selectorActive && m.input.Value() == "unsent draft"
}

// Check both terminal paths and native Ctrl+V without touching the user's
// clipboard or executing the file read. The result is a synthetic event.
func checkImagePaste() bool {
	m := checkApp()
	path := "/tmp/pasted-image-1.png"
	if runtime.GOOS == "windows" {
		path = "C:/Temp/pasted-image-1.png"
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(filepath.FromSlash(path)), Paste: true})
	if m.imageRead == nil || m.input.Value() != "unsent draft" {
		return false
	}
	m = checkStep(m, imageLoaded{request: m.imageRead, image: UserImage{Name: "pasted-image-1.png"}})
	if len(m.images) != 1 || len(m.input.history) != 0 {
		return false
	}
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyCtrlV})
	if m.input.clipboard == nil {
		return false
	}
	m = checkStep(m, clipboardPasteMsg{request: m.input.clipboard})
	reading := m.imageRead != nil && m.imageRead.cancel != nil
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	return reading && m.imageRead == nil && len(m.images) == 0 && m.input.Value() == "unsent draft" && !m.turnActive()
}
