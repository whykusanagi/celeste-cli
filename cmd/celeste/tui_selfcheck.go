package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func runTUISelfCheck(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "selfcheck" || len(args) > 2 || (len(args) == 2 && args[1] != "--json") {
		fmt.Fprintln(stderr, subcommandUsage["tui"])
		return 2
	}
	checks := tui.SelfCheck()
	ok := len(checks) > 0
	for _, c := range checks {
		ok = ok && c.Passed
	}
	if len(args) == 2 {
		if err := json.NewEncoder(stdout).Encode(map[string]any{"schema": 1, "version": Version, "passed": ok, "checks": checks}); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		for _, c := range checks {
			label := "PASS"
			if !c.Passed {
				label = "FAIL"
			}
			fmt.Fprintln(stdout, label, c.Name)
		}
	}
	if !ok {
		return 1
	}
	return 0
}
