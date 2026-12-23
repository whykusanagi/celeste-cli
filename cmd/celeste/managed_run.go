package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent/managed"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/server"
)

// Managed invocations have their own strict flag set. A legacy override
// such as --auto-approve must never widen a managed run, in either order.
func managedArgs(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch name {
		case "access", "status", "reconcile", "reverify", "verify-assembly", "artifact", "output", "contract", "check", "sandbox", "repair-attempts":
			return true
		}
	}
	return false
}

func managedCommand(ctx context.Context, args []string, in io.Reader, out io.Writer) int {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	access := fs.String("access", "", "")
	contract := fs.String("contract", "", "")
	sandbox := fs.String("sandbox", "", "")
	var checks []string
	fs.Func("check", "", func(s string) error { checks = append(checks, s); return nil })
	status := fs.String("status", "", "")
	reverify := fs.String("reverify", "", "")
	assembly := fs.String("verify-assembly", "", "")
	artifact := fs.String("artifact", "", "")
	reconcile := fs.String("reconcile", "", "")
	resume := fs.String("resume", "", "")
	format := fs.String("output", "", "")
	workspace := fs.String("workspace", ".", "")
	goal := fs.String("goal", "", "")
	file := fs.String("goal-file", "", "")
	repairs := fs.Int("repair-attempts", 0, "")
	turns := fs.Int("max-turns", 50, "")
	timeout := fs.Int("request-timeout", 0, "")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return managed.Reject(out, "invalid_flags")
	}
	seen := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	if server.SensitiveWorkspace(*workspace) != "" {
		return managed.Reject(out, "sensitive_workspace")
	}
	if seen["verify-assembly"] || seen["artifact"] {
		for name := range seen {
			switch name {
			case "verify-assembly", "artifact", "output", "workspace", "contract", "check", "sandbox":
			default:
				return managed.Reject(out, "conflicting_flags")
			}
		}
		if *assembly == "" || *artifact == "" || *sandbox != "required" || *contract == "" || len(checks) == 0 || seen["output"] && *format != "jsonl" {
			return managed.Reject(out, "invalid_assembly_flags")
		}
		return managed.VerifyAssembly(ctx, *assembly, *artifact, managed.Request{Workspace: *workspace, Contract: *contract, Bindings: checks}, out)
	}
	if seen["status"] || seen["reconcile"] {
		action := "status"
		if seen["reconcile"] {
			action = "reconcile"
		}
		for name := range seen {
			if name != "workspace" && name != action && name != "output" {
				return managed.Reject(out, "conflicting_flags")
			}
		}
		if seen["output"] && *format != "json" {
			return managed.Reject(out, "invalid_format")
		}
		if seen["reconcile"] {
			return managed.Reconcile(ctx, *workspace, *reconcile, out)
		}
		return managed.Status(ctx, *workspace, *status, out)
	}
	if seen["repair-attempts"] && (*access != "edit" || seen["reverify"] || *repairs < 0 || *repairs > 2) {
		return managed.Reject(out, "invalid_repair_flags")
	}
	if seen["reverify"] {
		if *sandbox != "required" || *contract == "" || len(checks) == 0 || (seen["access"] && *access != "edit") || (seen["output"] && *format != "jsonl") || seen["resume"] || seen["goal"] || seen["goal-file"] || seen["max-turns"] || seen["request-timeout"] {
			return managed.Reject(out, "invalid_reverify_flags")
		}
		return managed.Reverify(ctx, *reverify, managed.Request{Workspace: *workspace, Contract: *contract, Bindings: checks}, out)
	}
	if *access == "edit" {
		if *sandbox != "required" || *contract == "" || seen["resume"] && (*resume == "" || !seen["max-turns"]) || seen["goal"] || seen["goal-file"] || len(checks) == 0 {
			return managed.Reject(out, "invalid_edit_flags")
		}
	} else if seen["sandbox"] || seen["check"] || seen["contract"] {
		return managed.Reject(out, "conflicting_flags")
	} else if seen["resume"] {
		if *resume == "" || seen["goal"] || seen["goal-file"] || !seen["max-turns"] || (seen["access"] && *access != "review") {
			return managed.Reject(out, "invalid_resume_flags")
		}
	} else if *access != "review" || seen["goal"] == seen["goal-file"] {
		return managed.Reject(out, "invalid_review_flags")
	}
	if (seen["output"] && *format != "jsonl") || *timeout < 0 || *timeout > 86400 {
		return managed.Reject(out, "invalid_review_flags")
	}
	if seen["goal-file"] {
		if *file != "-" {
			fi, err := os.Lstat(*file)
			if err != nil || !fi.Mode().IsRegular() {
				return managed.Reject(out, "invalid_goal_file")
			}
			f, err := os.Open(*file)
			if err != nil {
				return managed.Reject(out, "invalid_goal_file")
			}
			defer f.Close()
			open, err := f.Stat()
			if err != nil || !os.SameFile(fi, open) {
				return managed.Reject(out, "invalid_goal_file")
			}
			in = f
		}
		b, err := io.ReadAll(io.LimitReader(in, (256<<10)+1))
		if err != nil || !utf8.Valid(b) {
			return managed.Reject(out, "invalid_goal")
		}
		*goal = string(b)
	}
	return managed.Review(ctx, managed.Request{
		Repairs: *repairs, Contract: *contract, Bindings: checks, Workspace: *workspace, Resume: *resume, Goal: *goal, MaxTurns: *turns, RequestTimeout: time.Duration(*timeout) * time.Second,
		Load: func() (*config.Config, error) {
			cfg, err := loadRunConfig()
			if err != nil {
				return nil, err
			}
			if cfg.APIKey == "" && needsAPIKey(cfg) {
				return nil, errors.New("credentials unavailable")
			}
			return cfg, nil
		},
	}, out)
}
