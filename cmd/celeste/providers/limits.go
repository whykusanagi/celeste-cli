package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/openaiid"
)

// Missing numeric values remain unknown. Tool and image capabilities are
// tri-state so an explicit refusal survives cache serialization.
type reportedLimits struct {
	Context    int `json:"context_length"`
	Input      int `json:"max_input_tokens"`
	Output     int `json:"max_output_tokens"`
	Completion int `json:"max_completion_tokens"`
	MaxTokens  int `json:"max_tokens"`
	Top        struct {
		Context    int `json:"context_length"`
		Completion int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Capabilities      json.RawMessage `json:"capabilities"`
	InputModes        []string        `json:"input_modalities"`
	FunctionCalling   *bool           `json:"supports_function_calling"`
	SupportsReasoning *bool           `json:"supports_reasoning"`
	Parallel          *bool           `json:"supports_parallel_tool_calls"`
}

func firstLimit(values ...int) int {
	for _, n := range values {
		if n > 0 && n <= 100_000_000 {
			return n
		}
	}
	return 0
}
func (l reportedLimits) apply(m *CatalogModel, provider string) {
	m.ContextTokens = firstLimit(l.Context, l.Input)
	m.OutputTokens = firstLimit(l.Output, l.Completion)
	m.Tools = l.FunctionCalling
	m.Reasoning = l.SupportsReasoning
	if len(l.InputModes) > 0 {
		v := slices.Contains(l.InputModes, "image")
		m.ImageInput = &v
	}
	switch provider {
	case "anthropic":
		m.OutputTokens = firstLimit(l.MaxTokens, m.OutputTokens)
		var caps struct {
			Image struct {
				Supported *bool `json:"supported"`
			} `json:"image_input"`
		}
		if json.Unmarshal(l.Capabilities, &caps) == nil && caps.Image.Supported != nil {
			m.ImageInput = caps.Image.Supported
		}
	case "openrouter":
		m.OutputTokens = firstLimit(l.Top.Completion, m.OutputTokens)
		top := firstLimit(l.Top.Context)
		if top > 0 && (m.ContextTokens == 0 || top < m.ContextTokens) {
			m.ContextTokens = top
		}
	case "sakana":
		if m.Tools == nil && l.Parallel != nil && *l.Parallel {
			m.Tools = l.Parallel
		}
	}
}

// ReportedModel is endpoint- and credential-scoped. No disk/network I/O on
// a render or send path. Catalog preparation populates the memory cache.
func ReportedModel(provider, base, key, model string) (CatalogModel, bool) {
	cat, stale, ok := MemoryCatalog(provider, base, key)
	if !ok || stale {
		return CatalogModel{}, false
	}
	if provider == "gemini" {
		model = strings.TrimPrefix(model, "models/")
	}
	return FindServed(cat, model)
}

func fetchGeminiCatalog(ctx context.Context, base, key string) ([]CatalogModel, error) {
	var result []CatalogModel
	token := ""
	for range 50 {
		q := url.Values{"pageSize": {"1000"}}
		if token != "" {
			q.Set("pageToken", token)
		}
		status, body, err := providerGet(ctx, "gemini", base+"/models?"+q.Encode(), key)
		if err != nil || status != http.StatusOK {
			return nil, fmt.Errorf("gemini models: status %d", status)
		}
		var response struct {
			Models []struct {
				Name                              string
				InputTokenLimit, OutputTokenLimit int
				SupportedGenerationMethods        []string
			}
			NextPageToken string
		}
		if json.Unmarshal(body, &response) != nil {
			return nil, fmt.Errorf("gemini models: unreadable response")
		}
		for _, d := range response.Models {
			if !slices.Contains(d.SupportedGenerationMethods, "generateContent") {
				continue
			}
			id := strings.TrimPrefix(d.Name, "models/")
			if id != "" {
				result = append(result, CatalogModel{ID: id, ContextTokens: firstLimit(d.InputTokenLimit), OutputTokens: firstLimit(d.OutputTokenLimit)})
			}
		}
		if response.NextPageToken == "" && len(result) > 0 {
			return result, nil
		}
		if response.NextPageToken == token {
			break
		}
		token = response.NextPageToken
	}
	return nil, fmt.Errorf("gemini models: incomplete catalog")
}

var knownImageModels = map[string][]string{
	"openai":    {"gpt-4o", "gpt-4o-mini", "gpt-4.1", "gpt-4.1-mini", "gpt-4.1-nano", "gpt-5", "gpt-5-mini", "gpt-5.1", "gpt-5.2", "gpt-5.4"},
	"anthropic": {"claude-sonnet-4-5", "claude-sonnet-4-6", "claude-opus-4-5", "claude-opus-4-6", "claude-haiku-4-5"},
	"gemini":    {"gemini-2.5-flash", "gemini-2.5-pro", "gemini-2.5-flash-lite"},
}

// ResolveImageInput shares one decision between submission and both limits
// displays. Never write a fallback into the provider's catalog. A reported
// refusal takes precedence over all local defaults and profile settings.
func ResolveImageInput(provider, base, model string, reported *bool, configured bool) (*bool, string) {
	if model == "" {
		return nil, "unknown"
	}
	if reported != nil {
		return reported, "catalog"
	}
	yes := true
	if configured {
		return &yes, "profile"
	}
	// Sakana lists only IDs and ownership at /models. A PNG was verified
	// through Chat Completions for this exact model and public endpoint.
	if provider == "sakana" && model == "fugu" && strings.EqualFold(strings.TrimRight(base, "/"), Registry["sakana"].BaseURL) {
		return &yes, "model default"
	}
	if IsOpenAIAstra(provider, base, model) || slices.Contains(knownImageModels[provider], model) {
		return &yes, "model default"
	}
	return nil, "unknown"
}

// EndpointTools uses only this endpoint's capability record. An unrelated
// account's last-used model list must never change a fallback decision.
func EndpointTools(provider, base, key, model string) bool {
	if entry, ok := ReportedModel(provider, base, key, model); ok && entry.Tools != nil {
		return *entry.Tools
	}
	if provider == "venice" {
		return !strings.Contains(model, "uncensored")
	}
	return ToolsEnabledForModel(provider, model)
}

// xAI reports context length on /models and modalities on /language-models.
// A missing or unsupported second endpoint leaves the original list intact.
func enrichGrokCatalog(ctx context.Context, base, key string, models []CatalogModel) {
	status, body, err := providerGet(ctx, "grok", base+"/language-models", key)
	if err != nil || status != http.StatusOK {
		return
	}
	var extra struct {
		Data []struct {
			ID      string   `json:"id"`
			Aliases []string `json:"aliases"`
			reportedLimits
		} `json:"data"`
	}
	if json.Unmarshal(body, &extra) != nil {
		return
	}
	byID := make(map[string]reportedLimits)
	for _, m := range extra.Data {
		if m.ID != "" {
			for _, alias := range m.Aliases {
				byID[alias] = m.reportedLimits
			}
		}
	}
	for _, m := range extra.Data {
		byID[m.ID] = m.reportedLimits
	}
	for i := range models {
		m := &models[i]
		if l, ok := byID[m.ID]; ok {
			var data CatalogModel
			l.apply(&data, "grok")
			if m.ImageInput == nil {
				m.ImageInput = data.ImageInput
			}
			if m.Tools == nil {
				m.Tools = data.Tools
			}
			m.OutputTokens = firstLimit(m.OutputTokens, data.OutputTokens)
			m.ContextTokens = firstLimit(m.ContextTokens, data.ContextTokens)
		}
	}
}

// IsOpenAIAstra scopes model defaults to the official endpoint. A compatible
// proxy with the same model name can have different capabilities.
func IsOpenAIAstra(provider, base, model string) bool {
	return provider == "openai" && strings.EqualFold(strings.TrimRight(base, "/"), Registry["openai"].BaseURL) && openaiid.IsAstra(model)
}

// WithModelDefaults fills only missing metadata in a copy. Keep reported
// values separate so limits displays can explain where the numbers came from.
func WithModelDefaults(provider, base, model string, m CatalogModel) CatalogModel {
	if !IsOpenAIAstra(provider, base, model) {
		return m
	}
	if m.ContextTokens == 0 {
		m.ContextTokens = openaiid.AstraContext
	}
	if m.OutputTokens == 0 {
		m.OutputTokens = openaiid.AstraOutput
	}
	if m.Reasoning == nil {
		m.Reasoning = new(true)
	}
	if m.Tools == nil {
		m.Tools = new(true)
	}
	return m
}
