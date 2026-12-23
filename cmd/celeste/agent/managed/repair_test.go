package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
)

func TestManagedEditRecovery(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("requires managed edit sandbox")
	}
	for _, mode := range []string{"correct", "repeat", "resume"} {
		t.Run(mode, func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			file := filepath.Join(ws, "src.go")
			contractFile := filepath.Join(t.TempDir(), "task.json")
			require.NoError(t, os.WriteFile(file, []byte("bad"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(ws, "test.go"), []byte("test"), 0600))
			require.NoError(t, os.WriteFile(contractFile, []byte(`{"version":1,"objective":"repair","write_paths":["src.go"],"protected_paths":["test.go"],"criteria":[{"id":"must","required":true},{"id":"also","required":false}]}`), 0600))
			patch := func(name string) fakeprovider.Turn {
				return fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{ID: "patch-" + name, Name: "propose_patch", Args: fmt.Sprintf(`{"path":"src.go","old_string":"bad","new_string":%q}`, name)}}}
			}
			turns := []fakeprovider.Turn{patch("wrong"), {Text: "first"}}
			switch mode {
			case "resume":
				turns = turns[:1]
			case "repeat":
				turns = append(turns, patch("wrong"), fakeprovider.Turn{Text: "again"})
			}
			if mode != "repeat" {
				turns = append(turns, patch("good"), fakeprovider.Turn{Text: "final"})
			}
			srv := fakeprovider.NewOpenAI(t, turns...)
			req := Request{Workspace: ws, Contract: contractFile, MaxTurns: 5, Repairs: 1, Bindings: []string{"must=echo PRIVATE_CHECK_OUTPUT && grep -q good src.go", "also=test -f test.go"}, Load: func() (*config.Config, error) {
				return &config.Config{BaseURL: srv.BaseURL(), Model: "fixture", APIKey: "fixture-key", ContextLimit: 20000}, nil
			}}
			var result Event
			call := func(want int) {
				var out bytes.Buffer
				require.Equal(t, want, Review(context.Background(), req, &out), out.String())
				require.NotContains(t, out.String(), "PRIVATE_CHECK_OUTPUT")
				lines := strings.Split(strings.TrimSpace(out.String()), "\n")
				result = Event{}
				require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &result))
			}
			if mode == "resume" {
				req.MaxTurns = 1
				call(4)
				require.True(t, result.Resumable)
				req.MaxTurns = 4
				req.Resume = *result.ID
				old := req.Bindings[0]
				req.Bindings[0] = "must=true"
				call(3)
				require.Equal(t, "contract_changed", result.Reason)
				req.Bindings[0] = old
			}
			want := "good"
			if mode == "repeat" {
				call(5)
				require.Equal(t, "candidate_repeated", result.Reason)
				want = "bad"
			} else {
				call(0)
				require.Equal(t, "accepted", result.Outcome)
				require.Len(t, result.Checks, 2)
				if mode == "correct" {
					require.Len(t, result.Rejected, 1)
					require.NotNil(t, result.TaskMemory)
					require.Len(t, result.TaskMemory.Rejected, 1)
					failed := result.TaskMemory.Rejected[0]
					require.Equal(t, "runner", failed.Source)
					require.Equal(t, result.Rejected[0].Checks[0].Evidence, failed.Evidence)
					require.Contains(t, failed.Text, result.Rejected[0].Candidate[:12])
					require.Empty(t, result.TaskMemory.Next)
					log, err := Diagnostic(ws, *result.ID, failed.Evidence)
					require.NoError(t, err)
					require.Contains(t, log, "PRIVATE_CHECK_OUTPUT")
					require.Equal(t, "caller", result.TaskMemory.Confirmed[0].Source)
					require.NotEqual(t, result.Rejected[0].Candidate, result.Candidate)
				}
			}
			body, err := os.ReadFile(file)
			require.NoError(t, err)
			require.Equal(t, want, string(body))
			for _, req := range srv.Requests() {
				require.NotContains(t, string(req.Raw), "PRIVATE_CHECK_OUTPUT")
			}
		})
	}
}
