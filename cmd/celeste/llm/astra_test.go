package llm

import (
	"strings"
	"testing"

	"github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

func TestAstraEffortOnBothAPIs(t *testing.T) {
	for _, level := range []string{"low", "medium", "high", "xhigh", "max", "off"} {
		t.Run(level, func(t *testing.T) {
			const model = "gpt-6-astra"
			srv := fakeprovider.NewOpenAIResponses(t, fakeprovider.Turn{Text: "OK"})
			c, _ := newResponsesTestClient(t, srv, model)
			tc := ThinkingConfig{Enabled: level != "off", Level: level}
			c.SetThinkingConfig(tc)
			res, err := c.SendMessageSync(t.Context(), userMsgs("ping"), nil)
			require.NoError(t, err)
			require.Equal(t, "OK", res.Content)
			body := srv.Requests()[0].Body
			require.Equal(t, []any{"reasoning.encrypted_content"}, body["include"])
			require.Equal(t, false, body["store"])
			cc := NewOpenAIBackend(&Config{BaseURL: "https://api.openai.com/v1", Model: model})
			cc.SetThinkingConfig(tc)
			req := openai.ChatCompletionRequest{Model: model}
			cc.applyRequestLimits(&req, userMsgs("ping"), nil)
			require.Equal(t, 128000, req.MaxCompletionTokens)
			if level == "off" {
				require.NotContains(t, body, "reasoning")
				require.Empty(t, req.ReasoningEffort)
			} else {
				require.Equal(t, map[string]any{"effort": level}, body["reasoning"])
				require.Equal(t, level, req.ReasoningEffort)
			}
		})
	}
	require.Empty(t, openAIEffort("gpt-6-astra", ThinkingConfig{Level: "max"}))
	require.Empty(t, openAIEffort("gpt-6-astra", ThinkingConfig{Enabled: true, Level: "unknown"}))
	require.Equal(t, "high", openAIEffort("gpt-5", ThinkingConfig{Enabled: true, Level: "max"}))
}

func TestAstraOutputFitsWindowAndHonorsCatalog(t *testing.T) {
	cfg := &Config{BaseURL: "https://api.openai.com/v1", Model: "gpt-6-astra"}
	b := NewResponsesBackend(cfg)
	b.SetThinkingConfig(ThinkingConfig{Enabled: true, Level: "high"})
	req, _ := b.request(userMsgs("ping"), nil)
	require.Equal(t, 128000, req.MaxOutputTokens)
	cfg.ContextLimit = 8192
	req, _ = b.request(userMsgs(strings.Repeat("hello ", 200)), nil)
	require.Positive(t, req.MaxOutputTokens)
	require.Less(t, req.MaxOutputTokens, 8192)
	defer providers.SetCatalogForTest("openai", []providers.CatalogModel{{ID: cfg.Model, Reasoning: new(false), OutputTokens: 256}})()
	req, _ = b.request(userMsgs("ping"), nil)
	require.Equal(t, 256, req.MaxOutputTokens)
	require.Empty(t, req.Include)
	require.Nil(t, req.Reasoning)
}
