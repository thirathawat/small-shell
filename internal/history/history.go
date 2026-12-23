// Package history keeps the lines that the user enters, across sessions.
package history

import (
	"errors"
	"io/fs"
	"os"
	"strings"
)

// History is a list of lines, with the oldest first.
type History struct {
	// path is the file that keeps the lines, or empty if there is none.
	path  string
	lines []string
	// needsNewline is set if the last line of the file doesn't end.
	needsNewline bool
}

// Open reads the history from the file at path. The file doesn't need to exist. With an empty path, the
// history lasts only as long as the value.
func Open(path string) (*History, error) {
	h := &History{path: path}
	if path == "" {
		return h, nil
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(content)) {
		if line = strings.TrimSuffix(line, "\n"); line != "" {
			h.lines = append(h.lines, line)
		}
	}
	h.needsNewline = len(content) > 0 && content[len(content)-1] != '\n'
	return h, nil
}

// Lines returns the lines. The caller must not change them.
func (h *History) Lines() []string {
	return h.lines
}

// Add adds a line and saves it right away, so that sessions at the same time don't overwrite each other.
// If that fails, it returns the error, and later calls no longer use the file.
func (h *History) Add(line string) error {
	h.lines = append(h.lines, line)
	if h.path == "" {
		return nil
	}
	text := line + "\n"
	if h.needsNewline {
		text = "\n" + text
	}
	if err := appendToFile(h.path, text); err != nil {
		h.path = ""
		return err
	}
	h.needsNewline = false
	return nil
}

func appendToFile(path, text string) (err error) {
	// The lines can contain secrets, so only the owner can read a new file.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = file.WriteString(text)
	return err
}
