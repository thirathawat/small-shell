// Command small-shell is an interactive shell.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/thirathawat/small-shell/internal/history"
	"github.com/thirathawat/small-shell/internal/input"
	"github.com/thirathawat/small-shell/internal/interp"
	"github.com/thirathawat/small-shell/internal/terminal"
)

const usage = `Run commands that you enter, or a program from the standard input.

Usage:
  small-shell               Read commands from the terminal or the standard input
  small-shell -c COMMANDS   Run COMMANDS and exit
  small-shell -h            Print this help
`

const (
	failureStatus = 1
	misuseStatus  = 2
)

func main() {
	os.Exit(run(os.Args[1:]))
}

// run runs small-shell and returns its exit status.
func run(args []string) int {
	switch {
	case len(args) == 0 && terminal.IsTerminal(os.Stdin) && terminal.IsTerminal(os.Stderr):
		return runInteractive()
	case len(args) == 0:
		return runProgram(input.FromFile(os.Stdin))
	case len(args) == 2 && args[0] == "-c":
		return runProgram(input.FromText(args[1]))
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help"):
		if _, err := io.WriteString(os.Stdout, usage); err != nil {
			return report(err, failureStatus)
		}
		return 0
	default:
		return report(errors.New("invalid arguments; run \"small-shell -h\" for usage"), misuseStatus)
	}
}

func runInteractive() int {
	lines, err := history.Open(historyPath())
	if err != nil {
		// The shell is still useful without its history.
		report(fmt.Errorf("read history: %w", err), 0)
		lines = &history.History{}
	}
	shell, err := interp.NewInteractive(lines)
	if err != nil {
		return report(err, failureStatus)
	}
	if err := shell.Run(input.FromTerminal(os.Stdin, os.Stderr, lines, shell.Complete)); err != nil {
		return report(err, failureStatus)
	}
	return shell.Status()
}

// historyPath returns the path of the history file, or an empty path if there is none.
func historyPath() string {
	if path, isSet := os.LookupEnv("HISTFILE"); isSet {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".small_shell_history")
}

func runProgram(readLine interp.LineReader) int {
	shell, err := interp.New()
	if err != nil {
		return report(err, failureStatus)
	}
	if err := shell.Run(readLine); err != nil {
		return report(err, failureStatus)
	}
	if received := shell.Interrupt(); received != 0 {
		return exitFromInterrupt(received, shell.Status())
	}
	return shell.Status()
}

func report(err error, status int) int {
	interp.PrintError(os.Stderr, err)
	return status
}

// exitFromInterrupt ends this process with the interrupt that the shell got, so that the program that started
// it can tell. It returns the status to exit with if that isn't possible: Go can't restore the default action
// of SIGQUIT, or that of SIGINT after a command in the background, for which the shell ignored it.
func exitFromInterrupt(received syscall.Signal, status int) int {
	if received != syscall.SIGINT {
		return status
	}
	signal.Reset(received)
	if err := syscall.Kill(os.Getpid(), received); err != nil {
		return report(fmt.Errorf("pass on the interrupt: %w", err), status)
	}
	time.Sleep(100 * time.Millisecond) // The signal can end the process a little later.
	return status
}
