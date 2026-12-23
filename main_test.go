package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runMainVariable makes the test binary behave as small-shell.
const runMainVariable = "SMALL_SHELL_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMainVariable) != "" {
		if err := os.Unsetenv(runMainVariable); err != nil {
			panic(err)
		}
		main()
		return
	}
	os.Exit(m.Run())
}

// result is what a shell did with a script. Error messages differ between shells, so tests compare
// them separately.
type result struct {
	stdout string
	status int
}

// runShell runs a program in an empty directory with the given input.
func runShell(t *testing.T, input, name string, args ...string) (result, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{runMainVariable + "=1", "PATH=" + os.Getenv("PATH"), "HOME=/tmp", "PWD=" + cmd.Dir, "GORACE=atexit_sleep_ms=0"}
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// A program that keeps the output open must not make the test hang.
	cmd.WaitDelay = 5 * time.Second
	var exitErr *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exitErr) {
		t.Fatal(err)
	}
	status := cmd.ProcessState.ExitCode()
	if waitStatus, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && waitStatus.Signaled() {
		status = 128 + int(waitStatus.Signal())
	}
	return result{stdout: stdout.String(), status: status}, stderr.String()
}

func TestMatchesDash(t *testing.T) {
	dash, err := exec.LookPath("dash")
	if err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{
		"echo hello world",
		"echo -n a; echo b",
		"echo",
		"printf '[%s]' a 'b  c' \"\" d\\ e",
		`echo 'a\tb\\c\0101\01012' 'x\qy\' '\a\b\f\n\r\v'`,
		`echo 'a\cb' c; echo d`,
		`echo -n 'a\n'`,
		`echo '\101\7x\18\1234'`,
		"sh -c 'kill -INT $$'; echo $?",
		"unset OLDPWD; cd /usr; /usr/bin/env | grep -c '^OLDPWD=/'; /usr/bin/env | grep ^PWD=",
		"touch abc 'x*'; A='\\a*' B='x\\*'; echo $A $B \"$A\"; printf '[%s]' $A",
		"touch f; f/x; echo $?",
		"echo > tool; tool 2>/dev/null; echo $?",
		"mkdir dir; touch dir/x; A='d\\ir'; echo $A/* $A/x",
		"mkdir bin; echo 'echo $0' > bin/tool; chmod +x bin/tool; PATH=bin:$PATH; tool",
		"touch a b c -; echo [a-b-c] [a-b-] [-a] [!a-b-c]",
		"HOME='/*'; echo ~ ~/x",
		"unset PWD; sh -c 'echo $PWD' | grep -c /; echo [$PWD]",
		"echo a; echo b",
		"echo a\necho b",
		"echo 'a\nb'",
		"echo a \\\nb",
		"",
		"# note",

		"true && echo yes || echo no",
		"false && echo yes || echo no",
		"false || false || echo last",
		"false; echo $?; echo $?",
		"sh -c 'exit 7'; echo $?",
		"sh -c 'exit 7'",
		"false; exit",
		"exit 3; echo no",
		"exit 256",
		"exit x; echo no",
		"exit -1; echo no",
		"exit 3 > missing/f; echo no",
		"exit x | true; echo yes",
		"export 1A=2; echo no",
		"unset 1A; echo no",
		"false && true; echo $?",

		"echo one | cat",
		"printf 'b\\na\\n' | sort | head -n 1",
		"false | true; echo $?",
		"true | false; echo $?",
		"echo a | sh -c 'cat; exit 4'; echo $?",
		"echo unread | true; echo $?",
		"yes | head -n 2",
		"exit 3 | true; echo $?",
		"true | exit 3; echo $?",
		"cd / | true; pwd | grep -c '^/$'",
		"echo a | echo b",
		"missing_program | echo b",

		"echo a > f; cat f; cat < f",
		"echo a > f; echo b >> f; cat f",
		"echo long line > f; echo b > f; cat f",
		"sh -c 'echo out; echo err >&2' > f 2>&1; cat f",
		"sh -c 'echo out; echo err >&2' 2>&1 > f | cat; echo -; cat f",
		"sh -c 'echo err >&2' 2> f; sh -c 'echo err2 >&2' 2>> f; cat f",
		"echo hidden >&2; echo shown",
		"> f; cat f; echo $?",
		"echo a > f > g; cat f; echo -; cat g",
		"cat < missing; echo $?",
		"cat < missing || echo failed",
		"echo a > missing/f; echo $?",
		"cat < missing | echo still runs",
		"echo a > f | cat; cat f",
		"cd missing_directory 2> f || echo failed",
		"cat 2> f < missing; grep -c missing f",
		"missing_program 2> f; grep -c missing_program f",

		"missing_program; echo $?",
		"./missing_program; echo $?",
		"/; echo $?",
		"echo echo hi > f; ./f; echo $?",
		"echo 'echo \"$0 $1\"' > f; chmod +x f; ./f arg; echo $?",
		"mkdir bin; echo echo found > bin/tool; chmod +x bin/tool; cd bin; ./tool; cd ..; bin/tool",
		"sh -c 'kill -TERM $$'; echo $?",
		"sleep 0.1 & echo $?",
		"cat & sleep 0.1",
		"false & sh -c 'echo $?'",
		"echo a & sleep 0.1",
		"echo a | cat & sleep 0.5; echo b",
		"A=1 & echo [$A]",
		"cd / & pwd | grep -c '^/$'",
		"exit 3 & echo yes",
		"missing_program & echo $?",
		"sh -c 'kill -INT $$; echo survived' & sleep 0.2",
		"sh -c 'kill -INT $$' & sh -c 'kill -INT $$'; echo $?",
		"sh -c 'kill -KILL $$' | true; echo $?",

		"mkdir d; cd d && pwd | sed 's/.*\\///'; cd ..; ls",
		"cd /usr; cd bin; pwd; cd ../lib; pwd; cd -; pwd",
		"cd; pwd",
		"cd /usr/./bin/..; pwd",
		"mkdir real; ln -s real link; cd link; cd ..; ls",
		"cd missing || echo no; echo a > f; cd f || echo no",
		"type echo cd > /dev/null; echo $?",
		"type missing_program > /dev/null 2>&1; echo $?",

		"A=1; echo $A ${A}2 \"$A\" '$A' \"${A}b\"",
		"A=1 B=$A; echo $B",
		"A=1 B=$A sh -c 'echo $B'; echo [$A$B]",
		"echo \"[$MISSING]\" $MISSING end",
		"A='a  b\tc'; printf '[%s]' $A \"$A\" x$A''y",
		"A=' a '; printf '[%s]' x$A$A'y'",
		"E=; printf '[%s]' $E '' \"$E\" $E''",
		"C='echo hi'; $C",
		"E=; $E echo hi",
		"E=; $E; echo $?",
		"false; A=1; echo $?",
		"A='a;b|c>d'; echo $A",
		"A=1; A=2 sh -c 'echo $A'; echo $A",
		"A=1; sh -c 'echo [$A]'",
		"A=1; export A; A=2; sh -c 'echo $A'",
		"export A=1 B; B=2; sh -c 'echo $A$B'",
		"export A=1; unset A; sh -c 'echo [$A]'; echo [$A]",
		"export A; sh -c 'echo ${A-unset}'",
		"unset MISSING; echo $?",
		"A='x y'; export B=$A; echo \"$B\"",
		"A=1 | true; echo [$A]",
		"echo $HOME; HOME=/usr cd; pwd; echo $HOME",
		"cd /usr; echo $PWD $OLDPWD | grep -c '^/usr /'",
		"mkdir bin; echo echo found > bin/tool; chmod +x bin/tool; PATH=$PWD/bin tool",
		"mkdir bin; echo echo found > bin/tool; chmod +x bin/tool; PATH=bin:$PATH; tool; cd bin; tool || echo no",

		"echo ~ ~/a '~' a~ x=~",
		"HOME='/a  b'; printf '[%s]' ~ ~/c",
		"A=~/x:~; echo $A",
		"unset HOME; echo ~",
		"cd ~; pwd",

		"touch b.txt a.txt c.md .hidden.txt; echo *.txt; echo *; echo .h*; echo ?.md; echo '*'.txt \"*\" \\*",
		"touch a1 a2 b1 b2 ']' '-' '!'; echo a[12]; echo [ab]1; echo [!a]1; echo []]; echo [a-b]?; echo [-x] [x-] [!]] [x!]",
		"echo *.none [a a] [] [!] [z",
		"touch '[a' 'a*b' axb 'a b'; echo a'*'b a*b; printf '[%s]' a?b",
		"touch a-b; echo a[a'-'z]b a[a-z]b",
		"mkdir -p d/e f; touch d/e/x d/e/y f/x top; echo */*; echo d/*/x; echo */; echo d//e/*; echo ./f/*; echo */e/x; echo f/../f/*",
		"mkdir d; touch d/x; echo $PWD/d/* | grep -c '/d/x$'; echo /usr/bi[n]",
		"touch x; A='*'; echo $A \"$A\"; B=$A; echo \"$B\"",
		"touch a.txt; A=*.txt; echo $A \"$A\"",
		"touch 'a b.txt'; printf '[%s]' *.txt",
		"touch x; echo a > *; ls",
		"mkdir d; chmod 0 d; echo d/*; chmod 755 d",
		"touch d; echo d/*",
		"ln -s missing link; echo l*",
	} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			got, stderr := runShell(t, "", os.Args[0], "-c", script)
			want, _ := runShell(t, "", dash, "-c", script)
			if got != want {
				t.Errorf("small-shell -c %q = %+v, want %+v as in dash; stderr: %s", script, got, want, stderr)
			}
		})
	}
}

// The dash on some systems matches bytes instead of characters, and none of the wildcards after an
// unclosed bracket.
func TestWildcardsMatchCharacters(t *testing.T) {
	got, _ := runShell(t, "", os.Args[0], "-c", "touch ก ข '[a'; echo ?; echo [ก-ค]; echo [a*")
	if want := "ก ข\nก ข\n[a\n"; got.stdout != want {
		t.Errorf("wildcards printed %q, want %q", got.stdout, want)
	}
}

func TestExpansionKeepsInvalidUTF8(t *testing.T) {
	got, _ := runShell(t, "", os.Args[0], "-c", "A=x\xff; echo $A y\xfe*")
	if want := "x\xff y\xfe*\n"; got.stdout != want {
		t.Errorf("echo printed %q, want %q", got.stdout, want)
	}
}

func TestExport(t *testing.T) {
	got, _ := runShell(t, "", os.Args[0], "-c", "unset PATH HOME PWD GORACE OLDPWD; export B=\"it's\" A='x y' C; export; export -p")
	list := "export A='x y'\nexport B='it'\\''s'\nexport C\n"
	if want := (result{stdout: list + list}); got != want {
		t.Errorf("export = %+v, want %+v", got, want)
	}
}

// Shells disagree on this status: bash and older versions of dash return 126, and newer ones 127.
func TestStatusOfFileThatCannotRun(t *testing.T) {
	script := "mkdir bin; echo echo found > bin/tool; PATH=bin:/bin:/usr/bin tool"
	got, _ := runShell(t, "", os.Args[0], "-c", script)
	if want := (result{status: 126}); got != want {
		t.Errorf("small-shell -c %q = %+v, want %+v", script, got, want)
	}
}

// Other shells look in the working directory here, which can run a program by surprise.
func TestEmptyPathFindsNothing(t *testing.T) {
	for _, script := range []string{"echo echo ran > tool; /bin/chmod +x tool; unset PATH; tool", "echo echo ran > tool; /bin/chmod +x tool; PATH=; tool"} {
		if got, _ := runShell(t, "", os.Args[0], "-c", script); got != (result{status: 127}) {
			t.Errorf("small-shell -c %q = %+v, want status 127", script, got)
		}
	}
}

// Opening a named pipe waits for the other side, which would block the shell.
func TestRejectsNamedPipe(t *testing.T) {
	for _, script := range []string{"mkfifo p; echo hi > p | true", "mkfifo p; cat < p", "mkfifo p; sleep 9 >> p"} {
		got, stderr := runShell(t, "", os.Args[0], "-c", script)
		if want := "small-shell: p: redirecting to or from a named pipe is not supported\n"; stderr != want {
			t.Errorf("small-shell -c %q = %+v, stderr %q, want stderr %q", script, got, stderr, want)
		}
	}
}

func TestExitStatusOfInvalidProgram(t *testing.T) {
	tests := []struct {
		script string
		want   result
	}{
		{"echo a\necho (\necho b", result{stdout: "a\n", status: 2}},
		{"echo 'a", result{status: 2}},
		{"echo a |", result{status: 2}},
		{"echo `date`; echo b", result{status: 2}},
	}
	for _, tt := range tests {
		got, stderr := runShell(t, "", os.Args[0], "-c", tt.script)
		if got != tt.want || !strings.HasPrefix(stderr, "small-shell: ") {
			t.Errorf("small-shell -c %q = %+v, stderr %q, want %+v and an error message", tt.script, got, stderr, tt.want)
		}
	}
}

func TestReadsProgramFromInput(t *testing.T) {
	tests := map[string]struct {
		input string
		want  result
	}{
		"lines":                              {"echo a\necho b\n", result{stdout: "a\nb\n"}},
		"no final newline":                   {"echo a\nexit 4", result{stdout: "a\n", status: 4}},
		"statement over lines":               {"echo 'a\nb' |\ncat\n", result{stdout: "a\nb\n"}},
		"a program reads the next lines":     {"cat\nhello\n", result{stdout: "hello\n"}},
		"a program reads only what it needs": {"head -c 0\necho a\n", result{stdout: "a\n"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got, stderr := runShell(t, tt.input, os.Args[0]); got != tt.want {
				t.Errorf("small-shell with input %q = %+v, want %+v; stderr: %s", tt.input, got, tt.want, stderr)
			}
		})
	}
}

func TestErrorMessages(t *testing.T) {
	tests := []struct{ script, want string }{
		{"missing_program", "small-shell: missing_program: command not found\n"},
		{"fg", "small-shell: fg: no job control outside an interactive shell\n"},
		{"history", "small-shell: history: no history outside an interactive shell\n"},
		{"cat < missing", "small-shell: missing: no such file or directory\n"},
		{"cd missing", "small-shell: cd: missing: no such file or directory\n"},
		{"cd a b", "small-shell: cd: too many arguments\n"},
		{"exit x", "small-shell: exit: x: not a number from 0 up\n"},
		{"type umask", "small-shell: type: not found: umask\n"},
		{"type nope gone", "small-shell: type: not found: nope gone\n"},
		{"umask 077", "small-shell: umask: not supported\n"},
		{"echo hi >&2", "hi\n"},
		{"export 1A=2", "small-shell: export: 1A=2: not a valid name\n"},
		{"unset A-B", "small-shell: unset: A-B: not a valid name\n"},
		{"unset -f A", "small-shell: unset: -f: option not supported\n"},
		{"E=export; $E A=1", "small-shell: export: must be written out, not come from a variable\n"},
		{"echo a > /dev/stdout", "small-shell: /dev/stdout: redirecting to or from a stream of the shell is not supported\n"},
		{"cat < /dev/fd/0", "small-shell: /dev/fd/0: redirecting to or from a stream of the shell is not supported\n"},
		{"echo [^a]", "small-shell: [^a]: write [!...] instead of [^...]\n"},
		{"cd -P /usr", "small-shell: cd: -P: option not supported\n"},
		{"pwd -P", "small-shell: pwd: -P: option not supported\n"},
		{"mkdir d; cd d; /bin/rmdir ../d; cat", "small-shell: cat: the working directory no longer exists\n"},
		{"export PS1", "small-shell: export: PS1: not supported\n"},
		{"IFS=: export A=1", "small-shell: IFS: not supported\n"},
		{"CDPATH=/usr", "small-shell: CDPATH: not supported\n"},
		{"echo $PPID", "small-shell: PPID: not supported\n"},
		{"IFS=:", "small-shell: IFS: not supported\n"},
		{"export IFS=:", "small-shell: export: IFS: not supported\n"},
		{"echo [[:alpha:]]", "small-shell: [[:alpha:]]: character classes are not supported\n"},
	}
	for _, tt := range tests {
		if got, stderr := runShell(t, "", os.Args[0], "-c", tt.script); stderr != tt.want {
			t.Errorf("small-shell -c %q printed error %q, want %q; result: %+v", tt.script, stderr, tt.want, got)
		}
	}
}

func TestTypeDescribesCommands(t *testing.T) {
	got, _ := runShell(t, "", os.Args[0], "-c", "echo > tool; chmod +x tool; type cd; type ./tool; type sh")
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	if want := "cd is a shell builtin\n./tool is ./tool\nsh is " + sh + "\n"; got.stdout != want {
		t.Errorf("type printed %q, want %q", got.stdout, want)
	}
}

func TestBuiltinReportsWriteError(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("this system has no /dev/full")
	}
	if got, stderr := runShell(t, "", os.Args[0], "-c", "echo a > /dev/full"); got.status != 1 || stderr == "" {
		t.Errorf("echo to a full disk = %+v, stderr %q, want status 1 and an error message", got, stderr)
	}
}

func TestArguments(t *testing.T) {
	tests := []struct {
		args   []string
		status int
		stdout string
	}{
		{[]string{"-h"}, 0, usage},
		{[]string{"--help"}, 0, usage},
		{[]string{"-c"}, 2, ""},
		{[]string{"-c", "echo a", "b"}, 2, ""},
		{[]string{"script.sh"}, 2, ""},
		{[]string{"-x"}, 2, ""},
	}
	for _, tt := range tests {
		got, stderr := runShell(t, "", os.Args[0], tt.args...)
		if want := (result{stdout: tt.stdout, status: tt.status}); got != want || (stderr == "") != (tt.status == 0) {
			t.Errorf("small-shell %q = %+v, stderr %q, want %+v", tt.args, got, stderr, want)
		}
	}
}

// The terminal sends an interrupt to the shell and to the program that it runs.
func TestInterruptStopsProgram(t *testing.T) {
	got, _ := runShell(t, "", os.Args[0], "-c", "sleep 1 > f 2> f & sh -c 'kill -INT $PPID; kill -INT $$'; echo no")
	if want := (result{status: 128 + int(syscall.SIGINT)}); got != want {
		t.Errorf("small-shell with an interrupted command = %+v, want %+v", got, want)
	}
}

func TestIgnoredInterruptStaysIgnored(t *testing.T) {
	script := "trap '' INT; " + runMainVariable + `=1 "$0" -c "sh -c 'kill -INT \$\$; echo child'; echo after"`
	got, _ := runShell(t, "", "/bin/sh", "-c", script, os.Args[0])
	if want := (result{stdout: "child\nafter\n"}); got != want {
		t.Errorf("small-shell with an ignored interrupt = %+v, want %+v", got, want)
	}
}

func TestBuiltinReportsLargeWriteErrorOnce(t *testing.T) {
	long := strings.Repeat("x", 100_000)
	if _, stderr := runShell(t, "", os.Args[0], "-c", "echo "+long+" | true"); stderr != "" {
		t.Errorf("echo into a closed pipe printed error %q, want none", stderr)
	}
	cmd := exec.Command(os.Args[0], "-c", "echo "+long)
	cmd.Env = append(os.Environ(), runMainVariable+"=1")
	readOnly, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stdout, cmd.Stderr = readOnly, &stderr
	var exitErr *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || strings.Count(stderr.String(), "\n") != 1 {
		t.Errorf("echo to a read-only file: error %v, stderr %q, want exit status 1 and one message", err, stderr.String())
	}
}

func TestSetsWorkingDirectoryVariable(t *testing.T) {
	for _, env := range [][]string{nil, {"PWD=/wrong"}} {
		cmd := exec.Command(os.Args[0], "-c", "pwd; echo $PWD; /usr/bin/env | /usr/bin/grep ^PWD=")
		cmd.Dir = t.TempDir()
		cmd.Env = append([]string{runMainVariable + "=1"}, env...)
		output, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		dir, rest, _ := strings.Cut(string(output), "\n")
		if want := dir + "\nPWD=" + dir + "\n"; rest != want || !strings.HasPrefix(dir, "/") {
			t.Errorf("with environment %q, pwd = %q and the variable shows %q, want %q", env, dir, rest, want)
		}
	}
}

func TestInheritedCDPathIsReported(t *testing.T) {
	for _, target := range []string{"bin", ".bin"} {
		cmd := exec.Command(os.Args[0], "-c", "cd ./bin && cd .. && cd "+target)
		cmd.Dir = t.TempDir()
		cmd.Env = []string{runMainVariable + "=1", "CDPATH=/usr"}
		if err := os.Mkdir(filepath.Join(cmd.Dir, "bin"), 0o700); err != nil {
			t.Fatal(err)
		}
		output, err := cmd.CombinedOutput()
		if want := "small-shell: cd: CDPATH: not supported\n"; err == nil || string(output) != want {
			t.Errorf("cd %s with CDPATH printed %q, error %v, want %q and an error", target, output, err, want)
		}
	}
}

func TestExportSkipsInvalidNames(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-c", "export; /usr/bin/env | /usr/bin/grep A.B")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{runMainVariable + "=1", "PWD=" + cmd.Dir, "A.B=1"}
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(output); strings.Contains(got, "export A.B") || !strings.HasSuffix(got, "\nA.B=1\n") {
		t.Errorf("export and env printed %q, want A.B only from env", got)
	}
}

// Other shells may also return the directory itself and its parent, which is rarely what the user wants.
func TestHiddenWildcardSkipsDots(t *testing.T) {
	got, _ := runShell(t, "", os.Args[0], "-c", "touch .a; echo .*")
	if want := (result{stdout: ".a\n"}); got != want {
		t.Errorf("small-shell echo .* = %+v, want %+v", got, want)
	}
}

func TestInterruptOfAnyCommandStopsProgram(t *testing.T) {
	got, _ := runShell(t, "", os.Args[0], "-c", "sh -c 'kill -INT $PPID; kill -INT $$' | echo x; echo no")
	if want := (result{stdout: "x\n", status: 128 + int(syscall.SIGINT)}); got != want {
		t.Errorf("small-shell with an interrupted pipeline = %+v, want %+v", got, want)
	}
}

func TestBackgroundIgnoresQuitIfInterruptIsIgnored(t *testing.T) {
	script := "trap '' INT; " + runMainVariable + `=1 "$0" -c "sh -c 'kill -QUIT \$\$; echo survived' & sleep 0.3"`
	got, _ := runShell(t, "", "/bin/sh", "-c", script, os.Args[0])
	if want := (result{stdout: "survived\n"}); got != want {
		t.Errorf("small-shell with a background job = %+v, want %+v", got, want)
	}
}

func TestInterruptThatCommandSurvivesStopsProgram(t *testing.T) {
	for _, script := range []string{
		// The pause gives the shell time to notice the signal before the command ends.
		"sh -c 'kill -INT $PPID; sleep 0.1'; echo no",
		"sh -c 'trap \"echo handled\" INT; kill -INT $PPID; sleep 0.1; kill -INT $$'; echo no",
	} {
		got, _ := runShell(t, "", os.Args[0], "-c", script)
		want, _ := runShell(t, "", "dash", "-c", script)
		if got != want || got.status != 128+int(syscall.SIGINT) {
			t.Errorf("small-shell -c %q = %+v, want %+v as in dash", script, got, want)
		}
	}
}

func TestQuitStopsProgramIfInterruptIsIgnored(t *testing.T) {
	script := "trap '' INT; " + runMainVariable + `=1 exec "$0" -c "sh -c 'kill -QUIT \$PPID; kill -QUIT \$\$'; echo no"`
	got, _ := runShell(t, "", "/bin/sh", "-c", script, os.Args[0])
	if want := (result{status: 128 + int(syscall.SIGQUIT)}); got != want {
		t.Errorf("small-shell with a quit command = %+v, want %+v", got, want)
	}
}

func TestQuitStopsProgram(t *testing.T) {
	got, stderr := runShell(t, "", os.Args[0], "-c", "sh -c 'kill -QUIT $PPID; kill -QUIT $$'; echo no")
	if want := (result{status: 128 + int(syscall.SIGQUIT)}); got != want || strings.Contains(stderr, "goroutine") {
		t.Errorf("small-shell with a quit command = %+v, stderr %q, want %+v", got, stderr, want)
	}
}

func TestInterruptEndsWaitForInput(t *testing.T) {
	for _, tt := range []struct {
		line       string
		signal     syscall.Signal
		isSignaled bool
	}{
		{"echo ready\n", syscall.SIGINT, true},
		{"true & echo ready\n", syscall.SIGINT, false},
		{"echo ready\n", syscall.SIGQUIT, false},
	} {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), runMainVariable+"=1")
		input, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(input, tt.line); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(output, make([]byte, len("ready\n"))); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Process.Signal(tt.signal); err != nil {
			t.Fatal(err)
		}
		timer := time.AfterFunc(5*time.Second, func() {
			if err := input.Close(); err != nil {
				t.Error(err)
			}
		})
		err = cmd.Wait()
		timer.Stop()
		status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
		if !ok {
			t.Fatalf("process state is %T, want a wait status", cmd.ProcessState.Sys())
		}
		got := status.ExitStatus()
		if status.Signaled() {
			got = 128 + int(status.Signal())
		}
		if want := 128 + int(tt.signal); got != want || status.Signaled() != tt.isSignaled {
			t.Errorf("after line %q and signal %v the shell ended with status %d, signaled %t (%v), want %d, %t",
				tt.line, tt.signal, got, status.Signaled(), err, want, tt.isSignaled)
		}
	}
}
