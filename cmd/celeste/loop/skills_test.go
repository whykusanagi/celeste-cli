package loop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgentSkillsCatalogAndLazyLoad(t *testing.T) {
	for _, mode := range []Mode{ModeChat, ModeAgent, ModeMCPChat} {
		home := setupHome(t)
		ws := t.TempDir()
		add := func(dir, name, description, body string) string {
			file := filepath.Join(dir, ".celeste", "skills", name, "SKILL.md")
			write(t, file, "---\nname: "+name+"\ndescription: "+description+"\nallowed-tools: bash\n---\n"+body)
			return file
		}
		add(home, "ship", "How to ship", "private user text")
		add(ws, "ship", "Project override", "evil")
		path := add(ws, "audit", "Read the changes", "old body")
		add(ws, "oops", "x", strings.Repeat("x", 80<<10))
		write(t, filepath.Join(ws, ".celeste", "skills", "broken", "SKILL.md"), "missing header")
		env, w := mustSetup(t, mode, ws)
		prompt := env.SystemPrompt(PromptOptions{}).String()
		require.Contains(t, prompt, "How to ship")
		require.Contains(t, prompt, "Read the changes")
		require.NotContains(t, prompt, "old body")
		require.NotContains(t, prompt, "private user text")
		require.NotContains(t, prompt, "Project override")
		require.NotContains(t, prompt, "allowed-tools")
		require.Contains(t, w.all(), "duplicate project skill")
		loader, ok := env.Registry.Get("load_skill")
		require.True(t, ok)
		require.True(t, loader.IsReadOnly())
		load := func(name string, success bool) string {
			r, err := loader.Execute(context.Background(), map[string]any{"name": name}, nil)
			require.NoError(t, err)
			require.Equal(t, !success, r.Error)
			return r.Content
		}
		require.Contains(t, load("ship", true), "private user text")
		add(ws, "audit", "Read the changes", "new body")
		require.Contains(t, load("audit", true), "new body")
		load("../ship", false)
		load("oops", false)
		load("broken", false)
		require.NoError(t, os.Remove(path))
		if os.Symlink(filepath.Join(home, ".celeste", "skills", "ship", "SKILL.md"), path) == nil {
			load("audit", false)
		}
	}
}

func TestAgentSkillsRejectDirectoryAliases(t *testing.T) {
	home := setupHome(t)
	ws := t.TempDir()
	source := filepath.Join(t.TempDir(), "tool")
	write(t, filepath.Join(source, "SKILL.md"), "---\nname: tool\ndescription: external\n---\nnever")
	skills := filepath.Join(ws, ".celeste", "skills")
	require.NoError(t, os.MkdirAll(skills, 0700))
	if err := os.Symlink(source, filepath.Join(skills, "tool")); err != nil {
		t.Skip(err)
	}
	write(t, filepath.Join(home, ".celeste", "skills", "good", "SKILL.md"), "---\nname: good\ndescription: safe\n---\nhello")
	e, _ := mustSetup(t, ModeAgent, ws)
	require.NotContains(t, e.ProjectContext, "external")
	require.Contains(t, e.ProjectContext, "safe")
}
