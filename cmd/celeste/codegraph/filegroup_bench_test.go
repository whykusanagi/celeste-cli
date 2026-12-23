package codegraph

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkIndexFileGroup(b *testing.B) {
	d := b.TempDir()
	store, err := NewStore(filepath.Join(d, "symbols.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	idx := NewIndexerWithStore(store, d)
	var content strings.Builder
	var syms []Symbol
	for i := 0; i < 80; i++ {
		name := fmt.Sprintf("fetchReport%d", i)
		fmt.Fprintf(&content, "function %s(input) { return normalize(input) + %d }\n", name, i)
		syms = append(syms, Symbol{Name: name, Kind: SymbolFunction, Line: i + 1})
	}
	if err := os.WriteFile(filepath.Join(d, "app.js"), []byte(content.String()), 0600); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if err := idx.storeFile("app.js", "javascript", "", syms); err != nil {
			b.Fatal(err)
		}
	}
}
