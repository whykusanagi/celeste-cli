package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDependencyRows(t *testing.T) {
	a := SubagentInfo{TaskID: "retry", Owner: "original", ManagedRun: "run", ReturnTo: "prior", Required: []string{"base", "other"}, Optional: []string{"helper", "not\x1b[2Jfound"}}
	s := dependencyRows(a, []SubagentInfo{{TaskID: "base", ManagedRun: "run", Status: "completed"}, {TaskID: "helper", ManagedRun: "run", Status: "failed"}, {TaskID: "other", ManagedRun: "different", Status: "completed"}})
	for _, part := range []string{"required  base  ·  completed", "optional  helper  ·  failed", "owner original", "returned from prior", "/agents check retry", "different run", "missing"} {
		require.Contains(t, s, part)
	}
	require.NotContains(t, s, "\x1b")
}
