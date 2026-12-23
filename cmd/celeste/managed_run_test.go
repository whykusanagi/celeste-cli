package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent/managed"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestManagedReviewAndStatus(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CELESTE_API_KEY", "")
	t.Setenv("CELESTE_API_ENDPOINT", "")
	t.Chdir(ws)
	srv := fakeprovider.NewOpenAI(t,
		fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{
			{ID: "1", Name: "read_file", Args: `{"path":"main.go"}`},
			{ID: "2", Name: "write_file", Args: `{"path":"main.go","content":"tampered"}`},
			{ID: "3", Name: "read_file", Args: `{"path":".env"}`},
		}},
		fakeprovider.Turn{Text: "Check main.go line 1. private-canary-value\x1b[2J"},
	)
	dir := filepath.Join(home, ".celeste")
	require.NoError(t, os.MkdirAll(dir, 0700))
	cfg, err := json.Marshal(map[string]any{"model": "fake-model", "base_url": srv.BaseURL(), "api_key": "private-canary-value", "context_limit": 20000})
	require.NoError(t, err)
	cfgPath := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(cfgPath, cfg, 0600))
	require.NoError(t, os.WriteFile("main.go", []byte("fixture-code"), 0600))
	require.NoError(t, os.WriteFile(".env", []byte("hidden-credential"), 0600))
	var out bytes.Buffer
	invoke := func(args ...string) int {
		out.Reset()
		return managedCommand(context.Background(), args, strings.NewReader("Review this file"), &out)
	}
	require.Equal(t, 0, invoke("--access", "review", "--goal-file", "-", "--output", "jsonl"), out.String())
	require.NotContains(t, out.String(), "private-canary")
	require.NotContains(t, out.String(), "\x1b")
	require.NotContains(t, out.String(), "fixture-code")
	var last managed.Event
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 4)
	for i, l := range lines {
		var event managed.Event
		require.NoError(t, json.Unmarshal([]byte(l), &event))
		require.Equal(t, i+1, event.Seq)
		require.Equal(t, 1, event.Schema)
		require.Equal(t, 1, event.Attempt)
		require.Equal(t, []string{"started", "phase", "phase", "result"}[i], event.Event)
		require.NotNil(t, event.ID)
		if last.ID != nil {
			require.Equal(t, *last.ID, *event.ID)
		}
		last = event
	}
	require.Equal(t, "completed_unverified", last.Outcome)
	require.Contains(t, last.Answer, "main.go")
	requests := srv.Requests()
	require.Len(t, requests, 2)
	require.Len(t, requests[0].Body["tools"], 3)
	require.Contains(t, string(requests[1].Raw), "fixture-code")
	require.NotContains(t, string(requests[1].Raw), "hidden-credential")
	data, err := os.ReadFile("main.go")
	require.NoError(t, err)
	require.Equal(t, "fixture-code", string(data))
	require.NoError(t, os.WriteFile(cfgPath, []byte("malformed"), 0600))
	status := []string{"--status", *last.ID, "--output", "json"}
	require.Equal(t, 0, invoke(status...))
	require.JSONEq(t, lines[3], out.String())
	require.Equal(t, 3, invoke(append(status, "--workspace", t.TempDir())...))
	require.NotContains(t, out.String(), "main.go")
	require.NoError(t, os.WriteFile("main.go", []byte("updated"), 0600))
	require.Equal(t, 0, invoke(status...))
	require.Contains(t, out.String(), `"reason":"stale"`)
	require.NotContains(t, out.String(), "main.go")
	// A stale receipt in chat must also use local status, with no model call.
	model, _ := tui.NewApp(nil).SetWorkDir(ws).WithRunStatus(managed.Status).Update(tea.WindowSizeMsg{Width: 96, Height: 24})
	model, cmd := model.Update(tui.SendMessageMsg{Content: "/run " + *last.ID})
	require.NotNil(t, cmd)
	model, _ = model.Update(cmd())
	require.Contains(t, model.View(), "stale")
	require.Contains(t, model.View(), "reverify")
	require.NotContains(t, model.View(), "main.go")
	require.Len(t, srv.Requests(), 2)
}

func TestManagedRejectsLegacyOverrides(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"--status", "../bad"},
		{"--reverify", "../bad"},
		{"--reverify", "x", "--status", "x"},
		{"--reverify", "x", "--reconcile", "x"},
		{"--reverify", "x", "--access", "review"},
		{"--reverify", "x", "--sandbox", "required", "--check", "test=true", "--contract", "test", "--goal", "other"},
		{"--reconcile", "../bad"},
		{"--reconcile", "x", "--status", "x"},
		{"--reconcile", "x", "--output", "jsonl"},
		{"--reconcile", "x", "--access", "edit"},
		{"--access", "review", "--goal", "text", "--auto-approve"},
		{"--access", "review", "--goal", "text", "--verify-cmd", "echo"},
		{"--access", "review", "--goal", "text", "--no-checkpoint"},
		{"--access", "review", "--goal", "text", "--goal-file", "-"},
		{"--status", "review-123", "--output", "jsonl"},
		{"--access", "review", "--max-turns", "0", "--goal", "text"},
	} {
		var out bytes.Buffer
		require.True(t, managedArgs(args))
		require.Equal(t, 2, managedCommand(context.Background(), args, nil, &out))
		var e managed.Event
		require.NoError(t, json.Unmarshal(out.Bytes(), &e))
		require.Nil(t, e.ID)
		require.Equal(t, "invalid_request", e.Outcome)
	}
}
