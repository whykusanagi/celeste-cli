package shellrun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestShellProbeTimeoutSettings(t *testing.T) {
	for _, value := range []string{"", "invalid", "0", "-1s", "10ms", "121s"} {
		t.Setenv("CELESTE_SHELL_PROBE_TIMEOUT", value)
		if probeTimeout("windows") != 20*time.Second || probeTimeout("darwin") != 2*time.Second {
			t.Fatal("unexpected fallback", value)
		}
	}
	for _, value := range []string{"15s", "250ms", "2m"} {
		t.Setenv("CELESTE_SHELL_PROBE_TIMEOUT", value)
		want, _ := time.ParseDuration(value)
		if got := probeTimeout("windows"); got != want || discoveryBudget(got) <= got {
			t.Fatal(value, got)
		}
	}
}

func TestShellSlowProbeAndCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell fixture")
	}
	ws, bin := t.TempDir(), t.TempDir()
	path := filepath.Join(bin, "bash")
	write := func(script string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho start >> probes\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("sleep 0.4; printf celeste-ok:5.2")
	t.Setenv("CELESTE_SHELL_PROBE_TIMEOUT", "100ms")
	s := Discover(ws, "", path)
	if s.State != "timeout" || s.Dialect != "bash" || s.Executable != "bash" || s.TimeoutMS != 100 || s.ElapsedMS < 90 || s.Pinned(ws) || !strings.Contains(s.Warning(), "timed out") {
		t.Fatalf("timeout state: %+v", s)
	}
	data, err := json.Marshal(s)
	if err != nil || strings.Contains(string(data), bin) {
		t.Fatalf("private path in diagnostic: %s %v", data, err)
	}
	t.Setenv("CELESTE_SHELL_PROBE_TIMEOUT", "3s")
	first := Discover(ws, "", path)
	if !first.Pinned(ws) || first.Version != "5.2" {
		t.Fatalf("failed to recover: %+v", first)
	}
	t.Setenv("CELESTE_SHELL_PROBE_TIMEOUT", "100ms")
	if cached := Discover(ws, path, ""); !cached.Pinned(ws) || cached.Source != "config" || cached.Version != "5.2" {
		t.Fatalf("missing cache hit: %+v", cached)
	}
	if Discover(bin, "", path).Ready() {
		t.Fatal("cached interpreter inside workspace")
	}
	if refreshed := discover(t.Context(), ws, "", path, 100*time.Millisecond, true); refreshed.State != "timeout" {
		t.Fatalf("refresh did not reprobe: %+v", refreshed)
	}
	t.Setenv("CELESTE_SHELL_PROBE_TIMEOUT", "3s")
	write("printf celeste-ok:5.4")
	second := Discover(ws, "", path)
	write("printf celeste-ok:5.5.1")
	if got := Discover(ws, "", path); first.Pinned(ws) || second.Pinned(ws) || second.Version != "5.4" || got.Version != "5.5.1" {
		t.Fatalf("stale version after modification: %+v", got)
	}
}

func TestShellFileCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture for the Windows cache")
	}
	bin, cache := t.TempDir(), t.TempDir()
	path := filepath.Join(bin, "bash")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	probe := func(refresh, cached, success bool) Selection {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		s := Selection{Path: path, Dialect: "bash", State: "ready", pinned: info}
		if ok := s.probeWithFileCache(t.Context(), cache, time.Second, refresh); ok != success || s.Cached != cached {
			t.Fatalf("probe success=%v cached=%v", ok, s.Cached)
		}
		return s
	}
	write("printf celeste-ok:5.2")
	first := probe(false, false, true)
	probe(false, true, true)
	probe(true, false, true)
	write("printf celeste-ok:5.3")
	mod := first.pinned.ModTime()
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	if s := probe(false, false, true); s.Version != "5.3" {
		t.Fatal("reused an old binary's version")
	}
	last := probe(false, true, true)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if r := Run(t.Context(), Options{Shell: last, Dir: t.TempDir(), Command: "echo"}); r.Err == nil {
		t.Fatal("ran a missing interpreter")
	}
	if _, err := os.Stat(filepath.Join(last.cacheDir, last.cacheName())); !os.IsNotExist(err) {
		t.Fatal("stale entry was not dropped")
	}
	write("exit 1")
	probe(false, false, false)
	probe(false, false, false)
}
