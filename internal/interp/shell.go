// Package interp runs the programs that package syntax parses.
package interp

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/thirathawat/small-shell/internal/history"
	"github.com/thirathawat/small-shell/internal/syntax"
)

const (
	failureStatus = 1
	// misuseStatus is the exit status after an error in how a program or a command is written.
	misuseStatus = 2
	// signalStatus is added to the number of the signal that ended a program.
	signalStatus = 128
)

// streams are the standard input, output, and error of a command.
type streams struct {
	in, out, err *os.File
}

// Shell runs programs and keeps the state that commands change, such as variables. It doesn't change
// the working directory or the environment of its own process.
type Shell struct {
	streams streams
	// dir is the absolute path of the working directory, with symbolic links as the user followed them.
	dir       string
	variables map[string]variable
	status    int
	hasExited bool
	// interrupt is the signal, such as from Control+C, that stops the running statements, or 0.
	interrupt syscall.Signal
	// jobs holds the job that stopped or started last at the end.
	jobs []*job
	// terminal is set in an interactive shell, which has job control.
	terminal *os.File
	// history holds the lines that the user entered. It is nil if the shell isn't interactive.
	history *history.History

	// interrupts gets the interrupts for the shell. It has a handler and doesn't ignore them, because
	// programs would inherit that. If a shell without a terminal was started to ignore SIGINT,
	// ignoresInterrupts is set, and the channel doesn't get that signal.
	interrupts        chan os.Signal
	ignoresInterrupts bool
}

// New returns a shell that starts in the working directory and the environment of this process, and
// uses its standard streams. It changes how this process handles signals.
//
// An interrupt from the terminal reaches both the shell and the program that it runs. The shell waits for
// the program, which decides what to do, and then stops.
func New() (*Shell, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	s := &Shell{
		streams:   streams{in: os.Stdin, out: os.Stdout, err: os.Stderr},
		dir:       dir,
		variables: make(map[string]variable),

		interrupts:        make(chan os.Signal, 1),
		ignoresInterrupts: signal.Ignored(syscall.SIGINT),
	}
	s.handleInterrupts()
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		s.variables[name] = variable{value: value, isSet: true, isExported: true}
	}
	s.variables["PWD"] = variable{value: dir, isSet: true, isExported: true}
	return s, nil
}

// NewInteractive returns a shell like New does, for a user at the terminal that is the standard input. It
// has job control, continues after errors and interrupts, and adds the lines that it reads to history.
func NewInteractive(history *history.History) (*Shell, error) {
	s, err := New()
	if err != nil {
		return nil, err
	}
	s.terminal, s.history = os.Stdin, history
	// These keys are for the program in the foreground. While there is none, they must not stop the shell.
	signal.Notify(s.interrupts, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTSTP)
	return s, nil
}

func (s *Shell) handleInterrupts() {
	signal.Notify(s.interrupts, syscall.SIGQUIT)
	if !s.ignoresInterrupts {
		signal.Notify(s.interrupts, syscall.SIGINT)
	}
}

// clone returns a shell with the same state for a command in a pipeline. Changes to one don't affect the
// other. The clone has no job control, because only one shell can wait for the jobs.
func (s *Shell) clone() *Shell {
	clone := *s
	clone.terminal = nil
	clone.variables = maps.Clone(s.variables)
	if s.history != nil {
		// The shell can add lines while a command in the background still prints the history.
		history := *s.history
		clone.history = &history
	}
	clone.jobs = nil
	for _, j := range s.jobs {
		jobClone := *j
		jobClone.processes = nil
		for _, p := range j.processes {
			processClone := *p
			jobClone.processes = append(jobClone.processes, &processClone)
		}
		clone.jobs = append(clone.jobs, &jobClone)
	}
	return &clone
}

// Status returns the exit status of the last command.
func (s *Shell) Status() int {
	return s.status
}

// Interrupt returns the signal, such as from Control+C, that ended the program, or 0 if there was none.
func (s *Shell) Interrupt() syscall.Signal {
	return s.interrupt
}

// ErrCanceled is what a LineReader returns if the user gives up the statement that they typed.
var ErrCanceled = errors.New("statement canceled")

// LineReader reads the next line of a program, without its line end. The argument reports whether the line
// continues a statement. At the end of the input, it returns io.EOF.
type LineReader func(isContinuation bool) (string, error)

// Run reads a program with readLine and runs each statement as soon as it is complete. It stops at the end
// of the input and after exit. Unless the shell is interactive, it also stops after a syntax error, or
// after an interrupt.
func (s *Shell) Run(readLine LineReader) error {
	source := ""
	for !s.hasExited {
		if s.terminal != nil && source == "" {
			s.reportJobs()
		}
		line, err := s.readLine(readLine, source != "")
		if s.interrupt != 0 {
			return nil
		}
		if errors.Is(err, ErrCanceled) {
			source = ""
			s.status = signalStatus + int(syscall.SIGINT)
			continue
		}
		isEnd := errors.Is(err, io.EOF)
		if err != nil && !isEnd {
			return err
		}
		if isEnd && source == "" {
			return nil
		}
		s.addToHistory(line)
		source += line
		program, err := syntax.Parse(source)
		if errors.Is(err, syntax.ErrIncomplete) && !isEnd {
			source += "\n"
			continue
		}
		source = ""
		if err != nil {
			s.fail(err)
		} else {
			s.runProgram(program)
		}
		if s.terminal == nil && (err != nil || s.interrupt != 0) {
			return nil
		}
		s.interrupt = 0
	}
	return nil
}

// readLine calls the LineReader. Without a terminal, which turns Control+C into a key, an interrupt ends
// the wait for the line and sets s.interrupt.
func (s *Shell) readLine(readLine LineReader, isContinuation bool) (string, error) {
	if s.terminal != nil {
		return readLine(isContinuation)
	}
	type result struct {
		line string
		err  error
	}
	results := make(chan result, 1)
	go func() {
		line, err := readLine(isContinuation)
		results <- result{line, err}
	}()
	select {
	case r := <-results:
		return r.line, r.err
	case number := <-s.interrupts:
		s.recordInterrupt(number)
		return "", nil
	}
}

func (s *Shell) addToHistory(line string) {
	if s.history == nil || strings.TrimSpace(line) == "" {
		return
	}
	if err := s.history.Add(line); err != nil {
		s.printError(fmt.Errorf("save history: %w", err))
	}
}

// fail reports an error that keeps a statement from running.
func (s *Shell) fail(err error) {
	s.printError(err)
	s.status = misuseStatus
}

func (s *Shell) printError(err error) {
	PrintError(s.streams.err, err)
}

// PrintError prints an error in the form that all errors of the shell have.
func PrintError(output io.Writer, err error) {
	fmt.Fprintln(output, "small-shell:", err) //nolint:errcheck // There is nowhere to report a failure.
}

func (s *Shell) runProgram(program syntax.Program) {
	for _, statement := range program {
		for _, pipeline := range statement.Pipelines {
			if pipeline.Condition == syntax.OnSuccess && s.status != 0 ||
				pipeline.Condition == syntax.OnFailure && s.status == 0 {
				continue
			}
			s.updateJobs()
			if statement.Background {
				s.runInBackground(pipeline)
			} else {
				s.runPipeline(pipeline)
			}
			if s.hasExited || s.interrupt != 0 {
				return
			}
		}
	}
}
