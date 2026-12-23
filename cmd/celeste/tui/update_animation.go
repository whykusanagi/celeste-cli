package tui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/textutil"
)

func (m AppModel) handleAnimationUpdate(msg TickMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	m.animFrame++

	// Handle simulated typing. Once the stream is done, enter even when
	// typing has caught up, so a reply typed out before the stream
	// closed still reaches the commit branch below.
	if m.typingContent != "" && (m.typingPos < len(m.typingContent) || m.streamDone) {
		// Advance typing position
		m.typingPos += m.typingStep()
		if m.typingPos > len(m.typingContent) {
			m.typingPos = len(m.typingContent)
		}

		// Update chat with typed content + fixed-width corruption buffer.
		// Pattern from celeste-tts-bot TypingTextReveal: revealed text
		// on the left, flickering corruption buffer on the right, buffer
		// always padded to a fixed width so the viewport never reflows.
		// Glamour is skipped for this message (typingActive flag) so the
		// ANSI styling in the buffer doesn't break markdown rendering.
		// The buffer is passed apart from the text: the reply is escaped
		// for the terminal, the buffer's styling is celeste's own.
		displayed := textutil.CutBytes(m.typingContent, m.typingPos)
		cursor := ""
		if m.typingPos < len(m.typingContent) {
			cursor = " " + GetFixedWidthCorruption(16)
		}
		m.chat = m.chat.SetLastAssistantTyping(displayed, cursor)

		// Show corruption phrases in the status bar instead of in the content
		m.status = m.status.SetText(StreamingSpinner(m.animFrame) + " " + ThinkingAnimation(m.animFrame))

		if m.typingPos < len(m.typingContent) {
			// More content to display — reschedule the typing tick.
			cmds = append(cmds, m.tick(typingTickInterval))
		} else if !m.streamDone {
			// Typing caught up to the end of the current buffer, but the
			// network stream is still in flight — a late chunk may extend
			// typingContent at any moment. Keep the ticker alive in an
			// idle state so the next tick picks up any extension. Do NOT
			// commit the content to session history yet; that's what
			// caused the v1.9.0 "O" truncation bug. See the streamDone
			// field doc on AppModel for the full story.
			cmds = append(cmds, m.tick(typingTickInterval))
		} else {
			// Typing complete and stream is done — show final content
			// without corruption and commit to session history.
			// Re-enable Glamour BEFORE setting final content so
			// updateContent() renders markdown on this pass.
			m.chat = m.chat.SetTypingActive(false)
			m.chat = m.chat.SetLastAssistantContent(m.typingContent)

			// Add assistant message to session for persistence
			if m.currentSession != nil {
				if configSession, ok := m.currentSession.(*config.Session); ok {
					configSession.Messages = append(configSession.Messages, config.SessionMessage{
						Role:      "assistant",
						Content:   m.typingContent,
						Timestamp: time.Now(),
					})
				}
			}

			typedContent := m.typingContent
			m.typingContent = ""
			m.typingPos = 0
			m.streaming = false
			m.streamDone = false
			m.status = m.status.SetStreaming(false)
			elapsed := time.Since(m.streamStart)
			inTok, outTok := m.lastMsgInTok, m.lastMsgOutTok
			isInferred := inTok == 0 && outTok == 0
			if isInferred {
				// API did not return token counts — estimate from response length.
				outTok = config.EstimateTokens(typedContent)
				if m.contextTracker != nil && m.contextTracker.CurrentTokens > 0 {
					inTok = m.contextTracker.CurrentTokens
				}
			}
			var statsStr string
			if isInferred && (inTok > 0 || outTok > 0) {
				statsStr = fmt.Sprintf("(%.1fs · ~↑%s ~↓%s)",
					elapsed.Seconds(),
					formatOrchestratorTokens(inTok),
					formatOrchestratorTokens(outTok))
			} else {
				statsStr = formatOrchestratorStats(elapsed, inTok, outTok)
			}
			if statsStr != "" {
				m.status = m.status.SetText("Ready " + statsStr)
			} else {
				m.status = m.status.SetText("Ready")
			}
			if m.stopHookRunning {
				// The turn is not over yet: shown when it ends.
				m.heldReady = m.status.text
				m.status = m.status.SetText(stopHookStatus)
			}

			// Clear completed tool progress entries now that the
			// response is fully rendered — no need to keep them
			// cluttering the bottom of the screen.
			m.toolProgress.ClearCompleted()

			// Persist session now that the message is complete
			m.persistSession()
		}
	} else if m.streaming {
		// Just streaming (waiting for response) - show animated status
		if !m.planning || m.thinkingChars > 0 {
			m.status = m.status.SetText(m.waitingStatus())
		}
		cmds = append(cmds, m.tick(typingTickInterval*2))
	}

	return m.finishUpdate(cmds)
}
