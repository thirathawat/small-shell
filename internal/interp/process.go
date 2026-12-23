package interp

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// processState says whether a process, or a job as a whole, still runs.
type processState int

const (
	running processState = iota
	stopped
	finished
)

// process is a command that has started.
type process struct {
	// pid is 0 for a builtin and for a program that didn't start.
	pid int
	// builtinStatus delivers the exit status of a builtin that runs beside the shell. It is nil otherwise.
	builtinStatus <-chan int
	state         processState
	// status is the exit status of a command that has finished.
	status int
	// signal is the signal that ended a program, or 0.
	signal syscall.Signal
}

// wait waits until a process has finished, or until it has stopped if canStop is set.
func (p *process) wait(canStop bool) {
	if p.builtinStatus != nil && p.state == running {
		p.finish(<-p.builtinStatus)
	}
	options := 0
	if canStop {
		options = syscall.WUNTRACED
	}
	for p.state == running {
		p.check(options)
	}
}

// poll updates the state of a process without waiting.
func (p *process) poll() {
	if p.pid == 0 {
		select {
		case status := <-p.builtinStatus:
			p.finish(status)
		default:
		}
		return
	}
	for p.state != finished && p.check(syscall.WNOHANG|syscall.WUNTRACED|unix.WCONTINUED) {
	}
}

// check asks the system for the next change of a program, and reports whether there was one. The options
// are those of the wait4 system call.
func (p *process) check(options int) bool {
	var status syscall.WaitStatus
	pid, err := syscall.Wait4(p.pid, &status, options, nil)
	// On macOS, WaitStatus mixes up a program that continued and one that got SIGSTOP. Both look stopped
	// there, and the signal tells them apart.
	looksStopped := status&0xff == 0x7f
	hasContinued := status.Continued()
	if looksStopped {
		hasContinued = syscall.Signal(status>>8) == syscall.SIGCONT
	}
	switch {
	case errors.Is(err, syscall.EINTR):
		return true
	case err != nil:
		// The only other error is that the program doesn't exist, so its status is unknown.
		p.finish(failureStatus)
	case pid == 0:
		return false
	case hasContinued:
		p.state = running
	case looksStopped:
		p.state = stopped
	case status.Signaled():
		p.signal = status.Signal()
		p.finish(signalStatus + int(p.signal))
	default:
		p.finish(status.ExitStatus())
	}
	return true
}

func (p *process) finish(status int) {
	p.state, p.status = finished, status
}
