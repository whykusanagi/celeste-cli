package managed

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/filelock"
)

func TestPendingRecovery(t *testing.T) {
	if !filelock.Supported {
		t.Skip("requires file locks")
	}
	for _, tc := range []struct {
		name, data, state, next string
		record                  bool
	}{
		{"before", "before", "preimage_observed", "fresh_authorization", true},
		{"after", "after", "postimage_observed", "reverify", true},
		{"diverged", "user change", "diverged", "inspect", false},
		{"changed fixture", "after", "postimage_observed", "inspect", false},
		{"missing", "", "pending", "inspect", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			s, err := openStore(ws, true)
			require.NoError(t, err)
			defer s.Close()
			id, err := s.create()
			require.NoError(t, err)
			src := filepath.Join(ws, "source.go")
			require.NoError(t, os.WriteFile(src, []byte("before"), 0600))
			snap, err := capture(t.Context(), s.home, s.ws)
			require.NoError(t, err)
			frame := Event{Schema: version, Seq: 7, ID: id, Access: "edit", Phase: "apply", Event: "phase", Artifact: snap.digest, Candidate: snap.rehash("source.go", "after"), Operation: &Intent{ID: *id + "-1", State: "pending", Path: "source.go", Preimage: hash("before"), Postimage: hash("after")}, Checks: []Check{{ID: "required", Required: true, Verdict: "passed"}}}
			require.NoError(t, s.save(frame))
			if tc.name == "missing" {
				require.NoError(t, os.Remove(src))
			} else {
				require.NoError(t, os.WriteFile(src, []byte(tc.data), 0600))
			}
			if tc.name == "changed fixture" {
				require.NoError(t, os.WriteFile(filepath.Join(ws, "test.go"), []byte("another edit"), 0600))
			}
			var out bytes.Buffer
			require.Zero(t, Status(t.Context(), ws, *id, &out))
			var preview Event
			require.NoError(t, json.Unmarshal(out.Bytes(), &preview))
			require.Equal(t, tc.state, preview.Operation.State)
			pending, err := s.load(*id)
			require.NoError(t, err)
			require.Equal(t, "pending", pending.Operation.State)
			for _, key := range []string{"review-" + s.scope[:32], *id} {
				unlock, err := s.acquire(key)
				require.NoError(t, err)
				out.Reset()
				code := Reconcile(t.Context(), ws, *id, &out)
				unlock()
				require.Equal(t, 3, code)
				require.Contains(t, out.String(), "_busy")
			}
			out.Reset()
			require.Equal(t, 3, Reconcile(t.Context(), ws, *id, &out))
			var result Event
			require.NoError(t, json.Unmarshal(out.Bytes(), &result))
			require.Equal(t, "blocked", result.Outcome)
			require.Equal(t, tc.next, result.Next)
			require.Equal(t, tc.state, result.Operation.State)
			saved, err := s.load(*id)
			require.NoError(t, err)
			if tc.record {
				require.Equal(t, 8, saved.Seq)
				require.Equal(t, tc.state, saved.Operation.State)
				out.Reset()
				require.Equal(t, 3, Reconcile(t.Context(), ws, *id, &out))
				require.Contains(t, out.String(), "no_pending_edit")
			} else {
				require.Equal(t, "stale", result.Checks[0].Verdict)
				require.Equal(t, "stale", preview.Checks[0].Verdict)
				require.Equal(t, 7, saved.Seq)
				require.Equal(t, "pending", saved.Operation.State)
			}
			if tc.data == "" {
				require.NoFileExists(t, src)
			} else {
				data, err := os.ReadFile(src)
				require.NoError(t, err)
				require.Equal(t, tc.data, string(data))
				require.Equal(t, hash(tc.data), result.Operation.Observed)
			}
		})
	}
}

func TestReverifyObservedCandidate(t *testing.T) {
	if !filelock.Supported {
		t.Skip("requires file locks")
	}
	for _, mode := range []string{"pass", "fail", "interrupted", "changed-during-check"} {
		t.Run(mode, func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			s, err := openStore(ws, true)
			require.NoError(t, err)
			defer s.Close()
			id, err := s.create()
			require.NoError(t, err)
			src, fixture := filepath.Join(ws, "source.go"), filepath.Join(ws, "test.go")
			require.NoError(t, os.WriteFile(src, []byte("after"), 0600))
			require.NoError(t, os.WriteFile(fixture, []byte("expected"), 0600))
			info, err := os.Stat(src)
			require.NoError(t, err)
			snap, err := capture(t.Context(), s.home, s.ws)
			require.NoError(t, err)
			req := Request{Workspace: ws, Contract: filepath.Join(t.TempDir(), "contract.json"), Bindings: []string{"check=grep -q after source.go"}}
			if mode == "fail" {
				req.Bindings = []string{"check=exit 1"}
			}
			require.NoError(t, os.WriteFile(req.Contract, []byte(`{"version":1,"objective":"repair","write_paths":["source.go"],"protected_paths":["test.go"],"criteria":[{"id":"check","required":true}]}`), 0600))
			e, err := bind(req, s.ws, snap)
			require.NoError(t, err)
			frame := Event{Schema: version, ID: id, Attempt: 1, Seq: 5, Phase: "reconcile", Event: "result", Access: "edit", Outcome: "blocked", Contract: e.digest, Artifact: snap.digest, Candidate: snap.digest, Operation: &Intent{ID: *id + "-1", State: "postimage_observed", Path: "source.go", Preimage: hash("before"), Postimage: hash("after"), Observed: hash("after")}, Checks: []Check{{ID: "old", Verdict: "passed"}}}
			require.NoError(t, s.save(frame))
			var out bytes.Buffer
			wrong := req
			wrong.Bindings = []string{"check=true"}
			require.Equal(t, 2, Reverify(t.Context(), *id, wrong, &out))
			require.Contains(t, out.String(), "contract_mismatch")
			out.Reset()
			require.NoError(t, os.WriteFile(fixture, []byte("drift"), 0600))
			require.Equal(t, 3, Reverify(t.Context(), *id, req, &out))
			require.Contains(t, out.String(), "stale")
			require.NoError(t, os.WriteFile(fixture, []byte("expected"), 0600))
			saved, err := s.load(*id)
			require.NoError(t, err)
			require.Equal(t, frame, saved)
			out.Reset()
			if mode == "interrupted" && runtime.GOOS == "darwin" {
				require.Equal(t, 1, Reverify(t.Context(), *id, req, closedOutput{}))
				saved, err = s.load(*id)
				require.NoError(t, err)
				require.Equal(t, "reverification", saved.Phase)
				require.Empty(t, saved.Checks)
				require.Empty(t, saved.Outcome)
			}
			if mode == "changed-during-check" {
				req.Publish = func(e Event) {
					if e.Event == "check" {
						require.NoError(t, os.WriteFile(fixture, []byte("drift"), 0600))
					}
				}
			}
			code := Reverify(t.Context(), *id, req, &out)
			if runtime.GOOS != "darwin" {
				require.Equal(t, 3, code)
				require.Contains(t, out.String(), "sandbox_unavailable")
				return
			}
			saved, err = s.load(*id)
			require.NoError(t, err)
			require.Len(t, saved.Checks, 1)
			require.Equal(t, "check", saved.Checks[0].ID)
			require.Empty(t, saved.Changed)
			require.Equal(t, "postimage_observed", saved.Operation.State)
			switch mode {
			case "fail":
				require.Equal(t, 1, code)
				require.Equal(t, "failed", saved.Checks[0].Verdict)
			case "changed-during-check":
				require.Equal(t, 3, code)
				require.Equal(t, "stale", saved.Checks[0].Verdict)
			default:
				require.Zero(t, code)
				require.Equal(t, "accepted", saved.Outcome)
				require.Equal(t, 3, Reverify(t.Context(), *id, req, &out))
			}
			after, err := os.Stat(src)
			require.NoError(t, err)
			require.True(t, os.SameFile(info, after))
			require.Equal(t, info.ModTime(), after.ModTime())
		})
	}
}

type closedOutput struct{}

func (closedOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
