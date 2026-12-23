package managed

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/pathutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
)

const version = 1
const recordLimit = 8 << 20

var validID = regexp.MustCompile("^review-[a-f0-9]{32}$")
var errStore = errors.New("managed record unavailable")

// Event is both the public frame and the durable status projection. Keep
// prompts, credentials, provider errors and tool arguments out of it.
type Event struct {
	TaskMemory  *TaskMemory         `json:"task_memory,omitempty"`
	Rejected    []RejectedCandidate `json:"rejected,omitempty"`
	Checks      []Check             `json:"checks,omitempty"`
	Sandbox     string              `json:"sandbox,omitempty"`
	Operation   *Intent             `json:"operation,omitempty"`
	Changed     []string            `json:"changed_paths,omitempty"`
	Contract    string              `json:"contract_digest,omitempty"`
	Candidate   string              `json:"candidate_digest,omitempty"`
	Schema      int                 `json:"schema_version"`
	ID          *string             `json:"run_id"`
	Attempt     int                 `json:"attempt"`
	Seq         int                 `json:"seq"`
	Event       string              `json:"event"`
	Phase       string              `json:"phase"`
	Access      string              `json:"access"`
	Outcome     string              `json:"outcome,omitempty"`
	Reason      string              `json:"reason,omitempty"`
	Next        string              `json:"next_action,omitempty"`
	Artifact    string              `json:"artifact_digest,omitempty"`
	Answer      string              `json:"answer,omitempty"`
	MaxTurns    int                 `json:"max_turns"`
	Turns       int                 `json:"turns"`
	Calls       int                 `json:"tool_calls"`
	TotalTokens *int                `json:"total_tokens"`
	CostUSD     *float64            `json:"cost_usd"`
	Elapsed     int64               `json:"elapsed_ms"`
	Resumable   bool                `json:"resumable"`
	Excluded    int                 `json:"excluded_entries"`
	Limitations []string            `json:"limitations,omitempty"`
}

type record struct {
	Logs   map[string]string `json:"diagnostics,omitempty"`
	Resume *continuation     `json:"resume,omitempty"`
	Scope  string            `json:"scope"`
	Frame  Event             `json:"frame"`
}

type store struct {
	logs   map[string]string
	resume *continuation
	*os.Root
	home, ws, scope string
}

func openStore(ws string, create bool) (*store, error) {
	home, err := config.HomeDir()
	if err != nil {
		return nil, err
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return nil, err
	}
	ws, err = filepath.Abs(ws)
	if err != nil {
		return nil, err
	}
	ws, err = filepath.EvalSymlinks(ws)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(ws)
	if err != nil || !fi.IsDir() || filepath.Dir(ws) == ws || pathutil.Within(ws, home) || pathutil.Same(ws, home) || pathutil.Within(filepath.Join(home, ".celeste"), ws) {
		return nil, errStore
	}
	for _, p := range strings.Split(filepath.ToSlash(ws), "/") {
		switch strings.ToLower(p) {
		case ".ssh", ".aws", ".gnupg", ".kube", ".celeste":
			return nil, errStore
		}
	}
	root, err := realroot.Open(home)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{".celeste", "agent", "managed"} {
		if create {
			if err := root.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
				_ = root.Close()
				return nil, err
			}
		}
		fi, err := root.Lstat(dir)
		if err != nil || !fi.IsDir() || (runtime.GOOS != "windows" && (fi.Mode().Perm()&0022 != 0 || (dir == "managed" && fi.Mode().Perm()&0077 != 0))) {
			_ = root.Close()
			return nil, errStore
		}
		next, err := root.OpenRoot(dir)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		actual, err := next.Stat(".")
		if err != nil || !os.SameFile(fi, actual) {
			_ = next.Close()
			return nil, errStore
		}
		root = next
	}
	return &store{Root: root, home: home, ws: ws, scope: fmt.Sprintf("%x", sha256.Sum256([]byte(ws)))}, nil
}

func (s *store) create() (*string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	id := fmt.Sprintf("review-%x", nonce)
	f, err := s.OpenFile(id+".json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	return &id, f.Close()
}

func (s *store) save(frame Event) error {
	data, err := json.Marshal(record{Scope: s.scope, Frame: frame, Resume: s.resume, Logs: s.logs})
	if err != nil {
		return err
	}
	if len(data) > recordLimit {
		return errStore
	}
	return atomicfile.ReplaceIn(s.Root, *frame.ID+".json", data, 0600)
}

func (s *store) load(id string) (Event, error) {
	if !validID.MatchString(id) {
		return Event{}, errStore
	}
	name := id + ".json"
	info, err := s.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > recordLimit || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return Event{}, errStore
	}
	f, err := s.Open(name)
	if err != nil {
		return Event{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !os.SameFile(fi, info) {
		return Event{}, errStore
	}
	data, err := io.ReadAll(io.LimitReader(f, recordLimit))
	var r record
	if err != nil || json.Unmarshal(data, &r) != nil || r.Scope != s.scope || r.Frame.Schema != version || r.Frame.ID == nil || *r.Frame.ID != id || (r.Frame.Access != "review" && r.Frame.Access != "edit") || !r.Frame.validTaskMemory() {
		return Event{}, errStore
	}
	s.resume = r.Resume
	s.logs = r.Logs
	return r.Frame, nil
}

// Status does not create a directory, load provider credentials, start a
// server, fire hooks or rewrite the stored result.
func Status(ctx context.Context, ws, id string, out io.Writer) int {
	if !validID.MatchString(id) {
		return Reject(out, "invalid_run_id")
	}
	s, err := openStore(ws, false)
	if err != nil {
		return blocked(out, "status_unavailable")
	}
	defer s.Close()
	frame, err := s.load(id)
	if err != nil {
		return blocked(out, "status_unavailable")
	}
	snap, err := capture(ctx, s.home, s.ws)
	if op := frame.Operation; op != nil && op.State == "pending" {
		if err != nil {
			snap = nil
		}
		observePending(&frame, snap)
	} else if err != nil || snap.digest != frame.Artifact {
		for i := range frame.Checks {
			frame.Checks[i].Verdict = "stale"
		}
		frame.Resumable = false
		frame.Outcome, frame.Reason, frame.Next, frame.Answer = "blocked", "stale", "reverify", ""
	}
	if frame.Reason == "stale" || frame.Reason == "write_unknown" {
		frame.projectTaskMemory()
	}
	if err := json.NewEncoder(out).Encode(frame); err != nil {
		return 1
	}
	return 0
}

func Reject(out io.Writer, reason string) int {
	return preflight(out, "invalid_request", reason, "correct_request", 2)
}
func blocked(out io.Writer, reason string) int {
	return preflight(out, "blocked", reason, "inspect", 3)
}
func preflight(out io.Writer, outcome, reason, next string, exit int) int {
	if err := json.NewEncoder(out).Encode(Event{Schema: version, Seq: 1, Event: "result", Phase: "preflight", Outcome: outcome, Reason: reason, Next: next}); err != nil {
		return 1
	}
	return exit
}

type reporter struct {
	observationNumber int
	lastObservation   string
	repairs           int
	edit              *edit
	publish           func(Event)
	s                 *store
	frame             Event
	start             time.Time
	out               io.Writer
}

func (r *reporter) emit(name string) error {
	r.frame.Seq++
	r.frame.Event = name
	if name == "check" {
		r.frame.observeCheck()
	}
	r.frame.projectTaskMemory()
	r.frame.Elapsed = time.Since(r.start).Milliseconds()
	if err := r.s.save(r.frame); err != nil {
		return errStore
	}
	if r.publish != nil {
		r.publish(r.frame)
	}
	return json.NewEncoder(r.out).Encode(r.frame)
}
func (r *reporter) finish(outcome, reason, next string, code int) int {
	if reason == "stale" {
		for i := range r.frame.Checks {
			r.frame.Checks[i].Verdict = "stale"
		}
	}
	r.frame.Outcome, r.frame.Reason, r.frame.Next = outcome, reason, next
	err := r.emit("result")
	if errors.Is(err, errStore) {
		r.frame.Resumable = false
		r.frame.Outcome, r.frame.Reason, r.frame.Next, r.frame.Answer = "blocked", "persistence_failed", "inspect", ""
		r.frame.projectTaskMemory()
		if err := json.NewEncoder(r.out).Encode(r.frame); err != nil {
			return 1
		}
		return 3
	}
	if err != nil {
		return 1
	}
	return code
}
