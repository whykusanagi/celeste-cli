// Package providers handles LLM provider capabilities and model management.
package providers

import (
	"net"
	"net/url"
	"sort"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/openaiid"
)

// ProviderCapabilities defines what a provider supports.
type ProviderCapabilities struct {
	Name                    string
	BaseURL                 string
	SupportsFunctionCalling bool
	SupportsModelListing    bool
	SupportsTokenTracking   bool // Returns usage data with stream_options
	DefaultModel            string
	PreferredToolModel      string // Best model for function calling
	RequiresAPIKey          bool
	IsOpenAICompatible      bool
	Notes                   string
	// ToolsPerModel marks a provider with no tool support by default whose
	// catalogue has some tool-capable models (checked live per model, see
	// ModelDetection.SupportsTools). SupportsFunctionCalling stays false: it
	// drives the TUI's skill gate for the provider's default model.
	ToolsPerModel bool
	// DefaultModelUnverified marks a shipped default model nobody has
	// checked against the live service.
	DefaultModelUnverified bool
	// ExampleBaseURL is shown by `providers info` when BaseURL is empty
	// because the endpoint is the user's own (a local server, a DO agent).
	ExampleBaseURL string
	// SupportsResponses marks an OpenAI-compatible provider whose endpoint
	// serves the OpenAI Responses API; celeste then talks to it through
	// /v1/responses instead of Chat Completions (2.0 W8).
	SupportsResponses bool
}

// ModelInfo represents metadata about a model.
type ModelInfo struct {
	ID            string
	Name          string
	SupportsTools bool
	ContextWindow int
	Description   string
	Provider      string
	// OrchestratesServerSide mirrors OrchestratesServerSide(Provider, ID) so
	// display surfaces (/config, the model picker) can show it without
	// recomputing. The function stays the single source of truth.
	OrchestratesServerSide bool
}

// Registry holds all supported provider configurations.
// Ordered by priority: Popular/Tested → OpenAI-Compatible → Untested
var Registry = map[string]ProviderCapabilities{
	// --- Tier 1: Fully Tested & Supported ---

	"openai": {
		Name:                    "OpenAI",
		BaseURL:                 "https://api.openai.com/v1",
		SupportsFunctionCalling: true,
		SupportsModelListing:    true,
		SupportsTokenTracking:   true, // Full support via stream_options
		DefaultModel:            "gpt-4.1-nano",
		PreferredToolModel:      "gpt-4.1-nano",
		RequiresAPIKey:          true,
		IsOpenAICompatible:      true,
		SupportsResponses:       true,
		Notes:                   "Native function calling support. Gold standard implementation.",
	},

	"grok": {
		Name:                    "xAI Grok",
		BaseURL:                 "https://api.x.ai/v1",
		SupportsFunctionCalling: true,
		SupportsModelListing:    true,
		SupportsTokenTracking:   true, // OpenAI-compatible token tracking
		DefaultModel:            "grok-4.20-0309-non-reasoning",
		PreferredToolModel:      "grok-4.20-0309-non-reasoning", // non-reasoning: reliable tool use, no reasoning burn, no grok-4.3 routing (#51)
		RequiresAPIKey:          true,
		IsOpenAICompatible:      true,
		Notes:                   "Default grok-4.20-0309-non-reasoning: reliable tool calling, no reasoning-token burn, never routes to the cost-prohibitive grok-4.3. Avoid grok-4-1-* (they route to grok-4.3).",
	},

	"venice": {
		Name:                    "Venice.ai",
		BaseURL:                 "https://api.venice.ai/api/v1",
		SupportsFunctionCalling: false, // decided per model from the catalog (ToolsPerModel)
		SupportsModelListing:    true,
		SupportsTokenTracking:   true, // Returns usage data
		// Offline fallback only: the session uses the model Venice flags as
		// its default in GET /models (ResolveModel).
		DefaultModel:       "venice-uncensored-1-2",
		PreferredToolModel: "",
		RequiresAPIKey:     true,
		IsOpenAICompatible: true,
		ToolsPerModel:      true, // live catalogue: some models have tools (#151)
		Notes:              "NSFW mode uses Venice. No function calling in uncensored mode. Image generation available.",
	},

	// --- Tier 2: OpenAI-Compatible (Needs Testing) ---

	"anthropic": {
		Name:                    "Anthropic Claude",
		BaseURL:                 "https://api.anthropic.com", // the SDK appends /v1/messages; /v1 is accepted too
		SupportsFunctionCalling: true,
		SupportsModelListing:    true, // GET /v1/models with x-api-key
		SupportsTokenTracking:   true, // native usage blocks, cache tokens included (#193)
		DefaultModel:            "claude-sonnet-4-5-20250929",
		PreferredToolModel:      "claude-sonnet-4-5-20250929",
		RequiresAPIKey:          true,
		IsOpenAICompatible:      false, // Has compatibility layer but native API differs
		Notes:                   "Advanced tool use features. OpenAI SDK compatibility is for testing only. Native API recommended.",
	},

	"gemini": {
		Name:                    "Google Gemini AI (AI Studio)",
		BaseURL:                 "https://generativelanguage.googleapis.com/v1beta",
		SupportsFunctionCalling: true,
		SupportsModelListing:    true,
		SupportsTokenTracking:   true,
		// gemini-flash-latest is a Google-maintained alias that currently
		// resolves to gemini-3.6-flash. Pinning an alias rather than a version
		// is deliberate: the previous default (gemini-2.0-flash) was retired
		// upstream and shipped broken. An alias moves that maintenance to
		// Google. Requires v1beta — the alias does not exist on v1.
		DefaultModel:       "gemini-flash-latest",
		PreferredToolModel: "gemini-flash-latest",
		RequiresAPIKey:     true,  // Simple API key from https://aistudio.google.com/apikey
		IsOpenAICompatible: false, // Uses native Google GenAI SDK
		Notes:              "RECOMMENDED: Native Google GenAI SDK with automatic authentication. Simple API keys (AIza...), free tier available. Full function calling support with streaming. Get key: https://aistudio.google.com/apikey",
	},

	"vertex": {
		Name:                    "Google Vertex AI (Cloud)",
		BaseURL:                 "https://aiplatform.googleapis.com/v1/projects/PROJECT_ID/locations/LOCATION",
		SupportsFunctionCalling: true,
		SupportsModelListing:    false,
		SupportsTokenTracking:   true,
		// UNVERIFIED (2026-08-08): gemini-2.0-flash was retired on AI Studio and
		// its default moved to the gemini-flash-latest alias. Vertex is a
		// separate service on aiplatform.googleapis.com with its own model
		// lifecycle and does not carry the -latest aliases, so this was left
		// alone rather than changed blind — verifying needs a GCP project with
		// billing. If Vertex runs also fail with NOT_FOUND, this is the line.
		DefaultModel:           "gemini-2.0-flash",
		PreferredToolModel:     "gemini-2.0-flash",
		DefaultModelUnverified: true,  // shown as "(unverified)" (#151)
		RequiresAPIKey:         false, // Uses ADC or service account - NO manual token needed!
		IsOpenAICompatible:     false, // Uses native Google GenAI SDK
		Notes:                  "ENTERPRISE: Native Google GenAI SDK with automatic authentication. No manual token refresh! Use: (1) gcloud auth application-default login OR (2) Service account JSON. Tokens auto-refresh indefinitely. Requires GCP project + billing.",
	},

	// Local OpenAI-compatible servers: mlx-vlm, Ollama, LM Studio, llama.cpp.
	// BaseURL is deliberately EMPTY. DetectProvider's exact-match loop skips
	// entries with no BaseURL; the URL's parsed host is checked by IsLocalHost
	// (loopback, LAN/private and link-local IPs, single-label names, and
	// .local/.lan/.internal/.home.arpa names), on any port. Hardcoding a
	// BaseURL would bind this to a port.
	"local": {
		Name:                    "Local (OpenAI-compatible)",
		BaseURL:                 "",
		SupportsFunctionCalling: true,
		// The mlx-vlm server's /v1/models advertises only its embedding model,
		// not the loaded chat model, so a picker built on that listing shows the
		// wrong thing. Anything local is configured by hand anyway.
		SupportsModelListing:  false,
		SupportsTokenTracking: true,
		DefaultModel:          "",
		PreferredToolModel:    "",
		RequiresAPIKey:        false,
		IsOpenAICompatible:    true,
		ExampleBaseURL:        "http://127.0.0.1:8080/v1",
		Notes:                 "Any OpenAI-compatible server on this machine or the LAN: loopback, private IPs, single-label names, .local/.lan/.internal/.home.arpa (mlx-vlm, Ollama, LM Studio, llama.cpp). Set the model to whatever the server expects — mlx-vlm wants the full filesystem path. No API key required.",
	},

	"openrouter": {
		Name:                    "OpenRouter",
		BaseURL:                 "https://openrouter.ai/api/v1",
		SupportsFunctionCalling: true,
		SupportsModelListing:    true,
		SupportsTokenTracking:   true, // OpenAI-compatible
		DefaultModel:            "openai/gpt-4.1-nano",
		PreferredToolModel:      "openai/gpt-4.1-nano",
		RequiresAPIKey:          true,
		IsOpenAICompatible:      true,
		Notes:                   "Aggregator for multiple providers. Full OpenAI compatibility. Parallel function calling supported.",
	},

	"sakana": {
		Name:                    "Sakana AI",
		BaseURL:                 "https://api.sakana.ai/v1",
		SupportsFunctionCalling: true,
		SupportsModelListing:    true, // exposes /v1/models
		SupportsTokenTracking:   true, // OpenAI-compatible
		DefaultModel:            "fugu",
		PreferredToolModel:      "fugu",
		RequiresAPIKey:          true,
		IsOpenAICompatible:      true,
		// Exposes /v1/chat/completions, /v1/responses, and /v1/models. We use chat
		// completions (the default OpenAI backend); Sakana recommends the Responses API
		// for best performance — that'd be a future backend, not required for support.
		// Reasoning effort is fixed server-side (default high; high/xhigh/max only),
		// so celeste's o-series reasoning_effort injection correctly skips Fugu.
		Notes: "Fugu / Fugu Ultra (1M context, deep reasoning). Fugu Ultra routes 1-3 expert agents. OpenAI-compatible chat completions. Install: curl -fsSL https://sakana.ai/fugu/install | bash",
	},

	// --- Tier 3: Limited or No Function Calling ---

	"digitalocean": {
		Name:                    "DigitalOcean Gradient",
		BaseURL:                 "", // Agent-specific URL
		ExampleBaseURL:          "https://your-agent.ondigitalocean.app/api/v1",
		SupportsFunctionCalling: false, // Requires cloud-hosted functions
		SupportsModelListing:    false,
		SupportsTokenTracking:   true, // Returns usage data with stream_options.include_usage
		DefaultModel:            "gpt-4.1-nano",
		PreferredToolModel:      "",
		RequiresAPIKey:          true,
		IsOpenAICompatible:      true,
		Notes:                   "Agent API with RAG capabilities. Token tracking supported via stream_options. Function calling requires cloud-hosted functions.",
	},

	"elevenlabs": {
		Name:                    "ElevenLabs",
		BaseURL:                 "https://api.elevenlabs.io/v1",
		SupportsFunctionCalling: false, // Voice AI focused, unclear tool support
		SupportsModelListing:    false,
		SupportsTokenTracking:   false, // Voice-focused API, no token tracking
		DefaultModel:            "",
		PreferredToolModel:      "",
		RequiresAPIKey:          true,
		IsOpenAICompatible:      false,
		Notes:                   "Voice AI provider. Function calling support unknown.",
	},

	// --- Future Consideration (Not Implementing Yet) ---

	// AWS Bedrock - Too complex, requires AWS SDK
	// Azure OpenAI - Different auth model, enterprise-focused
	// GCP Model Garden - Vertex AI is sufficient for Google
}

// GetProvider returns provider capabilities by name.
func GetProvider(name string) (ProviderCapabilities, bool) {
	caps, ok := Registry[name]
	return caps, ok
}

// ListProviders returns all provider names.
func ListProviders() []string {
	providers := make([]string, 0, len(Registry))
	for name := range Registry {
		providers = append(providers, name)
	}
	sort.Strings(providers)
	return providers
}

// GetToolCallingProviders returns only providers that support function calling.
func GetToolCallingProviders() []string {
	var providers []string
	for name, caps := range Registry {
		if caps.SupportsFunctionCalling {
			providers = append(providers, name)
		}
	}
	sort.Strings(providers)
	return providers
}

// GetPerModelToolProviders returns the providers with no default tool
// support whose tool support is decided per model (ToolsPerModel), sorted.
func GetPerModelToolProviders() []string {
	var providers []string
	for name, caps := range Registry {
		if !caps.SupportsFunctionCalling && caps.ToolsPerModel {
			providers = append(providers, name)
		}
	}
	sort.Strings(providers)
	return providers
}

// ToolsEnabledForModel reports whether celeste should offer tool calling for
// this provider/model pair. Most providers decide at the provider level
// (SupportsFunctionCalling); a ToolsPerModel provider (Venice) decides per
// model instead, since most of its models have no tool support but some do
// (#151). The chat's skillsEnabled gate calls this instead of reading
// SupportsFunctionCalling directly, so Venice stops being "no tools" for
// every model.
func ToolsEnabledForModel(provider, modelID string) bool {
	caps, ok := GetProvider(provider)
	if !ok {
		return false
	}
	if caps.ToolsPerModel {
		return NewModelDetection(provider).SupportsTools(modelID)
	}
	return caps.SupportsFunctionCalling
}

// DetectProvider attempts to detect provider from base URL.
func DetectProvider(baseURL string) string {
	for name, caps := range Registry {
		if caps.BaseURL != "" && caps.BaseURL == baseURL {
			return name
		}
	}

	// Anthropic, xAI and Google are decided by host, the same rules the
	// backend choice uses (#372), so a proxy path that merely mentions one
	// of their domains is not it.
	switch {
	case IsAnthropicURL(baseURL):
		return "anthropic"
	case IsXAIURL(baseURL):
		return "grok"
	case IsGeminiURL(baseURL):
		return "gemini"
	case IsVertexURL(baseURL):
		return "vertex"
	// A server on this machine or the local network, by its parsed host
	// (#377): the same rule as the timeouts and the window probe. No
	// hosted provider has a local host, so none is shadowed, and a LAN
	// server whose path names a hosted domain stays local.
	case IsLocalHost(baseURL):
		return "local"
	}

	// Check partial matches
	switch {
	case strings.Contains(baseURL, "openai.com"):
		return "openai"
	case strings.Contains(baseURL, "venice.ai"):
		return "venice"
	case strings.Contains(baseURL, "openrouter.ai"):
		return "openrouter"
	case strings.Contains(baseURL, "sakana.ai"):
		return "sakana"
	case strings.Contains(baseURL, "digitalocean"):
		return "digitalocean"
	case strings.Contains(baseURL, "elevenlabs.io"):
		return "elevenlabs"
	default:
		return "unknown"
	}
}

// urlHost returns baseURL's host, lower-cased, without a trailing dot or
// port, or "" when there is none. A URL without a scheme is read as https.
func urlHost(baseURL string) string {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return ""
	}
	// Only a real leading scheme counts: "api.anthropic.com/v1?r=http://x"
	// has "://" in its query but no scheme, and "host:443/v1" parses as an
	// opaque URL with no host.
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		u, err = url.Parse("https://" + baseURL)
		if err != nil {
			return ""
		}
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

// hostIs reports whether host is domain or a subdomain of it.
func hostIs(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// IsAnthropicURL reports whether baseURL points at Anthropic: its host is
// anthropic.com or a subdomain of it, in any case, with or without a
// trailing dot or port. It is the one rule both DetectProvider (the header,
// capabilities, context windows) and the llm backend choice use (#372). A
// URL without a scheme is read as https.
func IsAnthropicURL(baseURL string) bool {
	return hostIs(urlHost(baseURL), "anthropic.com")
}

// IsXAIURL recognizes x.ai hosts and the Grok API host. It
// is the one rule DetectProvider ("grok") and the llm backend choice use.
func IsXAIURL(baseURL string) bool {
	host := urlHost(baseURL)
	return hostIs(host, "x.ai") || host == "api.grok.com"
}

// IsGeminiURL reports whether baseURL's host is Google AI Studio's
// generativelanguage.googleapis.com.
func IsGeminiURL(baseURL string) bool {
	return urlHost(baseURL) == "generativelanguage.googleapis.com"
}

// IsVertexURL reports whether baseURL's host is Vertex AI's
// aiplatform.googleapis.com, global or regional (REGION-aiplatform...).
func IsVertexURL(baseURL string) bool {
	host := urlHost(baseURL)
	return hostIs(host, "aiplatform.googleapis.com") || strings.HasSuffix(host, "-aiplatform.googleapis.com")
}

// IsGoogleURL reports whether baseURL is Gemini (AI Studio) or Vertex AI:
// the endpoints the native Google backend serves.
func IsGoogleURL(baseURL string) bool {
	return IsGeminiURL(baseURL) || IsVertexURL(baseURL)
}

// ModelDetection provides heuristics for detecting model capabilities.
type ModelDetection struct {
	provider string
}

// NewModelDetection creates a model detection helper.
func NewModelDetection(provider string) *ModelDetection {
	return &ModelDetection{provider: provider}
}

// SupportsTools determines if a model supports function calling.
func (d *ModelDetection) SupportsTools(modelID string) bool {
	switch d.provider {
	case "openai":
		// All gpt-4* and gpt-3.5-turbo* support tools
		return openaiid.IsAstra(modelID) || strings.Contains(modelID, "gpt-4") || strings.Contains(modelID, "gpt-3.5-turbo")

	case "grok":
		// xAI text models support tools: grok-4.3, grok-4.20-* (reasoning /
		// non-reasoning / multi-agent), grok-build-0.1, grok-beta (docs.x.ai).
		// grok-imagine-* (image/video) and voice models do NOT — they don't match
		// "grok-4"/"grok-build" so they correctly return false here.
		return strings.Contains(modelID, "grok-build") || strings.Contains(modelID, "grok-4") || strings.Contains(modelID, "grok-beta")

	case "venice":
		// Prefer Venice's catalog (model_spec.capabilities.supportsFunctionCalling).
		// The old name heuristic was wrong both ways (some *-uncensored models DO
		// support tools; some do not). Fall back to it only with no catalog loaded.
		if supported, known := CatalogToolSupport(d.provider, modelID); known {
			return supported
		}
		return !strings.Contains(modelID, "uncensored")

	case "anthropic":
		// All Claude 3+ models support tools
		return strings.Contains(modelID, "claude-3") || strings.Contains(modelID, "claude-4") || strings.Contains(modelID, "claude-sonnet")

	case "vertex":
		// Gemini 1.5+ supports function calling
		return strings.Contains(modelID, "gemini")

	case "sakana":
		// Fugu models support parallel tool calls (supports_parallel_tool_calls).
		return strings.Contains(modelID, "fugu")

	case "local":
		// A local server's model name is an arbitrary string (mlx-vlm wants a
		// filesystem path), so no name heuristic can work here. Assume tools are
		// supported: the user chose to point celeste at this endpoint, and the
		// failure mode of assuming false is worse — celeste silently sends no
		// tools array at all and the model improvises an unparseable text block.
		return true

	case "openrouter":
		// Prefer OpenRouter's catalog (authoritative per-model capability:
		// supported_parameters includes "tools"). Falls through to a name
		// heuristic only with no catalog loaded.
		if supported, known := CatalogToolSupport(d.provider, modelID); known {
			return supported
		}
		return strings.Contains(modelID, "gpt-") || strings.Contains(modelID, "claude-") || strings.Contains(modelID, "gemini-")

	default:
		return false
	}
}

// IsLocalEndpoint reports whether baseURL is a server on this machine or
// the local network. It is IsLocalHost: one rule for the timeouts, the
// window probe and fallback, and the "local" provider (#377).
func IsLocalEndpoint(baseURL string) bool {
	return IsLocalHost(baseURL)
}

// IsLocalHost reports whether baseURL's parsed host is this machine or the
// local network: localhost, a loopback, private, link-local or unspecified
// IP, a single-label host, or a .local, .lan, .internal or .home.arpa name.
// A hosted URL that merely contains "localhost" in its path is not local.
// Such a server runs the model on the user's own hardware, which can take
// minutes before the first byte.
func IsLocalHost(baseURL string) bool {
	host := urlHost(baseURL)
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	if !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".lan", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
