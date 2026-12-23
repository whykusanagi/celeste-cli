package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/server"
)

// fallbackWorkspaceName is the directory under home that serve works in
// when the client started it somewhere sensitive and no --workspace was
// given.
const fallbackWorkspaceName = "celeste-workspace"

// serveWorkspace picks the directory celeste serve works in (Aikido
// 806869608). A --workspace the user chose is honoured, with a warning
// when it is sensitive. Without one, the start directory is used unless
// it is sensitive: the client picked that, not the user, so serve falls
// back to ~/celeste-workspace instead of exposing ~/.ssh and the like.
func serveWorkspace(chosen string) (ws, warning string, err error) {
	if chosen != "" {
		ws, err = checkedDir(chosen)
		if err != nil {
			return "", "", err
		}
		if why := server.SensitiveWorkspace(ws); why != "" {
			warning = fmt.Sprintf("serving %s, which %s: agents can read everything under it, keys included", ws, why)
		}
		return ws, warning, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	why := server.SensitiveWorkspace(cwd)
	if why == "" {
		return cwd, "", nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", fmt.Errorf("started in %s, which %s: pass --workspace <dir>", cwd, why)
	}
	ws = filepath.Join(home, fallbackWorkspaceName)
	if err := os.MkdirAll(ws, 0o700); err != nil {
		return "", "", err
	}
	// A fallback that is itself sensitive (say a symlink to home) is no fallback.
	if fwhy := server.SensitiveWorkspace(ws); fwhy != "" {
		return "", "", fmt.Errorf("started in %s, which %s, and %s %s: pass --workspace <dir>", cwd, why, ws, fwhy)
	}
	return ws, fmt.Sprintf("started in %s, which %s; serving %s instead. Pass --workspace <dir> to choose", cwd, why, ws), nil
}

// checkedDir is dir made absolute, refused unless it is an existing
// directory, so a typo fails loudly instead of serving the wrong place.
func checkedDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("--workspace %q is not a directory", dir)
	}
	return abs, nil
}
