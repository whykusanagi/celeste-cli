//go:build lore_integration

package builtin

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLorePrivateEvidence evaluates the registered lookup against an external
// answer key. Keep the corpus, queries and retrieved text out of test logs.
func TestLorePrivateEvidence(t *testing.T) {
	path := os.Getenv("CELESTE_LORE_CASES")
	if !filepath.IsAbs(path) {
		t.Fatal("set CELESTE_LORE_CASES to an absolute path")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal("cannot open the private answer key")
	}
	defer f.Close()
	var cases []struct {
		Query    string
		Evidence string
		Abstain  bool
	}
	dec := json.NewDecoder(io.LimitReader(f, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&cases) != nil || dec.Decode(new(any)) != io.EOF || len(cases) == 0 {
		t.Fatal("expected a JSON array of private test cases")
	}
	workspace, err := os.Getwd()
	if err != nil {
		t.Fatal("workspace unavailable")
	}
	tool := NewPersonaLoreTool(workspace)
	if tool == nil {
		t.Fatal("set CELESTE_PERSONA_LORE_DIR to a private corpus outside the checkout")
	}
	var hits, answerable, withheld, negative, count int
	for i, c := range cases {
		if strings.TrimSpace(c.Query) == "" || c.Abstain == (strings.TrimSpace(c.Evidence) != "") {
			t.Fatalf("case %d requires a query and either evidence or abstain=true", i+1)
		}
		r, err := tool.Execute(t.Context(), map[string]any{"query": c.Query}, nil)
		if err != nil || r.Error || r.Metadata["limited"] != false {
			t.Fatalf("case %d failed or reached a scan limit", i+1)
		}
		n, _ := r.Metadata["documents"].(int)
		if n == 0 || count != 0 && n != count {
			t.Fatalf("case %d had an empty or changing corpus", i+1)
		}
		count = n
		if c.Abstain {
			negative++
			if r.Metadata["returned"] == 0 {
				withheld++
			} else {
				t.Errorf("case %d returned unexpected evidence", i+1)
			}
			continue
		}
		answerable++
		_, body, ok := strings.Cut(r.Content, "\n[1] ")
		first, _, _ := strings.Cut(body, "\n[2] ")
		if ok && strings.Contains(strings.Join(strings.Fields(first), " "), strings.Join(strings.Fields(c.Evidence), " ")) {
			hits++
		} else {
			t.Errorf("case %d lacked expected first-result evidence", i+1)
		}
	}
	if negative == 0 || answerable == 0 {
		t.Error("supply both answerable and no-answer cases")
	}
	t.Logf("documents=%d top_one=%d/%d withheld=%d/%d", count, hits, answerable, withheld, negative)
}
