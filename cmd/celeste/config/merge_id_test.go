package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A merged session never takes the ID of a session file already on disk
// (another process's session from the same clock tick), as NewSession.
func TestMergeSessionsSkipsAnIDInUse(t *testing.T) {
	stateHome(t)
	m := NewSessionManager()
	if err := os.MkdirAll(m.sessionsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// The next ID is predictable with a fake clock.
	taken := fakeSessionClock(t, time.Now().Add(time.Hour))
	if err := os.WriteFile(filepath.Join(m.sessionsDir, taken+".json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	merged := m.MergeSessions(&Session{Name: "a"}, &Session{Name: "b"})
	if merged.ID == taken {
		t.Fatalf("merged session took ID %s, whose file exists", taken)
	}
}

// fakeSessionClock makes UniqueNanoID hand out base+1µs, base+2µs, ... and
// returns the first ID it will give.
func fakeSessionClock(t *testing.T, base time.Time) string {
	t.Helper()
	n := 0
	prev := sessionClock
	sessionClock = func() time.Time {
		n++
		return base.Add(time.Duration(n) * time.Microsecond)
	}
	t.Cleanup(func() { sessionClock = prev })
	return fmt.Sprintf("%d", base.Add(time.Microsecond).UnixNano())
}

func TestMergeSessionsKeepsParallelResultsBesideTheirCall(t *testing.T) {
	stateHome(t)
	at := func(n int64) time.Time { return time.Unix(n, 0) }
	a := &Session{Messages: []SessionMessage{
		{Role: "assistant", Timestamp: at(1), ToolCalls: []SessionToolCall{{ID: "a"}, {ID: "b"}}},
		{Role: "tool", Timestamp: at(3), ToolCallID: "b"},
		{Role: "tool", Timestamp: at(5), ToolCallID: "a"},
		{Role: "assistant", Timestamp: at(6), Content: "done"},
	}}
	b := &Session{Messages: []SessionMessage{
		{Role: "tool", Timestamp: at(1), ToolCallID: "a", Content: "stray"},
		{Role: "user", Timestamp: at(2), Content: "other"},
		{Role: "assistant", Timestamp: at(4), Content: "other answer"},
	}}
	got := NewSessionManager().MergeSessions(a, b).Messages
	if len(got) != 6 || len(got[0].ToolCalls) != 2 || got[1].ToolCallID != "b" || got[2].ToolCallID != "a" || got[2].Content != "" || got[3].Content != "other" || got[4].Content != "other answer" || got[5].Content != "done" {
		t.Fatalf("interleaved tool exchange: %+v", got)
	}
}
