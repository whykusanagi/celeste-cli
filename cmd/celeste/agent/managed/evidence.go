package managed

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

// Only a caller-selected, fixed Go runner gets test-count semantics. Text
// printed by a shell command cannot certify test discovery.
func goRunner() (path, digest string) {
	for _, bin := range []string{"/usr/local/go/bin/go", "/opt/homebrew/bin/go"} {
		p, err := filepath.EvalSymlinks(bin)
		if err != nil || (!strings.HasPrefix(p, "/usr/local/go/") && !strings.HasPrefix(p, "/opt/homebrew/Cellar/go/")) {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 || info.Size() > 128<<20 {
			_ = f.Close()
			continue
		}
		h := sha256.New()
		_, err = io.Copy(h, io.LimitReader(f, 128<<20))
		_ = f.Close()
		if err == nil {
			return p, fmt.Sprintf("%x", h.Sum(nil))
		}
	}
	return "", ""
}

func classifyCheck(c *Check, result shellrun.Result, adapter string) {
	switch {
	case result.TimedOut:
		c.Kind = "timeout"
	case result.Err != nil || result.ExitCode < 0:
		c.Kind = "environment_failure"
	case adapter != "go-test":
		if result.ExitCode != 0 {
			c.Kind = "command_failed"
		} else {
			c.Kind = "command_passed"
		}
	case result.Truncated:
		c.Kind = "incomplete"
	default:
		c.Kind, c.Tests = goTestVerdict(result.Output, result.ExitCode)
	}
	c.Verdict = "failed"
	if c.Kind == "command_passed" || c.Kind == "tests_passed" {
		c.Verdict = "passed"
	}
}

func goTestVerdict(output string, exit int) (string, *int) {
	started := map[string]bool{}
	active := map[string]bool{}
	tested := 0
	var assertion, setup bool
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		var event struct{ Action, Package, Test string }
		if json.Unmarshal([]byte(line), &event) != nil || event.Action == "" {
			return "environment_failure", nil
		}
		if event.Action == "build-fail" {
			setup = true
			continue
		}
		if event.Package == "" {
			if event.Action == "build-output" {
				continue
			}
			return "incomplete", nil
		}
		if event.Test == "" {
			switch event.Action {
			case "start":
				started[event.Package] = true
			case "fail", "pass", "skip":
				if !started[event.Package] {
					return "incomplete", nil
				}
				delete(started, event.Package)
				if event.Action == "fail" {
					setup = true
				}
			}
			continue
		}
		if strings.Contains(event.Test, "/") {
			continue
		}
		key := event.Package + "\x00" + event.Test
		switch event.Action {
		case "run":
			active[key] = true
		case "skip":
			delete(active, key)
		case "pass", "fail":
			if !active[key] || !started[event.Package] {
				return "incomplete", nil
			}
			delete(active, key)
			tested++
			if event.Action == "fail" {
				assertion = true
			}
		}
	}
	if assertion {
		return "test_failed", &tested
	}
	if setup || exit != 0 {
		return "environment_failure", nil
	}
	if len(started) > 0 || len(active) > 0 {
		return "incomplete", nil
	}
	if tested == 0 {
		return "zero_tests", &tested
	}
	return "tests_passed", &tested
}

// Diagnostic is available only to the local inspector. Public events and
// provider prompts carry no raw check output.
func Diagnostic(ws, id, evidence string) (string, error) {
	s, err := openStore(ws, false)
	if err != nil {
		return "", errStore
	}
	defer s.Close()
	frame, err := s.load(id)
	if err != nil || frame.Access != "edit" {
		return "", errStore
	}
	checks := frame.Checks
	for _, candidate := range frame.Rejected {
		checks = append(checks, candidate.Checks...)
	}
	for _, c := range checks {
		if c.Evidence != evidence {
			continue
		}
		output, ok := s.logs[evidence]
		if ok && len(output) <= 12000 && hash(output) == c.OutputDigest {
			return output, nil
		}
	}
	return "", errStore
}
