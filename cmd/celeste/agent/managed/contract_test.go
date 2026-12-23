package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
)

func TestManagedContract(t *testing.T) {
	for _, tc := range []struct {
		name, command, want string
		exit                int
	}{
		{"pass", "grep -q good src.go", "good", 0},
		{"fail", "exit 1", "bad", 1},
		{"stale", "grep -q good src.go", "bad", 3},
		{"environment", "test -z \"$CELESTE_TEST_SECRET\" && grep -q good src.go", "good", 0},
		{"private", "cat PRIVATE", "bad", 1},
		{"immutable", "echo changed > test.go", "bad", 1},
		{"workspace", "echo changed > WORKSPACE/test.go", "bad", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CELESTE_TEST_SECRET", "private")
			t.Setenv("USERPROFILE", home)
			file := filepath.Join(ws, "src.go")
			fixture := filepath.Join(ws, "test.go")
			require.NoError(t, os.WriteFile(file, []byte("bad"), 0600))
			require.NoError(t, os.WriteFile(fixture, []byte("check"), 0600))
			contractFile := filepath.Join(t.TempDir(), "task.json")
			require.NoError(t, os.WriteFile(contractFile, []byte(`{"version":1,"objective":"repair","write_paths":["src.go"],"protected_paths":["test.go"],"criteria":[{"id":"login","required":true}]}`), 0600))
			srv := fakeprovider.NewOpenAI(t, fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{ID: "propose", Name: "propose_patch", Args: `{"path":"src.go","old_string":"bad","new_string":"good"}`}}}, fakeprovider.Turn{Text: "Updated"})
			req := Request{Workspace: ws, Contract: contractFile, MaxTurns: 3, Load: func() (*config.Config, error) {
				return &config.Config{APIKey: "fixture-key", Model: "fake-model", BaseURL: srv.BaseURL(), ContextLimit: 20000}, nil
			}}
			var out bytes.Buffer
			for _, bad := range [][]string{nil, {"login="}, {"login=ok", "login=bad"}, {"login=ok", "unknown=ok"}} {
				req.Bindings = bad
				out.Reset()
				require.Equal(t, 2, Review(context.Background(), req, &out), out.String())
			}
			require.Empty(t, srv.Requests())
			out.Reset()
			if tc.name == "workspace" {
				tc.command = "echo changed > '" + fixture + "'"
			}
			if tc.name == "private" {
				tc.command = "cat '" + contractFile + "'"
			}
			if tc.name == "stale" {
				req.Publish = func(e Event) {
					if e.Event == "check" {
						require.NoError(t, os.WriteFile(fixture, []byte("changed"), 0600))
					}
				}
			}
			req.Bindings = []string{"login=" + tc.command}
			code := Review(context.Background(), req, &out)
			if runtime.GOOS != "darwin" {
				require.Equal(t, 3, code, out.String())
				require.Contains(t, out.String(), "sandbox_unavailable")
				require.Empty(t, srv.Requests())
				tc.want = "bad"
			} else {
				require.Equal(t, tc.exit, code, out.String())
				require.Contains(t, out.String(), `"event":"check"`)
				require.NotContains(t, out.String(), tc.command)
				require.NotContains(t, string(srv.Requests()[0].Raw), tc.command)
			}
			body, err := os.ReadFile(file)
			require.NoError(t, err)
			require.Equal(t, tc.want, string(body))
			body, err = os.ReadFile(fixture)
			require.NoError(t, err)
			if tc.name == "stale" && runtime.GOOS == "darwin" {
				require.Equal(t, "changed", string(body))
				require.Contains(t, out.String(), `"reason":"stale"`)
			} else {
				require.Equal(t, "check", string(body))
			}
			if tc.want == "good" {
				lines := strings.Split(strings.TrimSpace(out.String()), "\n")
				var result Event
				require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &result))
				require.Equal(t, "accepted", result.Outcome)
				require.Equal(t, "confirmed", result.Operation.State)
				require.Nil(t, result.Checks[0].Tests)
				require.NoError(t, os.WriteFile(fixture, []byte("stale"), 0600))
				out.Reset()
				require.Zero(t, Status(context.Background(), ws, *result.ID, &out))
				require.Contains(t, out.String(), `"verdict":"stale"`)
			}
		})
	}
}
