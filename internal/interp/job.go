package interp

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/thirathawat/small-shell/internal/terminal"
)

// interruptDelay is how much later than a program the shell can notice an interrupt for both.
const interruptDelay = 100 * time.Millisecond

// job is a pipeline that the shell doesn't wait for, because it runs in the background or has stopped.
type job struct {
	number int
	// text is the source of the pipeline.
	text      string
	processes []*process
	// group is the ID of the process group of the programs, or 0 without job control.
	group int
	// modes are the modes of the terminal when the job stopped, or nil.
	modes *terminal.Modes
	// reported is the last state that the user saw.
	reported processState
}

func (j *job) state() processState {
	state := finished
	for _, p := range j.processes {
		// A job with a stopped program can't go on, even if a builtin still waits to write to it.
		if p.state == stopped {
			return stopped
		}
		state = min(state, p.state)
	}
	return state
}

// describe returns the line that shows a job to the user. The current job has a plus sign.
func (j *job) describe(isCurrent bool) string {
	marker := " "
	if isCurrent {
		marker = "+"
	}
	state := map[processState]string{running: "Running", stopped: "Stopped", finished: "Done"}[j.state()]
	if status := j.processes[len(j.processes)-1].status; j.state() == finished && status != 0 {
		state = fmt.Sprintf("Exit %d", status)
	}
	return fmt.Sprintf("[%d]%s  %-10s %s", j.number, marker, state, j.text)
}

// addJob adds a job at the end of the list. A job that wasn't in the list before gets the next number.
func (s *Shell) addJob(j *job) {
	if j.number == 0 {
		for _, other := range s.jobs {
			j.number = max(j.number, other.number)
		}
		j.number++
	}
	s.jobs = append(s.jobs, j)
}

func (s *Shell) removeJob(j *job) {
	s.jobs = slices.DeleteFunc(s.jobs, func(other *job) bool { return other == j })
}

func (s *Shell) jobsByNumber() []*job {
	return slices.SortedFunc(slices.Values(s.jobs), func(a, b *job) int { return a.number - b.number })
}

// currentJob returns the job that fg and bg use by default: the last one that stopped, or else the last
// one that started. It returns nil if there are no jobs.
func (s *Shell) currentJob() *job {
	var current *job
	for _, j := range s.jobs {
		if current == nil || j.state() == stopped || current.state() != stopped {
			current = j
		}
	}
	return current
}

// updateJobs finds out which programs of the jobs have stopped, continued, or finished.
func (s *Shell) updateJobs() {
	for _, j := range s.jobs {
		for _, p := range j.processes {
			p.poll()
		}
	}
}

// reportJobs tells the user which jobs have stopped or finished since the last report.
func (s *Shell) reportJobs() {
	s.updateJobs()
	current := s.currentJob()
	for _, j := range s.jobsByNumber() {
		if state := j.state(); state != j.reported && state != running {
			s.printMessage(j.describe(j == current))
		}
		j.reported = j.state()
	}
	s.forgetFinishedJobs()
}

func (s *Shell) forgetFinishedJobs() {
	s.jobs = slices.DeleteFunc(s.jobs, func(j *job) bool { return j.state() == finished })
}

func (s *Shell) printMessage(text string) {
	fmt.Fprintln(s.streams.err, text) //nolint:errcheck // There is nowhere to report a failure.
}

// waitInForeground waits until a job, which isn't in the list, finishes or stops, and sets the exit
// status. With job control, the job must have the terminal, and the shell takes it back. The modes are
// those from before the job.
func (s *Shell) waitInForeground(j *job, modes *terminal.Modes) {
	for _, p := range j.processes {
		if p.pid != 0 {
			p.wait(s.terminal != nil)
		}
		if p.state == stopped {
			// The others may not have got the signal, for example if they started after the user sent it.
			if err := syscall.Kill(-j.group, syscall.SIGTSTP); err != nil {
				s.printError(fmt.Errorf("stop the job: %w", err))
			}
		}
	}
	// A builtin can't finish while the program that reads its output has stopped.
	hasStopped := j.state() == stopped
	if !hasStopped {
		for _, p := range j.processes {
			p.wait(false)
		}
	}
	if s.terminal != nil {
		s.takeTerminal(j, modes)
	}
	if hasStopped {
		s.status = signalStatus + int(syscall.SIGTSTP)
		s.addJob(j)
		j.reported = stopped
		s.printMessage("\n" + j.describe(true))
		return
	}
	s.recordResult(j)
}

// recordResult sets the exit status from a finished job, and reports the signal that ended it.
func (s *Shell) recordResult(j *job) {
	last := j.processes[len(j.processes)-1]
	s.status = last.status
	i := slices.IndexFunc(j.processes, func(p *process) bool {
		return p.signal == syscall.SIGINT || p.signal == syscall.SIGQUIT
	})
	if s.terminal == nil {
		s.checkInterrupt(i >= 0)
	} else if i >= 0 {
		s.recordInterrupt(j.processes[i].signal)
		// The terminal showed the key, such as ^C, and the cursor is still behind it.
		s.printMessage("")
	}
	switch last.signal {
	case 0, syscall.SIGPIPE, syscall.SIGINT:
	default:
		s.printError(errors.New(last.signal.String()))
	}
}

// checkInterrupt records an interrupt that the shell got. If one ended a program, the same one can reach
// the shell a little later.
func (s *Shell) checkInterrupt(isLikely bool) {
	// Stop returns when the signals that this process already got are in the channel. A new channel takes
	// over first, so that no signal is lost.
	received := s.interrupts
	s.interrupts = make(chan os.Signal, 1)
	s.handleInterrupts()
	signal.Stop(received)
	select {
	case number := <-received:
		s.recordInterrupt(number)
		return
	default:
	}
	if !isLikely {
		return
	}
	select {
	case number := <-s.interrupts:
		s.recordInterrupt(number)
	case <-time.After(interruptDelay):
	}
}

// recordInterrupt makes the shell stop the statements that it runs.
func (s *Shell) recordInterrupt(number os.Signal) {
	s.interrupt = number.(syscall.Signal) // On Unix, there is no other type.
	s.status = signalStatus + int(s.interrupt)
}

// takeTerminal makes the shell the reader of the terminal again after a job. If the job didn't end by
// itself, the terminal gets back the modes from before it.
func (s *Shell) takeTerminal(j *job, modes *terminal.Modes) {
	if err := terminal.SetForegroundGroup(s.terminal, unix.Getpgrp()); err != nil {
		s.printError(fmt.Errorf("take back the terminal: %w", err))
	}
	wasKilled := slices.ContainsFunc(j.processes, func(p *process) bool { return p.signal != 0 })
	if j.state() != stopped && !wasKilled {
		return
	}
	if j.state() == stopped {
		jobModes, err := terminal.ReadModes(s.terminal)
		if err != nil {
			s.printError(fmt.Errorf("read the terminal modes: %w", err))
		}
		j.modes = jobModes
	}
	if err := terminal.SetModes(s.terminal, modes); err != nil {
		s.printError(fmt.Errorf("restore the terminal modes: %w", err))
	}
}

// continueJob lets the programs of a job run again.
func (s *Shell) continueJob(j *job) error {
	for _, p := range j.processes {
		if p.state == stopped {
			p.state = running
		}
	}
	j.reported = running
	return syscall.Kill(-j.group, syscall.SIGCONT)
}

func (s *Shell) listJobs(args []string, output *bufio.Writer) error {
	if len(args) > 0 {
		return errTooManyArguments
	}
	current := s.currentJob()
	for _, j := range s.jobsByNumber() {
		if _, err := fmt.Fprintln(output, j.describe(j == current)); err != nil {
			return err
		}
		j.reported = j.state()
	}
	s.forgetFinishedJobs()
	return nil
}

// foreground continues a job and waits for it.
func (s *Shell) foreground(args []string, output *bufio.Writer) error {
	j, err := s.findJob(args)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(output, j.text); err != nil {
		return err
	}
	if err := output.Flush(); err != nil {
		return err
	}
	modes, err := terminal.ReadModes(s.terminal)
	if err != nil {
		return err
	}
	if j.modes != nil {
		if err := terminal.SetModes(s.terminal, j.modes); err != nil {
			return err
		}
	}
	if err := terminal.SetForegroundGroup(s.terminal, j.group); err != nil {
		return err
	}
	if err := s.continueJob(j); err != nil {
		return errors.Join(err, terminal.SetForegroundGroup(s.terminal, unix.Getpgrp()))
	}
	s.removeJob(j)
	s.waitInForeground(j, modes)
	return exitStatus(s.status)
}

// background continues a stopped job without waiting for it.
func (s *Shell) background(args []string, output *bufio.Writer) error {
	j, err := s.findJob(args)
	if err != nil {
		return err
	}
	if j.state() == running {
		return fmt.Errorf("job %d is already running", j.number)
	}
	if err := s.continueJob(j); err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "[%d] %s &\n", j.number, j.text)
	return err
}

// findJob returns the unfinished job that the arguments of fg or bg name in the form %1, or the current
// job if there are none.
func (s *Shell) findJob(args []string) (*job, error) {
	if s.terminal == nil {
		return nil, errors.New("no job control outside an interactive shell")
	}
	if len(args) > 1 {
		return nil, errTooManyArguments
	}
	if len(args) == 0 {
		if j := s.currentJob(); j != nil && j.state() != finished {
			return j, nil
		}
		return nil, errors.New("no current job")
	}
	number, err := strconv.Atoi(strings.TrimPrefix(args[0], "%"))
	i := slices.IndexFunc(s.jobs, func(j *job) bool { return j.number == number && j.state() != finished })
	if err != nil || i < 0 {
		return nil, fmt.Errorf("%s: no such job", args[0])
	}
	return s.jobs[i], nil
}
