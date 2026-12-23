// Direct codegraph MCP tools.
//
// Before this file existed, the MCP bridge to celeste's codegraph went
// through the celeste chat tool: the caller sent a natural-language
// prompt, a chat LLM decided to call code_review (or code_search, ...)
// as a function-call, the tool ran against the graph, and the chat LLM
// summarized the result back to the caller — with all the usual LLM
// costs: latency, token spend, and an output ceiling that truncated
// large findings mid-response.
//
// The tools here skip the chat LLM entirely. Each MCP tool is a direct
// handler that pulls the per-workspace Indexer from the Server cache,
// invokes the underlying celeste codegraph tool, and returns the tool
// result verbatim as an MCP ContentBlock. No model in the middle, no
// output ceiling — the client receives exactly what celeste computed.
//
// Indexing is explicit: none of these tools auto-reindex. If the
// caller's workspace has changed and the cached graph is stale, the
// caller must first call celeste_index with operation="update" (or
// "rebuild" for a full re-scan). This matches the user's mental model
// — "index once, serve the graph for many queries" — and avoids the
// silent-reindex latency spike that plagued the old chat-routed path.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/builtin"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/mcp"
)

// registerCodegraphTools adds the direct codegraph MCP tools to the
// server. Called from RegisterHandlers after the persona tools are
// registered.
func registerCodegraphTools(s *Server) {
	s.RegisterTool(celesteIndexToolDef(), s.handleCelesteIndex)
	search := s.makeDirectToolHandler(
		"celeste_code_search",
		func(idx *codegraph.Indexer) tools.Tool { return builtin.NewCodeSearchTool(idx) },
	)
	s.RegisterTool(celesteCodeSearchToolDef(), func(ctx context.Context, args map[string]any) ([]ContentBlock, error) {
		return search(ctx, searchArgs(args))
	})
	s.RegisterTool(celesteCodeReviewToolDef(), s.makeDirectToolHandler(
		"celeste_code_review",
		func(idx *codegraph.Indexer) tools.Tool { return builtin.NewCodeReviewTool(idx) },
	))
	s.RegisterTool(celesteCodeGraphToolDef(), s.makeDirectToolHandler(
		"celeste_code_graph",
		func(idx *codegraph.Indexer) tools.Tool { return builtin.NewCodeGraphTool(idx) },
	))
	s.RegisterTool(celesteCodeSymbolsToolDef(), s.makeDirectToolHandler(
		"celeste_code_symbols",
		func(idx *codegraph.Indexer) tools.Tool { return builtin.NewCodeSymbolsTool(idx) },
	))
}

// workspaceFromArgs extracts an optional "workspace" arg, falling back
// to the server's configured workspace. All direct tools accept this
// field so a single celeste serve process can answer queries against
// multiple checkouts when the client wants to.
func (s *Server) workspaceFromArgs(args map[string]any) (string, error) {
	workspace, _ := args["workspace"].(string)
	if workspace == "" {
		workspace = s.config.Workspace
	}
	workspace, err := resolveWorkspace(workspace, s.config.Workspace)
	if err != nil {
		return "", fmt.Errorf("workspace rejected: %w", err)
	}
	// Only an existing directory: an index is opened (and its directory
	// created) per workspace, so a made-up path must not get one
	// (Aikido 806869934).
	if workspace != "" {
		if fi, err := os.Stat(workspace); err != nil || !fi.IsDir() {
			return "", softError("workspace rejected: %s is not an existing directory", workspace)
		}
	}
	return workspace, nil
}

// canonicalWorkspace is workspace absolute and clean: the one spelling of a
// directory that keys its index, its rebuild gate and its chat cache, so
// "/w/" and "/w" are not two entries for one workspace (CodeRabbit review
// of #414). "" stays "".
func canonicalWorkspace(workspace string) string {
	if workspace == "" {
		return ""
	}
	if abs, err := filepath.Abs(workspace); err == nil {
		return abs
	}
	return filepath.Clean(workspace)
}

// noIndexError is the soft error the query tools return for a workspace
// whose code graph was never built. Without it a query reads an empty graph
// and answers "Codebase looks clean" or "Symbol not found" (#399).
func noIndexError(workspace string) error {
	return softError("No code graph index for %s; run celeste_index (operation rebuild) or `celeste index` to build one.", workspace)
}

// testHookRebuildEvicted, when set, runs in indexRebuild right after it
// evicts the cached Indexer and chat Env, before the rebuild starts.
var testHookRebuildEvicted func()

// indexBuildingError is the soft error the query tools return while an
// indexer is building the workspace's graph and it is not yet queryable.
func indexBuildingError(workspace string) error {
	return softError("The code graph index for %s is being built; try again when the build finishes.", workspace)
}

// queryIndexer is indexerFor for the read-only query tools: it fails with
// noIndexError when the workspace has no built index, and says so when the
// index is being built or its last build did not finish and left the graph
// empty. A graph that still has rows while an update finishes it (an
// upgrade, a rescope, a resumed build) is served, with note saying its
// results may be incomplete. A workspace with no index database on disk is
// answered without opening one, so a query never creates the database.
// On success the caller must call release when done with idx.
func (s *Server) queryIndexer(workspace string) (idx *codegraph.Indexer, release func(), cached bool, note string, err error) {
	if !s.indexerCached(workspace) {
		dbPath := codegraph.IndexPath(workspace)
		if _, err := os.Stat(dbPath); errors.Is(err, fs.ErrNotExist) {
			// A rebuild deletes the database and holds the lock until
			// the new one is built.
			if codegraph.IndexWriterActive(dbPath) {
				return nil, nil, false, "", indexBuildingError(workspace)
			}
			return nil, nil, false, "", noIndexError(workspace)
		}
	}
	idx, release, cached, err = s.indexerFor(workspace)
	if err != nil {
		return nil, nil, false, "", err
	}
	fail := func(err error) (*codegraph.Indexer, func(), bool, string, error) {
		release()
		return nil, nil, false, "", err
	}
	state, err := idx.State()
	if err != nil {
		return fail(fmt.Errorf("read index: %w", err))
	}
	switch state {
	case codegraph.IndexBuilt:
		return idx, release, cached, "", nil
	case codegraph.IndexUpdating:
		return idx, release, cached, fmt.Sprintf("Note: the code graph index for %s is being updated; results may be incomplete until the update finishes.", workspace), nil
	case codegraph.IndexUpdateUnfinished:
		return idx, release, cached, fmt.Sprintf("Note: the last update of the code graph index for %s did not finish, so results may be incomplete; run celeste_index (operation update) to finish it.", workspace), nil
	case codegraph.IndexBuilding:
		return fail(indexBuildingError(workspace))
	case codegraph.IndexInterrupted:
		return fail(softError("The code graph index build for %s did not finish; run celeste_index (operation update) to finish it.", workspace))
	default:
		return fail(noIndexError(workspace))
	}
}

// makeDirectToolHandler builds an MCP ToolHandler that runs a celeste
// builtin tool against the per-workspace Indexer and returns the
// result as a single text ContentBlock. All the direct-query tools
// share this plumbing — the only difference between them is which
// builtin they construct, passed as a closure so the Indexer can be
// resolved lazily per request.
func (s *Server) makeDirectToolHandler(toolName string, buildTool func(*codegraph.Indexer) tools.Tool) ToolHandler {
	return func(ctx context.Context, args map[string]any) ([]ContentBlock, error) {
		workspace, err := s.workspaceFromArgs(args)
		if err != nil {
			return nil, err
		}
		// Strip the workspace arg before handing args to the tool —
		// none of the codegraph tools expect it and leaving it in
		// would fail their ValidateInput checks if they ever get one.
		delete(args, "workspace")

		idx, release, cached, note, err := s.queryIndexer(workspace)
		if err != nil {
			return nil, err
		}
		defer release()
		if note == "" {
			if f, checkErr := idx.CheckFreshness(ctx); checkErr != nil {
				note = "Source freshness unknown. Verify results against the workspace."
			} else if f.Stale() {
				note = fmt.Sprintf("Graph %q is %s. Call celeste_index (operation update) before relying on these results.", idx.WorkspaceName(), f)
			}
		}
		if !cached {
			SendProgress(ctx, fmt.Sprintf("opened codegraph for %s", workspace), 0)
		}

		// Forward the tool's progress events onto the MCP progress
		// channel so long-running queries stream status back to the
		// caller. Buffered so the tool doesn't block if the transport
		// is slow.
		progress := make(chan tools.ProgressEvent, 16)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for evt := range progress {
				SendProgress(ctx, evt.Message, evt.Percent)
			}
		}()

		bt := buildTool(idx)
		result, execErr := bt.Execute(ctx, args, progress)
		close(progress)
		<-done

		if execErr != nil {
			return nil, fmt.Errorf("%s: %w", toolName, execErr)
		}
		if result.Error {
			// The underlying tool flagged a soft error — surface it
			// to the MCP client as an isError result. JSON-RPC level
			// errors are reserved for plumbing faults.
			return nil, &toolError{msg: withNote(note, result.Content)}
		}
		return []ContentBlock{{Type: "text", Text: withNote(note, result.Content)}}, nil
	}
}

// withNote puts queryIndexer's note, if any, above a tool's answer.
func withNote(note, text string) string {
	if note == "" {
		return text
	}
	return note + "\n\n" + text
}

// --- celeste_index ---

// celesteIndexToolDef exposes the indexer lifecycle. Keeping it as a
// single tool with an `operation` discriminator beats splitting into
// three tools because the operations share the same workspace field
// and the same progress-event shape; clients only need one descriptor
// to pin in their prompt.
func celesteIndexToolDef() mcp.MCPToolDef {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"operation": {
				"type": "string",
				"enum": ["status", "update", "rebuild"],
				"default": "status",
				"description": "status: report the current index health and stats. update: incrementally re-index only files whose content hash has changed since last run. rebuild: drop the existing index and full-scan the workspace from scratch."
			},
			"workspace": {
				"type": "string",
				"description": "Absolute workspace path (defaults to the server's cwd)."
			}
		}
	}`)
	return mcp.MCPToolDef{
		Name:        "celeste_index",
		Description: "Inspect or refresh the celeste codegraph for a workspace. Use operation=update after making code changes so subsequent celeste_code_search / celeste_code_review queries reflect the new state. This is the ONLY tool that writes to the index — the query tools never auto-reindex.",
		InputSchema: schema,
	}
}

// handleCelesteIndex dispatches to one of three operations. Rebuild and
// update stream progress events during the scan so the calling LLM can
// display per-file status instead of waiting in the dark.
func (s *Server) handleCelesteIndex(ctx context.Context, args map[string]any) ([]ContentBlock, error) {
	workspace, err := s.workspaceFromArgs(args)
	if err != nil {
		return nil, err
	}
	op, _ := args["operation"].(string)
	if op == "" {
		op = "status"
	}

	switch op {
	case "status":
		return s.indexStatus(ctx, workspace)
	case "update":
		return s.indexUpdate(ctx, workspace)
	case "rebuild":
		return s.indexRebuild(ctx, workspace)
	default:
		return nil, fmt.Errorf("unknown operation %q (expected status, update, or rebuild)", op)
	}
}

// indexStatus reports the stored stats without mutating the graph.
// Includes a confined source scan to distinguish build state from freshness.
func (s *Server) indexStatus(ctx context.Context, workspace string) ([]ContentBlock, error) {
	idx, release, _, err := s.indexerFor(workspace)
	if err != nil {
		return nil, err
	}
	defer release()
	stats, err := idx.Stats()
	if err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}
	report := map[string]any{
		"workspace":       workspace,
		"db_path":         codegraph.DefaultIndexPath(workspace),
		"freshness":       idx.SourceStatus(ctx),
		"total_files":     stats.TotalFiles,
		"total_symbols":   stats.TotalSymbols,
		"total_edges":     stats.TotalEdges,
		"symbols_by_kind": stats.SymbolsByKind,
		"files_by_lang":   stats.FilesByLang,
	}
	if bm25, _ := idx.Store().ReadBM25Stats(); bm25 != nil {
		report["bm25"] = map[string]any{
			"num_docs":       bm25.NumDocs,
			"avg_doc_length": bm25.AvgDocLength,
		}
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return []ContentBlock{{Type: "text", Text: string(data)}}, nil
}

// indexUpdate runs an incremental reindex. Only files whose content
// hash changed since the last run are re-parsed; deleted files have
// their symbols dropped. Progress events are forwarded to the MCP
// client so the caller sees "scanning X/Y files" in real time.
func (s *Server) indexUpdate(ctx context.Context, workspace string) ([]ContentBlock, error) {
	idx, release, _, err := s.indexerFor(workspace)
	if err != nil {
		return nil, err
	}
	defer release()
	SendProgress(ctx, fmt.Sprintf("starting incremental update on %s", workspace), 0)
	start := time.Now()
	// Another indexer (a TUI, a chat, another MCP server) writing this
	// index is not a failure: its run brings the index up to date, so the
	// update reports the index as it is (#392).
	busy := false
	if err := idx.UpdateWithContext(ctx); errors.Is(err, codegraph.ErrIndexBusy) {
		busy = true
	} else if err != nil {
		return nil, fmt.Errorf("update: %w", err)
	}
	elapsed := time.Since(start).Round(time.Millisecond)
	SendProgress(ctx, fmt.Sprintf("update complete in %s", elapsed), 1.0)
	stats, err := idx.Stats()
	if err != nil {
		return nil, err
	}
	report := map[string]any{
		"operation":     "update",
		"workspace":     workspace,
		"elapsed":       elapsed.String(),
		"total_files":   stats.TotalFiles,
		"total_symbols": stats.TotalSymbols,
		"total_edges":   stats.TotalEdges,
	}
	if busy {
		report["skipped"] = "another celeste process is indexing this workspace; the stats are the index as it is now"
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	return []ContentBlock{{Type: "text", Text: string(data)}}, nil
}

// indexRebuild drops the cached indexer (so its db connection closes
// and WAL files can be renamed), wipes the SQLite file on disk, then
// re-opens and runs a full Build. This is the escape hatch when the
// store schema changes between celeste versions or when the index is
// suspected corrupt.
func (s *Server) indexRebuild(ctx context.Context, workspace string) ([]ContentBlock, error) {
	// Evict from cache so we hold no fds on the old file, and mark the
	// workspace as rebuilding in the same step: until the rebuilt Indexer
	// is cached, indexerFor opens no Indexer on the database the rebuild
	// is about to delete (review of #393). A second rebuild of the same
	// workspace is refused the same way. A call still using the old
	// Indexer keeps it open until it releases it; the rebuild waits for
	// that instead of closing it under the call (Aikido 806869451).
	s.indexerMu.Lock()
	if s.rebuilding[workspace] {
		s.indexerMu.Unlock()
		return nil, indexBuildingError(workspace)
	}
	s.rebuilding[workspace] = true
	var old *indexerEntry
	closeOld := false
	if e, ok := s.indexers[workspace]; ok {
		old = e
		closeOld = s.retireIndexerLocked(workspace, e)
	}
	// Every entry of this workspace still in use, the one just retired and
	// any an eviction retired earlier, must close before the delete.
	waits := append([]*indexerEntry(nil), s.retiredBusy[workspace]...)
	s.indexerMu.Unlock()
	cached := false
	defer func() {
		if !cached {
			s.indexerMu.Lock()
			delete(s.rebuilding, workspace)
			s.indexerMu.Unlock()
			s.chatEnvs.invalidate(workspace)
		}
	}()
	if closeOld {
		s.closeIndexerEntries([]*indexerEntry{old})
	}
	for _, e := range waits {
		select {
		case <-e.idle:
		case <-ctx.Done():
			return nil, fmt.Errorf("rebuild: waiting for running queries: %w", ctx.Err())
		}
	}
	// A cached MCP chat Env holds the same codegraph DB open. Retire it so
	// the delete below succeeds (on Windows an open file can't be removed)
	// and the next chat call opens the rebuilt index.
	s.chatEnvs.invalidate(workspace)
	if testHookRebuildEvicted != nil {
		testHookRebuildEvicted()
	}

	// Remove the existing db + WAL files and build afresh. Rebuild holds
	// the index lock from before the delete until the build ends, so a TUI
	// or CLI process that is writing this index finishes first and no other
	// indexer starts on the deleted database in between (#392). Waiting for
	// that lock is bounded (two minutes), and so is the build's own work by
	// ctx. When the old files are in use by another process (Windows) the
	// graph is reset and rebuilt in place.
	SendProgress(ctx, fmt.Sprintf("starting full rebuild on %s", workspace), 0)
	start := time.Now()
	idx, removed, err := codegraph.Rebuild(ctx, workspace, codegraph.DefaultIndexPath(workspace))
	if err != nil {
		return nil, fmt.Errorf("rebuild: %w", err)
	}
	// Cache the rebuilt Indexer and clear the mark together, so the next
	// indexerFor gets this one. Nothing else cached one meanwhile: the
	// mark kept indexerFor from opening the old database.
	s.indexerMu.Lock()
	stale := s.evictIndexersLocked()
	e := &indexerEntry{idx: idx, idle: make(chan struct{})}
	s.indexers[workspace] = e
	release := s.acquireIndexerLocked(e)
	delete(s.rebuilding, workspace)
	cached = true
	s.indexerMu.Unlock()
	defer release()
	s.closeIndexerEntries(stale)
	// A chat call that built its Env while the rebuild ran opened the old
	// database (loop.Setup does not go through indexerFor), which the
	// rebuild then deleted. Retire it, as above, so the next chat call
	// builds an Env on the rebuilt index; a busy one closes on its last
	// release (review of #393).
	s.chatEnvs.invalidate(workspace)
	elapsed := time.Since(start).Round(time.Millisecond)
	SendProgress(ctx, fmt.Sprintf("rebuild complete in %s", elapsed), 1.0)
	stats, err := idx.Stats()
	if err != nil {
		return nil, err
	}
	report := map[string]any{
		"operation":     "rebuild",
		"workspace":     workspace,
		"elapsed":       elapsed.String(),
		"total_files":   stats.TotalFiles,
		"total_symbols": stats.TotalSymbols,
		"total_edges":   stats.TotalEdges,
	}
	if !removed {
		report["note"] = "the old index files are in use by another process, so the index was rebuilt in place"
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	return []ContentBlock{{Type: "text", Text: string(data)}}, nil
}

// --- celeste_code_search ---

func celesteCodeSearchToolDef() mcp.MCPToolDef {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"query": {
				"type": "string",
				"description": "Natural-language or keyword description of the code to find."
			},
			"top_k": {
				"type": "integer",
				"default": 10,
				"description": "Maximum number of results to return."
			},
			"workspace": {
				"type": "string",
				"description": "Absolute workspace path (defaults to the server's cwd)."
			}
		},
		"required": ["query"]
	}`)
	return mcp.MCPToolDef{
		Name:        "celeste_code_search",
		Description: "Semantic code search over the celeste codegraph. Returns symbols matching the query ranked by MinHash Jaccard + BM25 rank fusion, with path flags and confidence warnings. Reads the cached index — call celeste_index update first if the code has changed.",
		InputSchema: schema,
	}
}

// maxSearchResults caps celeste_code_search's result count. The semantic
// search sizes buffers from it (codegraph SemanticSearchOptions.TopK), so an
// unbounded top_k from a client would be an allocation, not just a long list.
const maxSearchResults = 100

// searchArgs maps the MCP contract's top_k (spec §3.1) onto the builtin
// code_search tool's limit (#209). top_k wins over a limit sent with it. A
// top_k or limit that is not a whole number of at least 1 is dropped, so the
// tool's default (10) applies; the builtin would otherwise parse a string or
// truncate a float itself, and a huge or negative value panics the search's
// make([]SearchResult, 0, TopK). The result is capped at maxSearchResults.
// args is modified in place.
func searchArgs(args map[string]any) map[string]any {
	if v, ok := args["top_k"]; ok {
		delete(args, "top_k")
		if n, ok := wholeNumber(v); ok && n >= 1 {
			args["limit"] = n
		}
	}
	if v, ok := args["limit"]; ok {
		n, ok := wholeNumber(v)
		switch {
		case !ok || n < 1:
			delete(args, "limit")
		case n > maxSearchResults:
			args["limit"] = maxSearchResults
		}
	}
	return args
}

// wholeNumber reads a JSON number (float64 after decoding) or a Go int as an
// int. Fractions, strings and other types are rejected.
func wholeNumber(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		if n != math.Trunc(n) || n > math.MaxInt32 || n < math.MinInt32 {
			return 0, false
		}
		return int(n), true
	default:
		return 0, false
	}
}

// --- celeste_code_review ---

func celesteCodeReviewToolDef() mcp.MCPToolDef {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"kinds": {
				"type": "string",
				"description": "Comma-separated categories: ALL, LAZY_REDIRECT, STUB, PLACEHOLDER, TODO_FIXME, EMPTY_HANDLER, HARDCODED (default ALL)."
			},
			"max_results": {
				"type": "integer",
				"description": "Maximum results per category (default 30)."
			},
			"include_tests": {
				"type": "boolean",
				"description": "Include test files in the findings (default false)."
			},
			"workspace": {
				"type": "string",
				"description": "Absolute workspace path (defaults to the server's cwd)."
			}
		}
	}`)
	return mcp.MCPToolDef{
		Name:        "celeste_code_review",
		Description: "Run celeste's structural code review against the codegraph and return findings as JSON grouped by kind. No chat LLM round-trip — output is returned verbatim with no output-token ceiling. Reads the cached index.",
		InputSchema: schema,
	}
}

// --- celeste_code_graph ---

// The underlying builtin code_graph tool expects {symbol, direction, depth}
// and validates symbol as required. Mirror its schema 1:1 so the MCP
// wrapper doesn't advertise fields the tool can't accept.
func celesteCodeGraphToolDef() mcp.MCPToolDef {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"symbol": {
				"type": "string",
				"description": "Symbol name to query relationships for. Use celeste_code_search first to find it."
			},
			"direction": {
				"type": "string",
				"enum": ["callers", "callees", "both"],
				"description": "Edge direction: callers (who calls this), callees (what this calls), both. Default: both."
			},
			"depth": {
				"type": "number",
				"description": "Number of hops to traverse. Default 1, max 3."
			},
			"workspace": {
				"type": "string",
				"description": "Absolute workspace path (defaults to the server's cwd)."
			}
		},
		"required": ["symbol"]
	}`)
	return mcp.MCPToolDef{
		Name:        "celeste_code_graph",
		Description: "Query structural relationships in the celeste codegraph: who calls a function, what it calls, implements, references. Reads the cached index.",
		InputSchema: schema,
	}
}

// --- celeste_code_symbols ---

// The underlying builtin code_symbols tool expects {file, package} and
// requires at least one. Mirror the real schema — name-only lookups
// aren't supported; the dedicated semantic search tool handles those.
func celesteCodeSymbolsToolDef() mcp.MCPToolDef {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"file": {
				"type": "string",
				"description": "Relative file path to list symbols for."
			},
			"package": {
				"type": "string",
				"description": "Package name to list symbols for."
			},
			"workspace": {
				"type": "string",
				"description": "Absolute workspace path (defaults to the server's cwd)."
			}
		}
	}`)
	return mcp.MCPToolDef{
		Name:        "celeste_code_symbols",
		Description: "List all symbols in a file or package from the celeste codegraph. Provide either file or package. Reads the cached index. For name-based search, use celeste_code_search instead.",
		InputSchema: schema,
	}
}
