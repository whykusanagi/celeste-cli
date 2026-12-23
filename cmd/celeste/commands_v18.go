package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
	"golang.org/x/term"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/checkpoints"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/costs"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/memories"
)

func runCostsCommand(args []string) {
	tracker := costs.NewSessionTracker()
	homeDir, _ := os.UserHomeDir()
	costPath := filepath.Join(homeDir, ".celeste", "session-costs.json")
	if err := tracker.Load(costPath); err != nil {
		fmt.Println("No cost data found for current session.")
		return
	}
	summary := tracker.GetSummary()
	fmt.Printf("Session Costs:\n")
	fmt.Printf("  Model:    %s\n", summary.Model)
	fmt.Printf("  Input:    %d tokens\n", summary.TotalInput)
	fmt.Printf("  Output:   %d tokens\n", summary.TotalOutput)
	fmt.Printf("  Cost:     $%.4f\n", summary.TotalCostUSD)
	fmt.Printf("  Turns:    %d\n", summary.Turns)
}

func runMemoriesCommand(args []string) {
	cwd, _ := os.Getwd()
	store := memories.NewStore(cwd)
	if err := store.Migrate(); err != nil {
		fmt.Fprintln(os.Stderr, "Memory migration incomplete:", termsafe.Line(err.Error()))
	}
	mems, err := store.List()
	if err != nil || len(mems) == 0 {
		fmt.Println("No memories found for this project.")
		return
	}
	printMemories(os.Stdout, mems)
}

// printMemories lists memories. A memory can be written by the model (the
// memory tool), so its fields are shown escaped.
func printMemories(w io.Writer, mems []*memories.Memory) {
	fmt.Fprintf(w, "Memories (%d):\n\n", len(mems))
	for _, m := range mems {
		fmt.Fprintf(w, "  [%s] %s\n", termsafe.Line(m.Type), termsafe.Line(m.Name))
		fmt.Fprintf(w, "    %s\n\n", termsafe.Line(m.Description))
	}
}

func runRememberCommand(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: celeste remember \"<text>\"")
		os.Exit(1)
	}
	text := strings.Join(args, " ")
	cwd, _ := os.Getwd()
	store := memories.NewStore(cwd)
	if err := store.Migrate(); err != nil {
		fmt.Fprintln(os.Stderr, "Memory migration incomplete:", termsafe.Line(err.Error()))
	}
	slug := generateMemorySlug(text)
	mem := memories.NewMemory(slug, text, "feedback", cwd, text)
	_ = mem.Created // already set by NewMemory
	if err := store.Save(mem); err != nil {
		fmt.Fprintf(os.Stderr, "Error saving memory: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Remembered: %s\n", mem.Name)
}

func runForgetCommand(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: celeste forget <memory-name>")
		os.Exit(1)
	}
	cwd, _ := os.Getwd()
	store := memories.NewStore(cwd)
	if err := store.Migrate(); err != nil {
		fmt.Fprintln(os.Stderr, "Memory migration incomplete:", termsafe.Line(err.Error()))
	}
	if err := store.Delete(args[0]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Forgot: %s\n", args[0])
}

// resumeSessionID, when set, makes runChatTUI open that saved session
// instead of starting a new one.
var resumeSessionID string

// runResumeCommand lists saved chat sessions, or opens the TUI on one.
// It used to read the sessions/ JSONL store, which nothing writes any more,
// and pointed at a --session flag that doesn't exist (#188).
func runResumeCommand(args []string) {
	mgr := config.NewSessionManager()
	if len(args) > 0 {
		session, err := findSession(mgr, args[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "Session '%s' not found. Run `celeste resume` to list sessions.\n", args[0])
			os.Exit(1)
		}
		resumeSessionID = session.ID
		runChatTUI()
		return
	}

	cwd, _ := os.Getwd()
	if err := printSessionList(os.Stdout, mgr, cwd); err != nil {
		fmt.Fprintf(os.Stderr, "Could not list sessions: %v\n", err)
		os.Exit(1)
	}
}

// printSessionList lists the saved sessions: ws's project's first, each
// marked " (this project)", then the rest; each group newest first (2.0
// W4 ruling 2).
func printSessionList(w io.Writer, mgr *config.SessionManager, ws string) error {
	list, err := mgr.List()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(w, "No saved sessions.")
		return nil
	}
	mine, others := config.SortForWorkspace(list, ws)
	fmt.Fprintf(w, "Saved sessions (%d):\n\n", len(list))
	line := func(s *config.Session, mark string) {
		sum := s.Summarize()
		label := sum.Name
		if label == "" {
			label = sum.FirstMessage
		}
		fmt.Fprintf(w, "  %s  %-40s  %3d messages  %s%s\n",
			sum.ID, truncateLabel(label, 40), sum.MessageCount, sum.UpdatedAt.Format("2006-01-02 15:04"), mark)
	}
	for i := range mine {
		line(&mine[i], " (this project)")
	}
	for i := range others {
		line(&others[i], "")
	}
	fmt.Fprintln(w, "\nResume with: celeste resume <id or name>")
	return nil
}

// findSession loads a saved session by ID, falling back to a case-insensitive
// name match (the same lookup as /session resume in the TUI).
func findSession(mgr *config.SessionManager, idOrName string) (*config.Session, error) {
	if s, err := mgr.Load(idOrName); err == nil {
		return s, nil
	}
	list, err := mgr.List()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name != "" && strings.EqualFold(list[i].Name, idOrName) {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("no session with ID or name %q", idOrName)
}

func truncateLabel(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func runPlanCommand(args []string) {
	cwd, _ := os.Getwd()
	if code := planCLI(args, cwd, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}

const planCLIUsage = `Usage: celeste plan [show]

Shows the plan approved in the chat's plan mode (.celeste/plan.json) with
each step's todo status. Enter plan mode with /plan in the chat.`

// planCLI is `celeste plan [show]` (2.0 W4e ruling 12): 0 after printing
// the plan (or "No plan yet."), 2 for bad arguments.
func planCLI(args []string, workspace string, stdout, stderr io.Writer) int {
	if len(args) > 1 || (len(args) == 1 && args[0] != "show") {
		fmt.Fprintln(stderr, planCLIUsage)
		return 2
	}
	fmt.Fprintln(stdout, planReport(workspace))
	return 0
}

func runRevertCommand(args []string) {
	if code := revertCommand(args, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}

const revertUsage = `Usage: celeste revert <file> [--session <id>] [--force]

Restores a file from its newest checkpoint (taken before each write_file,
patch_file and splice_file) in the given session, or in the latest session
that changed it, and drops that checkpoint: run it again to go back further.
When the file changed after that session's change to it (an editor, a
formatter, a command), it is left alone unless --force.`

// revertCommand is `celeste revert <file> [--session id]` (2.0 F4): 0 when
// the file was restored, 1 when there is nothing to restore or it failed,
// 2 for bad arguments.
func revertCommand(args []string, stdout, stderr io.Writer) int {
	usageErr := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "Error: "+format+"\n\n", a...)
		fmt.Fprintln(stderr, revertUsage)
		return 2
	}
	var file, session string
	force := false
	files := false // after "--" every argument is a file
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case !files && a == "--":
			files = true
		case !files && (a == "--help" || a == "-h" || a == "-help"):
			fmt.Fprintln(stdout, revertUsage)
			return 0
		case !files && (a == "--force" || a == "-force"):
			force = true
		case !files && (a == "--session" || a == "-session"):
			if i+1 >= len(args) {
				return usageErr("--session needs a session ID")
			}
			i++
			session = args[i]
		case !files && (strings.HasPrefix(a, "--session=") || strings.HasPrefix(a, "-session=")):
			session = a[strings.Index(a, "=")+1:]
			if session == "" {
				return usageErr("--session needs a session ID")
			}
		case !files && strings.HasPrefix(a, "-") && a != "-":
			return usageErr("unknown flag %s", a)
		case file == "":
			file = a
		default:
			return usageErr("unexpected argument %q", a)
		}
	}
	if file == "" {
		return usageErr("no file given")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		fmt.Fprintf(stderr, "Error resolving path: %v\n", err)
		return 1
	}
	check := func(e checkpoints.Entry) error {
		if force || e.NotBackedUp > 0 {
			return nil
		}
		if _, changed, err := checkpoints.Changed(e); err != nil || !changed {
			return err
		}
		return outsideChangeError(file, e, "run again with --force")
	}
	sid, e, err := checkpoints.RevertFile(checkpoints.Root(), abs, session, check)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	if e.NotBackedUp > 0 {
		fmt.Fprintf(stderr, "Error: %s was not reverted: at %d bytes it was too large to back up before change %d (session %s), so it was left as it is.\n", file, e.NotBackedUp, e.Version, sid)
		return 1
	}
	if e.Backup == "" {
		fmt.Fprintf(stdout, "Removed %s: session %s created it.\n", file, sid)
		return 0
	}
	fmt.Fprintf(stdout, "Reverted %s to its state before change %d (session %s).\n", file, e.Version, sid)
	return 0
}

func printIndexSummary(w io.Writer, idx *codegraph.Indexer) {
	if f, ok := w.(*os.File); ok && term.IsTerminal(int(f.Fd())) && os.Getenv("NO_COLOR") == "" {
		width, _, err := term.GetSize(int(f.Fd()))
		if err == nil && width >= 50 {
			fmt.Fprintln(w, tui.RenderIndexStatus(idx, width, true))
			return
		}
	}
	fmt.Fprintln(w, termsafe.Text(idx.ProjectSummary()))
}

func writeIndexStatus(w io.Writer, idx *codegraph.Indexer) error {
	state, err := idx.State()
	if err != nil {
		return err
	}
	names := map[codegraph.IndexState]string{
		codegraph.IndexBuilt:            "built",
		codegraph.IndexBuilding:         "building",
		codegraph.IndexUpdating:         "updating",
		codegraph.IndexInterrupted:      "interrupted",
		codegraph.IndexUpdateUnfinished: "unfinished",
		codegraph.IndexMissing:          "missing",
	}
	stats, err := idx.Stats()
	if err != nil {
		return err
	}
	files, err := idx.Store().FileResolutions()
	if err != nil {
		return err
	}
	typed := 0
	for _, r := range files {
		if r == codegraph.GoResolutionTyped {
			typed++
		}
	}
	return json.NewEncoder(w).Encode(map[string]any{
		"workspace": idx.WorkspaceName(), "freshness": idx.SourceStatus(context.Background()),
		"state": names[state], "project": idx.ProjectName(), "files": stats.TotalFiles, "symbols": stats.TotalSymbols, "edges": stats.TotalEdges,
		"go_typed": typed, "go_approximate": len(files) - typed, "languages": stats.FilesByLang, "symbol_kinds": stats.SymbolsByKind,
	})
}

func runIndexCommand(args []string) {
	cwd, _ := os.Getwd()

	// Parse subcommands
	if len(args) > 0 {
		switch args[0] {
		case "rebuild", "--rebuild":
			// Delete and rebuild from scratch. Rebuild waits for another
			// celeste process that is writing the index and keeps the lock
			// until the new index is built (#392).
			os.Exit(runIndexRebuild(cwd, os.Stdout, os.Stderr))

		case "status":
			asJSON := len(args) > 1 && args[1] == "--json"
			dbPath := codegraph.IndexPath(cwd)
			if _, err := os.Stat(dbPath); os.IsNotExist(err) {
				if asJSON {
					fmt.Println(`{"state":"missing"}`)
					return
				}
				fmt.Println("No index exists for this project.")
				fmt.Println("Run `celeste index` to create one.")
				return
			}
			indexer, err := codegraph.NewIndexer(cwd, dbPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
			defer indexer.Close()
			if asJSON {
				if err := writeIndexStatus(os.Stdout, indexer); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				return
			}
			printIndexSummary(os.Stdout, indexer)
			if freshness, err := indexer.CheckFreshness(context.Background()); err == nil {
				fmt.Printf("Workspace %q · %s\n", indexer.WorkspaceName(), freshness)
				if freshness.Stale() {
					fmt.Println("Run celeste index to refresh this workspace.")
				}
			} else {
				fmt.Println("Source freshness unknown.")
			}
			return

		case "selfcheck":
			// Hidden: the release workflow's proof that tree-sitter shipped.
			os.Exit(runIndexSelfCheck())

		case "reset":
			// Delete index entirely
			os.Exit(runIndexReset(cwd, os.Stdout, os.Stderr))
		}
	}

	// Default: build/update index
	dbPath := codegraph.DefaultIndexPath(cwd)
	indexer, err := codegraph.NewIndexer(cwd, dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating indexer: %v\n", err)
		os.Exit(1)
	}
	defer indexer.Close()

	fmt.Printf("Indexing %s...\n", cwd)
	start := time.Now()
	if err := indexer.Update(); errors.Is(err, codegraph.ErrIndexBusy) {
		// Another celeste process is indexing this project (#392).
		fmt.Println("Another celeste process is indexing this project; showing the index as it is.")
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	elapsed := time.Since(start)

	printIndexSummary(os.Stdout, indexer)
	fmt.Printf("Completed in %s\n", elapsed.Round(time.Millisecond))
}

// runIndexRebuild deletes the project's index and builds it again, and
// returns the exit code. When the old files are in use by another process
// (Windows) the graph is reset and rebuilt in place, as before the index
// lock.
func runIndexRebuild(cwd string, stdout, stderr io.Writer) int {
	start := time.Now()
	fmt.Fprintf(stdout, "Rebuilding the index of %s...\n", cwd)
	idx, removed, err := codegraph.Rebuild(context.Background(), cwd, codegraph.DefaultIndexPath(cwd))
	if err != nil {
		fmt.Fprintf(stderr, "Error: could not rebuild the index: %v\n", err)
		return 1
	}
	defer idx.Close()
	if !removed {
		fmt.Fprintln(stderr, "Warning: the old index files are in use by another celeste process, so the index was rebuilt in place.")
	}
	printIndexSummary(stdout, idx)
	fmt.Fprintf(stdout, "Completed in %s\n", time.Since(start).Round(time.Millisecond))
	return 0
}

// runIndexReset deletes the project's index and returns the exit code.
// Index files that another process has open (Windows) are reported but are
// not a failure: nothing was deleted, and closing that process and running
// reset again deletes them.
func runIndexReset(cwd string, stdout, stderr io.Writer) int {
	err := codegraph.RemoveIndex(context.Background(), codegraph.DefaultIndexPath(cwd))
	switch {
	case errors.Is(err, codegraph.ErrIndexInUse):
		fmt.Fprintln(stderr, "Index not deleted: its files are in use by another celeste process. Close it and run `celeste index reset` again.")
		return 0
	case err != nil:
		fmt.Fprintf(stderr, "Error: could not delete index: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Index deleted for current project.")
	return 0
}

// generateMemorySlug creates a short slug from text for use as a memory name.
func generateMemorySlug(text string) string {
	slug := strings.ToLower(text)
	slug = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		if r == ' ' || r == '-' || r == '_' {
			return '-'
		}
		return -1
	}, slug)
	// Collapse multiple dashes
	for strings.Contains(slug, "--") {
		slug = strings.ReplaceAll(slug, "--", "-")
	}
	slug = strings.Trim(slug, "-")
	if len(slug) > 48 {
		slug = slug[:48]
		slug = strings.TrimRight(slug, "-")
	}
	if slug == "" {
		slug = fmt.Sprintf("memory-%d", time.Now().Unix())
	}
	return slug
}
