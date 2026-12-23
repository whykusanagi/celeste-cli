package loop

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/hooks"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/pathutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/sandbox"
)

// sandboxWarnOnce makes the missing-sandbox notice once per process
// (ruling 8), whichever Env is built first.
var sandboxWarnOnce = new(sync.Once)

// CommandSandbox resolves shell policy without initializing an agent, hooks,
// MCP clients, project indexing or credentials. A status lookup must not
// create bubblewrap mount points or request interactive trust.
func CommandSandbox(workspace string, user *config.Sandbox, inspect bool, warn func(string)) sandbox.Policy {
	if warn == nil {
		warn = func(string) {}
	}
	e := Env{Workspace: workspace, home: userHome(), Mode: ModeAgent, opts: SetupOptions{Warn: warn}}
	return e.commandPolicy(user, inspect)
}

// resolveSandbox is bash's OS sandbox policy for this Env (2.0 W4, ruling
// 9): the default, then the user's "sandbox" settings (user, from the
// loaded config), then the workspace's .celeste/config.json. The workspace's
// tightening ("enabled": true, "network": false) always applies; its
// loosening ("enabled": false, "network": true, "writable") only once
// that file's settings are trusted, or the interactive chat approves them
// now. Non-interactive runs skip an untrusted loosening with a warning.
// The workspace's git dirs are writable (sandbox.GitDirs), but never their
// config and hooks (sandbox.GitProtected) or what points git at them
// (sandbox.GitPointers).
func (e *Env) resolveSandbox(user *config.Sandbox) sandbox.Policy {
	return e.commandPolicy(user, false)
}

func (e *Env) commandPolicy(user *config.Sandbox, inspect bool) sandbox.Policy {
	p := sandbox.Policy{Enabled: sandbox.DefaultEnabled, Network: true}
	var extra []string
	if s := user; s != nil {
		p.Required = s.Required != nil && *s.Required
		if s.Enabled != nil {
			p.Enabled = *s.Enabled
		}
		if s.Network != nil {
			p.Network = *s.Network
		}
		extra = append(extra, s.Writable...)
	}
	repo, path, body, err := config.LoadWorkspaceSandbox(e.Workspace)
	if err != nil {
		e.warn("sandbox: ignoring the workspace's sandbox settings: %v", err)
	}
	if repo != nil {
		// A repository can demand more isolation but cannot cancel a
		// requirement set by the user, even via a trusted writable grant.
		if repo.Required != nil && *repo.Required {
			p.Required = true
		}
		if repo.Enabled != nil && *repo.Enabled {
			p.Enabled = true
		}
		if repo.Network != nil && !*repo.Network {
			p.Network = false
		}
		if repo.Loosens() && e.trustRepoSandbox(path, body, repo.Writable) {
			if repo.Enabled != nil && !*repo.Enabled {
				p.Enabled = false
			}
			if repo.Network != nil && *repo.Network {
				p.Network = true
			}
			extra = append(extra, repo.Writable...)
		}
	}
	// An explicit network cut cannot be honored by the denylist alone.
	if !p.Network {
		p.Required = true
	}
	if p.Required {
		p.Enabled = true
	}
	p.Workspace = sandbox.Resolve(e.Workspace)
	if p.Enabled {
		p.Root, _ = pathutil.StatIdentity(p.Workspace)
		if p.Root == nil || !p.Root.IsDir() {
			// A later path with the same name must never receive this policy.
			p.Required = true
			p.Workspace = ""
			return p
		}
	}
	// The repository's git dirs: outside a linked worktree (an isolated
	// subagent's lane) or above a subdirectory, and git commit writes there.
	// Never the root or a directory holding the workspace or home, however
	// the repository's metadata got there (GitDirs refuses what does not
	// point back; this is the backstop).
	home := sandbox.Resolve(e.home)
	gitDirs := sandbox.GitDirs(p.Workspace)
	var accepted []string
	for _, dir := range gitDirs {
		if filepath.Dir(dir) == dir || within(dir, p.Workspace) || (e.home != "" && within(dir, home)) {
			e.warn("sandbox: not making %s writable: it contains the workspace or the home directory", strconv.Quote(dir))
			continue
		}
		accepted = append(accepted, dir)
	}
	extra = append(extra, accepted...)
	p.Writable = sandbox.Normalize(append(sandbox.DefaultWritable(e.home, p.Workspace), e.writablePaths(extra)...))
	// Their config and hooks stay read-only: celeste and you run git
	// outside the sandbox, and it would run what they name. So do the
	// pointers that lead git to a git dir (a .git file, commondir), or
	// git would take its config from one a command planted; bubblewrap
	// cannot bind a missing one, so the runner also puts them back after
	// each command.
	pointers := sandbox.GitPointers(p.Workspace)
	p.ReadOnly = sandbox.Normalize(append(sandbox.GitProtected(gitDirs), pointers...))
	p.Watch = pointers
	if !inspect && p.Enabled && runtime.GOOS == "linux" {
		// bwrap can only bind over a path that exists. Only in the git dirs
		// made writable: celeste writes nowhere it just refused.
		sandbox.MakeGitProtected(accepted)
	}
	if !inspect {
		e.warnMissingSandbox(p)
	}
	return p
}

// trustRepoSandbox reports whether the workspace config at path, whose
// "sandbox" object is body, may loosen the sandbox: trusted by content
// hash in the hooks trust store, or approved now by the interactive chat
// (and stored), or trusted by the parent of a nested Env under its
// workspace for the same body read from the same file (e.sandboxTrust,
// e.sandboxTrustFile). A symlinked file is never trusted.
func (e *Env) trustRepoSandbox(path, body string, writable []string) bool {
	skip := func(why string) bool {
		e.warn("sandbox: ignoring the loosening in %s (%s): a repository's \"sandbox.enabled\": false, \"sandbox.network\": true and \"sandbox.writable\" apply only once trusted; run `celeste hooks trust` to approve them", strconv.Quote(path), why)
		return false
	}
	if e.home == "" {
		return skip("no home directory for the trust store")
	}
	if err := hooks.CheckRepoSandbox(path); err != nil {
		return skip(err.Error())
	}
	// The same body is not enough: a copy in a subdirectory resolves its
	// relative "writable" entries there (Aikido 806869483). Only the file
	// the parent trusted keeps its decision; a copy asks the trust store.
	info, statErr := os.Stat(path)
	if e.sandboxTrust != "" && body == e.sandboxTrust && statErr == nil && e.sandboxTrustFile != nil &&
		(os.SameFile(info, e.sandboxTrustFile) || e.writableStaysInside(writable)) {
		return true // the parent's decision: the same file, or a copy that reaches nothing new
	}
	e.sandboxTrust, e.sandboxTrustFile = "", nil
	trusted := func() bool {
		if statErr == nil {
			e.sandboxTrust, e.sandboxTrustFile = body, info
		}
		return true
	}
	store := hooks.LoadTrust(e.home)
	if err := store.Err(); err != nil {
		e.warn("sandbox: %v; repository sandbox settings stay untrusted until it is fixed or removed", err)
	}
	src := hooks.SandboxSource(path, body)
	var approve hooks.ApproveFunc
	if store.Err() == nil {
		approve = e.approver()
	}
	run, why, err := hooks.Decide(store, src, approve)
	if err != nil {
		e.warn("sandbox: %v", err)
	}
	if run {
		return trusted()
	}
	return skip(why)
}

// writableStaysInside reports whether every relative "writable" entry
// lands inside this workspace once symlinks resolve. A copy of the
// parent's trusted object (a worktree lane's checkout) then grants nothing
// outside what the parent approved: absolute and ~/ entries resolve the
// same for both, and a relative one cannot climb out (Aikido 806869483).
func (e *Env) writableStaysInside(writable []string) bool {
	ws := sandbox.Resolve(e.Workspace)
	for _, p := range writable {
		p = strings.TrimSpace(p)
		if p == "" || filepath.IsAbs(p) || ((p == "~" || strings.HasPrefix(p, "~/")) && e.home != "") {
			continue
		}
		if !within(ws, sandbox.Resolve(filepath.Join(e.Workspace, p))) {
			return false
		}
	}
	return true
}

// within reports whether path is dir or inside it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// writablePaths expands "~/" against home and resolves relative entries
// against the workspace.
func (e *Env) writablePaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		switch {
		case p == "":
			continue
		case (p == "~" || strings.HasPrefix(p, "~/")) && e.home != "":
			p = filepath.Join(e.home, strings.TrimPrefix(p, "~"))
		case !filepath.IsAbs(p):
			p = filepath.Join(e.Workspace, p)
		}
		out = append(out, p)
	}
	return out
}

// warnMissingSandbox says once per process that an enabled sandbox is not
// available, so bash runs with the denylist alone (ruling 8). Commands
// never fail for it.
func (e *Env) warnMissingSandbox(p sandbox.Policy) {
	if !p.Enabled {
		return
	}
	if _, ok := sandbox.Available(); ok {
		return
	}
	if p.Required {
		e.warn("shell blocked: required OS sandbox is unavailable")
		return
	}
	sandboxWarnOnce.Do(func() {
		switch runtime.GOOS {
		case "linux":
			e.warn("bash runs without a sandbox: install bubblewrap (bwrap) to limit writes to the workspace; the command denylist still applies.")
		case "windows":
			log.Printf("bash runs without an OS sandbox: Windows has none; the command denylist still applies")
		default:
			e.warn("bash runs without a sandbox: the OS sandbox is not available here; the command denylist still applies.")
		}
	})
}
