package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
)

func TestManagedResumeReadOnly(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	const testText = "review-original"
	path := filepath.Join(ws, "src.go")
	require.NoError(t, os.WriteFile(path, []byte(testText), 0600))
	srv := fakeprovider.NewOpenAI(t,
		fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{ID: "read", Name: "read_file", Args: `{"path":"src.go"}`}}},
		fakeprovider.Turn{Text: "review finished"})
	cfg := &config.Config{APIKey: "local-test", Model: "fake-model", BaseURL: srv.BaseURL(), ContextLimit: 20000}
	req := Request{Workspace: ws, Goal: "review", MaxTurns: 1, Load: func() (*config.Config, error) { return cfg, nil }}
	var out bytes.Buffer
	invoke := func() int {
		out.Reset()
		return Review(context.Background(), req, &out)
	}
	require.Equal(t, 4, invoke(), out.String())
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var final Event
	require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &final))
	require.True(t, final.Resumable)
	require.Equal(t, "budget", final.Outcome)
	id := *final.ID
	req.Resume = id
	req.Goal = ""
	require.Equal(t, 2, invoke())
	req.MaxTurns = 2
	require.NoError(t, os.WriteFile(path, []byte("someone else"), 0600))
	require.Equal(t, 3, invoke())
	require.Contains(t, out.String(), "stale")
	require.NoError(t, os.WriteFile(path, []byte(testText), 0600))
	cfg.APIKey = "another-user"
	require.Equal(t, 3, invoke())
	require.Contains(t, out.String(), "provider_changed")
	cfg.APIKey = "local-test"
	s, err := openStore(ws, false)
	require.NoError(t, err)
	defer s.Close()
	unlock, err := s.acquire(id)
	require.NoError(t, err)
	require.Equal(t, 3, invoke())
	require.Contains(t, out.String(), "run_busy")
	unlock()
	require.Len(t, srv.Requests(), 1)
	require.Equal(t, 0, invoke(), out.String())
	lines = strings.Split(strings.TrimSpace(out.String()), "\n")
	var result Event
	require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &result))
	require.Equal(t, 2, result.Attempt)
	require.Equal(t, 2, result.Turns)
	require.Equal(t, id, *result.ID)
	require.Equal(t, "completed_unverified", result.Outcome)
	require.Contains(t, string(srv.Requests()[1].Raw), testText)
	require.NotContains(t, out.String(), testText)
	require.Equal(t, 3, invoke())
	require.Contains(t, out.String(), "not_resumable")
	require.Len(t, srv.Requests(), 2)
}

// Two independent callers can race after observing the same budget stop.
// Only one may advance the attempt or spend another provider turn.
func TestManagedRacingResumes(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	require.NoError(t, os.WriteFile(filepath.Join(ws, "file.txt"), []byte("input"), 0600))
	srv := fakeprovider.NewOpenAI(t,
		fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{ID: "read", Name: "read_file", Args: `{"path":"file.txt"}`}}},
		fakeprovider.Turn{Text: "review complete"})
	req := Request{Workspace: ws, Goal: "review", MaxTurns: 1, Load: func() (*config.Config, error) {
		return &config.Config{APIKey: "synthetic", Model: "fake-model", BaseURL: srv.BaseURL(), ContextLimit: 20000}, nil
	}}
	var out bytes.Buffer
	require.Equal(t, 4, Review(context.Background(), req, &out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	var final Event
	require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &final))
	require.True(t, final.Resumable)
	req.Goal, req.Resume, req.MaxTurns = "", *final.ID, 2
	start := make(chan struct{})
	results := make(chan int, 2)
	for range 2 {
		go func() {
			<-start
			results <- Review(context.Background(), req, &bytes.Buffer{})
		}()
	}
	close(start)
	require.ElementsMatch(t, []int{0, 3}, []int{<-results, <-results})
	require.Len(t, srv.Requests(), 2)
	out.Reset()
	require.Equal(t, 0, Status(context.Background(), ws, req.Resume, &out))
	require.NoError(t, json.Unmarshal(out.Bytes(), &final))
	require.Equal(t, 2, final.Attempt)
	require.Equal(t, "completed_unverified", final.Outcome)
}
