# Security policy

## Supported versions

Security fixes apply to the latest version only.

## Report a vulnerability

Don't open a public issue for a security vulnerability. Instead,
[report it privately on GitHub][report]. In the report, include the following
information:

*   The version that you use.
*   The steps to reproduce the problem.
*   What an attacker can do.

A shell runs the commands that you give it, so a harmful command isn't a
vulnerability. The following problems are examples of vulnerabilities:

*   The value of a variable or the name of a file runs as a command.
*   Completion inserts the name of a file in a way that runs a command.
*   Other users can read the history file that the shell creates.

[report]: https://github.com/thirathawat/small-shell/security/advisories/new
