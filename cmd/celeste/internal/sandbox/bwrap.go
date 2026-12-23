package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path"
	"strings"
	"time"
)

// BwrapArgs is the bubblewrap argument list (everything after "bwrap")
// that runs command under p: the whole filesystem read-only, a fresh /dev
// and /proc, /run hidden behind a tmpfs (its sockets, the docker and
// session buses among them, reach outside the sandbox) except the
// directory /etc/resolv.conf points into (systemd's, NetworkManager's or
// resolvconf's), read-only, then each
// writable directory that exists bound read-write, then each read-only
// path that exists bound read-only over them. --unshare-pid is what
// lets an unprivileged bwrap mount /proc; --new-session takes the command
// off the terminal. bwrap itself leads the runner's new session and
// process group, so a timeout kills it whole.
func BwrapArgs(p Policy, command string) []string {
	return bwrapArgv(p, []string{"sh", "-c", command})
}
func bwrapArgv(p Policy, argv []string) []string {
	args := []string{
		"--ro-bind", "/", "/",
		"--dev", "/dev",
		"--proc", "/proc",
		"--tmpfs", "/run",
		"--ro-bind-try", "/run/systemd/resolve", "/run/systemd/resolve",
	}
	if dir := runResolverDir(Resolve(resolvConf)); dir != "" {
		args = append(args, "--ro-bind-try", dir, dir)
	}
	for _, dir := range p.Writable {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			args = append(args, "--bind", dir, dir)
		}
	}
	// After the writable binds, so they stay read-only inside them. Each is
	// a mount point then, which cannot be renamed or removed, and a
	// writable git dir is its own bind, so it cannot be moved aside either.
	for _, ro := range p.ReadOnly {
		if _, err := os.Lstat(ro); err == nil {
			args = append(args, "--ro-bind", ro, ro)
		}
	}
	if !p.Network {
		args = append(args, "--unshare-net")
	}
	// --new-session: no controlling terminal to type into (TIOCSTI,
	// CVE-2017-5226).
	args = append(args, "--unshare-pid", "--new-session", "--die-with-parent")
	if p.Workspace != "" {
		args = append(args, "--chdir", p.Workspace)
	}
	return append(append(args, "--"), argv...)
}

// resolvConf is the resolver file DNS reads. A var so tests can move it.
var resolvConf = "/etc/resolv.conf"

// runResolverDir returns the directory under /run that the resolved
// resolver file target lives in, when the /run tmpfs would hide it and
// the systemd bind does not cover it (NetworkManager's
// /run/NetworkManager, resolvconf's /run/resolvconf); "" otherwise. A
// file directly in /run is returned itself: binding /run back would undo
// the tmpfs.
func runResolverDir(target string) string {
	if !strings.HasPrefix(target, "/run/") || target == "/run/systemd/resolve" || strings.HasPrefix(target, "/run/systemd/resolve/") {
		return ""
	}
	if dir := path.Dir(target); dir != "/run" { // bwrap paths are POSIX on every host
		return dir
	}
	return target
}

// probeTimeout bounds one self-test run of a sandbox program.
const probeTimeout = 5 * time.Second

// bwrapProbe reports whether the bwrap at path can build the sandbox
// BwrapArgs asks for. Where unprivileged user namespaces are disabled
// (many containers and CI runners) it cannot, and the sandbox counts as
// missing. A var so tests can make it fail.
var bwrapProbe = func(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	return exec.CommandContext(ctx, path, BwrapArgs(Policy{Network: false}, "true")...).Run() == nil
}

// seatbeltProbe reports whether sandbox-exec can apply a profile here; it
// cannot inside another seatbelt sandbox.
var seatbeltProbe = func(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	return exec.CommandContext(ctx, path, "-p", "(version 1)\n(allow default)\n", "/usr/bin/true").Run() == nil
}
