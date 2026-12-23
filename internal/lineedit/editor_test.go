package lineedit

import (
	"errors"
	"io"
	"strings"
	"testing"
)

const (
	up, down, right, left = "\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D"
	home, end, deleteKey  = "\x1b[H", "\x1b[F", "\x1b[3~"
	backspace             = "\x7f"
)

// readLine sends keys to an editor and returns the result with what the screen shows at the end.
func readLine(t *testing.T, keys string, editor Editor) (string, *screen, error) {
	t.Helper()
	screen := &screen{width: 20}
	editor.Input = strings.NewReader(keys)
	editor.Output = screen
	editor.Width = func() int { return screen.width }
	line, err := editor.ReadLine("$ ")
	return line, screen, err
}

func TestReadLineEdits(t *testing.T) {
	tests := map[string]struct{ keys, want string }{
		"typing":                       {"echo hi", "echo hi"},
		"insert before cursor":         {"helo" + left + "l", "hello"},
		"insert after moving right":    {"ac" + left + left + right + "b", "abc"},
		"movement stops at the ends":   {left + "a" + right + right + "b", "ab"},
		"home and end":                 {"b" + home + "a" + end + "c", "abc"},
		"other home and end sequences": {"b\x1b[1~a\x1b[4~c\x1bOHx\x1bOFy", "xabcy"},
		"control A, E, B, and F":       {"b\x01a\x05d\x02c\x06e", "abcde"},
		"backspace":                    {"abc" + left + backspace, "ac"},
		"control H":                    {"ab\x08", "a"},
		"backspace at the start":       {"a" + home + backspace, "a"},
		"delete":                       {"abc" + home + deleteKey, "bc"},
		"delete at the end":            {"a" + deleteKey, "a"},
		"control D deletes":            {"ab" + home + "\x04", "b"},
		"control K":                    {"abc" + left + "\x0b", "ab"},
		"control U":                    {"abc" + left + "\x15", "c"},
		"control W":                    {"echo one  two  \x17", "echo one  "},
		"control W in a word":          {"echo two" + left + "\x17", "echo o"},
		"modified arrow":               {"ab\x1b[1;5Dc", "acb"},
		"unknown keys":                 {"a\x1b[15~\x1b[Zb\x00\x1bx", "ab"},
		"Thai vowels and tone marks":   {"กี่ข" + left + backspace, "ข"},
		"Thai movement":                {"กี่" + left + "ข", "ขกี่"},
		"Thai deletion":                {"กี่ข" + home + deleteKey, "ข"},
		"invalid UTF-8":                {"a\xffb" + left + left + backspace, "\xffb"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, _, err := readLine(t, tt.keys+"\r", Editor{})
			if err != nil || got != tt.want {
				t.Errorf("ReadLine with keys %q = %q, error %v, want %q", tt.keys, got, err, tt.want)
			}
		})
	}
}

func TestReadLineShowsText(t *testing.T) {
	tests := map[string]struct{ keys, want string }{
		"typing":                 {"echo", "$ echo|"},
		"cursor in the line":     {"echo" + left + left, "$ ec|ho"},
		"deleted text":           {"echo" + left + backspace, "$ ec|o"},
		"Thai":                   {"กี่ข" + left, "$ กี่|ข"},
		"wide characters":        {"漢字" + left, "$ 漢|字"},
		"full row":               {strings.Repeat("a", 18), "$ " + strings.Repeat("a", 18) + "\n|"},
		"second row":             {strings.Repeat("a", 19), "$ " + strings.Repeat("a", 18) + "\na|"},
		"back to the first row":  {strings.Repeat("a", 20) + home, "$ |" + strings.Repeat("a", 18) + "\naa"},
		"row removed":            {strings.Repeat("a", 19) + backspace + backspace, "$ " + strings.Repeat("a", 17) + "|"},
		"wide at the end of row": {strings.Repeat("a", 17) + "漢", "$ " + strings.Repeat("a", 17) + "\n漢|"},
		"cleared screen":         {"ab" + left + "\x0c", "$ a|b"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, screen, err := readLine(t, tt.keys, Editor{})
			if !errors.Is(err, io.EOF) {
				t.Fatalf("ReadLine error = %v, want %v", err, io.EOF)
			}
			if got := screen.String(); got != tt.want {
				t.Errorf("after keys %q the screen shows\n%s\nwant\n%s", tt.keys, got, tt.want)
			}
		})
	}
}

func TestReadLineKeepsUnfinishedRow(t *testing.T) {
	tests := map[string]struct{ output, want string }{
		"empty row":     {"hello\r\n", "hello\n$ |"},
		"part of a row": {"hello", "hello%\n$ |"},
		"last column":   {strings.Repeat("a", 19), strings.Repeat("a", 19) + "%\n$ |"},
		"full row":      {strings.Repeat("a", 20), strings.Repeat("a", 20) + "\n$ |"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			screen := &screen{width: 20}
			if _, err := screen.Write([]byte(tt.output)); err != nil {
				t.Fatal(err)
			}
			editor := Editor{Input: strings.NewReader(""), Output: screen, Width: func() int { return screen.width }}
			if _, err := editor.ReadLine("$ "); !errors.Is(err, io.EOF) {
				t.Fatalf("ReadLine error = %v, want %v", err, io.EOF)
			}
			if got := screen.String(); got != tt.want {
				t.Errorf("after output %q the screen shows\n%s\nwant\n%s", tt.output, got, tt.want)
			}
		})
	}
}

func TestReadLineEnds(t *testing.T) {
	tests := map[string]struct {
		keys, line string
		err        error
		screen     string
	}{
		"enter":                      {"ab" + left + "\r", "ab", nil, "$ ab\n|"},
		"enter after a full row":     {strings.Repeat("a", 18) + "\r", strings.Repeat("a", 18), nil, "$ " + strings.Repeat("a", 18) + "\n\n|"},
		"control C":                  {"ab" + left + "\x03", "", ErrInterrupted, "$ ab^C\n|"},
		"control D on an empty line": {"\x04", "", io.EOF, "$\n|"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			line, screen, err := readLine(t, tt.keys, Editor{})
			if line != tt.line || !errors.Is(err, tt.err) || screen.String() != tt.screen {
				t.Errorf("ReadLine with keys %q = %q, error %v, screen\n%s\nwant %q, error %v, screen\n%s",
					tt.keys, line, err, screen, tt.line, tt.err, tt.screen)
			}
		})
	}
}

func TestReadLineReadsNothingAfterEnter(t *testing.T) {
	input := strings.NewReader("a\rrest")
	editor := Editor{Input: input, Output: io.Discard, Width: func() int { return 80 }}
	if _, err := editor.ReadLine("$ "); err != nil {
		t.Fatal(err)
	}
	if rest, err := io.ReadAll(input); err != nil || string(rest) != "rest" {
		t.Errorf("input after ReadLine = %q, error %v, want %q", rest, err, "rest")
	}
}

func TestReadLineRecallsHistory(t *testing.T) {
	history := []string{"first", "second\tline"}
	tests := map[string]struct{ keys, line, screen string }{
		"last":                  {up, "second\tline", "$ second^Iline|"},
		"first":                 {up + up, "first", "$ first|"},
		"stops at the first":    {up + up + up, "first", "$ first|"},
		"back to the new line":  {"new" + up + up + down + down, "new", "$ new|"},
		"stops at the new line": {"new" + down, "new", "$ new|"},
		"edited":                {up + up + "ly", "firstly", "$ firstly|"},
		"control P and N":       {"\x10\x10\x0e", "second\tline", "$ second^Iline|"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, screen, err := readLine(t, tt.keys, Editor{History: history})
			if !errors.Is(err, io.EOF) {
				t.Fatalf("ReadLine error = %v, want %v", err, io.EOF)
			}
			line, _, err := readLine(t, tt.keys+"\r", Editor{History: history})
			if err != nil || line != tt.line || screen.String() != tt.screen {
				t.Errorf("ReadLine with keys %q = %q, error %v, screen %s, want %q, screen %s", tt.keys, line, err, screen, tt.line, tt.screen)
			}
		})
	}
}

func TestReadLineCompletes(t *testing.T) {
	complete := func(text string) (string, []string) {
		switch text {
		case "ec":
			return "ho ", nil
		case "a":
			return "b", []string{"abc", "abd"}
		case "ab":
			return "", []string{"abc", "abd", "กี่", "abcdefgh"}
		default:
			return "", nil
		}
	}
	tests := map[string]struct {
		keys, screen string
		bells        int
	}{
		"only match":              {"ec\t", "$ echo |", 0},
		"before the cursor":       {"ecx" + left + "\t", "$ echo |x", 0},
		"no match":                {"x\t", "$ x|", 1},
		"common part":             {"a\t", "$ ab|", 0},
		"several matches":         {"ab\t", "$ ab|", 1},
		"list":                    {"ab\t\t", "$ ab\nabc       abd\nกี่         abcdefgh\n$ ab|", 1},
		"another key in between":  {"ab\t" + left + right + "\t", "$ ab|", 2},
		"list with cursor inside": {"abz" + left + "\t\t", "$ abz\nabc       abd\nกี่         abcdefgh\n$ ab|z", 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, screen, err := readLine(t, tt.keys, Editor{Complete: complete})
			if !errors.Is(err, io.EOF) {
				t.Fatalf("ReadLine error = %v, want %v", err, io.EOF)
			}
			if screen.String() != tt.screen || screen.bells != tt.bells {
				t.Errorf("after keys %q the screen shows\n%s\nwith %d bells, want\n%s\nwith %d bells", tt.keys, screen, screen.bells, tt.screen, tt.bells)
			}
		})
	}
}
