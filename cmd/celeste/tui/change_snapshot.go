package tui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/gitsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

type changeSnapshot struct {
	id           string
	rows         []string
	ranges       []codegraph.ChangedRange
	files, hunks []int
	targets      map[codegraph.ImpactOrigin]int
}

type fileDelta struct {
	path               string
	plus, minus, first int
}

var unifiedHeader = regexp.MustCompile("^@@ -([0-9]+)(?:,[0-9]+)? [+]([0-9]+)(?:,([0-9]+))? @@")

// Parse only header positions. A source line starting with "++ b/" can
// otherwise redirect the following hunk to a different file.
func parseChangeSnapshot(raw []byte, cut bool, ownership func(string) string) *changeSnapshot {
	s := &changeSnapshot{id: fmt.Sprintf("%x", sha256.Sum256(raw))[:10], targets: map[codegraph.ImpactOrigin]int{}}
	if len(raw) == 0 {
		s.rows = []string{"No tracked changes against HEAD"}
		return s
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) > 3000 {
		lines = lines[:3000]
		cut = true
	}
	var files []fileDelta
	var oldLine, newLine int
	var inHunk bool
	for _, rawLine := range lines {
		line := termsafe.Line(rawLine)
		if strings.HasPrefix(line, "diff --git ") {
			files = append(files, fileDelta{first: len(s.rows), path: "(metadata)"})
			inHunk = false
		}
		if len(files) == 0 {
			continue
		}
		f := &files[len(files)-1]
		switch {
		case !inHunk && (strings.HasPrefix(rawLine, "+++ ") || strings.HasPrefix(rawLine, "--- ")):
			path := strings.TrimSuffix(rawLine[4:], "\t")
			if strings.HasPrefix(path, "\"") {
				if decoded, err := strconv.Unquote(path); err == nil {
					path = decoded
				}
			}
			if strings.HasPrefix(path, "b/") || strings.HasPrefix(path, "a/") {
				f.path = path[2:]
			}
		case strings.HasPrefix(line, "@@ "):
			match := unifiedHeader.FindStringSubmatch(line)
			if len(match) > 0 {
				inHunk = true
				oldLine, _ = strconv.Atoi(match[1])
				newLine, _ = strconv.Atoi(match[2])
				n := 1
				if match[3] != "" {
					n, _ = strconv.Atoi(match[3])
				}
				if f.plus+f.minus == 0 {
					f.first = len(s.rows)
				}
				s.hunks = append(s.hunks, len(s.rows))
				s.targets[codegraph.ImpactOrigin{File: f.path, Line: newLine}] = len(s.rows)
				s.ranges = append(s.ranges, codegraph.ChangedRange{File: f.path, StartLine: newLine, EndLine: newLine + max(0, n-1)})
			}
		case inHunk && strings.HasPrefix(line, "+"):
			line = fmt.Sprintf("+%s   · L%d", line[1:], newLine)
			newLine++
			f.plus++
		case inHunk && strings.HasPrefix(line, "-"):
			line = fmt.Sprintf("-%s   · L%d", line[1:], oldLine)
			oldLine++
			f.minus++
		}
		s.rows = append(s.rows, line)
	}
	header := []string{}
	for _, f := range files {
		owner := "unknown"
		if ownership != nil {
			owner = ownership(f.path)
		}
		header = append(header, fmt.Sprintf("▸ %s  +%d −%d  · %s", termsafe.Line(f.path), f.plus, f.minus, owner))
		s.files = append(s.files, len(files)+f.first)
	}
	for i := range s.hunks {
		s.hunks[i] += len(header)
	}
	for k := range s.targets {
		s.targets[k] += len(header)
	}
	s.rows = append(header, s.rows...)
	if cut {
		s.id += "…"
		s.rows = append(s.rows, "… preview truncated · use git diff HEAD for full changes")
		s.ranges = nil
	}
	if len(s.rows) == 0 {
		s.rows = []string{"No readable hunks"}
	}
	return s
}

// A matching postimage proves only this file. Pre-existing edits are
// distinguishable when the run preimage differs from the HEAD blob.
func changeOwner(ctx context.Context, ws string, op *runOperation, path string) string {
	if op == nil || op.Path != path || op.State != "confirmed" {
		return "unknown"
	}
	root, err := os.OpenRoot(ws)
	if err != nil {
		return "unknown"
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return "unknown"
	}
	f, err := root.Open(path)
	if err != nil {
		return "unknown"
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != op.Postimage {
		return "changed since run"
	}
	cmd, err := gitsafe.Command(ctx, ws, "cat-file", "blob", "HEAD:"+path)
	if err != nil {
		return "run postimage · base unknown"
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "run postimage · base unknown"
	}
	base, err := io.ReadAll(io.LimitReader(pipe, (8<<20)+1))
	_ = pipe.Close()
	if wait := cmd.Wait(); wait != nil || err != nil || len(base) > 8<<20 {
		return "run postimage · base unknown"
	}
	if fmt.Sprintf("%x", sha256.Sum256(base)) != op.Preimage {
		return "run postimage · preimage differs from HEAD"
	}
	return "run postimage · preimage matches HEAD"
}

func (p *changePane) jump(row int) {
	if row < 0 || row >= len(p.lines) {
		return
	}
	p.offset = row
	p.cursor = row
}
