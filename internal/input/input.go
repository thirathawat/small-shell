// Package input reads the lines of a program for the shell.
package input

import (
	"errors"
	"io"
	"os"
	"strings"

	"github.com/thirathawat/small-shell/internal/history"
	"github.com/thirathawat/small-shell/internal/interp"
	"github.com/thirathawat/small-shell/internal/lineedit"
	"github.com/thirathawat/small-shell/internal/terminal"
)

// FromText reads the lines of text.
func FromText(text string) interp.LineReader {
	isEnd := false
	return func(bool) (string, error) {
		if isEnd {
			return "", io.EOF
		}
		line, rest, hasMore := strings.Cut(text, "\n")
		text, isEnd = rest, !hasMore
		return line, nil
	}
}

// FromFile reads lines byte by byte, so that a program that the shell starts gets the input after the
// line.
func FromFile(file io.Reader) interp.LineReader {
	return func(bool) (string, error) {
		var line []byte
		var next [1]byte
		for {
			_, err := io.ReadFull(file, next[:])
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return string(line), nil
			}
			if err != nil {
				return "", err
			}
			if next[0] == '\n' {
				return string(line), nil
			}
			line = append(line, next[0])
		}
	}
}

// FromTerminal lets the user edit each line in the terminal in. It writes prompts to out. Between lines,
// the terminal has the modes that programs expect.
func FromTerminal(in, out *os.File, lines *history.History, complete func(text string) (insert string, names []string)) interp.LineReader {
	return func(isContinuation bool) (line string, err error) {
		modes, err := terminal.ReadModes(in)
		if err != nil {
			return "", err
		}
		if err := terminal.SetModes(in, modes.Raw()); err != nil {
			return "", err
		}
		defer func() { err = errors.Join(err, terminal.SetModes(in, modes)) }()

		editor := lineedit.Editor{
			Input:    in,
			Output:   out,
			Width:    func() int { return terminal.Width(in) },
			History:  lines.Lines(),
			Complete: complete,
		}
		prompt := "$ "
		if isContinuation {
			prompt = "> "
		}
		line, err = editor.ReadLine(prompt)
		if errors.Is(err, lineedit.ErrInterrupted) {
			return "", interp.ErrCanceled
		}
		return line, err
	}
}
