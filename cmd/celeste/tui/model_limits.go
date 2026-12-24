package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

type limitsReady struct {
	endpoint, model string
	failed          bool
}

func (m AppModel) endpointTools(model string) bool {
	if src, ok := m.llmClient.(ActiveEndpointer); ok {
		ep := src.ActiveEndpoint()
		if ep.Provider == m.provider {
			return providers.EndpointTools(ep.Provider, ep.BaseURL, ep.APIKey, model)
		}
	}
	return providers.ToolsEnabledForModel(m.provider, model)
}

func (m AppModel) activeLimits(ep ActiveEndpoint) (int, string) {
	override := ep.ContextLimit
	if providers.IsLocalHost(ep.BaseURL) && m.contextTracker != nil {
		return m.contextTracker.MaxTokens, "local session"
	}
	if providers.IsLocalHost(ep.BaseURL) && override == 0 {
		return 0, "local probe pending"
	}
	return config.ResolveContextLimitSource(ep.BaseURL, ep.Model, override, ep.APIKey)
}
func (m AppModel) updateModelLimits() AppModel {
	src, ok := m.llmClient.(ActiveEndpointer)
	if !ok {
		return m
	}
	ep := src.ActiveEndpoint()
	if ep.Model == "" || ep.Model != m.model || ep.Provider != m.provider {
		return m
	}
	if f, ok := m.llmClient.(WindowFollower); ok && !m.turnActive() {
		f.FollowWindow()
	}
	if m.contextTracker != nil && !providers.IsLocalHost(ep.BaseURL) {
		n, _ := m.activeLimits(ep)
		m.contextTracker.FollowModel(ep.Model, n)
		m.header = m.header.SetContextUsage(m.contextTracker.CurrentTokens, n)
		m.input = m.input.SetContextWindow(n)
	}
	return m
}
func (m AppModel) limitsCommand(args []string) (tea.Model, tea.Cmd) {
	src, ok := m.llmClient.(ActiveEndpointer)
	if !ok || len(args) > 1 || len(args) == 1 && args[0] != "refresh" {
		m.status = m.status.SetText("Use /limits or /limits refresh on an active endpoint")
		return m, nil
	}
	ep := src.ActiveEndpoint()
	if len(args) == 0 {
		return m.showLimits(ep, ""), nil
	}
	if !providers.HasCatalog(ep.Provider) {
		return m.showLimits(ep, "No hosted catalog for this endpoint"), nil
	}
	m.status = m.status.SetText("Refreshing model capabilities…")
	return m, func() tea.Msg {
		_, err := providers.RefreshCatalog(context.Background(), ep.Provider, ep.BaseURL, ep.APIKey)
		return limitsReady{endpointID(ep), ep.Model, err != nil}
	}
}

func (m AppModel) receiveLimits(ev limitsReady) AppModel {
	src, ok := m.llmClient.(ActiveEndpointer)
	if !ok {
		return m
	}
	ep := src.ActiveEndpoint()
	if endpointID(ep) != ev.endpoint || ep.Model != ev.model {
		return m
	}
	if ev.failed {
		return m.showLimits(ep, "Refresh failed · using previous information")
	}
	m = m.recomputeSkills().updateModelLimits()
	return m.showLimits(ep, "Catalog refreshed")
}

func (m AppModel) showLimits(ep ActiveEndpoint, note string) AppModel {
	entry, found := providers.ReportedModel(ep.Provider, ep.BaseURL, ep.APIKey, ep.Model)
	effective := providers.WithModelDefaults(ep.Provider, ep.BaseURL, ep.Model, entry)
	window, source := m.activeLimits(ep)
	response := "provider default · limit unknown"
	if entry.OutputTokens > 0 {
		response = fmt.Sprintf("%d tokens · provider maximum", entry.OutputTokens)
	} else if effective.OutputTokens > 0 {
		response = fmt.Sprintf("%d tokens · model default", effective.OutputTokens)
	}
	flag := func(v *bool) string {
		if v == nil {
			return "unknown"
		}
		if *v {
			return "yes"
		}
		return "no"
	}
	reasoning := flag(effective.Reasoning)
	if entry.Reasoning == nil && effective.Reasoning != nil {
		reasoning += " (model default)"
	}
	tools := flag(effective.Tools)
	if entry.Tools == nil && effective.Tools != nil {
		tools += " (model default)"
	} else if entry.Tools == nil {
		tools = fmt.Sprintf("%t · provider fallback", m.endpointTools(ep.Model))
	}
	images, sourceImage := providers.ResolveImageInput(ep.Provider, ep.BaseURL, ep.Model, entry.ImageInput, ep.ImageInput)
	imageLabel := flag(images)
	if images != nil && entry.ImageInput == nil {
		imageLabel += " (" + sourceImage + ")"
	}
	rows := []string{
		"Model  " + termsafe.Line(ep.Provider+" / "+ep.Model),
		fmt.Sprintf("Context  %d tokens · %s", window, source),
		"Response  " + response,
		"Tools  " + tools + "   Images  " + imageLabel + "   Multiple  " + flag(entry.MultipleImages),
		"Reasoning  " + reasoning,
	}
	if !found {
		rows = append(rows, "No fresh model entry · /limits refresh")
	}
	if note != "" {
		rows = append(rows, note)
	}
	m.status = m.status.SetText("Ready")
	m.chat = m.chat.AddPlainSystemMessage(strings.Join(rows, "\n"))
	return m
}
