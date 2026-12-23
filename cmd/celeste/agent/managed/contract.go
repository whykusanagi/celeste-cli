package managed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/pathutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/permissions"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/builtin"
)

type criterion struct {
	Adapter  string `json:"adapter,omitempty"`
	ID       string `json:"id"`
	Required bool   `json:"required"`
}
type contract struct {
	Version     int         `json:"version"`
	Objective   string      `json:"objective"`
	Constraints []string    `json:"constraints"`
	Paths       []string    `json:"write_paths"`
	Protected   []string    `json:"protected_paths"`
	Criteria    []criterion `json:"criteria"`
}
type Check struct {
	Kind         string    `json:"kind,omitempty"`
	OutputDigest string    `json:"output_digest,omitempty"`
	RunnerDigest string    `json:"runner_digest,omitempty"`
	InputDigest  string    `json:"input_digest,omitempty"`
	ID           string    `json:"id"`
	Required     bool      `json:"required"`
	Verdict      string    `json:"verdict"`
	Exit         int       `json:"exit"`
	TimedOut     bool      `json:"timed_out"`
	Truncated    bool      `json:"truncated"`
	Started      time.Time `json:"started_at"`
	Finished     time.Time `json:"finished_at"`
	Evidence     string    `json:"evidence"`
	Tests        *int      `json:"tests"`
}
type Intent struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Path      string `json:"path"`
	Preimage  string `json:"preimage"`
	Postimage string `json:"postimage"`
	Observed  string `json:"observed,omitempty"`
}
type edit struct {
	contract
	digest   string
	checks   map[string]string
	snap     *snapshot
	mu       sync.Mutex
	proposed string
	ready    bool
}

var criterionID = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_-]{0,47}$")
var errContract = errors.New("invalid contract")

func hash(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }

func bind(req Request, ws string, snap *snapshot) (*edit, error) {
	file, err := filepath.Abs(req.Contract)
	if err != nil {
		return nil, errContract
	}
	real, err := filepath.EvalSymlinks(file)
	if err != nil || pathutil.Within(ws, real) {
		return nil, errContract
	}
	data, err := builtin.ReadSnapshotFile(filepath.Dir(real), filepath.Base(real), 65536)
	if err != nil || !utf8.Valid(data) {
		return nil, errContract
	}
	e := &edit{snap: snap, checks: map[string]string{}}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&e.contract) != nil || dec.Decode(&struct{}{}) != io.EOF || e.Version != 1 || strings.TrimSpace(e.Objective) == "" || len(e.Paths) != 1 || len(e.Protected) == 0 || len(e.Criteria) > 16 {
		return nil, errContract
	}
	seen := map[string]bool{}
	for _, path := range append([]string{e.Paths[0]}, e.Protected...) {
		if !fs.ValidPath(path) || !filepath.IsLocal(filepath.FromSlash(path)) || termsafe.UnsafeRune(path) >= 0 || seen[strings.ToLower(path)] {
			return nil, errContract
		}
		if _, ok := snap.files[path]; !ok {
			return nil, errContract
		}
		seen[strings.ToLower(path)] = true
	}
	for _, b := range req.Bindings {
		id, command, ok := strings.Cut(b, "=")
		if !ok || !criterionID.MatchString(id) || strings.TrimSpace(command) == "" || strings.ContainsRune(command, 0) || len(command) > 8192 || e.checks[id] != "" {
			return nil, errContract
		}
		e.checks[id] = command
	}
	ids := map[string]bool{}
	required := 0
	for _, c := range e.Criteria {
		if !criterionID.MatchString(c.ID) || ids[c.ID] || c.Required && e.checks[c.ID] == "" {
			return nil, errContract
		}
		if c.Adapter != "" && (c.Adapter != "go-test" || e.checks[c.ID] != "go test -json ./...") {
			return nil, errContract
		}
		ids[c.ID] = true
		if c.Required {
			required++
		}
	}
	if required == 0 {
		return nil, errContract
	}
	for id := range e.checks {
		if !ids[id] {
			return nil, errContract
		}
	}
	raw, err := json.Marshal([]any{e.contract, e.checks, ws, runtime.GOOS, "managed-edit-v1:/bin/sh:readonly:network-off"})
	if err != nil {
		return nil, errContract
	}
	e.digest = hash(string(raw))
	return e, nil
}

// The model can only propose one change to one existing authorized file.
// The proposal cannot write or supply a verification command.
type proposal struct {
	builtin.BaseTool
	e *edit
}

func (e *edit) tool() tools.Tool {
	return &proposal{BaseTool: builtin.BaseTool{
		ToolName: "propose_patch", ToolDescription: "Propose one exact old_string/new_string replacement for the authorized file. Does not write. Caller checks run separately.",
		ToolParameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"old_string":{"type":"string"},"new_string":{"type":"string"}},"required":["path","old_string","new_string"],"additionalProperties":false}`),
		RequiredFields: []string{"path", "old_string", "new_string"}, ReadOnly: true,
	}, e: e}
}
func (p *proposal) Execute(ctx context.Context, in map[string]any, _ chan<- tools.ProgressEvent) (tools.ToolResult, error) {
	e := p.e
	e.mu.Lock()
	defer e.mu.Unlock()
	path, _ := in["path"].(string)
	old, _ := in["old_string"].(string)
	replacement, ok := in["new_string"].(string)
	base := e.snap.files[path]
	if ctx.Err() != nil || e.ready || path != e.Paths[0] || len(in) != 3 || !ok || old == "" || replacement == old || len(replacement) > 16384 || strings.ContainsRune(replacement, 0) || strings.Count(base, old) != 1 || len(base)-len(old)+len(replacement) > maxFile {
		return tools.ToolResult{Error: true, Content: "Expected a single exact replacement in the authorized file"}, nil
	}
	e.proposed = strings.Replace(base, old, replacement, 1)
	e.ready = true
	return tools.ToolResult{Content: "Proposed only. Finish with a short description of the intended change."}, nil
}

type patchPermission struct{}

func (patchPermission) ToolName() string   { return "patch_file" }
func (patchPermission) PrimaryArg() string { return "path" }
func (patchPermission) IsReadOnly() bool   { return false }

func (e *edit) allowed() bool {
	c := e.snap.checker
	result := c.Check(patchPermission{}, map[string]any{"path": e.Paths[0]})
	// Explicit write_paths authorize only the default, unscoped interactive ask.
	return result.Decision == permissions.Allow || (result.Decision == permissions.Ask && result.MatchedRule == nil && c.Mode() == permissions.ModeDefault)
}

// Fail closed on platforms without the dedicated restricted check profile.
// The general command sandbox allows host reads and local sockets.
func checkCommand(ctx context.Context, source, tmp, command string) shellrun.Result {
	return runCheck(ctx, source, tmp, command, "")
}
func runCheck(ctx context.Context, source, tmp, command, runner string) shellrun.Result {
	if runtime.GOOS != "darwin" || termsafe.UnsafeRune(source+tmp) >= 0 {
		return shellrun.Result{ExitCode: -1, Err: errContract}
	}
	profile := fmt.Sprintf(`(version 1)
(deny default)
(allow process-fork process-exec sysctl-read file-read-metadata)
(allow file-read* (subpath %q) (subpath %q) (literal "/") (subpath "/usr/bin") (subpath "/usr/lib") (subpath "/usr/share") (subpath "/usr/local/go") (subpath "/bin") (subpath "/System/Library") (subpath "/Library/Developer") (subpath "/opt/homebrew/Cellar/go") (literal "/dev/null") (literal "/dev/random") (literal "/dev/urandom") (literal "/private/etc/localtime"))
(allow file-write* (subpath %q) (literal "/dev/null"))
(deny network*)`, source, tmp, tmp)
	args := []string{"/usr/bin/sandbox-exec", "-p", profile, "/bin/sh", "-c", command}
	if runner != "" {
		args = []string{"/usr/bin/sandbox-exec", "-p", profile, runner, "test", "-json", "./..."}
	}
	return shellrun.Run(ctx, shellrun.Options{Dir: source, Args: args, Env: []string{"PWD=" + source, "GOCACHE=" + filepath.Join(tmp, "go-cache"), "GOMAXPROCS=3", "HOME=" + tmp, "TMPDIR=" + tmp, "PATH=/usr/bin:/bin:/usr/local/go/bin:/opt/homebrew/bin", "GOPROXY=off", "GOTOOLCHAIN=local", "GOWORK=off"}, Timeout: 60 * time.Second, MaxOutput: 12000})
}
func preflightSandbox(ctx context.Context) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	dir, err := os.MkdirTemp("", "celeste-policy-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	result := checkCommand(ctx, dir, "/dev/null", "printf ok")
	return result.Err == nil && result.ExitCode == 0 && result.Output == "ok"
}

func (r *reporter) unchanged(ctx context.Context) bool {
	current, err := capture(ctx, r.s.home, r.s.ws)
	return err == nil && current.digest == r.frame.Artifact
}

func (r *reporter) verify(ctx context.Context, e *edit) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.ready {
		return r.finish("blocked", "no_patch", "review", 3)
	}
	if !e.allowed() {
		return r.finish("blocked", "policy", "review", 3)
	}
	return r.checkCandidate(ctx, e, e.proposed, r.apply)
}

// checkCandidate checks a private candidate copy. Only the original edit
// path supplies an apply callback. Recovery can never replay a mutation.
func (r *reporter) checkCandidate(ctx context.Context, e *edit, candidate string, onPass func(context.Context, *edit) int) int {
	path := e.Paths[0]
	dir, err := os.MkdirTemp(filepath.Join(r.s.home, ".celeste", "agent", "managed"), "verify-")
	if err != nil {
		return r.finish("blocked", "scratch_unavailable", "inspect", 3)
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "src")
	for _, name := range e.snap.names {
		dest := filepath.Join(src, filepath.FromSlash(name))
		data := e.snap.files[name]
		if name == path {
			data = candidate
		}
		if os.MkdirAll(filepath.Dir(dest), 0700) != nil || os.WriteFile(dest, []byte(data), 0600|(e.snap.modes[name]&0100)) != nil {
			return r.finish("blocked", "scratch_unavailable", "inspect", 3)
		}
	}
	if onPass != nil {
		r.frame.Phase = "verification"
	} else if r.frame.Phase != "assembly_verification" {
		r.frame.Phase = "reverification"
	}
	r.frame.Candidate = e.snap.rehash(path, candidate)
	if onPass != nil {
		for _, old := range r.frame.Rejected {
			if old.Candidate == r.frame.Candidate {
				return r.finish("stalled", "candidate_repeated", "replan", 5)
			}
		}
	}
	if err := r.emit("phase"); err != nil {
		if errors.Is(err, errStore) {
			return r.finish("blocked", "persistence_failed", "inspect", 3)
		}
		return 1
	}
	failed := false
	for _, criterion := range e.Criteria {
		cmd := e.checks[criterion.ID]
		if cmd == "" {
			r.frame.Limitations = append(r.frame.Limitations, "Advisory check not bound: "+criterion.ID)
			continue
		}
		tmp, err := os.MkdirTemp(dir, "scratch-")
		if err != nil {
			return r.finish("blocked", "scratch_unavailable", "inspect", 3)
		}
		if !r.unchanged(ctx) {
			return r.finish("blocked", "stale", "reverify", 3)
		}
		start := time.Now().UTC()
		var runner, digest string
		var result shellrun.Result
		if criterion.Adapter == "go-test" {
			runner, digest = goRunner()
		}
		if criterion.Adapter == "go-test" && runner == "" {
			result = shellrun.Result{ExitCode: -1, Err: errContract}
		} else {
			result = runCheck(ctx, src, tmp, cmd, runner)
			if runner != "" {
				if path, after := goRunner(); path != runner || after != digest {
					result.Err = errContract
				}
			}
		}
		finished := time.Now().UTC()
		if ctx.Err() != nil {
			return r.finish("cancelled", "cancelled", "inspect", 130)
		}
		if !r.unchanged(ctx) {
			return r.finish("blocked", "stale", "reverify", 3)
		}
		c := Check{ID: criterion.ID, Required: criterion.Required, Started: start, Finished: finished, Exit: result.ExitCode, TimedOut: result.TimedOut, Truncated: result.Truncated, Verdict: "passed", Evidence: *r.frame.ID + "-" + criterion.ID}
		classifyCheck(&c, result, criterion.Adapter)
		c.RunnerDigest = digest
		c.InputDigest = hash(r.frame.Contract + "|" + r.frame.Candidate + "|" + criterion.ID + "|" + digest)
		if c.Verdict != "passed" && criterion.Required {
			failed = true
		}
		if len(r.frame.Rejected) > 0 {
			c.Evidence = fmt.Sprintf("%s-candidate-%d-%s", *r.frame.ID, len(r.frame.Rejected)+1, criterion.ID)
		}
		if onPass == nil {
			c.Evidence = fmt.Sprintf("%s-attempt-%d-%s", *r.frame.ID, r.frame.Attempt, criterion.ID)
		}
		if r.s.logs == nil {
			r.s.logs = map[string]string{}
		}
		log := strings.ToValidUTF8(result.Output, "?")
		if len(log) > 12000 {
			log = strings.ToValidUTF8(log[:12000], "?")
		}
		c.OutputDigest = hash(log)
		r.s.logs[c.Evidence] = log
		r.frame.Checks = append(r.frame.Checks, c)
		if err := r.emit("check"); err != nil {
			if errors.Is(err, errStore) {
				return r.finish("blocked", "persistence_failed", "inspect", 3)
			}
			return 1
		}
	}
	if failed {
		if onPass != nil && r.canRepair() {
			return repairRequested
		}
		return r.finish("failed", "check_failed", "fix", 1)
	}
	if ctx.Err() != nil {
		return r.finish("cancelled", "cancelled", "inspect", 130)
	}
	if !r.unchanged(ctx) {
		return r.finish("blocked", "stale", "reverify", 3)
	}
	if onPass == nil {
		if r.frame.Phase == "assembly_verification" {
			return r.finish("accepted", "assembly_verified", "none", 0)
		}
		return r.finish("accepted", "observed_candidate_verified", "none", 0)
	}
	return onPass(ctx, e)
}

func (r *reporter) apply(ctx context.Context, e *edit) int {
	path := e.Paths[0]
	before := e.snap.files[path]
	r.frame.Phase = "apply"
	r.frame.Operation = &Intent{ID: *r.frame.ID + "-1", State: "pending", Path: path, Preimage: hash(before), Postimage: hash(e.proposed)}
	if err := r.emit("phase"); err != nil {
		if errors.Is(err, errStore) {
			return r.finish("blocked", "persistence_failed", "inspect", 3)
		}
		return 1
	}
	if ctx.Err() != nil {
		return r.finish("cancelled", "cancelled", "reconcile", 130)
	}
	if !r.unchanged(ctx) {
		return r.finish("blocked", "stale", "reconcile", 3)
	}
	if err := builtin.CommitSnapshotPatch(r.s.ws, filepath.FromSlash(path), before, e.proposed); err != nil {
		return r.finish("blocked", "write_unknown", "reconcile", 3)
	}
	r.frame.Artifact = r.frame.Candidate
	if !r.unchanged(ctx) {
		return r.finish("blocked", "write_unknown", "reconcile", 3)
	}
	r.frame.Operation.State = "confirmed"
	r.frame.Changed = []string{path}
	return r.finish("accepted", "required_commands_passed", "none", 0)
}
