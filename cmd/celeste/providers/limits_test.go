package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReportedLimits(t *testing.T) {
	for _, tt := range []struct {
		provider, fields string
		window, out      int
	}{
		{"venice", `"context_length":500,"model_spec":{"availableContextTokens":1000000,"maxCompletionTokens":262144,"capabilities":{"supportsVision":true,"supportsMultipleImages":false,"supportsReasoning":true,"supportsFunctionCalling":true}}`, 1000000, 262144},
		{"anthropic", `"max_input_tokens":200000,"max_tokens":64000,"capabilities":{"image_input":{"supported":true}}`, 200000, 64000},
		{"openrouter", `"context_length":100000,"top_provider":{"context_length":90000,"max_completion_tokens":4096},"supported_parameters":["tools","reasoning"],"architecture":{"input_modalities":["image","text"]}`, 90000, 4096},
		{"sakana", `"context_length":128000,"max_output_tokens":16000,"supports_parallel_tool_calls":true`, 128000, 16000},
		{"openai", `"owned_by":"openai"`, 0, 0},
	} {
		t.Run(tt.provider, func(t *testing.T) {
			models, err := parseCatalog(tt.provider, []byte(`{"data":[{"id":"check",`+tt.fields+`}]}`))
			require.NoError(t, err)
			m := models[0]
			require.Equal(t, tt.window, m.ContextTokens)
			require.Equal(t, tt.out, m.OutputTokens)
			if tt.provider == "venice" || tt.provider == "openrouter" || tt.provider == "anthropic" {
				require.True(t, *m.ImageInput)
			}
			if tt.provider == "venice" {
				require.False(t, *m.MultipleImages)
				require.True(t, *m.Reasoning)
			}
			if tt.provider == "openai" {
				require.Nil(t, m.Tools)
				require.Nil(t, m.ImageInput)
			}
		})
	}
}

func TestGeminiCatalogPages(t *testing.T) {
	isolateCatalog(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "fake" || r.Header.Get("Authorization") != "" || r.URL.Path != "/v1beta/models" {
			http.Error(w, "wrong request", 400)
			return
		}
		if r.URL.Query().Get("pageToken") == "" {
			fmt.Fprint(w, `{"models":[{"name":"models/embed","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"more"}`)
			return
		}
		fmt.Fprint(w, `{"models":[{"name":"models/flash","inputTokenLimit":1000000,"outputTokenLimit":8192,"supportedGenerationMethods":["generateContent"]}]}`)
	}))
	defer srv.Close()
	models, err := fetchCatalog(context.Background(), "gemini", srv.URL+"/v1beta", "fake")
	require.NoError(t, err)
	require.Equal(t, []CatalogModel{{ID: "flash", ContextTokens: 1000000, OutputTokens: 8192}}, models)
}

func TestReportedGrokModalities(t *testing.T) {
	require.Equal(t, "grok", DetectProvider("https://api.grok.com/v1"))
	require.False(t, IsXAIURL("https://example.net/api.grok.com"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"groktest","context_length":256000,"capabilities":["chat"]},{"id":"latest","context_length":131072}]}`)
		case "/v1/language-models":
			fmt.Fprint(w, `{"data":[{"id":"groktest","aliases":["latest"],"input_modalities":["text","image"]}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	models, err := fetchCatalog(t.Context(), "grok", srv.URL+"/v1", "fixture")
	require.NoError(t, err)
	require.Len(t, models, 2)
	require.Equal(t, 256000, models[0].ContextTokens)
	require.Equal(t, 131072, models[1].ContextTokens)
	for _, m := range models {
		require.True(t, *m.ImageInput)
		require.Nil(t, m.Tools)
		require.Zero(t, m.OutputTokens)
	}
}

func TestImageInputResolution(t *testing.T) {
	const api = "https://api.sakana.ai/v1"
	for _, tt := range []struct{ base, model string }{
		{api, "fugu-unknown"}, {api, ""}, {"https://api.sakana.ai.example.org/v1", "fugu"},
		{"http://api.sakana.ai/v1", "fugu"}, {"https://example.net/sakana.ai/v1", "fugu"},
	} {
		v, source := ResolveImageInput("sakana", tt.base, tt.model, nil, false)
		require.Nil(t, v)
		require.Equal(t, "unknown", source)
	}
	v, source := ResolveImageInput("sakana", api+"/", "fugu", nil, false)
	require.True(t, *v)
	require.Equal(t, "model default", source)
	v, source = ResolveImageInput("local", "http://localhost", "demo", nil, true)
	require.True(t, *v)
	require.Equal(t, "profile", source)
	no := false
	v, source = ResolveImageInput("sakana", api, "fugu", &no, true)
	require.False(t, *v)
	require.Equal(t, "catalog", source)
}
