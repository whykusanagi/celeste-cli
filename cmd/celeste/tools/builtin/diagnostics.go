package builtin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/grimoire"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/pathutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/proctree"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/sandbox"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/textutil"
)

// Only the caller may bind a server and approve a workspace. Project files
// and model-selected arguments cannot nominate an executable or change flags.
type diagnostics struct {
	TimeoutMS  int      `json:"timeout_ms,omitempty"`
	Workspace  string   `json:"workspace"`
	Go         []string `json:"go"`
	TypeScript []string `json:"typescript"`
	policy     *sandbox.Policy
	pinned     os.FileInfo
}

func configuredDiagnostics(ws string, policy *sandbox.Policy) *diagnostics {
	raw := os.Getenv("CELESTE_LSP")
	if raw == "" || len(raw) > 16384 {
		return nil
	}
	d := &diagnostics{policy: policy}
	if json.Unmarshal([]byte(raw), d) != nil || !filepath.IsAbs(d.Workspace) {
		return nil
	}
	dir, err := filepath.EvalSymlinks(ws)
	if err != nil {
		return nil
	}
	path, err := filepath.EvalSymlinks(d.Workspace)
	if err != nil || !pathEqual(dir, path) {
		return nil
	}
	d.Workspace = dir
	d.pinned, err = pathutil.StatIdentity(dir)
	if err != nil {
		return nil
	}
	return d
}

func readDocument(workspace, path string) []byte {
	root, rel, err := workspaceRoot(workspace, path)
	if err != nil {
		return nil
	}
	defer root.Close()
	f, err := grimoire.OpenRegularIn(root, rel)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || hardLinked(path, st) {
		return nil
	}
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) {
		return nil
	}
	return data
}

// All files affected by a single edit share one bounded deadline.
// Validate milliseconds before converting to avoid duration overflow.
func (d *diagnostics) timeout() time.Duration {
	if d.TimeoutMS <= 0 {
		return 2 * time.Second
	}
	return time.Duration(min(d.TimeoutMS, 5000)) * time.Millisecond
}

func (d *diagnostics) after(ctx context.Context, result map[string]any, paths ...string) {
	if d == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, d.timeout())
	defer cancel()
	var lines []string
	for _, path := range paths {
		if ctx.Err() != nil {
			break
		}
		var lang string
		var cmd []string
		switch filepath.Ext(path) {
		case ".go":
			lang, cmd = "go", d.Go
		case ".ts":
			lang, cmd = "typescript", d.TypeScript
		case ".tsx":
			lang, cmd = "typescriptreact", d.TypeScript
		default:
			continue
		}
		if len(cmd) == 0 || !filepath.IsAbs(cmd[0]) {
			continue
		}
		bin, err := filepath.EvalSymlinks(cmd[0])
		if err != nil {
			continue
		}
		if local, err := filepath.Rel(d.Workspace, bin); err == nil && filepath.IsLocal(local) {
			continue
		}
		if st, err := os.Stat(d.Workspace); err != nil || !os.SameFile(st, d.pinned) {
			continue
		}
		argv := append([]string{bin}, cmd[1:]...)
		if d.policy != nil && d.policy.Enabled {
			wrapped, kind := sandbox.WrapArgv(*d.policy, argv)
			if kind == "" {
				continue
			}
			argv = wrapped
		}
		doc := readDocument(d.Workspace, path)
		if doc == nil {
			continue
		}
		reported := runLSP(ctx, d.Workspace, argv, path, lang, doc)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// A timeout can follow useful findings on an earlier file.
			// Preserve those findings and mark the observation incomplete.
			result["lsp_status"] = "timeout"
			break
		}
		if len(reported) == 0 || ctx.Err() != nil || !bytes.Equal(doc, readDocument(d.Workspace, path)) {
			continue
		}
		rel, _ := filepath.Rel(d.Workspace, path)
		for _, item := range reported {
			if len(lines) >= 5 {
				break
			}
			if item.Range.Start.Line < 0 || item.Range.Start.Character < 0 || item.Message == "" {
				continue
			}
			line := fmt.Sprintf("%s:%d:%d %s", termsafe.Line(rel), item.Range.Start.Line+1, item.Range.Start.Character+1, termsafe.Line(item.Message))
			lines = append(lines, textutil.CutBytes(line, 400))
		}
	}
	if len(lines) > 0 {
		result["lsp_diagnostics"] = lines
	}
}

func documentURI(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}

type diagnostic struct {
	Message string
	Range   struct{ Start struct{ Line, Character int } }
}

type serverMessage struct {
	ID     json.RawMessage
	Method string
	Result json.RawMessage
	Params struct {
		TextDocument struct{ URI string }
		URI          string
		Version      json.RawMessage
		Diagnostics  []diagnostic
	}
}

func readLSP(r *bufio.Reader) (serverMessage, error) {
	var msg serverMessage
	n := 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return msg, err
		}
		if line == "\r\n" {
			break
		}
		key, value, _ := strings.Cut(line, ":")
		if strings.EqualFold(key, "Content-Length") {
			n, _ = strconv.Atoi(strings.TrimSpace(value))
		}
	}
	if n <= 0 || n > 512<<10 {
		return msg, errors.New("invalid LSP content length")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return msg, err
	}
	err := json.Unmarshal(data, &msg)
	return msg, err
}

type rpcObject = map[string]any

func sendLSP(w io.Writer, m rpcObject) error {
	m["jsonrpc"] = "2.0"
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(data), data)
	return err
}

// One private process per observation. Do not service edits, execute commands
// or answer server requests with the user's settings. Absent diagnostics
// do not establish success.
func runLSP(ctx context.Context, workspace string, argv []string, path, lang string, doc []byte) []diagnostic {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = workspace
	cmd.Env = []string{"GOPROXY=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off"}
	for _, name := range []string{"HOME", "PATH", "SystemRoot", "USERPROFILE", "LOCALAPPDATA", "TEMP", "TMP", "TMPDIR", "GOCACHE", "GOPATH", "GOROOT", "GOMODCACHE"} {
		if value := os.Getenv(name); value != "" {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil
	}
	defer out.Close()
	if proctree.StartSession(cmd) != nil {
		return nil
	}
	defer func() { _ = proctree.Kill(cmd); _ = cmd.Wait(); proctree.Release(cmd) }()
	// Bound the pipes even if a misbehaving descendant holds an inherited fd.
	stop := context.AfterFunc(ctx, func() { _ = out.Close(); _ = in.Close() })
	defer stop()
	reader := bufio.NewReader(io.LimitReader(out, 1<<20))
	uri := documentURI(path)
	caps := rpcObject{"textDocument": rpcObject{"publishDiagnostics": rpcObject{"versionSupport": true}}}
	if sendLSP(in, rpcObject{"id": 1, "method": "initialize", "params": rpcObject{"processId": os.Getpid(), "rootUri": documentURI(workspace), "capabilities": caps}}) != nil {
		return nil
	}
	opened := false
	for ctx.Err() == nil {
		msg, err := readLSP(reader)
		if err != nil {
			return nil
		}
		switch {
		case msg.Method != "" && len(msg.ID) > 0:
			if sendLSP(in, rpcObject{"id": msg.ID, "error": rpcObject{"code": -32601, "message": "unsupported request"}}) != nil {
				return nil
			}
		case !opened && string(msg.ID) == "1":
			if len(msg.Result) == 0 || sendLSP(in, rpcObject{"method": "initialized", "params": rpcObject{}}) != nil {
				return nil
			}
			file := rpcObject{"uri": uri, "languageId": lang, "version": 1, "text": string(doc)}
			if sendLSP(in, rpcObject{"method": "textDocument/didOpen", "params": rpcObject{"textDocument": file}}) != nil {
				return nil
			}
			opened = true
		case opened && msg.Method == "textDocument/publishDiagnostics" && msg.Params.URI == uri:
			// typescript-language-server publishes without a version and sends
			// a string version on its unrelated $/typescriptVersion notification.
			// Accept an omitted version only for this single-open TS process.
			// after also checks the on-disk contents before reporting anything.
			version := msg.Params.Version
			ts := lang == "typescript" || lang == "typescriptreact"
			if string(version) == "1" || (ts && len(version) == 0) {
				if ts && len(msg.Params.Diagnostics) == 0 {
					// An empty syntax report can precede the semantic results.
					continue
				}
				return msg.Params.Diagnostics
			}
		}
	}
	return nil
}
