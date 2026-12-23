package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/imagefit"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestUserImagesTravelTogether(t *testing.T) {
	a, b := tui.UserImage{Data: []byte("first-image"), Format: "png"}, tui.UserImage{Data: []byte("second-image"), Format: "jpeg"}
	msgs := []tui.ChatMessage{{Role: "user", Content: "caption", Images: []tui.UserImage{a, b}}}
	resp, _ := responsesInput(msgs, "", imagefit.OpenAI)
	for name, v := range map[string]any{
		"responses": resp,
		"openai":    (&OpenAIBackend{config: &Config{}}).convertMessages(msgs),
		"xai":       (&XAIBackend{}).convertMessages(msgs),
		"anthropic": (&AnthropicBackend{config: &Config{}}).convertMessages(msgs),
		"gemini":    (&GoogleBackend{}).convertMessagesToGenAI(msgs),
	} {
		t.Run(name, func(t *testing.T) {
			require.Len(t, v, 1)
			raw, err := json.Marshal(v)
			require.NoError(t, err)
			txt := string(raw)
			require.Contains(t, txt, "caption")
			require.Equal(t, 1, strings.Count(txt, a.Base64()))
			require.Equal(t, 1, strings.Count(txt, b.Base64()))
			require.Less(t, strings.Index(txt, a.Base64()), strings.Index(txt, b.Base64()))
		})
	}
}
