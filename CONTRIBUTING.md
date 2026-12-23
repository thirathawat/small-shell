# Contribute to Small shell

Bug reports, suggestions, and pull requests are welcome. Before you start a large
change, [open an issue][issues] to discuss it.

## Set up the project

1.  Install [Go](https://go.dev/doc/install), at the version in [`go.mod`](go.mod)
    or later, and [golangci-lint][golangci-lint], at the version in
    [`ci.yml`](.github/workflows/ci.yml).
1.  Make sure that the `dash` command exists. The tests compare results with it.
    macOS, Debian, and Ubuntu include it.
1.  Clone the repository:

    ```sh
    git clone https://github.com/thirathawat/small-shell.git
    cd small-shell
    ```

## Code layout

The code has the following packages:

| Package | Responsibility |
| --- | --- |
| `main` | Reads the arguments and connects the parts |
| `internal/syntax` | Parses commands, and reports what isn't supported |
| `internal/interp` | Expands and runs commands, and keeps variables and jobs |
| `internal/input` | Reads lines from the terminal, a file, or an argument |
| `internal/lineedit` | Lets the user edit a line |
| `internal/history` | Keeps the entered lines in a file |
| `internal/terminal` | Changes the modes and the foreground job of the terminal |
| `internal/ttytest` | Runs programs in a pseudo-terminal for tests |

## Make a change

What the shell supports must give the same result as `sh`. For what it doesn't
support, it must report an error.

1.  Add a test that fails without your change. For a script, add it to
    `TestMatchesDash` in [`main_test.go`](main_test.go). For keys and jobs, use a
    pseudo-terminal, as in [`interactive_test.go`](interactive_test.go).
1.  Make the change. Use only the standard library and `golang.org/x/sys`.
1.  If the behavior changes, update the [README](README.md).
1.  Run the same checks as CI:

    ```sh
    make test
    make lint
    make vuln
    ```

1.  Open a pull request that explains what changes and why.

[golangci-lint]: https://golangci-lint.run/docs/welcome/install/
[issues]: https://github.com/thirathawat/small-shell/issues
