package interp

import (
	"testing"

	"github.com/thirathawat/small-shell/internal/history"
)

// A command in the background reads its copy of the history while the shell adds lines.
func TestCloneKeepsItsHistory(t *testing.T) {
	s := &Shell{history: &history.History{}}
	clone := s.clone()
	if err := s.history.Add("echo new"); err != nil {
		t.Fatal(err)
	}
	if got := clone.history.Lines(); len(got) != 0 {
		t.Errorf("after adding a line to the shell, its clone has history %q, want none", got)
	}
}
