// Package terminal controls the terminal that a shell and its programs share.
package terminal

import (
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
)

// Modes are the settings of a terminal, such as whether it shows what the user types.
type Modes struct {
	termios unix.Termios
}

// IsTerminal reports whether file is a terminal.
func IsTerminal(file *os.File) bool {
	_, err := ReadModes(file)
	return err == nil
}

// ReadModes returns the current modes of a terminal.
func ReadModes(file *os.File) (*Modes, error) {
	termios, err := unix.IoctlGetTermios(int(file.Fd()), getTermios)
	if err != nil {
		return nil, err
	}
	return &Modes{termios: *termios}, nil
}

// SetModes changes the modes of a terminal.
func SetModes(file *os.File, modes *Modes) error {
	return unix.IoctlSetTermios(int(file.Fd()), setTermios, &modes.termios)
}

// Raw returns the modes for a line editor: the terminal passes on each key at once, doesn't show it, and
// doesn't turn Control+C and similar keys into signals. Output works as before, so that programs in the
// background can still print lines.
func (m *Modes) Raw() *Modes {
	raw := *m
	raw.termios.Iflag &^= unix.ICRNL | unix.INLCR | unix.IGNCR | unix.IXON
	raw.termios.Lflag &^= unix.ICANON | unix.ECHO | unix.ISIG | unix.IEXTEN
	raw.termios.Cc[unix.VMIN] = 1
	raw.termios.Cc[unix.VTIME] = 0
	return &raw
}

// Width returns the number of columns of a terminal, or 80 if it doesn't say.
func Width(file *os.File) int {
	size, err := unix.IoctlGetWinsize(int(file.Fd()), unix.TIOCGWINSZ)
	if err != nil || size.Col == 0 {
		return 80
	}
	return int(size.Col)
}

// ForegroundGroup returns the process group that reads from the terminal and gets its signals.
func ForegroundGroup(file *os.File) (int, error) {
	return unix.IoctlGetInt(int(file.Fd()), unix.TIOCGPGRP)
}

// SetForegroundGroup makes a process group the foreground group.
func SetForegroundGroup(file *os.File, group int) error {
	// The system stops a background process that does this, unless it ignores the signal.
	signal.Ignore(syscall.SIGTTOU)
	err := unix.IoctlSetPointerInt(int(file.Fd()), unix.TIOCSPGRP, group)
	// Programs inherit ignored signals. Reset doesn't undo Ignore, but a handler isn't inherited.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGTTOU)
	return err
}
