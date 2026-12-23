package managed

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/filelock"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
)

// A private continuation is only saved after a completed read-only tool
// boundary. Never load Options, tools, shell scripts, or plans from disk.
type continuation struct {
	Target  string         `json:"target"`
	History []loop.Message `json:"history"`
}

func target(cfg *config.Config) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q %q %q %q %t", cfg.ResolveAgentModel(), cfg.BaseURL, cfg.APIKey, cfg.GoogleCredentialsFile, cfg.GoogleUseADC))))
}

// The sidecar outlives every generation. Holding its kernel lock from
// load through the final atomic save fences all cooperating writers.
func (s *store) acquire(id string) (func(), error) {
	if !filelock.Supported || !validID.MatchString(id) {
		return nil, errStore
	}
	name := id + ".lock"
	if fi, err := s.Lstat(name); err == nil {
		if !fi.Mode().IsRegular() {
			return nil, errStore
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return filelock.Lock(filepath.Join(s.home, ".celeste", "agent", "managed", name), 0)
}
