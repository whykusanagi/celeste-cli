package codegraph

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
)

// Freshness compares stored rows to a scan of the workspace, independently
// of State (a completed build may describe older sources).
type Freshness struct {
	Added       int  `json:"added"`
	Changed     int  `json:"changed"`
	Removed     int  `json:"removed"`
	NeedsUpdate bool `json:"needs_update"`
}

func (f Freshness) Stale() bool {
	return f.Added+f.Changed+f.Removed > 0 || f.NeedsUpdate
}

func (f Freshness) String() string {
	if !f.Stale() {
		return "current"
	}
	s := fmt.Sprintf("stale (%d added, %d changed, %d removed)", f.Added, f.Changed, f.Removed)
	if f.NeedsUpdate {
		s += " · graph maintenance pending"
	}
	return s
}

// WorkspaceName is the directory, which may differ from the Go module name.
func (idx *Indexer) WorkspaceName() string { return filepath.Base(idx.workspace) }

// CheckFreshness does not write the graph. Use a separate confined root
// rather than touching passRoot, which belongs to a concurrent writer.
func (idx *Indexer) CheckFreshness(ctx context.Context) (Freshness, error) {
	var result Freshness
	if err := ctx.Err(); err != nil {
		return result, err
	}
	// A deferred graph can be inspected, but even a read-only freshness
	// check would otherwise hash the entire workspace again.
	if d := idx.IndexDeferral(); d != "" {
		return result, d
	}
	state, err := idx.State()
	if err != nil {
		return result, err
	}
	if state != IndexBuilt {
		return result, errors.New("graph not ready")
	}
	root, err := realroot.Open(idx.realWorkspace)
	if err != nil {
		return result, err
	}
	defer root.Close()
	files, err := idx.store.GetAllFiles()
	if err != nil {
		return result, err
	}
	hashes := make(map[string]string, len(files))
	for _, f := range files {
		hashes[f.Path] = f.ContentHash
	}
	scan := Indexer{passRoot: root}
	paths, err := scan.walkSourceFilesContext(ctx, true)
	if err != nil {
		return result, err
	}
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return Freshness{}, err
		}
		hash, ok := hashes[p]
		if !ok {
			result.Added++
			continue
		}
		delete(hashes, p)
		b, err := readIn(root, p)
		if err != nil {
			return Freshness{}, err
		}
		if hash != contentHash(b) {
			result.Changed++
		}
	}
	result.Removed = len(hashes)
	for k, expected := range map[string]string{metaGraphVersion: graphVersion, metaEdgeScope: edgeScope, metaGoPassPending: ""} {
		actual, err := idx.store.GetMeta(k)
		if err != nil {
			return Freshness{}, err
		}
		if string(actual) != expected {
			result.NeedsUpdate = true
		}
	}
	if IndexWriterActive(idx.store.path) {
		return Freshness{}, ErrIndexBusy
	}
	return result, ctx.Err()
}

// SourceStatus is the common CLI and MCP status field. Never report an
// incomplete or unreadable scan as a clean index.
func (idx *Indexer) SourceStatus(ctx context.Context) map[string]any {
	f, err := idx.CheckFreshness(ctx)
	if err != nil {
		return map[string]any{"state": "unknown"}
	}
	state := "current"
	if f.Stale() {
		state = "stale"
	}
	return map[string]any{"state": state, "added": f.Added, "changed": f.Changed, "removed": f.Removed, "needs_update": f.Stale()}
}
