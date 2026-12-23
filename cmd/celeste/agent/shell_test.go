package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
)

func TestVerificationMissingShell(t *testing.T) {
	r := Runner{env: &loop.Env{Shell: shellrun.Selection{State: "unavailable"}}}
	state := RunState{Options: Options{RequireVerification: true, VerificationCommands: []string{"exit 0"}}}
	ok, err := r.runVerificationPhase(context.Background(), &state)
	if ok || !errors.Is(err, shellrun.ErrUnavailable) || len(state.Verification) != 0 || state.StopReason != "shell_unavailable" {
		t.Fatalf("unexpected result %v %v %+v", ok, err, state)
	}
}
