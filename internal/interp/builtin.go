package interp

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// builtin is a command that the shell runs itself. The arguments don't include its name. An error of
// type exitStatus only sets the exit status.
type builtin func(s *Shell, args []string, output *bufio.Writer) error

// builtins is set by init because typeOf reads it.
var builtins map[string]builtin

func init() {
	builtins = map[string]builtin{
		"bg":      (*Shell).background,
		"cd":      (*Shell).cd,
		"echo":    (*Shell).echo,
		"exit":    (*Shell).exit,
		"export":  (*Shell).export,
		"fg":      (*Shell).foreground,
		"history": (*Shell).listHistory,
		"jobs":    (*Shell).listJobs,
		"pwd":     (*Shell).pwd,
		"type":    (*Shell).typeOf,
		"unset":   (*Shell).unset,
	}
}

// unsupportedBuiltins are the other commands that sh runs itself. A program with the same name can
// exist, but it can't change the shell, so running it would silently do nothing.
var unsupportedBuiltins = []string{
	".", ":", "alias", "break", "command", "continue", "eval", "exec", "fc", "getopts", "hash", "local",
	"read", "readonly", "return", "set", "shift", "source", "times", "trap", "ulimit", "umask", "unalias", "wait",
}

// specialBuiltins differ from other commands, as POSIX requires: assignments before them last, as in
// A=1 export A, and an error in them ends the shell.
var specialBuiltins = []string{"exit", "export", "unset"}

// exitStatus is the exit status of a builtin that has nothing to print about it.
type exitStatus int

func (e exitStatus) Error() string {
	return fmt.Sprintf("exit status %d", int(e))
}

// statusError is an error with an exit status other than failureStatus.
type statusError struct {
	error
	status int
}

var errTooManyArguments = statusError{errors.New("too many arguments"), misuseStatus}

// isBuiltin reports whether the shell runs the call itself. That includes a call without a command,
// which only sets variables or opens files.
func (c *call) isBuiltin() bool {
	return len(c.args) == 0 || builtins[c.args[0]] != nil || slices.Contains(unsupportedBuiltins, c.args[0])
}

// runBuiltin runs a call for which isBuiltin is true, and returns its exit status.
func (s *Shell) runBuiltin(call *call) int {
	if len(call.args) == 0 {
		for _, a := range call.assignments {
			if err := s.assign(a); err != nil {
				PrintError(call.streams.err, err)
				return misuseStatus
			}
		}
		return 0
	}
	name, args := call.args[0], call.args[1:]
	run := builtins[name]
	if run == nil {
		PrintError(call.streams.err, unsupportedError(name))
		return misuseStatus
	}

	for _, a := range call.assignments {
		if !slices.Contains(specialBuiltins, name) {
			defer s.restoreVariable(a.name)()
		}
		if err := s.assign(a); err != nil {
			PrintError(call.streams.err, err)
			s.exitAfterError(call)
			return misuseStatus
		}
	}
	output := bufio.NewWriter(call.streams.out)
	err := run(s, args, output)
	// The writer keeps its first error, so this is also the reason if the builtin could not write.
	if flushErr := output.Flush(); errors.Is(flushErr, syscall.EPIPE) {
		err = exitStatus(failureStatus)
	} else if flushErr != nil {
		err = pathError("write", flushErr)
	}

	var status exitStatus
	if errors.As(err, &status) {
		return int(status)
	}
	if err == nil {
		return 0
	}
	PrintError(call.streams.err, fmt.Errorf("%s: %w", name, err))
	s.exitAfterError(call)
	var withStatus statusError
	if errors.As(err, &withStatus) {
		return withStatus.status
	}
	return failureStatus
}

// exitAfterError ends a shell that isn't interactive if a call that failed is a special builtin.
func (s *Shell) exitAfterError(call *call) {
	if s.terminal == nil && len(call.args) > 0 && slices.Contains(specialBuiltins, call.args[0]) {
		s.hasExited = true
	}
}

// cd changes the working directory. PWD and OLDPWD hold the new and the previous one.
func (s *Shell) cd(args []string, output *bufio.Writer) error {
	if err := rejectOptions(args); err != nil {
		return err
	}
	if len(args) > 1 {
		return errTooManyArguments
	}
	target := s.variables["HOME"].value
	isPrevious := len(args) == 1 && args[0] == "-"
	switch {
	case isPrevious:
		if target = s.variables["OLDPWD"].value; target == "" {
			return errors.New("OLDPWD is not set")
		}
	case len(args) == 1:
		target = args[0]
		// Other shells look in the directories of CDPATH first. A program can get it from its environment.
		first, _, _ := strings.Cut(target, "/")
		if s.variables["CDPATH"].value != "" && first != "" && first != "." && first != ".." {
			return unsupportedError("CDPATH")
		}
	case target == "":
		return errors.New("HOME is not set")
	}

	dir, err := s.followDirectory(target)
	if err != nil {
		return pathError(target, err)
	}
	s.variables["OLDPWD"] = variable{value: s.dir, isSet: true, isExported: true}
	s.variables["PWD"] = variable{value: dir, isSet: true, isExported: true}
	s.dir = dir
	if isPrevious {
		_, err = fmt.Fprintln(output, dir)
	}
	return err
}

// followDirectory returns the absolute path of a directory. A ".." undoes the step before it, even if
// that followed a symbolic link. Each step must exist, because a later ".." would hide a missing one.
func (s *Shell) followDirectory(path string) (string, error) {
	dir := s.dir
	if filepath.IsAbs(path) {
		dir = "/"
	}
	for step := range strings.SplitSeq(path, "/") {
		dir = filepath.Join(dir, step)
		info, err := os.Stat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", syscall.ENOTDIR
		}
	}
	return dir, unix.Access(dir, unix.X_OK)
}

// echo prints its arguments. Like echo in dash, it replaces escape sequences.
func (s *Shell) echo(args []string, output *bufio.Writer) error {
	end := "\n"
	if len(args) > 0 && args[0] == "-n" {
		args, end = args[1:], ""
	}
	text, isCut := unescape(strings.Join(args, " "))
	if isCut {
		end = ""
	}
	_, err := output.WriteString(text + end)
	return err
}

var escapes = map[byte]byte{'a': '\a', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v', '\\': '\\'}

// unescape replaces the escape sequences of echo. The sequence \c cuts the text.
func unescape(text string) (result string, isCut bool) {
	var unescaped strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '\\' || i+1 == len(text) {
			unescaped.WriteByte(text[i])
			continue
		}
		next := text[i+1]
		if next == 'c' {
			return unescaped.String(), true
		}
		if char, ok := escapes[next]; ok {
			unescaped.WriteByte(char)
			i++
			continue
		}
		if next >= '0' && next <= '7' {
			// A character code has up to three octal digits, not counting a zero before them.
			end := i + 1
			if next == '0' {
				end++
			}
			value := 0
			for limit := end + 3; end < min(limit, len(text)) && text[end] >= '0' && text[end] <= '7'; end++ {
				value = value*8 + int(text[end]-'0')
			}
			unescaped.WriteByte(byte(value))
			i = end - 1
			continue
		}
		unescaped.WriteByte('\\')
	}
	return unescaped.String(), false
}

func (s *Shell) exit(args []string, _ *bufio.Writer) error {
	if len(args) > 1 {
		return errTooManyArguments
	}
	status := s.status
	if len(args) == 1 {
		number, err := strconv.ParseUint(args[0], 10, 31)
		if err != nil {
			return statusError{fmt.Errorf("%s: not a number from 0 up", args[0]), misuseStatus}
		}
		// The system keeps only the lowest 8 bits of an exit status.
		status = int(number & 0xff)
	}
	s.hasExited = true
	return exitStatus(status)
}

func (s *Shell) pwd(args []string, output *bufio.Writer) error {
	if err := rejectOptions(args); err != nil {
		return err
	}
	if len(args) > 0 {
		return errTooManyArguments
	}
	_, err := fmt.Fprintln(output, s.dir)
	return err
}

// typeOf prints what each name runs.
func (s *Shell) typeOf(args []string, output *bufio.Writer) error {
	var missing []string
	for _, name := range args {
		if slices.Contains(unsupportedBuiltins, name) {
			missing = append(missing, name)
			continue
		}
		description := "a shell builtin"
		if builtins[name] == nil {
			path, err := s.findProgram(name, s.variables["PATH"].value)
			if err != nil {
				missing = append(missing, name)
				continue
			}
			description = path
		}
		if _, err := fmt.Fprintf(output, "%s is %s\n", name, description); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		return statusError{fmt.Errorf("not found: %s", strings.Join(missing, " ")), notFoundStatus}
	}
	return nil
}

func rejectOptions(args []string) error {
	if len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' {
		return statusError{fmt.Errorf("%s: option not supported", args[0]), misuseStatus}
	}
	return nil
}

// listHistory prints the lines that the user entered, or as many of the last ones as the argument says.
func (s *Shell) listHistory(args []string, output *bufio.Writer) error {
	if len(args) > 1 {
		return errTooManyArguments
	}
	if s.history == nil {
		return errors.New("no history outside an interactive shell")
	}
	lines := s.history.Lines()
	first := 0
	if len(args) == 1 {
		count, err := strconv.Atoi(args[0])
		if err != nil || count < 0 {
			return statusError{fmt.Errorf("%s: not a number from 0 up", args[0]), misuseStatus}
		}
		first = max(0, len(lines)-count)
	}
	for i, line := range lines[first:] {
		if _, err := fmt.Fprintf(output, "%5d  %s\n", first+i+1, line); err != nil {
			return err
		}
	}
	return nil
}
