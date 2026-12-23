package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The IPFS and Venice upscale tools upload a model-chosen file; one outside
// the workspace is refused before anything reads it (Aikido 806782111).
func TestUploadToolsRefuseFilesOutsideWorkspace(t *testing.T) {
	ws := t.TempDir()
	secret := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(secret, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ws, "innocent.png")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{secret, "../" + filepath.Base(filepath.Dir(secret)) + "/id_ed25519", link} {
		ipfs, _ := NewIPFSTool(ws, countingConfigLoader{}).Execute(context.Background(),
			map[string]any{"operation": "upload", "file_path": path}, nil)
		if !ipfs.Error || !strings.Contains(ipfs.Content, "escapes workspace") {
			t.Errorf("ipfs accepted %s: %s", path, ipfs.Content)
		}
		up, _ := NewUpscaleImageTool(ws, countingConfigLoader{}).Execute(context.Background(),
			map[string]any{"image_path": path}, nil)
		if !up.Error || !strings.Contains(up.Content, "escapes workspace") {
			t.Errorf("upscale accepted %s: %s", path, up.Content)
		}
	}
}
