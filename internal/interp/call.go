package interp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/thirathawat/small-shell/internal/syntax"
)

// call is a command after expansion, with its files open.
type call struct {
	args        []string
	assignments []assignment
	streams     streams
	// redirected holds the files that redirections opened.
	redirected openFiles
}

type assignment struct {
	name, value string
}

// prepare expands a command and opens the files that it is redirected to. After an error, the call has
// what succeeded before it, and the caller must still close the files.
func (s *Shell) prepare(command syntax.Command, streams streams) (*call, error) {
	call := &call{streams: streams}
	var err error
	if call.args, err = s.expandArgs(command.Args); err != nil {
		return call, err
	}
	for _, r := range command.Redirections {
		if err := call.redirect(s, r); err != nil {
			return call, err
		}
	}
	if len(command.Assignments) == 0 {
		return call, nil
	}
	// Each assignment sees the ones before it. The shell itself changes only if a builtin runs the call.
	scope := s.clone()
	for _, a := range command.Assignments {
		value, err := scope.expandText(a.Value)
		if err != nil {
			return call, err
		}
		scope.setVariable(a.Name, value)
		call.assignments = append(call.assignments, assignment{name: a.Name, value: value})
	}
	return call, nil
}

func (c *call) redirect(s *Shell, r syntax.Redirection) error {
	if r.Operator == syntax.Duplicate {
		*c.streams.output(r.Descriptor) = *c.streams.output(r.Source)
		return nil
	}
	path, err := s.expandText(r.Path)
	if err != nil {
		return err
	}
	stream, flags := &c.streams.in, os.O_RDONLY
	switch r.Operator {
	case syntax.Truncate:
		stream, flags = c.streams.output(r.Descriptor), os.O_WRONLY|os.O_CREATE|os.O_TRUNC
	case syntax.Append:
		stream, flags = c.streams.output(r.Descriptor), os.O_WRONLY|os.O_CREATE|os.O_APPEND
	}
	// These paths open a stream of this process, which isn't always the one of the command.
	if slices.Contains([]string{"/dev/stdin", "/dev/stdout", "/dev/stderr"}, path) || strings.HasPrefix(path, "/dev/fd/") {
		return fmt.Errorf("%s: redirecting to or from a stream of the shell is not supported", path)
	}
	// Opening a named pipe waits until a program opens the other side, and meanwhile the shell would hang.
	if info, err := os.Stat(s.resolve(path)); err == nil && info.Mode()&fs.ModeNamedPipe != 0 {
		return fmt.Errorf("%s: redirecting to or from a named pipe is not supported", path)
	}
	file, err := os.OpenFile(s.resolve(path), flags, 0o666)
	if err != nil {
		return pathError(path, err)
	}
	c.redirected = append(c.redirected, file)
	*stream = file
	return nil
}

// output returns the stream for descriptor 1 or 2.
func (s *streams) output(descriptor int) **os.File {
	if descriptor == 2 {
		return &s.err
	}
	return &s.out
}

// resolve returns the absolute form of a path that is relative to the working directory of the shell.
// It keeps a final slash, which requires a directory.
func (s *Shell) resolve(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return s.dir + "/" + path
}

// pathError describes a failed system call on the path that the user wrote, without the name of the
// call and the absolute path.
func pathError(path string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		err = errno
	}
	return fmt.Errorf("%s: %w", path, err)
}

// openFiles are files that the shell opened for a command.
type openFiles []*os.File

// close closes the files. A program has its own copies, and a builtin reports its write errors.
func (f openFiles) close() {
	for _, file := range f {
		file.Close() //nolint:errcheck // No write is pending, so an error has no effect.
	}
}
