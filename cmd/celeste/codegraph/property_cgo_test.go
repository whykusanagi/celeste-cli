//go:build cgo

package codegraph

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPythonPropertyAccessors(t *testing.T) {
	idx, _ := buildFixture(t, map[string]string{
		"shapes.py": `class Shape:
    @property
    def name(self): return read_value()
    @name.setter
    def name(self, value): write_value(value)

class Circle(Shape):
    def rename(self): self.name = "circle"

def read_value(): return "test"
def write_value(value): pass
def color(): pass
`,
		"tests/test_shapes.py": `from shapes import Circle

def read(circle): return circle.name
def write(circle): circle.name = "circle"
def update(circle): circle.name += "!"
def unrelated(circle): return circle.color
def test_name_property_and_setter(circle):
    assert circle.name == "circle"
    circle.name = "renamed"
    assert circle.name == "renamed"
`,
	})
	check := func() {
		t.Helper()
		syms, err := idx.store.GetSymbolsByFile("shapes.py")
		require.NoError(t, err)
		lines := map[string]int{}
		for _, sym := range syms {
			if sym.Name == "name" {
				require.Equal(t, "Shape", sym.Scope)
				lines[sym.Decorators] = sym.Line
			}
		}
		require.Equal(t, map[string]int{"property": 3, "name.setter": 5}, lines)
		for op, line := range lines {
			hit, err := idx.LookupSymbol(fmt.Sprintf("Shape.name:%d", line))
			require.NoError(t, err)
			require.Len(t, hit.Symbols, 1)
			require.Equal(t, op, hit.Symbols[0].Decorators)
		}
		rows, err := idx.store.db.Query(`SELECT src.name, src.decorators, dst.name, dst.decorators
			FROM edges e JOIN symbols src ON src.id = e.source_id JOIN symbols dst ON dst.id = e.target_id`)
		require.NoError(t, err)
		defer rows.Close()
		var edges [][4]string
		for rows.Next() {
			var e [4]string
			require.NoError(t, rows.Scan(&e[0], &e[1], &e[2], &e[3]))
			edges = append(edges, e)
		}
		require.NoError(t, rows.Err())
		require.ElementsMatch(t, [][4]string{
			{"name", "property", "read_value", ""},
			{"name", "name.setter", "write_value", ""},
			{"rename", "", "name", "name.setter"},
			{"read", "", "name", "property"},
			{"write", "", "name", "name.setter"},
			{"update", "", "name", "property"},
			{"update", "", "name", "name.setter"},
			{"test_name_property_and_setter", "", "name", "property"},
			{"test_name_property_and_setter", "", "name", "name.setter"},
		}, edges)
	}
	check()
	// Simulate the v5 collision: only the setter survived, and all source
	// content hashes still match. A routine update must restore both rows.
	_, err := idx.store.db.Exec("DELETE FROM symbols WHERE decorators = 'property'")
	require.NoError(t, err)
	require.NoError(t, idx.store.SetMeta(metaGraphVersion, []byte("5")))
	f, err := idx.CheckFreshness(t.Context())
	require.NoError(t, err)
	require.True(t, f.Stale())
	require.NoError(t, idx.Update())
	check()
}

func TestPythonPropertyReceiverScope(t *testing.T) {
	idx, _ := buildFixture(t, map[string]string{
		"other.py": "class Other:\n    @property\n    def name(self): return 'other'\n",
		"base.py":  "class Shape:\n    @property\n    def name(self): return 'shape'\n",
		"child.py": `from base import Shape
class Circle(Shape):
    def show(self): return self.name
def known(): return Circle().name
def ambiguous(item): return item.name
def readonly(item): item.name = "red"
`,
	})
	got := scopedEdgeKeys(t, idx, "child.py")
	require.Equal(t, map[string]bool{
		"Circle.show -> Shape.name": true,
		".known -> .Circle":         true,
		".known -> Shape.name":      true,
	}, got)
}
