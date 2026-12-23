package codegraph

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGraphExplorerUsesIDsAndOnlyCallEdges(t *testing.T) {
	dir := t.TempDir()
	idx, err := NewIndexer(dir, filepath.Join(t.TempDir(), "graph.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = idx.Close() })
	s := idx.Store()
	ctx := context.Background()
	add := func(file, name string) int64 {
		require.NoError(t, s.UpsertFile(FileRecord{Path: file, Language: "go", Resolution: GoResolutionTyped}))
		id, err := s.UpsertSymbol(Symbol{File: file, Name: name, Kind: SymbolFunction, Line: 1})
		require.NoError(t, err)
		return id
	}
	a := add("a.go", "Open")
	b := add("b.go", "Open")
	c := add("c.go", "Call")
	test := add("c_test.go", "TestOpen")
	require.NoError(t, s.AddEdge(c, a, EdgeCalls))
	require.NoError(t, s.AddEdge(test, a, EdgeCalls))
	require.NoError(t, s.AddEdge(c, b, EdgeReferences))
	require.NoError(t, s.AddEdge(a, c, EdgeCalls))
	rows, err := s.FileSummaries(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	require.Equal(t, 2, rows[0].In)
	require.Equal(t, 1, rows[0].Out)
	require.Equal(t, 1, rows[0].Kinds["function"])
	for _, id := range []int64{0, a} {
		links, err := s.Calls(ctx, "a.go", id)
		require.NoError(t, err)
		require.Len(t, links, 3)
		require.True(t, links[0].Incoming)
		require.True(t, links[1].Test)
		require.False(t, links[2].Incoming)
	}
	links, err := s.Calls(ctx, "b.go", b)
	require.NoError(t, err)
	require.Empty(t, links)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.FileSummaries(canceled)
	require.ErrorIs(t, err, context.Canceled)
	data := []byte("package p\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), data, 0600))
	lines, err := idx.SourceLines("a.go", contentHash(data))
	require.NoError(t, err)
	require.Equal(t, "package p", lines[0])
	_, err = idx.SourceLines("a.go", "old")
	require.ErrorContains(t, err, "changed")
	_, err = idx.SourceLines("../a.go", contentHash(data))
	require.Error(t, err)
}

func TestStableSearchTies(t *testing.T) {
	body := []byte("func Example() { " + strings.Join(strings.Fields("alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa quebec romeo sierra tango uniform victor whiskey xray yankee zulu"), " ") + " }")
	sym := Symbol{Line: 1, Name: "Example"}
	want := ShinglesForSymbol(sym, body, "go")
	for range 100 {
		require.Equal(t, want, ShinglesForSymbol(sym, body, "go"))
	}
}

func TestSearchWriteFailureRollsBack(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "index.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	id, err := s.UpsertSymbol(Symbol{Name: "open", File: "a.go", Kind: SymbolFunction})
	require.NoError(t, err)
	require.NoError(t, s.UpsertSymbolTokens(id, []string{"before"}))
	require.NoError(t, s.UpsertLSHBands(id, []uint64{1, 2}))
	_, err = s.RebuildTokenStats()
	require.NoError(t, err)
	for _, table := range []string{"symbol_tokens", "lsh_bands", "token_stats"} {
		_, err = s.db.Exec("CREATE TRIGGER fail_" + table + " BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(ABORT,'write failed'); END")
		require.NoError(t, err)
	}
	require.Error(t, s.UpsertSymbolTokens(id, []string{"after"}))
	require.Error(t, s.UpsertLSHBands(id, []uint64{5, 6}))
	_, err = s.RebuildTokenStats()
	require.Error(t, err)
	tokens, _, err := s.GetSymbolTokens(id)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"before": 1}, tokens)
	var n int
	require.NoError(t, s.db.QueryRow("SELECT count(*) FROM lsh_bands WHERE band_hash IN (1,2)").Scan(&n))
	require.Equal(t, 2, n)
	require.NoError(t, s.db.QueryRow("SELECT df FROM token_stats WHERE token='before'").Scan(&n))
	require.Equal(t, 1, n)
	require.NoError(t, s.UpsertSymbolTokens(id, nil))
	require.NoError(t, s.UpsertLSHBands(id, nil))
	require.NoError(t, s.db.QueryRow("SELECT (SELECT COUNT(*) FROM symbol_tokens)+(SELECT COUNT(*) FROM lsh_bands)").Scan(&n))
	require.Zero(t, n)
}

func TestStoreFailureDoesNotStampFile(t *testing.T) {
	ws := t.TempDir()
	idx, err := NewIndexer(ws, filepath.Join(t.TempDir(), "g.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = idx.Close() })
	require.NoError(t, os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module example.org/demo/v2\n\ngo 1.22\n"), 0600))
	require.Equal(t, "demo", idx.ProjectName())
	require.NoError(t, os.WriteFile(filepath.Join(ws, "a.go"), []byte("package demo\nfunc WriteData() {}\n"), 0600))
	_, err = idx.Store().db.Exec("CREATE TRIGGER fail_write BEFORE INSERT ON lsh_bands BEGIN SELECT RAISE(ABORT,'write failed'); END")
	require.NoError(t, err)
	require.ErrorContains(t, idx.Build(), "write failed")
	files, err := idx.Store().GetAllFiles()
	require.NoError(t, err)
	require.Empty(t, files)
	_, err = idx.Store().db.Exec("DROP TRIGGER fail_write")
	require.NoError(t, err)
	require.NoError(t, idx.Update())
	files, err = idx.Store().GetAllFiles()
	require.NoError(t, err)
	require.Len(t, files, 1)
}

func TestFileGroupRollbackAtLastWrite(t *testing.T) {
	ws := t.TempDir()
	s := newTestStore(t)
	defer s.Close()
	idx := NewIndexerWithStore(s, ws)
	path := filepath.Join(ws, "task.js")
	require.NoError(t, os.WriteFile(path, []byte("function prior(value) { return value; }\n"), 0600))
	symbols := []Symbol{{Name: "prior", Kind: SymbolFunction, Line: 1}}
	require.NoError(t, idx.storeFile("task.js", "javascript", "", symbols))
	before, err := s.GetSymbolsByFile("task.js")
	require.NoError(t, err)
	require.Len(t, before, 1)
	files, err := s.GetAllFiles()
	require.NoError(t, err)
	old, err := s.GetMinHash(before[0].ID)
	require.NoError(t, err)
	tokens, _, err := s.GetSymbolTokens(before[0].ID)
	require.NoError(t, err)
	_, err = s.db.Exec("CREATE TRIGGER fail_file BEFORE INSERT ON files BEGIN SELECT RAISE(ABORT,'last write'); END")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("function prior(arg) { return arg.newName; }\nfunction extra() {}\n"), 0600))
	symbols[0].Signature = "changed"
	symbols = append(symbols, Symbol{Name: "extra", Kind: SymbolFunction, Line: 2})
	require.Error(t, idx.storeFile("task.js", "javascript", "", symbols))
	after, err := s.GetSymbolsByFile("task.js")
	require.NoError(t, err)
	require.Equal(t, before, after)
	got, err := s.GetMinHash(before[0].ID)
	require.NoError(t, err)
	require.Equal(t, old, got)
	now, _, err := s.GetSymbolTokens(before[0].ID)
	require.NoError(t, err)
	require.Equal(t, tokens, now)
	latest, err := s.GetAllFiles()
	require.NoError(t, err)
	require.Equal(t, files, latest)
}
