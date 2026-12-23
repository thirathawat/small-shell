package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/thirathawat/small-shell/internal/ttytest"
)

const (
	controlC = "\x03"
	controlD = "\x04"
	controlZ = "\x1a"
)

// startInteractive starts small-shell in a terminal and waits for its first prompt.
func startInteractive(t *testing.T, env ...string) *ttytest.Terminal {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Dir = t.TempDir()
	cmd.Env = append([]string{
		runMainVariable + "=1", "PATH=" + os.Getenv("PATH"), "HOME=" + cmd.Dir, "PWD=" + cmd.Dir, "TERM=xterm", "GORACE=atexit_sleep_ms=0",
	}, env...)
	terminal := ttytest.Start(t, cmd)
	terminal.WaitFor(t, "$ ")
	return terminal
}

var controlSequence = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// enter types a line and returns what the command prints before the next prompt.
func enter(t *testing.T, terminal *ttytest.Terminal, line string) string {
	t.Helper()
	terminal.Type(t, line+"\r")
	terminal.WaitFor(t, "\r\n")
	return output(terminal.WaitFor(t, "$ "))
}

// output returns what programs printed, without what the editor writes to show the prompt.
func output(text string) string {
	text = strings.ReplaceAll(text, "\x1b[7m%\x1b[m"+strings.Repeat(" ", 79)+"\r", "")
	text = controlSequence.ReplaceAllString(text, "")
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "")
}

func checkOutput(t *testing.T, line, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s printed %q, want %q", line, got, want)
	}
}

func TestInteractiveSession(t *testing.T) {
	terminal := startInteractive(t)
	for _, tt := range []struct{ line, want string }{
		{"echo hello", "hello\n"},
		{"echo (", "small-shell: ( is not supported\n"},
		{"echo $?", "2\n"},
		{"", ""},
		{"echo a | cat", "a\n"},
		{"sh -c 'test -t 0 && echo terminal'", "terminal\n"},
	} {
		checkOutput(t, tt.line, enter(t, terminal, tt.line), tt.want)
	}
	terminal.Type(t, "false\r")
	terminal.WaitFor(t, "$ ")
	terminal.Type(t, controlD)
	if got := terminal.Wait(t); got != 1 {
		t.Errorf("exit status = %d, want 1", got)
	}
}

func TestInteractiveContinuesLines(t *testing.T) {
	terminal := startInteractive(t)
	terminal.Type(t, "echo 'a\r")
	terminal.WaitFor(t, "> ")
	terminal.Type(t, "b'\r")
	terminal.WaitFor(t, "\r\n")
	checkOutput(t, "echo with two lines", output(terminal.WaitFor(t, "$ ")), "a\nb\n")

	terminal.Type(t, "echo |\r")
	terminal.WaitFor(t, "> ")
	terminal.Type(t, controlC)
	terminal.WaitFor(t, "$ ")
	checkOutput(t, "echo $?", enter(t, terminal, "echo $?"), "130\n")
}

func TestControlCStopsProgramAndRestOfLine(t *testing.T) {
	terminal := startInteractive(t)
	terminal.Type(t, "echo ready; sleep 7; echo no\r")
	terminal.WaitFor(t, "\nready\r\n")
	terminal.WaitForProgram(t)
	terminal.Type(t, controlC)
	checkOutput(t, "sleep", output(terminal.WaitFor(t, "$ ")), "^C\n")
	checkOutput(t, "echo $?", enter(t, terminal, "echo $?"), "130\n")
}

func TestQuitKeyStopsProgram(t *testing.T) {
	terminal := startInteractive(t)
	terminal.Type(t, "sh -c 'echo ready; exec sleep 7'\r")
	terminal.WaitFor(t, "\nready\r\n")
	terminal.Type(t, "\x1c")
	checkOutput(t, "sleep", output(terminal.WaitFor(t, "$ ")), "^\\\nsmall-shell: quit\n")
}

func TestJobsReportsStoppedJobOnce(t *testing.T) {
	terminal := startInteractive(t)
	enter(t, terminal, "sh -c 'read x' &")
	checkOutput(t, "jobs", enter(t, terminal, "sh -c 'sleep 0.3'; jobs"), "[1]+  Stopped    sh -c 'read x'\n")
}

func TestJobStopsAndContinues(t *testing.T) {
	terminal := startInteractive(t)
	terminal.Type(t, "sleep 7 | sh -c 'echo ready; cat'\r")
	terminal.WaitFor(t, "\nready\r\n")
	terminal.Type(t, controlZ)
	stopped := "[1]+  Stopped    sleep 7 | sh -c 'echo ready; cat'\n"
	checkOutput(t, "sleep", output(terminal.WaitFor(t, "$ ")), "^Z\n"+stopped)
	checkOutput(t, "jobs", enter(t, terminal, "jobs"), stopped)
	checkOutput(t, "jobs | cat", enter(t, terminal, "jobs | cat"), stopped)
	checkOutput(t, "bg", enter(t, terminal, "bg"), "[1] sleep 7 | sh -c 'echo ready; cat' &\n")
	checkOutput(t, "jobs", enter(t, terminal, "jobs"), "[1]+  Running    sleep 7 | sh -c 'echo ready; cat'\n")
	checkOutput(t, "bg", enter(t, terminal, "bg"), "small-shell: bg: job 1 is already running\n")

	terminal.Type(t, "fg; echo no\r")
	terminal.WaitFor(t, "\r\n")
	terminal.WaitFor(t, "sleep 7 | sh -c 'echo ready; cat'\r\n")
	terminal.WaitForProgram(t)
	terminal.Type(t, controlC)
	checkOutput(t, "fg", output(terminal.WaitFor(t, "$ ")), "^C\n")
	checkOutput(t, "echo $?; jobs", enter(t, terminal, "echo $?; jobs"), "130\n")
}

func TestStatusOfStoppedJob(t *testing.T) {
	terminal := startInteractive(t)
	terminal.Type(t, "sh -c 'echo ready; sleep 7' && echo no\r")
	terminal.WaitFor(t, "\nready\r\n")
	terminal.Type(t, controlZ)
	terminal.WaitFor(t, "$ ")
	want := map[bool]string{true: "148\n", false: "146\n"}[syscall.SIGTSTP == 20]
	checkOutput(t, "echo $?", enter(t, terminal, "echo $?"), want)
}

func TestBackgroundJobs(t *testing.T) {
	terminal := startInteractive(t)
	started := regexp.MustCompile(`^\[\d\] \d+\n$`)
	for _, line := range []string{"sleep 6 &", "sleep 7 &", "sleep 8 | cat &"} {
		if got := enter(t, terminal, line); !started.MatchString(got) {
			t.Errorf("%s printed %q, want its number and process", line, got)
		}
	}
	checkOutput(t, "fg %9", enter(t, terminal, "fg %9"), "small-shell: fg: %9: no such job\n")
	terminal.Type(t, "fg %2\r")
	terminal.WaitFor(t, "\r\nsleep 7\r\n")
	terminal.WaitForProgram(t)
	terminal.Type(t, controlC)
	terminal.WaitFor(t, "$ ")
	checkOutput(t, "jobs", enter(t, terminal, "jobs"), "[1]   Running    sleep 6\n[3]+  Running    sleep 8 | cat\n")
}

func TestFinishedJobIsReportedOnce(t *testing.T) {
	terminal := startInteractive(t)
	enter(t, terminal, "mkfifo f g")
	enter(t, terminal, "sh -c 'read x < f; exit 3' &")
	enter(t, terminal, "sh -c 'read x < g' &")
	got := enter(t, terminal, "sh -c 'echo > f; echo > g; sleep 0.5'")
	want := "[1]   Exit 3     sh -c 'read x < f; exit 3'\n[2]+  Done       sh -c 'read x < g'\n"
	checkOutput(t, "finished jobs", got, want)
	checkOutput(t, "jobs", enter(t, terminal, "jobs"), "")
}

func TestPipelineStopsAsWhole(t *testing.T) {
	terminal := startInteractive(t)
	line := "sh -c 'kill -STOP $$' | sleep 20"
	checkOutput(t, line, enter(t, terminal, line), "\n[1]+  Stopped    "+line+"\n")
}

func TestStopSignalStopsJob(t *testing.T) {
	terminal := startInteractive(t)
	checkOutput(t, "kill -STOP", enter(t, terminal, "sh -c 'kill -STOP $$; exit 4'"),
		"\n[1]+  Stopped    sh -c 'kill -STOP $$; exit 4'\n")
	enter(t, terminal, "fg")
	checkOutput(t, "echo $?", enter(t, terminal, "echo $?"), "4\n")
}

func TestBackgroundJobThatReadsTerminalStops(t *testing.T) {
	terminal := startInteractive(t)
	enter(t, terminal, "sh -c 'read x; echo got $x' &")
	got := enter(t, terminal, "sleep 0.3")
	checkOutput(t, "background read", got, "[1]+  Stopped    sh -c 'read x; echo got $x'\n")
	terminal.Type(t, "fg\r")
	terminal.WaitFor(t, "$x'\r\n")
	terminal.WaitForProgram(t)
	terminal.Type(t, "typed\n")
	terminal.WaitFor(t, "got typed\r\n")
	terminal.WaitFor(t, "$ ")
}

func TestRestoresTerminalModes(t *testing.T) {
	showMode := `stty -a | tr ' ;' '\n\n' | grep -x -e echo -e -echo`
	terminal := startInteractive(t, "SHOW="+showMode, "STOP=stty -echo; kill -STOP $$; "+showMode)
	for _, tt := range []struct{ line, want string }{
		{"sh -c 'stty -echo; kill -KILL $$'", "small-shell: killed\n"},
		{`sh -c "$SHOW"`, "echo\n"},
		{`sh -c "$STOP"`, "\n[1]+  Stopped    sh -c \"$STOP\"\n"},
		{`sh -c "$SHOW"`, "echo\n"},
		{"fg", "sh -c \"$STOP\"\n-echo\n"},
		{"stty echo", ""},
		{"stty -echo", ""},
		{`sh -c "$SHOW"`, "-echo\n"},
	} {
		checkOutput(t, tt.line, enter(t, terminal, tt.line), tt.want)
	}
}

func TestInteractiveHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	terminal := startInteractive(t, "HISTFILE="+path)
	enter(t, terminal, "echo one")
	enter(t, terminal, "  ")
	checkOutput(t, "up", enter(t, terminal, "\x1b[A two"), "one two\n")
	checkOutput(t, "history", enter(t, terminal, "history 2"), "    2  echo one two\n    3  history 2\n")
	terminal.Type(t, "exit\r")
	terminal.Wait(t)

	terminal = startInteractive(t, "HISTFILE="+path)
	checkOutput(t, "history", enter(t, terminal, "history | head -n 2"), "    1  echo one\n    2  echo one two\n")
}

func TestInteractiveHistoryFile(t *testing.T) {
	home := t.TempDir()
	terminal := startInteractive(t, "HOME="+home)
	enter(t, terminal, "echo saved")
	content, err := os.ReadFile(filepath.Join(home, ".small_shell_history"))
	if err != nil || string(content) != "echo saved\n" {
		t.Errorf("history file = %q, error %v, want the line", content, err)
	}

	terminal = startInteractive(t, "HISTFILE=/missing/history")
	if got := enter(t, terminal, "echo a"); !strings.HasPrefix(got, "small-shell: save history: ") || !strings.HasSuffix(got, "a\n") {
		t.Errorf("first line printed %q, want an error and the output", got)
	}
	checkOutput(t, "second line", enter(t, terminal, "echo b"), "b\n")
}

func TestInteractiveCompletion(t *testing.T) {
	terminal := startInteractive(t)
	enter(t, terminal, "echo content > notes.txt")
	checkOutput(t, "completed line", enter(t, terminal, "cat n\t"), "content\n")
}
