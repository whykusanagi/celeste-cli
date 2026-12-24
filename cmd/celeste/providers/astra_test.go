package providers

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAstraBoundaries(t *testing.T) {
	const base = "https://api.openai.com/v1"
	for _, name := range []string{"gpt-6-astra", "gpt-6-astra-2026-12-01", "GPT-6-ASTRA"} {
		require.True(t, NewModelDetection("openai").SupportsTools(name))
		yes, src := ResolveImageInput("openai", base, name, nil, false)
		require.Equal(t, "model default", src)
		require.True(t, *yes)
		v, _ := ResolveImageInput("openai", base, name, new(false), true)
		require.False(t, *v)
	}
	for _, name := range []string{"gpt-6-astra-2026-99-99", "gpt-6-astra-chat", "gpt-6", "gpt-6-astra-2026-03-01-pro", "gpt-6-astra-mini"} {
		require.False(t, IsOpenAIAstra("openai", base, name))
	}
	for _, url := range []string{"https://example.org/api.openai.com/v1", "http://127.0.0.1:9999/v1"} {
		v, _ := ResolveImageInput("openai", url, "gpt-6-astra", nil, false)
		require.Nil(t, v)
	}
	cat, err := parseCatalog("openai", []byte(`{"data":[{"id":"gpt-6-astra","supports_reasoning":false,"supports_function_calling":false,"max_output_tokens":800,"context_length":4096}]}`))
	require.NoError(t, err)
	require.Len(t, cat, 1)
	m := WithModelDefaults("openai", base, "gpt-6-astra", cat[0])
	require.False(t, *m.Reasoning)
	require.False(t, *m.Tools)
	require.Equal(t, 800, m.OutputTokens)
	require.Equal(t, 4096, m.ContextTokens)
}
