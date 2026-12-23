# Small shell

[![CI][ci-badge]][ci]
[![License: MIT][license-badge]](LICENSE)

`small-shell` is a command-line shell for everyday commands on macOS and Linux. It
runs programs and pipelines, controls jobs, and completes the names of commands and
files. What it supports works as in `sh`, apart from the
[differences](#differences-from-sh) in this document. For what it doesn't support, it
reports an error instead of guessing. It's written in Go.

## Before you begin

Install [Go](https://go.dev/doc/install) 1.27.5 or later on macOS or Linux.

## Get started

1.  Install the command:

    ```sh
    go install github.com/thirathawat/small-shell@latest
    ```

    Go installs it in `$(go env GOPATH)/bin` unless you set `GOBIN`. Make sure
    that the directory is in your `PATH`.

1.  Start the shell:

    ```sh
    small-shell
    ```

1.  At the `$` prompt, enter a command:

    ```sh
    ls /usr | sort -r | head -n 3 && echo "Done in $PWD"
    ```

1.  To leave the shell, enter `exit` or press Control+D.

You can also run commands without a prompt:

```sh
small-shell -c 'echo one; echo two'
echo 'echo three' | small-shell
```

The exit status is that of the last command. For a summary of the options, run
`small-shell -h`.

Don't make `small-shell` your login shell. It has no configuration file, and other
programs expect a login shell to run scripts for `sh`.

## Syntax

| Syntax | Meaning |
| --- | --- |
| `a \| b` | Pass the output of `a` to `b` |
| `a; b` | Run `b` after `a` |
| `a && b`, `a \|\| b` | Run `b` only if `a` succeeds, or only if it fails |
| `a &` | Run `a` in the background |
| `< FILE`, `> FILE`, `>> FILE` | Read from a file, replace a file, or add to it |
| `2> FILE`, `2>> FILE`, `2>&1` | Redirect errors to a file, or to where the output goes |
| `'text'`, `"text"`, `\c` | Quote text, or a single character |
| `NAME=value`, `$NAME`, `${NAME}` | Set and use a variable |
| `$?` | The exit status of the last command |
| `~` | Your home directory |
| `*`, `?`, `[a-z]`, `[!a-z]` | The names of the files that match |
| `# text` | A comment |

There are no functions, loops, conditions such as `if`, command substitutions such as
`$(date)`, or here-documents. To run a script, use `sh`.

## Builtin commands

| Command | Description |
| --- | --- |
| `cd [DIRECTORY]` | Change the working directory. Without an argument, go to your home directory. `cd -` goes to the previous one. |
| `pwd` | Print the working directory. |
| `echo [-n] [TEXT]` | Print text. With `-n`, don't end the line. |
| `export [NAME[=VALUE]]` | Pass variables on to programs. Without a name, or with `-p`, print those that are passed on. |
| `unset NAME` | Remove variables. |
| `type NAME` | Show what a command name runs. |
| `history [COUNT]` | Show the lines that you entered, or only the last ones. |
| `jobs` | List the jobs in the background and those that have stopped. |
| `fg [%NUMBER]` | Continue a job in the foreground. |
| `bg [%NUMBER]` | Continue a stopped job in the background. |
| `exit [STATUS]` | Leave the shell. |

## Keys

| Key | Action |
| --- | --- |
| Tab | Complete the name of a command or a file. Press it twice to list the possible names. |
| Up, Down, Control+P, Control+N | Go through the history |
| Left, Right, Control+B, Control+F | Move the cursor |
| Home, End, Control+A, Control+E | Move to the start or the end of the line |
| Backspace, Delete, Control+H | Delete the character before or at the cursor |
| Control+U, Control+K | Delete to the start or to the end of the line |
| Control+W | Delete the word before the cursor |
| Control+L | Clear the screen |
| Control+C | Stop the program, or discard the line |
| Control+Z | Stop the program so that `fg` or `bg` can continue it |

If the output of a program doesn't end with a new line, the shell marks the place with a
highlighted `%` before it shows the prompt.

If Control+Z has no effect in the first moment of a program, press it again.

## History

The shell saves the lines that you enter at the prompt in `~/.small_shell_history`,
which only you can read. To use another file, set `HISTFILE` before you start the
shell. To save nothing, start the shell with an empty value:

```sh
HISTFILE= small-shell
```

A line that contains a password is saved like any other line.

## Differences from sh

The tests compare the results with [`dash`][dash], a common `sh` on Linux. The
following differences are intentional:

*   `a && b &` is an error. Only a single pipeline can run in the background.
*   Redirecting to or from a named pipe, or a path such as `/dev/stdout`, is an error.
*   You can't set or read the variables `CDPATH`, `IFS`, `LINENO`, `OPTIND`, `PPID`,
    `PS1`, `PS2`, and `PS4`, unless a variable comes from the environment. Then you can
    read it. If that variable is `CDPATH`, `cd NAME` is an error, but `cd ./NAME` works.
*   `[^a]` is an error, because shells disagree on its meaning. Use `[!a]`. Classes
    such as `[[:alpha:]]` are also errors.
*   `.*` doesn't match `.` and `..`.
*   Wildcards match whole characters, such as `ก`, and not single bytes.
*   If `PATH` is empty, the shell doesn't look for programs in the working directory.
*   Commands that only a shell can provide and that aren't in the table, such as `read`
    and `umask`, are errors. Others, such as `kill` and `test`, run as programs.
*   If the only file for a command in `PATH` can't be executed, the exit status is `126`,
    as in `bash`. Newer versions of `dash` return `127`.
*   If `cd` fails, its exit status is `1`, as in `bash`, and not `2`.
*   A backslash at the very end of the input is ignored.
*   A program that you start from a script on the standard input can read the lines
    after its own. In `dash`, the shell may already have read them.
*   The signal from Control+\\ ends the shell and its programs even if the program that
    starts the shell ignores it. The shell then exits with status `131`.
*   If you press Control+C while `small-shell -c` runs its last command, the shell always
    reports the interrupt. In `sh`, the exit status is that of the command if it handles
    Control+C itself.
*   If a program handles Control+C and ends within about a millisecond, a shell without a
    prompt can still run the next command.
*   After a command in the background, Control+C makes a shell without a prompt exit with
    status `130` instead of ending it by the signal. While such a command starts,
    Control+C can have no effect.
*   If another program moves the working directory, the shell stays at the old path.

## Contribute

To report a bug or suggest a change, [open an issue][issues]. To work on the code,
see [Contribute to Small shell](CONTRIBUTING.md). To report a vulnerability, follow
the [security policy](SECURITY.md).

## License

This project is available under the [MIT License](LICENSE).

[ci]: https://github.com/thirathawat/small-shell/actions/workflows/ci.yml
[ci-badge]: https://github.com/thirathawat/small-shell/actions/workflows/ci.yml/badge.svg?branch=main
[dash]: http://gondor.apana.org.au/~herbert/dash/
[issues]: https://github.com/thirathawat/small-shell/issues
[license-badge]: https://img.shields.io/badge/license-MIT-blue.svg
