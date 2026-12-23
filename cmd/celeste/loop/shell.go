package loop

import (
	"errors"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/builtin"
)

// SwitchShell runs between turns. A nested environment acquires a shared
// reference before copying the selection and retains it until Close.
func (e *Env) SwitchShell(s shellrun.Selection) error {
	if e.shared != nil {
		e.shared.mu.Lock()
		defer e.shared.mu.Unlock()
		if e.shared.refs != 1 {
			return errors.New("wait for child sessions to close")
		}
	}
	if e.Shell.State == "disabled" {
		return errors.New("shell disabled at launch")
	}
	if !s.Pinned(e.Workspace) {
		return errors.New("shell changed or unavailable · refresh the list")
	}
	// Initial discovery retains the launch preference. Picker selections
	// already carry "session" and always require fresh approval.
	if e.Shell.State != "checking" {
		s.Source = "session"
	}
	restore := !e.Shell.Ready()
	staged := tools.NewRegistry()
	builtin.RegisterWithShell(staged, e.Workspace, nil, e.Files, e.Snapshots, &e.SandboxPolicy, s)
	if restore && e.Shell.State != "checking" && e.home != "" {
		if err := staged.LoadCommandsWithPolicy(e.home, s, &e.SandboxPolicy, nil); err != nil {
			return err
		}
	}
	if err := e.Registry.InstallShell(staged, s, restore); err != nil {
		return err
	}
	e.Shell = s
	e.RefreshDiscovery()
	return nil
}
