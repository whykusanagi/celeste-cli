package managed

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/filelock"
)

func TestVerifyAssembly(t *testing.T) {
	if !filelock.Supported {
		t.Skip("requires locking")
	}
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, err := openStore(ws, true)
	require.NoError(t, err)
	defer s.Close()
	id, err := s.create()
	require.NoError(t, err)
	src := filepath.Join(ws, "file.go")
	require.NoError(t, os.WriteFile(src, []byte("after"), 0600))
	before, err := os.Stat(src)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(ws, "test.go"), []byte("test"), 0600))
	snap, err := capture(t.Context(), s.home, s.ws)
	require.NoError(t, err)
	req := Request{Workspace: ws, Contract: filepath.Join(t.TempDir(), "contract.json"), Bindings: []string{"one=grep after file.go", "two=grep test test.go"}}
	require.NoError(t, os.WriteFile(req.Contract, []byte(`{"version":1,"objective":"verify","write_paths":["file.go"],"protected_paths":["test.go"],"criteria":[{"id":"one","required":true},{"id":"two","required":true}]}`), 0600))
	e, err := bind(req, s.ws, snap)
	require.NoError(t, err)
	frame := Event{Schema: version, ID: id, Seq: 12, Attempt: 1, Access: "edit", Phase: "apply", Outcome: "accepted", Event: "result", Contract: e.digest, Candidate: snap.digest, Artifact: snap.digest, Changed: []string{"file.go"}, Operation: &Intent{ID: *id + "-1", State: "confirmed", Path: "file.go", Preimage: hash("before"), Postimage: hash("after")}}
	require.NoError(t, s.save(frame))
	var out bytes.Buffer
	check := func(digest string, r Request) int {
		out.Reset()
		return VerifyAssembly(t.Context(), *id, digest, r, &out)
	}
	require.Equal(t, 3, check(hash("other"), req))
	wrong := req
	wrong.Bindings = []string{"one=true", "two=true"}
	require.Equal(t, 2, check(snap.digest, wrong))
	code := check(snap.digest, req)
	if runtime.GOOS != "darwin" {
		require.Equal(t, 3, code)
		return
	}
	require.Zero(t, code, out.String())
	got, err := s.load(*id)
	require.NoError(t, err)
	require.Equal(t, 2, got.Attempt)
	require.Len(t, got.Checks, 2)
	require.Equal(t, "assembly_verified", got.Reason)
	require.Equal(t, frame.Changed, got.Changed)
	after, err := os.Stat(src)
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after))
	require.NoError(t, os.WriteFile(src, []byte("human"), 0600))
	require.Equal(t, 3, check(snap.digest, req))
	require.Contains(t, out.String(), "stale")
}
