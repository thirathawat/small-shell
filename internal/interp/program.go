package interp

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/thirathawat/small-shell/internal/terminal"
)

const (
	cannotRunStatus = 126
	notFoundStatus  = 127
)

// startDelay is how long a program can take to start before the shell checks that nothing holds it up.
const startDelay = 100 * time.Millisecond

var (
	errCommandNotFound    = errors.New("command not found")
	errNoWorkingDirectory = errors.New("the working directory no longer exists")
)

// processGroup is where a program of a job runs, so that the terminal can send signals to the whole job.
type processGroup struct {
	// id is 0 for the first program, which starts the group.
	id           int
	terminal     *os.File
	isForeground bool
}

// startProgram starts the program that a call names. If it can't, it prints an error and returns a
// process that has finished.
func (s *Shell) startProgram(call *call, group *processGroup) *process {
	started, err := s.startCall(call, group)
	if err != nil {
		PrintError(call.streams.err, pathError(call.args[0], err))
		if errors.Is(err, errCommandNotFound) || errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return &process{state: finished, status: notFoundStatus}
		}
		return &process{state: finished, status: cannotRunStatus}
	}
	process := &process{pid: started.Pid}
	started.Release() //nolint:errcheck // The shell waits for the ID itself, and an unused handle does no harm.
	return process
}

func (s *Shell) startCall(call *call, group *processGroup) (*os.Process, error) {
	variables := maps.Clone(s.variables)
	for _, a := range call.assignments {
		variables[a.name] = variable{value: a.value, isSet: true, isExported: true}
	}
	path, err := s.findProgram(call.args[0], variables["PATH"].value)
	if err != nil {
		return nil, err
	}
	// Another program may have removed the directory. The system would report the program as missing.
	if _, err := os.Stat(s.dir); errors.Is(err, fs.ErrNotExist) {
		return nil, errNoWorkingDirectory
	}
	var attributes *syscall.SysProcAttr
	if group != nil {
		attributes = &syscall.SysProcAttr{
			Setpgid:    true,
			Pgid:       group.id,
			Foreground: group.isForeground,
			Ctty:       int(group.terminal.Fd()),
		}
	}
	if group != nil && group.isForeground {
		started, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			keepStarting(group.terminal, started)
		}()
		defer func() {
			close(started)
			<-done
		}()
	}
	return startProcess(path, call.args, &os.ProcAttr{
		Dir:   s.dir,
		Env:   environment(variables),
		Files: []*os.File{call.streams.in, call.streams.out, call.streams.err},
		Sys:   attributes,
	})
}

// keepStarting continues the job in the foreground until started is closed. The user can stop a new
// process before it runs its program, and the shell would then wait for the start forever.
func keepStarting(tty *os.File, started <-chan struct{}) {
	ticker := time.NewTicker(startDelay)
	defer ticker.Stop()
	for {
		select {
		case <-started:
			return
		case <-ticker.C:
			// Without a job in the foreground, there is nothing to continue.
			if group, err := terminal.ForegroundGroup(tty); err == nil && group != unix.Getpgrp() {
				syscall.Kill(-group, syscall.SIGCONT) //nolint:errcheck // The job may just have ended.
			}
		}
	}
}

// startProcess starts the program at path. Like other shells, it runs a file without an executable
// format as a script for sh.
func startProcess(path string, args []string, attr *os.ProcAttr) (*os.Process, error) {
	process, err := os.StartProcess(path, args, attr)
	if errors.Is(err, syscall.ENOEXEC) {
		return os.StartProcess("/bin/sh", append([]string{"sh", path}, args[1:]...), attr)
	}
	return process, err
}

// findProgram returns the path of the program that a command name refers to. searchPath is the value of
// PATH. A name with a slash is returned as it is.
func (s *Shell) findProgram(name, searchPath string) (string, error) {
	if strings.Contains(name, "/") {
		return name, checkExecutable(s.resolve(name))
	}
	err := errCommandNotFound
	if name == "" {
		return "", err
	}
	for _, dir := range searchDirs(searchPath) {
		path := filepath.Join(dir, name)
		checkErr := checkExecutable(s.resolve(path))
		if checkErr == nil {
			return path, nil
		}
		// A file that can't run explains the failure better, unless another directory has one that can.
		if info, statErr := os.Stat(s.resolve(path)); statErr == nil && info.Mode().IsRegular() {
			err = checkErr
		}
	}
	return "", err
}

// searchDirs returns the directories in the value of PATH. An empty one is the working directory. Unlike
// in other shells, an empty value has none, because running programs from the working directory would be a
// surprise.
func searchDirs(searchPath string) []string {
	if searchPath == "" {
		return nil
	}
	return strings.Split(searchPath, ":")
}

func checkExecutable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return syscall.EISDIR
	}
	return unix.Access(path, unix.X_OK)
}
