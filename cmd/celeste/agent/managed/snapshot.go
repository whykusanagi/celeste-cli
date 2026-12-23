// Package managed executes parent-driven reviews using the shared model
// loop, but deliberately without starting an interactive tool environment.
package managed

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/permissions"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/builtin"
)

const maxFile = 512000

type snapshot struct {
	modes   map[string]fs.FileMode
	policy  []byte
	files   map[string]string
	names   []string
	digest  string
	skipped int
	checker *permissions.Checker
}

type readPermission struct{}

func (readPermission) ToolName() string   { return "read_file" }
func (readPermission) IsReadOnly() bool   { return true }
func (readPermission) PrimaryArg() string { return "path" }

func excluded(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, ".") || strings.ContainsAny(name, ":\\") || !utf8.ValidString(name) {
		return true
	}
	switch name {
	case "node_modules", "vendor", "target", "dist", "build", "credentials", "credentials.json", "id_rsa", "id_ed25519", "secrets", "secrets.json", "secrets.yaml", "secrets.yml":
		return true
	}
	switch filepath.Ext(name) {
	case ".key", ".pem", ".p12", ".pfx", ".env", ".jks", ".kdbx":
		return true
	}
	return false
}

// Snapshot only regular text files authorized for read_file. list_files and
// search operate on the same immutable bytes, including per-file denies.
// Neither a late symlink nor an instruction in a workspace file can broaden it.
func capture(ctx context.Context, home, ws string) (*snapshot, error) {
	pc, err := permissions.LoadConfig(filepath.Join(home, ".celeste", "permissions.json"))
	if err != nil {
		return nil, err
	}
	checker := permissions.NewChecker(*pc)
	checker.SetWorkspace(ws)
	root, err := realroot.Open(ws)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	before, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	s := &snapshot{checker: checker, files: map[string]string{}}
	s.modes = map[string]fs.FileMode{}
	s.policy, err = json.Marshal(pc)
	if err != nil {
		return nil, err
	}
	s.policy = append(s.policy, '\n')
	total, entries := 0, 0
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		entries++
		if entries > 50000 || len(path) > 4096 {
			return errors.New("too many paths")
		}
		if excluded(d.Name()) || d.Type()&os.ModeSymlink != 0 {
			s.skipped++
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() || info.Size() > maxFile || checker.Check(readPermission{}, map[string]any{"path": path}).Decision != permissions.Allow {
			s.skipped++
			return nil
		}
		total += int(info.Size())
		if total > 64<<20 {
			return errors.New("workspace exceeds review size limit")
		}
		data, err := builtin.ReadSnapshotFile(ws, filepath.FromSlash(path), info.Size())
		if err != nil || int64(len(data)) != info.Size() {
			return errors.New("file changed or unavailable")
		}
		if !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 {
			s.skipped++
			return nil
		}
		s.files[path] = string(data)
		s.names = append(s.names, path)
		s.modes[path] = info.Mode()
		return nil
	})
	if err != nil {
		return nil, err
	}
	after, err := os.Stat(ws)
	if err != nil || !os.SameFile(before, after) {
		return nil, errors.New("workspace changed")
	}
	sort.Strings(s.names)
	s.digest = s.rehash("", "")
	return s, nil
}

// Reuse the reviewed schemas. A managed tool cannot fall back to disk.
type viewTool struct {
	tools.Tool
	s *snapshot
}

func (s *snapshot) registry() *tools.Registry {
	r := tools.NewRegistry()
	r.SetPermissionChecker(s.checker)
	for _, t := range []tools.Tool{builtin.NewReadFileTool(""), builtin.NewListFilesTool(""), builtin.NewSearchTool("")} {
		r.RegisterWithModes(viewTool{t, s}, tools.ModeAgent)
	}
	return r
}

func number(in map[string]any, name string, def int) int {
	if n, ok := in[name].(float64); ok && n > 0 && n <= 1<<30 {
		return int(n)
	}
	return def
}

func (v viewTool) Execute(ctx context.Context, in map[string]any, _ chan<- tools.ProgressEvent) (tools.ToolResult, error) {
	bad := tools.ToolResult{Error: true, Content: "Path or argument unavailable in this review snapshot"}
	path, _ := in["path"].(string)
	path = filepath.ToSlash(filepath.Clean(path))
	if !fs.ValidPath(path) || strings.ContainsAny(path, ":\\") {
		return bad, nil
	}
	var out strings.Builder
	const limit = 48 << 10
	write := func(line string) bool {
		if len(line)+out.Len() > limit {
			out.WriteString("\n[truncated]")
			return false
		}
		out.WriteString(line)
		return true
	}
	if v.Name() == "read_file" {
		data, ok := v.s.files[path]
		if !ok {
			return bad, nil
		}
		start, end := number(in, "start_line", 1), number(in, "end_line", 1<<30)
		if start > end {
			return bad, nil
		}
		n := 0
		for line := range strings.SplitSeq(data, "\n") {
			n++
			if n > end {
				break
			}
			if n >= start && !write(fmt.Sprintf("%d\t%s\n", n, line)) {
				break
			}
		}
		return tools.ToolResult{Content: out.String()}, nil
	}
	pattern, _ := in["pattern"].(string)
	sensitive, _ := in["case_sensitive"].(bool)
	recursive, _ := in["recursive"].(bool)
	if !sensitive {
		pattern = strings.ToLower(pattern)
	}
	if v.Name() == "search" && pattern == "" {
		return bad, nil
	}
	prefix := ""
	if path != "." {
		prefix = path + "/"
	}
	remaining := min(1000, number(in, "max_results", 100))
	if v.Name() == "list_files" {
		remaining = min(1000, number(in, "max_entries", 200))
	}
	prev := ""
files:
	for _, name := range v.s.names {
		if err := ctx.Err(); err != nil {
			return tools.ToolResult{}, err
		}
		if !strings.HasPrefix(name, prefix) && (v.Name() != "search" || name != path) {
			continue
		}
		if v.Name() == "list_files" {
			if !recursive {
				if part, _, ok := strings.Cut(strings.TrimPrefix(name, prefix), "/"); ok {
					name = prefix + part + "/"
				}
			}
			if prev == name {
				continue
			}
			prev = name
			if !write(name + "\n") {
				break
			}
			remaining--
			if remaining == 0 {
				break
			}
			continue
		}
		n := 0
		for line := range strings.SplitSeq(v.s.files[name], "\n") {
			n++
			target := line
			if !sensitive {
				target = strings.ToLower(target)
			}
			if !strings.Contains(target, pattern) {
				continue
			}
			if !write(fmt.Sprintf("%s:%d:%s\n", name, n, line)) {
				break files
			}
			remaining--
			if remaining == 0 {
				break files
			}
		}
	}
	return tools.ToolResult{Content: out.String()}, nil
}

func (s *snapshot) rehash(target, postimage string) string {
	digest := sha256.New()
	digest.Write(s.policy)
	for _, path := range s.names {
		content := s.files[path]
		if path == target {
			content = postimage
		}
		fmt.Fprintf(digest, "%q %o %x\n", path, s.modes[path], sha256.Sum256([]byte(content)))
	}
	return fmt.Sprintf("%x", digest.Sum(nil))
}
