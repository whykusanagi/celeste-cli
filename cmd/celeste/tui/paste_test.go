package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPasteCapture(t *testing.T) {
	old := keyClock
	defer func() { keyClock = old }()
	for _, mode := range []string{"clipboard", "bracketed", "CR", "LF", "CRLF", "single-rune CR", "tab"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Unix(10, 0)
			keyClock = func() time.Time { return now }
			m := NewInputModel().Focus()
			var sent []SendMessageMsg
			feed := func(k tea.Msg) {
				now = now.Add(time.Millisecond)
				n := len(m.history)
				var cmd tea.Cmd
				m, cmd = m.Update(k)
				if len(m.history) > n {
					if cmd == nil {
						t.Fatal("history grew without a command")
					}
					out, ok := cmd().(SendMessageMsg)
					if !ok {
						t.Fatal("unexpected command")
					}
					sent = append(sent, out)
				}
			}
			row := "alpha beta"
			const n = 100
			want := strings.Repeat(row+"\n", n)
			switch mode {
			case "clipboard":
				feed(clipboardPasteMsg{text: strings.ReplaceAll(want, "\n", "\r\n")})
			case "bracketed":
				feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.ReplaceAll(want, "\n", "\r\n")), Paste: true})
			default:
				feed(tea.KeyMsg{Type: tea.KeyF6})
				if mode == "tab" {
					want = strings.Repeat(row+"    ", n)
				}
				for i := 0; i < n; i++ {
					if mode == "single-rune CR" {
						for _, r := range row {
							feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
						}
					} else {
						for _, k := range burst(row) {
							feed(k)
						}
					}
					if strings.Contains(mode, "CR") {
						feed(tea.KeyMsg{Type: tea.KeyEnter})
					}
					if strings.Contains(mode, "LF") {
						feed(tea.KeyMsg{Type: tea.KeyCtrlJ})
					}
					if mode == "tab" {
						feed(tea.KeyMsg{Type: tea.KeyTab})
					}
				}
			}
			if mode != "bracketed" && mode != "clipboard" {
				feed(tea.KeyMsg{Type: tea.KeyF6})
			}
			if len(m.history) != 0 || m.Value() != want {
				t.Fatalf("premature submissions=%d, draft=%d bytes (want %d), line breaks=%d", len(sent), len(m.Value()), len(want), strings.Count(m.Value(), "\n"))
			}
			now = now.Add(time.Second)
			feed(tea.KeyMsg{Type: tea.KeyEnter})
			if len(sent) != 1 || sent[0].FollowUp || sent[0].Content != want || len(m.history) != 1 || m.history[0] != want || m.Value() != "" {
				t.Fatal("expected one intact message on deliberate Enter")
			}
		})
	}
}

func TestPasteCaptureBoundary(t *testing.T) {
	old := keyClock
	defer func() { keyClock = old }()
	for _, gap := range []time.Duration{time.Millisecond, 12 * time.Millisecond, 80 * time.Millisecond, 2 * time.Second} {
		t.Run(gap.String(), func(t *testing.T) {
			now := time.Unix(20, 0)
			keyClock = func() time.Time { return now }
			m := NewInputModel().Focus()
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF6})
			for i := 0; i < 100; i++ {
				now = now.Add(time.Millisecond)
				m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("sample")})
				now = now.Add(gap)
				m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			}
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF6})
			if len(m.history) > 0 || m.Value() != strings.Repeat("sample\n", 100) {
				t.Errorf("premature submissions=%d with %v before each CR", len(m.history), gap)
			}
		})
	}
}

func TestPasteCaptureControls(t *testing.T) {
	old := keyClock
	defer func() { keyClock = old }()
	now := time.Unix(30, 0)
	keyClock = func() time.Time { return now }
	for _, k := range []tea.KeyType{tea.KeyEnter, tea.KeyTab} {
		m := NewInputModel().Focus()
		for _, r := range "hello" {
			now = now.Add(60 * time.Millisecond)
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		now = now.Add(35 * time.Millisecond)
		_, cmd := m.Update(tea.KeyMsg{Type: k})
		if cmd == nil {
			t.Fatal("ordinary key swallowed")
		}
		msg, ok := cmd().(SendMessageMsg)
		if !ok || msg.FollowUp != (k == tea.KeyTab) || msg.Content != "hello" {
			t.Fatal("normal Enter/Tab changed")
		}
	}
	m := NewInputModel().Focus().SetValue("start ")
	m, _ = m.Update(bracketed("a\r\n\r\n/stop\r天\tB"))
	if got := m.Value(); got != "start a\n\n/stop\n天    B" || len(m.history) > 0 {
		t.Errorf("bracketed payload = %q", got)
	}
}

func TestPasteCaptureCancel(t *testing.T) {
	for _, end := range []tea.KeyType{tea.KeyEsc, tea.KeyF6} {
		m := NewInputModel().Focus().SetValue("draft")
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF6})
		m, _ = m.Update(bracketed(strings.Repeat("x", m.CharLimit()+maxInputLines+1)))
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m, _ = m.Update(tea.KeyMsg{Type: end})
		if m.Value() != "draft" || len(m.history) > 0 || m.capture {
			t.Fatal("oversize capture changed the original draft")
		}
	}
	m := NewInputModel().Focus().SetValue("keep ")
	for _, k := range []tea.KeyMsg{{Type: tea.KeyF6}, bracketed("discard"), {Type: tea.KeyEsc}} {
		m, _ = m.Update(k)
	}
	if m.Value() != "keep " || len(m.history) > 0 || m.capture {
		t.Fatal("cancel lost the original draft")
	}
}

func TestPasteCaptureLarge(t *testing.T) {
	old := keyClock
	defer func() { keyClock = old }()
	now := time.Unix(60, 0)
	keyClock = func() time.Time { return now }
	m := NewInputModel().Focus().SetValue("log:\n")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF6})
	row := "example Windows output"
	for i := 0; i < 8000; i++ {
		for _, k := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune(row)}, {Type: tea.KeyEnter}, {Type: tea.KeyCtrlJ}} {
			now = now.Add(80 * time.Millisecond)
			var cmd tea.Cmd
			m, cmd = m.Update(k)
			if cmd != nil || len(m.history) != 0 {
				t.Fatal("dispatched while collecting")
			}
		}
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF6})
	want := "log:\n" + strings.Repeat(row+"\n", 8000)
	if m.Value() != want || len(m.history) != 0 {
		t.Fatalf("review size %d want %d notice %s", len(m.Value()), len(want), m.Notice())
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || len(m.history) != 1 || cmd().(SendMessageMsg).Content != want {
		t.Fatal("expected a single full message")
	}
}

func TestPasteCaptureApp(t *testing.T) {
	app := newAuditApp(t, nil, 80, 24)
	for _, k := range []tea.KeyMsg{{Type: tea.KeyF6}, {Type: tea.KeyRunes, Runes: []rune("first")}, {Type: tea.KeyEnter}, {Type: tea.KeyCtrlJ}, {Type: tea.KeyRunes, Runes: []rune("/quit")}, {Type: tea.KeyTab}, {Type: tea.KeyEnter}, {Type: tea.KeyF6}} {
		next, _ := app.Update(k)
		app = next.(AppModel)
		if len(app.input.history) != 0 {
			t.Fatal("premature submission")
		}
	}
	if got := app.input.Value(); got != "first\n/quit    \n" {
		t.Fatalf("capture at app boundary got %q", got)
	}
}

func TestUnmarkedPasteLatchesUntilReview(t *testing.T) {
	for _, gap := range []time.Duration{time.Millisecond, 12 * time.Millisecond, 80 * time.Millisecond} {
		t.Run(gap.String(), func(t *testing.T) {
			move := stoppedKeyClock(t)
			m := NewInputModel().Focus().SetValue("draft ")
			for i := 0; i < 100; i++ {
				for _, k := range burst("hello world") {
					move(time.Millisecond)
					m, _ = m.Update(k)
				}
				move(gap)
				for _, kt := range []tea.KeyType{tea.KeyEnter, tea.KeyCtrlJ, tea.KeyTab} {
					m, _ = m.Update(tea.KeyMsg{Type: kt})
				}
				move(2 * time.Second)
			}
			if !m.capture || len(m.history) != 0 {
				t.Fatalf("%d automatic sends", len(m.history))
			}
			m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF6})
			if got, want := m.Value(), "draft "+strings.Repeat("hello world\n    ", 100); got != want {
				t.Fatalf("wrong draft length %d want %d", len(got), len(want))
			}
			m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil || len(m.history) != 1 || cmd().(SendMessageMsg).FollowUp {
				t.Fatal("expected exactly one explicit send")
			}
		})
	}
}

func TestLateClipboardDoesNotReplaceDraft(t *testing.T) {
	m := NewInputModel().Focus()
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	req := m.clipboard
	m = m.SetValue("replacement")
	m, _ = m.Update(clipboardPasteMsg{text: "old", request: req})
	if m.Value() != "replacement" {
		t.Fatal("late clipboard escaped into a different draft")
	}
}

func TestPasteFrameRefresh(t *testing.T) {
	app := newAuditApp(t, nil, 88, 24)
	send := func(msg tea.Msg) tea.Cmd {
		model, cmd := app.Update(msg)
		app = model.(AppModel)
		return cmd
	}
	if send(tea.KeyMsg{Type: tea.KeyF6}) == nil {
		t.Fatal("missing review refresh")
	}
	frame := app.View()
	for range 1000 {
		send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("abc")})
		send(tea.KeyMsg{Type: tea.KeyEnter})
		if app.View() != frame {
			t.Fatal("redrew during burst")
		}
	}
	send(pasteRefresh{})
	if !strings.Contains(app.View(), "1001 lines") {
		t.Fatal("stale line count")
	}
	send(tea.KeyMsg{Type: tea.KeyEnter})
	send(tea.WindowSizeMsg{Width: 60, Height: 20})
	if app.pasteFrame != "" {
		t.Fatal("resize kept old frame")
	}
	send(tea.KeyMsg{Type: tea.KeyF6})
	send(pasteRefresh{})
	if app.input.capture || app.pasteFrame != "" || len(app.input.history) > 0 || app.input.Value() != strings.Repeat("abc\n", 1000)+"\n" {
		t.Fatal("draft or review lost")
	}
}
