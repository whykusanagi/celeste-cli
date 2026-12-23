package subagents

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent/managed"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
)

func TestHandoffBinding(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(ws, "file.txt")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0600))
	srv := fakeprovider.NewOpenAI(t, fakeprovider.Turn{Text: "review finished"})
	cfg := &config.Config{APIKey: "local-test", Model: "fake-model", BaseURL: srv.BaseURL(), ContextLimit: 20000}
	var out bytes.Buffer
	req := managed.Request{Workspace: ws, Goal: "review", MaxTurns: 1, Load: func() (*config.Config, error) { return cfg, nil }}
	require.Zero(t, managed.Review(t.Context(), req, &out), out.String())
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var final managed.Event
	require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &final))
	require.NotNil(t, final.ID)
	h, err := readHandoff(t.Context(), ws, *final.ID)
	require.NoError(t, err)
	require.True(t, h.current(t.Context(), ws))
	require.NoError(t, os.WriteFile(path, []byte("changed"), 0600))
	require.False(t, h.current(t.Context(), ws))
}

func TestHandoffDependencies(t *testing.T) {
	ws := t.TempDir()
	m := NewManager(&config.Config{}, ws, false)
	task := func(id string, deps ...string) *SubagentRun {
		r := &SubagentRun{TaskID: id, Name: id, Type: TypeReview, Workspace: ws, Handoff: &Handoff{Run: "test", Artifact: "revision", Owner: id}, Status: "completed", DependsOn: deps, Result: "evidence from " + id}
		m.runs[id] = r
		return r
	}
	origin := task("first")
	child := task("second", "first")
	grand := task("third", "second")
	other := task("independent")
	child.Optional = []string{"independent", "missing"}
	goal, err := m.scopedGoal(child, "inspect", 4)
	require.NoError(t, err)
	require.Contains(t, goal, "evidence from independent")
	require.Contains(t, goal, "missing unavailable")
	origin.Handoff.Artifact = "wrong"
	_, err = m.scopedGoal(child, "inspect", 4)
	require.Error(t, err)
	origin.Handoff.Artifact = "revision"
	retry := &SubagentRun{TaskID: "retry", Workspace: ws, Handoff: &Handoff{Run: "test", Artifact: "revision", ReturnTo: "first"}, Type: TypeExplore}
	require.Error(t, m.bindOwner(retry))
	retry.Type = TypeReview
	retry.DependsOn = []string{"third"}
	require.Error(t, m.bindOwner(retry))
	require.False(t, origin.superseded)
	retry.DependsOn = []string{"missing"}
	require.Error(t, m.bindOwner(retry))
	retry.DependsOn = nil
	require.NoError(t, m.bindOwner(retry))
	require.Equal(t, "first", retry.Handoff.Owner)
	require.True(t, origin.superseded && child.superseded && grand.superseded)
	require.False(t, other.superseded)
	_, err = m.scopedGoal(child, "inspect", 4)
	require.Error(t, err)
	require.Error(t, scopeOptions(map[string]any{"optional_depends_on": []any{"missing"}}, &SpawnOptions{}))
	require.Error(t, scopeOptions(map[string]any{"managed_run": "test", "task_id": "unit", "depends_on": []any{"unit"}}, &SpawnOptions{Type: TypeReview}))
}

func TestAssemblyGraph(t *testing.T) {
	m := NewManager(&config.Config{}, t.TempDir(), false)
	task := func(name string, parents ...string) *SubagentRun {
		r := &SubagentRun{ID: name, TaskID: name, Status: "completed", Summary: "review", DependsOn: parents, Handoff: &Handoff{Run: "review", Artifact: "same", Attempt: 1}}
		m.runs[name] = r
		return r
	}
	base := task("base")
	task("a", "base")
	b := task("b", "base")
	all := task("all", "a", "b")
	all.Optional = []string{"optional"}
	rows, err := m.assemblyLocked(all)
	require.NoError(t, err)
	text := strings.Join(rows, "\n")
	require.Equal(t, 1, strings.Count(text, "✓ base"))
	require.Contains(t, text, "optional · unavailable")
	require.Contains(t, text, "still unverified")
	for _, failure := range []string{"stale", "superseded", "cycle", "failed", "unsubmitted"} {
		saved := *b
		switch failure {
		case "stale":
			b.Handoff = &Handoff{Run: "review", Artifact: "other"}
		case "superseded":
			b.superseded = true
		case "cycle":
			b.DependsOn = []string{"all"}
		case "failed":
			b.Status = "failed"
		case "unsubmitted":
			b.Summary = ""
		}
		_, err = m.assemblyLocked(all)
		require.Error(t, err, failure)
		*b = saved
	}
	base.superseded = true
	_, err = m.assemblyLocked(all)
	require.Error(t, err)
}
