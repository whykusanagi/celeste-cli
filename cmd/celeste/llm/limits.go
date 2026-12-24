package llm

import (
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/compact"
	ctxmgr "github.com/whykusanagi/celeste-cli/v2/cmd/celeste/context"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func reported(cfg *Config) providers.CatalogModel {
	if cfg == nil {
		return providers.CatalogModel{}
	}
	provider := providers.DetectProvider(cfg.BaseURL)
	m, _ := providers.ReportedModel(provider, cfg.BaseURL, cfg.APIKey, cfg.Model)
	return providers.WithModelDefaults(provider, cfg.BaseURL, cfg.Model, m)
}
func allowedTools(cfg *Config, defs []tui.SkillDefinition) []tui.SkillDefinition {
	if m := reported(cfg); m.Tools != nil && !*m.Tools {
		return []tui.SkillDefinition{}
	}
	return defs
}

// Keep a backend's smaller default. A provider's maximum is a ceiling.
// OpenAI-compatible endpoints normally choose their own default when the
// catalog has no response limit.
func outputLimit(cfg *Config, defaultLimit int) int {
	n := reported(cfg).OutputTokens
	if n > 0 && (defaultLimit == 0 || n < defaultLimit) {
		return n
	}
	return defaultLimit
}

// A combined context window includes the prompt. Sending the advertised
// maximum unconditionally can overbook it on a long turn. Allow for
// estimation error and image patches. Providers still enforce exact usage.
func fitCompletion(m providers.CatalogModel, cfg *Config, prompt string, msgs []tui.ChatMessage, defs []tui.SkillDefinition) int {
	window := m.ContextTokens
	if cfg.ContextLimit > 0 && (window == 0 || cfg.ContextLimit < window) {
		window = cfg.ContextLimit
	}
	if window <= 0 || m.OutputTokens <= 0 {
		return m.OutputTokens
	}
	used := compact.Estimate(msgs) + compact.DefinitionTokens(defs) + ctxmgr.EstimateTokens(prompt)
	for _, msg := range msgs {
		for _, img := range msg.Images {
			used += ((img.Width + 31) / 32) * ((img.Height + 31) / 32)
		}
	}
	return min(m.OutputTokens, max(1, window-used-max(128, used/10)))
}
