package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/sandbox"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
)

func runShellStatus(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 || (len(args) == 1 && args[0] != "--json") {
		fmt.Fprintln(stderr, subcommandUsage["shell"])
		return 2
	}
	cfg, err := loadRunConfig()
	if err != nil {
		fmt.Fprintln(stderr, termsafe.Line(err.Error()))
		return 1
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, termsafe.Line(err.Error()))
		return 1
	}
	s := shellrun.Discover(wd, cfg.Shell, cfg.ShellOverride)
	policy := loop.CommandSandbox(wd, cfg.Sandbox, true, func(msg string) { fmt.Fprintln(stderr, termsafe.Line(msg)) })
	backend, network := "off", "unrestricted"
	blocked := false
	if policy.Enabled {
		if kind, ok := sandbox.Available(); ok {
			backend = kind
			if !policy.Network {
				network = "blocked"
			}
		} else {
			backend = "unavailable"
			blocked = policy.Required
			if blocked {
				network = "no_execution"
			}
		}
	}
	timeout, source := shellrun.ProbeSettings(runtime.GOOS)
	if source == "default_invalid_env" {
		fmt.Fprintf(stderr, "Invalid CELESTE_SHELL_PROBE_TIMEOUT. Use a duration from 100ms to 2m. Using %s.\n", timeout)
	}
	if s.State != "timeout" {
		s.TimeoutMS = timeout.Milliseconds()
	}
	if len(args) == 1 {
		var hint string
		if s.State == "timeout" {
			s.Executable = s.Path // Only this explicit local diagnostic exposes the path.
			hint = s.Warning()
		}
		report := struct {
			shellrun.Selection
			Backend       string `json:"sandbox"`
			Network       string `json:"sandbox_network"`
			Required      bool   `json:"sandbox_required"`
			TimeoutSource string `json:"timeout_source"`
			Hint          string `json:"hint,omitempty"`
		}{s, backend, network, policy.Required, source, hint}
		if err := json.NewEncoder(stdout).Encode(report); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else if s.Ready() {
		fmt.Fprintf(stdout, "%s · %s\n", s.Label(), termsafe.Line(s.Path))
	} else {
		fmt.Fprintln(stdout, s.Label(), termsafe.Line(s.Path), s.Warning())
	}
	if len(args) == 0 {
		fmt.Fprintf(stdout, "Shell sandbox %s · network %s", backend, network)
		if policy.Required {
			fmt.Fprint(stdout, " · required")
		}
		fmt.Fprintln(stdout)
	}
	if s.State == "timeout" {
		if len(args) == 1 {
			fmt.Fprintln(stderr, termsafe.Line(s.Path), s.Warning())
		}
		return 1
	}
	if blocked || s.State == "unavailable" {
		return 1
	}
	return 0
}
