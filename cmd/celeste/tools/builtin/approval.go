package builtin

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strings"
)

func (t *BashTool) ApprovalTarget(_ map[string]any) (string, string, error) {
	return t.workspace, "", nil
}
func (t *PatchFileTool) ApprovalTarget(input map[string]any) (string, string, error) {
	return approvalFiles(t.workspace, input, "path")
}
func (t *WriteFileTool) ApprovalTarget(input map[string]any) (string, string, error) {
	return approvalFiles(t.workspace, input, "path")
}
func (t *SpliceFileTool) ApprovalTarget(input map[string]any) (string, string, error) {
	return approvalFiles(t.workspace, input, "source", "dest")
}

func approvalFiles(ws string, input map[string]any, fields ...string) (string, string, error) {
	var rows []string
	for _, field := range fields {
		path, _ := input[field].(string)
		if path == "" && field == "dest" {
			continue
		}
		_, real, err := resolvePathReal(ws, path, true)
		if err != nil {
			return "", "", err
		}
		root, rel, err := workspaceRoot(ws, real)
		if err != nil {
			return "", "", err
		}
		digest, err := approvalFile(root, rel)
		root.Close()
		if err != nil {
			return "", "", err
		}
		rows = append(rows, fmt.Sprintf("%s %q · %s", field, rel, digest))
	}
	return ws, strings.Join(rows, "\n"), nil
}

func approvalFile(root *os.Root, rel string) (string, error) {
	info, err := root.Lstat(rel)
	if os.IsNotExist(err) {
		return "new file", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file")
	}
	f, err := root.OpenFile(rel, os.O_RDONLY|oNoFollow, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return "", fmt.Errorf("file changed")
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
