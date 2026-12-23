package interp

import (
	"fmt"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/thirathawat/small-shell/internal/syntax"
	"github.com/thirathawat/small-shell/internal/terminal"
)

func (s *Shell) runPipeline(pipeline syntax.Pipeline) {
	var modes *terminal.Modes
	if s.terminal != nil {
		var err error
		if modes, err = terminal.ReadModes(s.terminal); err != nil {
			s.fail(fmt.Errorf("read the terminal modes: %w", err))
			return
		}
	}
	s.waitInForeground(s.startPipeline(pipeline, s.streams.in, true), modes)
}

// runInBackground starts a pipeline and adds it to the jobs if it has programs.
func (s *Shell) runInBackground(pipeline syntax.Pipeline) {
	in := s.streams.in
	if s.terminal == nil {
		// Without job control, nothing else keeps the pipeline from taking the input and the interrupts
		// that are meant for the shell.
		null, err := os.Open(os.DevNull)
		if err != nil {
			s.fail(err)
			return
		}
		defer openFiles{null}.close()
		in = null
		defer s.ignoreInterrupts()()
	}
	j := s.startPipeline(pipeline, in, false)
	s.status = 0
	if !slices.ContainsFunc(j.processes, func(p *process) bool { return p.pid != 0 }) {
		// Builtins finish by themselves, so there is nothing to manage.
		for _, p := range j.processes {
			p.wait(false)
		}
		return
	}
	s.addJob(j)
	if s.terminal != nil {
		s.printMessage(fmt.Sprintf("[%d] %d", j.number, j.group))
	}
}

// ignoreInterrupts makes the programs that start before the call of restore ignore interrupts.
func (s *Shell) ignoreInterrupts() (restore func()) {
	signal.Ignore(syscall.SIGINT, syscall.SIGQUIT)
	return func() {
		// Reset alone doesn't undo Ignore.
		s.handleInterrupts()
	}
}

// startPipeline starts commands, each reading the output of the one before it. The first one reads from
// in. In the foreground, a builtin that is the only command changes the shell and has finished on
// return. All other commands run in a copy of the shell.
func (s *Shell) startPipeline(pipeline syntax.Pipeline, in *os.File, isForeground bool) *job {
	j := &job{text: pipeline.Text}
	for i, command := range pipeline.Commands {
		place := place{
			streams: streams{in: in, out: s.streams.out, err: s.streams.err},
			isShell: isForeground && len(pipeline.Commands) == 1,
		}
		if i > 0 {
			place.pipes = append(place.pipes, in)
		}
		if i < len(pipeline.Commands)-1 {
			reader, writer, err := os.Pipe()
			if err != nil {
				place.pipes.close()
				s.printError(fmt.Errorf("connect commands: %w", err))
				j.processes = append(j.processes, &process{state: finished, status: failureStatus})
				return j
			}
			place.streams.out = writer
			place.pipes = append(place.pipes, writer)
			in = reader
		}
		if s.terminal != nil {
			place.group = &processGroup{id: j.group, terminal: s.terminal, isForeground: isForeground}
		}
		shell := s
		if !place.isShell {
			shell = s.clone()
		}
		started := shell.startCommand(command, place)
		if s.terminal != nil && j.group == 0 {
			j.group = started.pid
		}
		j.processes = append(j.processes, started)
	}
	return j
}

// place is where a command of a pipeline runs.
type place struct {
	streams streams
	// pipes are the files to close when the command no longer needs them.
	pipes openFiles
	// isShell is set if a builtin changes the shell itself, which then waits for it.
	isShell bool
	// group is where a program runs with job control. Without it, group is nil.
	group *processGroup
}

func (s *Shell) startCommand(command syntax.Command, place place) *process {
	call, err := s.prepare(command, place.streams)
	files := append(call.redirected, place.pipes...)
	if err != nil {
		defer files.close()
		PrintError(call.streams.err, err)
		s.exitAfterError(call)
		return &process{state: finished, status: misuseStatus}
	}
	if !call.isBuiltin() {
		defer files.close()
		return s.startProgram(call, place.group)
	}
	if place.isShell {
		defer files.close()
		return &process{state: finished, status: s.runBuiltin(call)}
	}
	status := make(chan int, 1)
	go func() {
		result := s.runBuiltin(call)
		files.close()
		status <- result
	}()
	return &process{builtinStatus: status}
}
