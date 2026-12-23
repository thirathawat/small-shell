package history

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func openHistory(t *testing.T, path string) *History {
	t.Helper()
	h, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func addLine(t *testing.T, h *History, line string) {
	t.Helper()
	if err := h.Add(line); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryKeepsLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	first, second := openHistory(t, path), openHistory(t, path)
	addLine(t, first, "a")
	addLine(t, second, "b  'c'")
	addLine(t, first, "d")

	if got, want := first.Lines(), []string{"a", "d"}; !slices.Equal(got, want) {
		t.Errorf("Lines() of the first session = %q, want %q", got, want)
	}
	if got, want := openHistory(t, path).Lines(), []string{"a", "b  'c'", "d"}; !slices.Equal(got, want) {
		t.Errorf("Lines() of the next session = %q, want %q", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode of the history file = %o, want 600", got)
	}
}

func TestOpenReadsFileWithoutFinalNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(path, []byte("a\n\nb"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := openHistory(t, path)
	addLine(t, h, "c")
	if got, want := openHistory(t, path).Lines(), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("Lines() = %q, want %q", got, want)
	}
}

func TestHistoryWithoutFile(t *testing.T) {
	h := openHistory(t, "")
	addLine(t, h, "a")
	if got, want := h.Lines(), []string{"a"}; !slices.Equal(got, want) {
		t.Errorf("Lines() = %q, want %q", got, want)
	}
}

func TestHistoryReportsFailureOnce(t *testing.T) {
	if _, err := Open(t.TempDir()); err == nil {
		t.Error("Open of a directory succeeded, want an error")
	}
	h := openHistory(t, filepath.Join(t.TempDir(), "missing", "history"))
	if err := h.Add("a"); err == nil {
		t.Error("Add in a missing directory succeeded, want an error")
	}
	if err := h.Add("b"); err != nil {
		t.Errorf("second Add error = %v, want none", err)
	}
	if got, want := h.Lines(), []string{"a", "b"}; !slices.Equal(got, want) {
		t.Errorf("Lines() = %q, want %q", got, want)
	}
}
