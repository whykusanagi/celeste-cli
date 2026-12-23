package loop

import "testing"

func TestRemoveSteerGeneration(t *testing.T) {
	l := &Loop{}
	l.Steer("same")
	items, rev := l.PendingSteers()
	items[0] = "mutated"
	if got := l.TakeSteers(); got[0] != "same" {
		t.Fatal(got)
	}
	l.Steer("same")
	if l.RemoveSteer(0, rev) {
		t.Fatal("removed replacement")
	}
	l.Steer("later")
	_, rev = l.PendingSteers()
	if !l.RemoveSteer(0, rev) || l.RemoveSteer(0, rev) {
		t.Fatal("invalid removal")
	}
	if got := l.TakeSteers(); len(got) != 1 || got[0] != "later" {
		t.Fatal(got)
	}
}
