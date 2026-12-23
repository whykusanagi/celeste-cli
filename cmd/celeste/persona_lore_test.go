package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/llm"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/prompts"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/prompts/promptstest"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

func TestLoreChatOnly(t *testing.T) {
	ws, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	writeFile := func(name, body string) {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, []byte(body), 0600))
	}
	writeFile("alpha.md", "Aster Observatory opened in 2100.")
	writeFile("b.md", "The observatory stays open at night.")
	writeFile("platform_rules/skip.md", "secret-canary")
	writeFile("outside.txt", "secret-canary")
	external := filepath.Join(ws, "note.md")
	require.NoError(t, os.WriteFile(external, []byte("secret-canary"), 0600))
	_ = os.Symlink(external, filepath.Join(dir, "symlink.md"))
	_ = os.Link(external, filepath.Join(dir, "hardlink.md"))
	for _, invalid := range []string{"", "project/lore", ws} {
		t.Setenv("CELESTE_PERSONA_LORE_DIR", invalid)
		reg := tools.NewRegistry()
		registerChatOnlyTools(reg, ws, config.DefaultConfig())
		_, ok := reg.Get("persona_lore")
		require.False(t, ok)
	}
	t.Setenv("CELESTE_PERSONA_LORE_DIR", dir)
	reg := tools.NewRegistry()
	registerChatOnlyTools(reg, ws, config.DefaultConfig())
	tool, ok := reg.Get("persona_lore")
	require.True(t, ok)
	require.Contains(t, reg.GetTools(tools.ModeChat), tool)
	require.NotContains(t, reg.GetTools(tools.ModeAgent), tool)
	exec := func(q string) tools.ToolResult {
		out, err := tool.Execute(context.Background(), map[string]any{"query": q}, nil)
		require.NoError(t, err)
		return out
	}
	out := exec("aster OBSERVATORY")
	require.False(t, out.Error)
	require.Contains(t, out.Content, "[1] Aster Observatory")
	require.Equal(t, 2, out.Metadata["documents"])
	require.Equal(t, 2, out.Metadata["matched_terms"])
	data, err := json.Marshal(out.Metadata)
	require.NoError(t, err)
	require.NotContains(t, string(data), "Aster")
	require.NotContains(t, out.Content, dir)
	miss := exec("secret-canary")
	require.Equal(t, 0, miss.Metadata["matches"])
	require.NotContains(t, miss.Content, "secret-canary")
	require.True(t, exec(strings.Repeat("a", 257)).Error)
}

func TestLoreFollowsChatProfile(t *testing.T) {
	promptstest.Install(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.md", i)), []byte(fmt.Sprintf("Canary %d ", i)+strings.Repeat("long ", 300)), 0600))
	}
	t.Setenv("CELESTE_PERSONA_LORE_DIR", dir)
	cfg := &config.Config{BaseURL: "http://127.0.0.1:1/v1", Model: "fixture", ContextLimit: 200000}
	reg := tools.NewRegistry()
	a := &TUIClientAdapter{client: llm.NewClient(llm.ConfigFrom(cfg), reg), registry: reg, baseConfig: cfg}
	a.applySystemPrompt()
	require.NotContains(t, a.client.SystemPrompt(), "persona_lore")
	registerChatOnlyTools(reg, t.TempDir(), cfg)
	tool, ok := reg.Get("persona_lore")
	require.True(t, ok)
	for _, tc := range []struct{ window, count, size int }{{200000, 3, 1024}, {32768, 2, 768}, {8192, 1, 512}, {2048, 1, 256}, {200000, 3, 1024}} {
		cfg.ContextLimit = tc.window
		a.applySystemPrompt()
		prompt := a.client.SystemPrompt()
		baseline := prompts.Compose(prompts.ComposeOptions{Mode: prompts.ModeChat, Window: tc.window})
		require.True(t, strings.HasPrefix(prompt, baseline.Static))
		require.Contains(t, prompt, "persona_lore")
		require.NotContains(t, prompt, "Canary")
		r, err := tool.Execute(context.Background(), map[string]any{"query": "Canary"}, nil)
		require.NoError(t, err)
		require.Equal(t, tc.count, r.Metadata["returned"])
		require.Equal(t, tc.count, strings.Count(r.Content, "Canary"))
		for _, part := range strings.Split(r.Content, "\n[")[1:] {
			require.LessOrEqual(t, len(part), tc.size+4)
		}
	}
	for _, opts := range []prompts.ComposeOptions{{Mode: prompts.ModeAgent, PersonaLore: true}, {Mode: prompts.ModeChat, PersonaLevel: prompts.PersonaOff, PersonaLore: true}, {Mode: prompts.ModeChat}} {
		require.NotContains(t, prompts.Compose(opts).String(), "persona_lore")
	}
}
