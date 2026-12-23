package managed

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

func TestGoCheckEvidence(t *testing.T) {
	start := `{"Action":"start","Package":"example"}` + "\n"
	run := start + `{"Action":"run","Package":"example","Test":"TestOne"}` + "\n"
	pass := `{"Action":"pass","Package":"example"}`
	good := run + `{"Action":"pass","Package":"example","Test":"TestOne"}` + "\n" + pass
	for _, tt := range []struct {
		output string
		exit   int
		want   string
		tests  int
	}{
		{good, 0, "tests_passed", 1},
		{start + pass, 0, "zero_tests", 0},
		{run + `{"Action":"fail","Package":"example","Test":"TestOne"}`, 1, "test_failed", 1},
		{"go: cannot find module", 1, "environment_failure", -1},
		{start, 0, "incomplete", -1},
	} {
		var c Check
		classifyCheck(&c, shellrun.Result{Output: tt.output, ExitCode: tt.exit}, "go-test")
		require.Equal(t, tt.want, c.Kind)
		if tt.tests >= 0 {
			require.Equal(t, tt.tests, *c.Tests)
		} else {
			require.Nil(t, c.Tests)
		}
		require.Equal(t, tt.want == "tests_passed", c.Verdict == "passed")
	}
	var c Check
	classifyCheck(&c, shellrun.Result{Output: good}, "")
	require.Nil(t, c.Tests)
	classifyCheck(&c, shellrun.Result{Output: good, Truncated: true}, "go-test")
	require.Equal(t, "failed", c.Verdict)
}
func TestPrivateDiagnostic(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, err := openStore(ws, true)
	require.NoError(t, err)
	defer s.Close()
	id, err := s.create()
	require.NoError(t, err)
	key := *id + "-check"
	const data = "private fixture"
	s.logs = map[string]string{key: data}
	frame := Event{Schema: version, ID: id, Access: "edit", Checks: []Check{{Evidence: key, OutputDigest: hash(data)}}}
	require.NoError(t, s.save(frame))
	public, _ := json.Marshal(frame)
	require.False(t, strings.Contains(string(public), data))
	got, err := Diagnostic(ws, *id, key)
	require.NoError(t, err)
	require.Equal(t, data, got)
	_, err = Diagnostic(t.TempDir(), *id, key)
	require.Error(t, err)
	s.logs[key] = "different"
	require.NoError(t, s.save(frame))
	_, err = Diagnostic(ws, *id, key)
	require.Error(t, err)
}
