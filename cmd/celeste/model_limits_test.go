package main

import (
	"bytes"
	"encoding/json"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"

	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

func TestLimitsJSON(t *testing.T) {
	off := false
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: "example", ContextTokens: 100000, OutputTokens: 4096, Tools: &off}})()
	cfg := &config.Config{BaseURL: "https://api.venice.ai/api/v1", Model: "other", APIKey: "fixture-only", ContextLimit: 8192}
	var out bytes.Buffer
	require.NoError(t, writeModelLimits(t.Context(), &out, cfg, "example"))
	require.NotContains(t, out.String(), cfg.APIKey)
	var data map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &data))
	require.Equal(t, "live", data["catalog"])
	require.Equal(t, float64(8192), data["context_tokens"])
	require.Equal(t, float64(100000), data["reported_context_tokens"])
	require.Equal(t, float64(4096), data["max_output_tokens"])
	require.Equal(t, false, data["tools"])
	require.Nil(t, data["image_input"])
	require.Equal(t, "other", cfg.Model)
	out.Reset()
	require.Error(t, writeModelLimits(t.Context(), &out, cfg, "missing"))
	require.Contains(t, out.String(), "unlisted")
}

func TestLimitsFuguImageSource(t *testing.T) {
	defer providers.SetCatalogForTest("sakana", []providers.CatalogModel{{ID: "fugu"}})()
	cfg := &config.Config{BaseURL: "https://api.sakana.ai/v1", Model: "fugu"}
	var out bytes.Buffer
	require.NoError(t, writeModelLimits(t.Context(), &out, cfg, ""))
	var data map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &data))
	require.Equal(t, true, data["image_input"])
	require.Equal(t, "model default", data["image_input_source"])
	require.Nil(t, data["reported_image_input"])
}

func TestAstraLimitsSparseCatalog(t *testing.T) {
	cfg := &config.Config{BaseURL: "https://api.openai.com/v1", Model: "gpt-6-astra"}
	defer providers.SetCatalogForTest("openai", []providers.CatalogModel{{ID: cfg.Model}})()
	var out bytes.Buffer
	require.NoError(t, writeModelLimits(t.Context(), &out, cfg, ""))
	var data map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &data))
	require.Equal(t, float64(1050000), data["context_tokens"])
	require.Equal(t, float64(128000), data["max_output_tokens"])
	require.Nil(t, data["reported_context_tokens"])
	require.Nil(t, data["reported_image_input"])
	for _, key := range []string{"tools", "image_input", "reasoning"} {
		require.Equal(t, true, data[key])
	}
	for _, key := range []string{"tools_source", "image_input_source", "reasoning_source", "max_output_source", "context_source"} {
		require.Equal(t, "model default", data[key], key)
	}
}
