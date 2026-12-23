// Change impact analysis — maps git diffs to affected symbols and callers.
//
// Given a set of changed files + line ranges from git diff, identifies
// which symbols were directly modified and which callers are transitively
// affected. Produces risk-scored, priority-ordered review guidance.
package codegraph

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/gitsafe"
)

// ChangedRange represents a modified line range in a file.
type ChangedRange struct {
	File      string
	StartLine int
	EndLine   int
}

// ImpactResult holds the blast radius analysis for a set of changes.
type ImpactResult struct {
	// DirectlyChanged are symbols whose line ranges overlap the diff.
	DirectlyChanged []ImpactSymbol `json:"directly_changed"`
	// AffectedCallers are symbols that call the directly changed symbols.
	AffectedCallers []ImpactSymbol `json:"affected_callers"`
	// UncoveredByTests are changed symbols with no test edges.
	UncoveredByTests []string `json:"uncovered_by_tests"`
	// Summary statistics
	Summary ImpactSummary `json:"summary"`
}

// ImpactOrigin identifies the changed hunk that first reached a caller.
type ImpactOrigin struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// ImpactSymbol is a symbol with risk metadata.
type ImpactSymbol struct {
	Qualified string        `json:"qualified,omitempty"`
	Origin    *ImpactOrigin `json:"origin,omitempty"`
	Via       []string      `json:"via,omitempty"`
	Name      string        `json:"name"`
	Kind      SymbolKind    `json:"kind"`
	File      string        `json:"file"`
	Line      int           `json:"line"`
	RiskScore float64       `json:"risk_score"`
}

// ImpactSummary holds aggregate counts.
type ImpactSummary struct {
	FilesChanged    int     `json:"files_changed"`
	SymbolsChanged  int     `json:"symbols_changed"`
	CallersAffected int     `json:"callers_affected"`
	TestGaps        int     `json:"test_gaps"`
	MaxRiskScore    float64 `json:"max_risk_score"`
}

var (
	diffFilePattern = regexp.MustCompile(`^\+\+\+ b/(.+)$`)
	hunkPattern     = regexp.MustCompile(`^@@ .+? \+(\d+)(?:,(\d+))? @@`)
)

// maxImpactDepth bounds the transitive blast radius and its query cost.
const maxImpactDepth = 3

// securityKeywords trigger elevated risk scores.
var securityKeywords = []string{
	"auth", "login", "password", "token", "secret", "key",
	"crypt", "hash", "session", "permission", "credential",
	"oauth", "jwt", "csrf", "xss", "inject", "sanitize",
}

// ParseGitDiffRanges runs git diff and extracts changed line ranges per file.
func ParseGitDiffRanges(workspace string, base string) ([]ChangedRange, error) {
	if base == "" {
		base = "HEAD~1"
	}
	// base is a revision from the model or the user: one that starts with
	// '-' would be read as a git option, so it is refused, and
	// --end-of-options keeps any later change from reopening that.
	if strings.HasPrefix(base, "-") {
		return nil, fmt.Errorf("git diff: base %q is not a revision", base)
	}
	cmd, err := gitsafe.Command(context.Background(), workspace, "diff", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", "--unified=0", "--end-of-options", base, "--")
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	return parseUnifiedDiff(string(out)), nil
}

func parseUnifiedDiff(diff string) []ChangedRange {
	var ranges []ChangedRange
	var currentFile string

	for _, line := range strings.Split(diff, "\n") {
		if m := diffFilePattern.FindStringSubmatch(line); m != nil {
			currentFile = m[1]
			continue
		}
		if m := hunkPattern.FindStringSubmatch(line); m != nil && currentFile != "" {
			start, _ := strconv.Atoi(m[1])
			count := 1
			if m[2] != "" {
				count, _ = strconv.Atoi(m[2])
			}
			end := start + count - 1
			if count == 0 {
				end = start // pure deletion
			}
			ranges = append(ranges, ChangedRange{
				File:      currentFile,
				StartLine: start,
				EndLine:   end,
			})
		}
	}
	return ranges
}

// AnalyzeChanges maps changed line ranges to affected symbols and their callers.
func (idx *Indexer) AnalyzeChanges(base string) (*ImpactResult, error) {
	ranges, err := ParseGitDiffRanges(idx.workspace, base)
	if err != nil {
		return nil, err
	}
	return idx.AnalyzeRanges(ranges)
}

// AnalyzeRanges resolves a captured diff so the UI can link back to its
// original hunks even if the working tree changes during traversal.
func (idx *Indexer) AnalyzeRanges(ranges []ChangedRange) (*ImpactResult, error) {
	if len(ranges) == 0 {
		return &ImpactResult{}, nil
	}

	// Find directly changed symbols
	changedFiles := make(map[string]bool)
	var directlyChanged []ImpactSymbol
	var testGaps []string
	changedIDs := make(map[int64]bool)
	origins := make(map[int64]*ImpactOrigin)
	paths := make(map[int64][]string)
	display := func(s Symbol) string {
		if s.QualName != "" {
			return s.QualName
		}
		return s.Name
	}

	for _, r := range ranges {
		changedFiles[r.File] = true
		symbols := idx.store.SymbolsInLineRange(r.File, r.StartLine, r.EndLine)
		for _, sym := range symbols {
			if changedIDs[sym.ID] {
				continue
			}
			changedIDs[sym.ID] = true
			origins[sym.ID] = &ImpactOrigin{r.File, r.StartLine}
			paths[sym.ID] = []string{display(sym)}
			risk, covered, err := computeRiskScore(sym, idx.store)
			if err != nil {
				return nil, err
			}
			if !covered {
				testGaps = append(testGaps, sym.Name)
			}
			directlyChanged = append(directlyChanged, ImpactSymbol{
				Name:      sym.Name,
				Qualified: sym.QualName,
				Origin:    origins[sym.ID],
				Kind:      sym.Kind,
				File:      sym.File,
				Line:      sym.Line,
				RiskScore: risk,
			})
		}
	}

	// Find callers of changed symbols (blast radius)
	var affectedCallers []ImpactSymbol
	seen := make(map[int64]bool)
	frontier := make([]int64, 0, len(changedIDs))
	for id := range changedIDs {
		frontier = append(frontier, id)
	}
	sort.Slice(frontier, func(i, j int) bool { return frontier[i] < frontier[j] })
	for depth := 0; depth < maxImpactDepth && len(frontier) > 0; depth++ {
		var nextFrontier []int64
		for _, id := range frontier {
			callers, err := idx.store.CallersOfID(id)
			if err != nil {
				return nil, err
			}
			for _, caller := range callers {
				if changedIDs[caller.ID] || seen[caller.ID] {
					continue
				}
				seen[caller.ID] = true
				origins[caller.ID] = origins[id]
				paths[caller.ID] = append([]string{display(caller)}, paths[id]...)
				risk, _, err := computeRiskScore(caller, idx.store)
				if err != nil {
					return nil, err
				}
				affectedCallers = append(affectedCallers, ImpactSymbol{
					Name:      caller.Name,
					Qualified: caller.QualName,
					Origin:    origins[id],
					Via:       paths[id],
					Kind:      caller.Kind,
					File:      caller.File,
					Line:      caller.Line,
					RiskScore: risk,
				})
				nextFrontier = append(nextFrontier, caller.ID)
			}
		}
		frontier = nextFrontier
	}

	// Sort by risk score descending
	sort.Slice(directlyChanged, func(i, j int) bool {
		return directlyChanged[i].RiskScore > directlyChanged[j].RiskScore
	})
	// Stable so equal-risk callers keep BFS order: direct callers before deeper ones.
	sort.SliceStable(affectedCallers, func(i, j int) bool {
		return affectedCallers[i].RiskScore > affectedCallers[j].RiskScore
	})

	var maxRisk float64
	for _, sym := range directlyChanged {
		if sym.RiskScore > maxRisk {
			maxRisk = sym.RiskScore
		}
	}

	return &ImpactResult{
		DirectlyChanged:  directlyChanged,
		AffectedCallers:  affectedCallers,
		UncoveredByTests: testGaps,
		Summary: ImpactSummary{
			FilesChanged:    len(changedFiles),
			SymbolsChanged:  len(directlyChanged),
			CallersAffected: len(affectedCallers),
			TestGaps:        len(testGaps),
			MaxRiskScore:    maxRisk,
		},
	}, nil
}

// computeRiskScore estimates the risk of modifying a symbol.
// Factors: caller count, security keywords, edge density.
func computeRiskScore(sym Symbol, store *Store) (float64, bool, error) {
	// Resolve all three statistics by ID. A test for a same-named symbol
	// in an unrelated package cannot establish coverage here.
	var callerCount, edgeCount int
	var covered bool
	err := store.db.QueryRow(`SELECT
        COUNT(DISTINCT CASE WHEN e.target_id=?1 AND e.kind='calls' THEN e.source_id END),
        COUNT(*),
        COALESCE(MAX(e.target_id=?1 AND e.kind='calls' AND
          (s.file GLOB '*_test.go' OR s.file GLOB '*_test.py' OR s.file GLOB '*_test.rs'
          OR s.file GLOB '*.test.[jt]s' OR s.file GLOB '*.spec.[jt]s')),0)
        FROM edges e JOIN symbols s ON s.id=e.source_id
        WHERE e.target_id=?1 OR e.source_id=?1`, sym.ID).Scan(&callerCount, &edgeCount, &covered)
	if err != nil {
		return 0, false, err
	}
	score := 0.0
	score += min64(float64(callerCount)/20.0, 0.30)

	// Security sensitivity
	nameLower := strings.ToLower(sym.Name)
	for _, kw := range securityKeywords {
		if strings.Contains(nameLower, kw) {
			score += 0.25
			break
		}
	}

	// Test coverage: untested = higher risk
	if !covered {
		score += 0.25
	}

	// Edge count: highly connected = more risk

	score += min64(float64(edgeCount)/30.0, 0.20)

	if score > 1.0 {
		score = 1.0
	}
	return score, covered, nil
}

func min64(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// IndexedSourcesID identifies the indexed source set, independent of
// timestamps or connection-local SQLite counters. It does not certify that
// the working tree or the inferred edges are current.
func (idx *Indexer) IndexedSourcesID() (string, error) {
	rows, err := idx.store.db.Query("SELECT path, COALESCE(content_hash,'') FROM files ORDER BY path")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var path, hash string
		if err := rows.Scan(&path, &hash); err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%d:%s%d:%s", len(path), path, len(hash), hash)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:10], nil
}
