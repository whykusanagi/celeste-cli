package builtin

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
)

func TestCodeSymbolsGroups(t *testing.T) {
	idx, err := codegraph.NewIndexer(t.TempDir(), filepath.Join(t.TempDir(), "cg.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })
	for i, kind := range []codegraph.SymbolKind{codegraph.SymbolImport, codegraph.SymbolClass, codegraph.SymbolFunction, "trait", "enum"} {
		if _, err := idx.Store().UpsertSymbol(codegraph.Symbol{
			Name: "example", File: "sample.py", Kind: kind, Line: i + 1, Signature: "example",
		}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := NewCodeSymbolsTool(idx).Execute(t.Context(), map[string]any{"file": "sample.py"}, nil)
	if err != nil || result.Error {
		t.Fatalf("%v %s", err, result.Content)
	}
	text := result.Content
	for _, want := range []string{"Functions", "Classes", "Imports", "Enums", "Traits"} {
		var ok bool
		_, text, ok = strings.Cut(text, "### "+want+" (1)")
		if !ok {
			t.Fatalf("expected ordered group %s in %s", want, result.Content)
		}
	}
}
