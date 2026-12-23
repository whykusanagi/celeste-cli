package codegraph

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/pathutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/privfs"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
)

const (
	maxAutomaticEntries               = 32768
	maxAutomaticDepth                 = 64
	maxIgnoreBytes                    = 1 << 20
	scopeTimeout                      = time.Second
	ErrAutomaticEntries IndexDeferral = "Over 32,768 directory entries"
	ErrAutomaticDepth   IndexDeferral = "Over 64 directory levels"
	ErrAutomaticSlow    IndexDeferral = "Project scan exceeded one second"
	ErrAutomaticUnknown IndexDeferral = "Could not verify project size"
	ErrAutomaticCost    IndexDeferral = "First index may exceed 10 seconds"
)

// Use a local cold-build estimate only for a new database. Cached files
// need not be parsed again. The actual update still has its own deadline.
func expensiveFirstBuild(files int, bytes int64) bool {
	return float64(files)*0.0001+float64(bytes)/(1<<20)*1.2 > 10
}

// scanAutomatic reads directory entries in bounded batches. WalkDir loads
// and sorts a whole directory before its first callback, even for one with
// millions of unrelated files. Only the root ignore file needs content.
func scanAutomatic(ctx context.Context, root *os.Root, maxFiles, maxEntries int, cold bool) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := readInLimit(root, ".gitignore", maxIgnoreBytes)
	if (err != nil && !errors.Is(err, fs.ErrNotExist)) || len(data) > maxIgnoreBytes {
		return nil, ErrAutomaticUnknown
	}
	ignore := parseGitignore(data)
	var files []string
	var bytes int64
	var visited int
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		if depth > maxAutomaticDepth {
			return ErrAutomaticDepth
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := root.OpenFile(dir, os.O_RDONLY|oNonblock, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			batch, readErr := f.ReadDir(128)
			for _, d := range batch {
				if err := ctx.Err(); err != nil {
					return err
				}
				visited++
				if visited > maxEntries {
					return ErrAutomaticEntries
				}
				rel := filepath.Join(dir, d.Name())
				if !d.IsDir() && (!d.Type().IsRegular() || !IsIndexableFile(d.Name())) {
					continue
				}
				if ShouldSkipPath(rel) || ignore.ShouldSkip(rel, d.IsDir()) {
					continue
				}
				if d.IsDir() {
					if err := walk(rel, depth+1); err != nil {
						return err
					}
					continue
				}
				if len(files) >= maxFiles {
					return ErrAutomaticLimit
				}
				info, err := root.Lstat(rel)
				if err != nil {
					return err
				}
				if !info.Mode().IsRegular() || info.Size() < 0 {
					return ErrAutomaticUnknown
				}
				if info.Size() > maxAutomaticBytes-bytes {
					return ErrAutomaticSize
				}
				bytes += info.Size()
				files = append(files, rel)
			}
			if readErr == io.EOF {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	}
	if err := walk(".", 0); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var reason IndexDeferral
		if errors.As(err, &reason) {
			return nil, reason
		}
		return nil, ErrAutomaticUnknown
	}
	if cold && expensiveFirstBuild(len(files), bytes) {
		return nil, ErrAutomaticCost
	}
	sort.Strings(files)
	return files, ctx.Err()
}

// A pending graph has no database connection, lock or project cache
// directory. Session readers check Pending before using query methods.
type pendingIndex struct {
	path string
	root os.FileInfo
}

func (idx *Indexer) Pending() bool { return idx.pending.Load() != nil }

// NewSessionIndexer checks scope before even opening an existing database.
// A slow filesystem call may outlive the timer. The worker can only scan
// metadata, never open the graph or start a writer after the deadline.
func NewSessionIndexer(ctx context.Context, workspace string) (*Indexer, error) {
	return newSessionIndexer(ctx, workspace, scopeTimeout)
}

func newSessionIndexer(ctx context.Context, workspace string, budget time.Duration) (*Indexer, error) {
	real := resolveWorkspace(workspace)
	info, err := pathutil.StatIdentity(real)
	if err != nil {
		return nil, err
	}
	path := IndexPath(workspace)
	if !info.IsDir() || !filepath.IsAbs(path) {
		return nil, fmt.Errorf("invalid project or index path")
	}
	idx := &Indexer{workspace: workspace, realWorkspace: real}
	idx.pending.Store(&pendingIndex{path, info})
	scan, stop := context.WithTimeout(ctx, budget)
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- checkScope(scan, real, path)
	}()
	var scanErr error
	select {
	case <-scan.Done():
		scanErr = scan.Err()
	case scanErr = <-done:
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if scan.Err() != nil {
		scanErr = scan.Err()
	}
	if scanErr != nil {
		var reason IndexDeferral
		if errors.Is(scanErr, context.DeadlineExceeded) {
			reason = ErrAutomaticSlow
		} else if !errors.As(scanErr, &reason) {
			reason = ErrAutomaticUnknown
		}
		idx.DeferAutomatic(reason)
		return idx, nil
	}
	if err := idx.openPending(ctx); err != nil {
		return nil, err
	}
	return idx, nil
}

func checkScope(ctx context.Context, real, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := realroot.Open(real)
	if err != nil {
		return err
	}
	defer root.Close()
	stat, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, err = scanAutomatic(ctx, root, maxAutomaticFiles, maxAutomaticEntries, stat == nil || stat.Size() == 0)
	return err
}

// Called before publication or under buildMu. Publish the store and
// hasher together only after both are ready. Never revive a closed session.
func (idx *Indexer) openPending(ctx context.Context) error {
	if idx.closed {
		return os.ErrClosed
	}
	p := idx.pending.Load()
	if p == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(idx.workspace)
	if err != nil || !os.SameFile(p.root, info) || resolveWorkspace(idx.workspace) != idx.realWorkspace {
		return errors.New("project directory changed, restart Celeste")
	}
	if err := privfs.MkdirAll(filepath.Dir(p.path)); err != nil {
		return err
	}
	opened, err := NewIndexer(idx.workspace, p.path)
	if err != nil {
		return err
	}
	idx.store, idx.hasher = opened.store, opened.hasher
	idx.pending.Store(nil)
	return nil
}
