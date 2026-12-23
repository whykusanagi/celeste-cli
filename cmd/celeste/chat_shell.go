package main

import (
	"errors"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

func (a *TUIClientAdapter) SwitchShell(s shellrun.Selection) error {
	env, ok := a.parentEnv.(interface {
		SwitchShell(shellrun.Selection) error
	})
	if !ok {
		return errors.New("shell selection unavailable")
	}
	if a.subMgr != nil && a.subMgr.HasPending() {
		return errors.New("wait for pending agents to finish")
	}
	if err := env.SwitchShell(s); err != nil {
		return err
	}
	a.overhead.Store(0)
	return nil
}
