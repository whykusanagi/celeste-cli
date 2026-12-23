package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/textutil"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	v := strings.TrimSpace(value)
	if v == "" {
		return nil
	}
	*s = append(*s, v)
	return nil
}

func runAgentCommand(args []string) {
	if managedArgs(args) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := managedCommand(ctx, args, os.Stdin, os.Stdout)
		stop()
		if code != 0 {
			os.Exit(code)
		}
		return
	}
	fs := flag.NewFlagSet("agent", flag.ExitOnError)
	goal := fs.String("goal", "", "Task goal text")
	goalFile := fs.String("goal-file", "", "Path to a file containing task goal text")
	resume := fs.String("resume", "", "Resume an existing run by run id")
	listRuns := fs.Bool("list-runs", false, "List recent agent runs")
	evalFile := fs.String("eval", "", "Run evaluation cases from JSON file")
	benchmarkFile := fs.String("benchmark", "", "Run benchmark suite JSON file")
	benchmarkOut := fs.String("benchmark-out", "", "Write benchmark report JSON to this path")
	workspace := fs.String("workspace", "", "Workspace root for agent development tools (defaults to current directory)")
	artifactDir := fs.String("artifact-dir", "", "Directory where run artifact bundles are written")
	maxTurns := fs.Int("max-turns", 0, "Maximum agent turns (with --resume, replaces the run's saved limit)")
	maxToolCalls := fs.Int("max-tool-calls", 0, "Maximum tool calls per turn")
	maxNoToolTurns := fs.Int("max-no-tool-turns", 0, "Maximum consecutive no-tool turns before stopping")
	requireMarker := fs.Bool("require-complete-marker", true, "Require completion marker in final response")
	completionMarker := fs.String("completion-marker", "TASK_COMPLETE:", "Completion marker token")
	requestTimeout := fs.Int("request-timeout", 0, "Most seconds one model turn may take (default: the 30-minute cap; the profile timeout still fails a request that sends nothing for that long)")
	toolTimeout := fs.Int("tool-timeout", 0, "Tool execution timeout in seconds")
	verifyTimeout := fs.Int("verify-timeout", 0, "Verification command timeout in seconds")
	enablePlanning := fs.Bool("planner", true, "Enable explicit planning phase")
	planMaxSteps := fs.Int("plan-max-steps", 0, "Maximum steps extracted from planning phase")
	requireVerification := fs.Bool("require-verify", false, "Require verification commands to pass before completion")
	var verifyCommands stringSliceFlag
	fs.Var(&verifyCommands, "verify-cmd", "Verification command to run before completion (repeatable)")
	noArtifacts := fs.Bool("no-artifacts", false, "Disable per-run artifact bundle output")
	verbose := fs.Bool("verbose", true, "Print turn-by-turn output")
	noCheckpoint := fs.Bool("no-checkpoint", false, "Disable checkpoint persistence for this run")
	autoApprove := fs.Bool("auto-approve", false, "Approve every tool without prompting. Required for unattended runs: `celeste agent` has no interactive prompt, so tools needing approval are otherwise denied")

	_ = fs.Parse(args)

	if *listRuns {
		store, err := agent.NewCheckpointStore("")
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening run store: %v\n", err)
			os.Exit(1)
		}
		runs, err := store.List(20)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error listing runs: %v\n", err)
			os.Exit(1)
		}
		if len(runs) == 0 {
			fmt.Println("No agent runs found")
			return
		}

		printRunList(os.Stdout, runs)
		return
	}

	cfg, err := loadRunConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		os.Exit(1)
	}

	if cfg.APIKey == "" && needsAPIKey(cfg) {
		fmt.Fprintln(os.Stderr, "No API key or Google ADC credentials configured.")
		os.Exit(1)
	}

	resolveServedModels(cfg, os.Stderr)
	printPersonaNoticeOnce(os.Stderr)

	opts := agent.DefaultOptions()
	// The goal is the user's: UserPromptSubmit sees it once, before any
	// model call (2.0 F2e).
	opts.CheckGoal = true
	// Agent work runs on agent_model when one is set, as subagents and MCP
	// agent mode do (2.0 F2e).
	opts.Model = cfg.ResolveAgentModel()
	opts.Workspace = *workspace
	opts.RequireCompletionMarker = *requireMarker
	opts.CompletionMarker = strings.TrimSpace(*completionMarker)
	opts.EnablePlanning = *enablePlanning
	opts.PlanMaxSteps = *planMaxSteps
	opts.RequireVerification = *requireVerification
	// Same contract the subagent and MCP server paths already use: there is no
	// prompt outside the TUI, so invoking the agent with this flag IS the
	// approval. Without it the runtime refuses to start rather than denying
	// every mutating tool and still exiting 0.
	opts.AutoApproveTools = *autoApprove
	// Only the CLI can offer -auto-approve, so only the CLI refuses to start.
	opts.FailOnBlockedTools = true

	// NewRunner stands the local planner down for conductor models. An
	// explicitly passed -planner/-require-verify overrides that, which is what
	// makes a local-vs-server-side planner comparison possible at all.
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "planner":
			opts.PlanningExplicit = true
		case "require-verify":
			opts.VerificationExplicit = true
		case "request-timeout":
			_, opts.RequestTimeoutExplicit = requestTimeoutFlag(*requestTimeout)
		case "max-turns":
			opts.MaxTurnsExplicit = *maxTurns > 0
		}
	})
	opts.VerificationCommands = append(opts.VerificationCommands, verifyCommands...)
	opts.ArtifactDir = strings.TrimSpace(*artifactDir)
	opts.EmitArtifacts = !*noArtifacts
	opts.DisableCheckpoints = *noCheckpoint
	opts.Verbose = *verbose
	if *maxTurns > 0 {
		opts.MaxTurns = *maxTurns
	}
	if *maxToolCalls > 0 {
		opts.MaxToolCallsPerTurn = *maxToolCalls
	}
	if *maxNoToolTurns > 0 {
		opts.MaxConsecutiveNoToolTurns = *maxNoToolTurns
	}
	if d, ok := requestTimeoutFlag(*requestTimeout); ok {
		opts.RequestTimeout = d
	}
	if *toolTimeout > 0 {
		opts.ToolTimeout = time.Duration(*toolTimeout) * time.Second
	}
	if *verifyTimeout > 0 {
		opts.VerifyTimeout = time.Duration(*verifyTimeout) * time.Second
	}

	opts.ResumeRunID = *resume // its checkpoints stay under its run ID
	runner, err := agent.NewRunner(cfg, opts, os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating agent runner: %v\n", err)
		os.Exit(1)
	}
	defer runner.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *evalFile != "" {
		cases, err := agent.LoadEvalCases(*evalFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading eval cases: %v\n", err)
			os.Exit(1)
		}
		results, err := runner.RunEval(ctx, cases)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Eval failed: %v\n", err)
			os.Exit(1)
		}

		passed := printEvalResults(os.Stdout, results)
		if passed != len(results) {
			os.Exit(1)
		}
		return
	}

	if *benchmarkFile != "" {
		suite, err := agent.LoadBenchmarkSuite(*benchmarkFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error loading benchmark suite: %v\n", err)
			os.Exit(1)
		}
		report, err := runner.RunBenchmark(ctx, suite)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Benchmark failed: %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Benchmark: %s\n", termsafe.Line(report.SuiteName))
		for _, result := range report.Results {
			fmt.Printf("- %s pass=%d/%d (%.2f%%) avg_turns=%.2f avg_tools=%.2f avg_ms=%.2f\n",
				termsafe.Line(result.CaseName),
				result.PassedIterations,
				result.Iterations,
				result.PassRate*100.0,
				result.AverageTurns,
				result.AverageToolCalls,
				result.AverageDurationMS)
			if len(result.FailureReasons) > 0 {
				fmt.Printf("  failures: %s\n", termsafe.Text(strings.Join(result.FailureReasons, "; ")))
			}
		}
		fmt.Printf("\nBenchmark Summary: cases passed %d/%d\n", report.PassedCases, report.TotalCases)

		if strings.TrimSpace(*benchmarkOut) != "" {
			data, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error serializing benchmark report: %v\n", err)
				os.Exit(1)
			}
			if err := os.WriteFile(*benchmarkOut, data, 0644); err != nil {
				fmt.Fprintf(os.Stderr, "Error writing benchmark report: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("Benchmark report written: %s\n", *benchmarkOut)
		}

		if report.FailedCases > 0 {
			os.Exit(1)
		}
		return
	}

	if *resume != "" {
		state, err := runner.Resume(ctx, *resume)
		if err != nil {
			printAgentFailure(os.Stderr, "Resume failed", err)
			os.Exit(1)
		}
		printRunSummary(os.Stdout, state)
		if state.Status != agent.StatusCompleted {
			os.Exit(1)
		}
		return
	}

	finalGoal := strings.TrimSpace(*goal)
	if *goalFile != "" {
		data, err := os.ReadFile(*goalFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading goal file: %v\n", err)
			os.Exit(1)
		}
		if finalGoal != "" {
			finalGoal += "\n\n"
		}
		finalGoal += strings.TrimSpace(string(data))
	}
	if finalGoal == "" {
		finalGoal = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}

	if finalGoal == "" {
		fmt.Fprintln(os.Stderr, "Usage: celeste agent --goal \"<task>\" [--workspace <path>] [--max-turns N]")
		fmt.Fprintln(os.Stderr, "       celeste agent --resume <run-id>")
		fmt.Fprintln(os.Stderr, "       celeste agent --list-runs")
		fmt.Fprintln(os.Stderr, "       celeste agent --eval <cases.json>")
		fmt.Fprintln(os.Stderr, "       celeste agent --benchmark <suite.json>")
		os.Exit(1)
	}

	state, err := runner.RunGoal(ctx, finalGoal)
	if err != nil {
		printAgentFailure(os.Stderr, "Agent failed", err)
		if state != nil {
			printRunSummary(os.Stdout, state)
		}
		os.Exit(1)
	}

	printRunSummary(os.Stdout, state)
	if state.Status != agent.StatusCompleted {
		os.Exit(1)
	}
}

// printAgentFailure writes "what: err". The error carries provider and
// model text, so it is shown escaped.
func printAgentFailure(w io.Writer, what string, err error) {
	fmt.Fprintf(w, "%s: %s\n", what, termsafe.Text(err.Error()))
}

// printRunList lists stored runs. Goals come from the user or a goal file
// and are shown escaped.
func printRunList(w io.Writer, runs []agent.RunSummary) {
	fmt.Fprintf(w, "Recent Agent Runs (%d):\n", len(runs))
	for _, r := range runs {
		goalPreview := strings.TrimSpace(r.Goal)
		if len(goalPreview) > 60 {
			goalPreview = textutil.CutBytes(goalPreview, 60) + "..."
		}
		fmt.Fprintf(w, "- %s [%s] turns=%d tools=%d updated=%s\n  goal: %s\n",
			termsafe.Line(r.RunID), termsafe.Line(r.Status), r.Turn, r.ToolCalls, r.UpdatedAt.Format("2006-01-02 15:04:05"), termsafe.Line(goalPreview))
	}
}

// printEvalResults writes one line per eval case and the summary, and
// returns how many passed.
func printEvalResults(w io.Writer, results []agent.EvalResult) int {
	passed := 0
	for _, result := range results {
		status := "FAIL"
		if result.Passed {
			status = "PASS"
			passed++
		}
		fmt.Fprintf(w, "[%s] %s (%s) - %s\n", status, termsafe.Line(result.CaseName), termsafe.Line(result.Status), termsafe.Line(result.Reason))
	}
	fmt.Fprintf(w, "\nEval Summary: %d/%d passed\n", passed, len(results))
	return passed
}

func printRunSummary(w io.Writer, state *agent.RunState) {
	if state == nil {
		return
	}
	fmt.Fprintf(w, "\nRun ID: %s\n", termsafe.Line(state.RunID))
	fmt.Fprintf(w, "Status: %s\n", termsafe.Line(state.Status))
	fmt.Fprintf(w, "Turns: %d\n", state.Turn)
	fmt.Fprintf(w, "Tool Calls: %d\n", state.ToolCallCount)
	if strings.TrimSpace(state.ArtifactBundlePath) != "" {
		fmt.Fprintf(w, "Artifacts: %s\n", termsafe.Line(state.ArtifactBundlePath))
	}
	if state.LastAssistantResponse != "" {
		fmt.Fprintf(w, "\nFinal Response:\n%s\n", termsafe.Text(state.LastAssistantResponse))
	}
	if state.Error != "" {
		fmt.Fprintf(w, "\nError: %s\n", termsafe.Text(state.Error))
	}
}

// resolveServedModels puts cfg on the models its provider serves now, for
// this process only (the config file is untouched), and writes each note to
// w. It may fetch the provider's catalog, bounded by the fetch timeout.
func resolveServedModels(cfg *config.Config, w io.Writer) {
	for _, n := range cfg.ResolveServedModels(context.Background()) {
		fmt.Fprintln(w, "celeste: "+n)
	}
}

// requestTimeoutFlag reads -request-timeout: a positive number of seconds is
// a deliberate turn deadline; 0 (or less) leaves the turn to the 30-minute
// cap, as if the flag were absent.
func requestTimeoutFlag(secs int) (time.Duration, bool) {
	if secs <= 0 {
		return 0, false
	}
	return time.Duration(secs) * time.Second, true
}
