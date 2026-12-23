package builtin

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

func TestLSPProcess(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "--" {
		t.Skip("helper")
	}
	mode := os.Args[len(os.Args)-1]
	if mode == "crash" {
		os.Exit(2)
	}
	if mode == "slow" {
		time.Sleep(20 * time.Second)
		os.Exit(0)
	}
	r := bufio.NewReader(os.Stdin)
	m, err := readLSP(r)
	require.NoError(t, err)
	require.Equal(t, "initialize", m.Method)
	require.NoError(t, sendLSP(os.Stdout, rpcObject{"id": 1, "result": rpcObject{"capabilities": rpcObject{}}}))
	m, err = readLSP(r)
	require.NoError(t, err)
	require.Equal(t, "initialized", m.Method)
	m, err = readLSP(r)
	require.NoError(t, err)
	require.Equal(t, "textDocument/didOpen", m.Method)
	uri := m.Params.TextDocument.URI
	if mode == "ts" {
		require.NoError(t, sendLSP(os.Stdout, rpcObject{"method": "$/typescriptVersion", "params": rpcObject{"version": "5.9.3"}}))
		for _, v := range []any{0, 2, "1", nil} {
			require.NoError(t, sendLSP(os.Stdout, rpcObject{"method": "textDocument/publishDiagnostics", "params": rpcObject{"uri": uri, "version": v, "diagnostics": []rpcObject{{"message": "stale"}}}}))
		}
		for _, target := range []string{uri + "other", uri} {
			require.NoError(t, sendLSP(os.Stdout, rpcObject{"method": "textDocument/publishDiagnostics", "params": rpcObject{"uri": target, "diagnostics": []rpcObject{}}}))
			require.NoError(t, sendLSP(os.Stdout, rpcObject{"method": "textDocument/publishDiagnostics", "params": rpcObject{"uri": target, "diagnostics": []rpcObject{{"message": "error in " + target}}}}))
		}
		os.Exit(0)
	}
	emit := func(target string, version int, message string) {
		require.NoError(t, sendLSP(os.Stdout, rpcObject{"method": "textDocument/publishDiagnostics", "params": rpcObject{"uri": target, "version": version, "diagnostics": []rpcObject{{"message": message, "range": rpcObject{"start": rpcObject{"line": 5, "character": 2}}}}}}))
	}
	emit(uri+"other", 1, "unrelated")
	emit(uri, 0, "stale")
	if mode == "changed" {
		require.NoError(t, os.WriteFile("x.go", []byte("user change"), 0600))
	}
	emit(uri, 1, "missing name"+strings.Repeat("x", 5000))
	os.Exit(0)
}

func diagnosticRegistry(t *testing.T, ws string, cmd []string) *tools.Registry {
	t.Helper()
	// The instrumented helper re-execs this entire test binary for each
	// document. Give protocol assertions the maximum startup budget under
	// -race. TestLSPTimeoutBudget checks the production deadline separately.
	raw, err := json.Marshal(diagnostics{Workspace: ws, Go: cmd, TypeScript: cmd, TimeoutMS: 5000})
	require.NoError(t, err)
	t.Setenv("CELESTE_LSP", string(raw))
	reg := tools.NewRegistry()
	RegisterAll(reg, ws, nil, nil, nil, nil)
	return reg
}

func TestLSPAfterEdits(t *testing.T) {
	ws := t.TempDir()
	bin, err := os.Executable()
	require.NoError(t, err)
	r := diagnosticRegistry(t, ws, []string{bin, "-test.run=^TestLSPProcess$", "--", "valid"})
	for _, tc := range []struct {
		name   string
		params rpcObject
	}{
		{"write_file", rpcObject{"path": "x.go", "content": "package p\n"}},
		{"patch_file", rpcObject{"path": "x.go", "old_string": "package p", "new_string": "package something"}},
		{"splice_file", rpcObject{"op": "copy", "source": "x.go", "dest": "target.ts", "start_line": 1, "end_line": 1}},
	} {
		tool, ok := r.Get(tc.name)
		require.True(t, ok)
		out, err := tool.Execute(context.Background(), tc.params, nil)
		require.NoError(t, err)
		require.False(t, out.Error, out.Content)
		require.Contains(t, out.Content, "lsp_diagnostics")
		require.Contains(t, out.Content, ":6:3 missing name")
		require.NotContains(t, out.Content, "stale")
		require.NotContains(t, out.Content, "unrelated")
		require.Less(t, len(out.Content), 2048)
	}
}

func TestLSPFailureIsAdvisory(t *testing.T) {
	bin, err := os.Executable()
	require.NoError(t, err)
	for _, mode := range []string{"crash", "missing", "slow", "changed"} {
		t.Run(mode, func(t *testing.T) {
			ws := t.TempDir()
			argv := []string{bin, "-test.run=^TestLSPProcess$", "--", mode}
			if mode == "missing" {
				argv[0] += ".missing"
			}
			reg := diagnosticRegistry(t, ws, argv)
			tool, _ := reg.Get("write_file")
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			start := time.Now()
			out, err := tool.Execute(ctx, rpcObject{"path": "x.go", "content": "package p\n"}, nil)
			require.NoError(t, err)
			require.False(t, out.Error)
			require.NotContains(t, out.Content, "lsp_diagnostics")
			require.Less(t, time.Since(start), 4*time.Second)
		})
	}
}

func TestLSPGoplsOptIn(t *testing.T) {
	bin := os.Getenv("CELESTE_TEST_GOPLS")
	if bin == "" {
		t.Skip("set CELESTE_TEST_GOPLS to an absolute path for a real local server")
	}
	ws := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module example.org/test\n\ngo 1.26\n"), 0600))
	tool, _ := diagnosticRegistry(t, ws, []string{bin}).Get("write_file")
	out, err := tool.Execute(context.Background(), rpcObject{"path": "x.go", "content": "package p\nvar x = missingName\n"}, nil)
	require.NoError(t, err)
	require.Contains(t, out.Content, "missingName")
}

func TestLSPTypeScriptNotifications(t *testing.T) {
	bin, err := os.Executable()
	require.NoError(t, err)
	ws := t.TempDir()
	tool, _ := diagnosticRegistry(t, ws, []string{bin, "-test.run=^TestLSPProcess$", "--", "ts"}).Get("write_file")
	for _, path := range []string{"x.ts", "x.tsx", "x.go"} {
		out, err := tool.Execute(context.Background(), rpcObject{"path": path, "content": "// test"}, nil)
		require.NoError(t, err)
		require.False(t, out.Error)
		if path == "x.go" {
			require.NotContains(t, out.Content, "lsp_diagnostics")
		} else {
			require.Contains(t, out.Content, "error in file:")
			require.NotContains(t, out.Content, "other")
			require.NotContains(t, out.Content, "stale")
		}
	}
}

func TestLSPTypeScriptOptIn(t *testing.T) {
	bin := os.Getenv("CELESTE_TEST_TYPESCRIPT_LSP")
	if bin == "" {
		t.Skip("set CELESTE_TEST_TYPESCRIPT_LSP to an absolute path for a real local server")
	}
	ws := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(ws, "tsconfig.json"), []byte(`{"compilerOptions":{"lib":["ES5"],"types":[]}}`), 0600))
	tool, _ := diagnosticRegistry(t, ws, []string{bin, "--stdio"}).Get("write_file")
	out, err := tool.Execute(context.Background(), rpcObject{"path": "x.ts", "content": "export const count: number = 'bad';\n"}, nil)
	require.NoError(t, err)
	require.Contains(t, out.Content, "x.ts:1:14")
	require.Contains(t, out.Content, "not assignable")
}

func TestLSPTimeoutBudget(t *testing.T) {
	for _, tc := range []struct {
		ms   int
		want time.Duration
	}{
		{-1, 2 * time.Second}, {0, 2 * time.Second}, {4000, 4 * time.Second}, {5001, 5 * time.Second}, {int(^uint(0) >> 1), 5 * time.Second},
	} {
		require.Equal(t, tc.want, (&diagnostics{TimeoutMS: tc.ms}).timeout())
	}
	ws := t.TempDir()
	bin, err := os.Executable()
	require.NoError(t, err)
	raw, err := json.Marshal(diagnostics{Workspace: ws, TypeScript: []string{bin, "-test.run=^TestLSPProcess$", "--", "slow"}, TimeoutMS: 100})
	require.NoError(t, err)
	t.Setenv("CELESTE_LSP", string(raw))
	reg := tools.NewRegistry()
	RegisterAll(reg, ws, nil, nil, nil, nil)
	tool, _ := reg.Get("write_file")
	out, err := tool.Execute(t.Context(), rpcObject{"path": "test.ts", "content": "const n = 1"}, nil)
	require.NoError(t, err)
	require.False(t, out.Error)
	require.Contains(t, out.Content, `"lsp_status":"timeout"`)
	require.NotContains(t, out.Content, "lsp_diagnostics")
	data, err := os.ReadFile(filepath.Join(ws, "test.ts"))
	require.NoError(t, err)
	require.Equal(t, "const n = 1", string(data))
}
