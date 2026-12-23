package config

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

func TestReportedWindow(t *testing.T) {
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: "deepseek-v4-1-flash", ContextTokens: 1000000}})()
	n, source := ResolveContextLimitSource("https://api.venice.ai/api/v1", "deepseek-v4-1-flash", 0, "fake")
	require.Equal(t, 1000000, n)
	require.Equal(t, SourceReported, source)
	n, source = ResolveContextLimitSource("https://api.venice.ai/api/v1", "deepseek-v4-1-flash", 8192, "fake")
	require.Equal(t, 8192, n)
	require.Equal(t, SourceConfigured, source)
}
