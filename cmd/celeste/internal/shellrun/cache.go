package shellrun

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
)

// Cache data can supply a version, never an executable path, command, or
// preference. Candidates are resolved and pinned anew for each discovery.
type handshake struct {
	Version                       string
	Size, ModifiedNS, ExpiresUnix int64
	Digest                        string
}

func (s Selection) cacheName() string {
	return fmt.Sprintf("%x.json", sha256.Sum256([]byte(s.Dialect+"\x00"+s.Path)))
}

func (s Selection) forgetProbe() {
	if s.cacheDir == "" {
		return
	}
	if root, err := os.OpenRoot(s.cacheDir); err == nil {
		defer root.Close()
		_ = root.Remove(s.cacheName())
	}
}

func (s Selection) executableDigest() string {
	if s.pinned.Size() > 64<<20 {
		return ""
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !sameExecutable(info, s.pinned) {
		return ""
	}
	hash := sha256.New()
	if n, err := io.Copy(hash, io.LimitReader(f, info.Size()+1)); err != nil || n != info.Size() {
		return ""
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func (s Selection) matches(h handshake, digest string) bool {
	ttl := time.Until(time.Unix(h.ExpiresUnix, 0))
	return ttl > 0 && ttl <= 5*time.Minute && h.Size == s.pinned.Size() && h.ModifiedNS == s.pinned.ModTime().UnixNano() &&
		digest != "" && h.Digest == digest && len(h.Version) <= 48 && h.Version != "" && strings.Trim(h.Version, "0123456789.") == "" &&
		(!s.PowerShell() || supportedPowerShell(s.Dialect, h.Version))
}

func (s *Selection) probeWithFileCache(ctx context.Context, base string, timeout time.Duration, refresh bool) bool {
	if !filepath.IsAbs(base) {
		return s.probe(ctx, timeout)
	}
	s.cacheDir = filepath.Join(base, "celeste", "shell-probes-v1")
	if err := os.MkdirAll(s.cacheDir, 0700); err != nil {
		return s.probe(ctx, timeout)
	}
	root, err := os.OpenRoot(s.cacheDir)
	if err != nil {
		return s.probe(ctx, timeout)
	}
	defer root.Close()
	name := s.cacheName()
	digest := s.executableDigest()
	if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() {
		if !refresh && info.Size() <= 1024 {
			if f, err := root.Open(name); err == nil {
				var h handshake
				err = json.NewDecoder(io.LimitReader(f, 1024)).Decode(&h)
				_ = f.Close()
				if err == nil && s.matches(h, digest) {
					s.Version, s.Cached = h.Version, true
					return true
				}
			}
		}
		_ = root.Remove(name)
	}
	if !s.probe(ctx, timeout) {
		return false
	}
	if digest != "" {
		h := handshake{s.Version, s.pinned.Size(), s.pinned.ModTime().UnixNano(), time.Now().Add(5 * time.Minute).Unix(), digest}
		data, err := json.Marshal(h)
		if err == nil {
			_ = atomicfile.ReplaceIn(root, name, data, 0600)
		}
	}
	return true
}
