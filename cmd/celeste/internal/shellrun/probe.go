package shellrun

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Endpoint protection can make the first Windows PowerShell startup take
// over ten seconds. This budget applies only to interpreter discovery.
func probeTimeout(host string) time.Duration {
	d, _ := ProbeSettings(host)
	return d
}

// ProbeSettings reports the effective duration and origin for shell --json.
func ProbeSettings(host string) (time.Duration, string) {
	source := "default"
	if os.Getenv("CELESTE_SHELL_PROBE_TIMEOUT") != "" {
		source = "default_invalid_env"
	}
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("CELESTE_SHELL_PROBE_TIMEOUT"))); err == nil && d >= 100*time.Millisecond && d <= 2*time.Minute {
		return d, "env"
	}
	if host == "windows" {
		return 20 * time.Second, source
	}
	return 2 * time.Second, source
}

func discoveryBudget(timeout time.Duration) time.Duration {
	return 2*timeout + time.Second
}

func sameExecutable(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size() && a.Mode() == b.Mode()
}

type probeEntry struct {
	file    os.FileInfo
	version string
	expires time.Time
}

var probeCache = struct {
	sync.Mutex
	entries map[string]probeEntry
}{entries: make(map[string]probeEntry)}

// Reuse only successful handshakes. The caller always
// re-resolves the path, workspace boundary and mode before looking here.
func (s *Selection) cachedProbe(ctx context.Context, timeout time.Duration, refresh bool) bool {
	if runtime.GOOS == "windows" {
		dir, _ := os.UserCacheDir()
		return s.probeWithFileCache(ctx, dir, timeout, refresh)
	}
	key := s.Dialect + "\x00" + s.Path
	probeCache.Lock()
	entry, ok := probeCache.entries[key]
	if refresh {
		delete(probeCache.entries, key)
	}
	probeCache.Unlock()
	if !refresh && ok && time.Now().Before(entry.expires) && sameExecutable(s.pinned, entry.file) {
		s.Cached = true
		s.Version = entry.version
		return true
	}
	if !s.probe(ctx, timeout) {
		return false
	}
	probeCache.Lock()
	defer probeCache.Unlock()
	if len(probeCache.entries) >= 64 {
		clear(probeCache.entries)
	}
	probeCache.entries[key] = probeEntry{s.pinned, s.Version, time.Now().Add(5 * time.Minute)}
	return true
}
