package lineedit

import (
	"fmt"
	"strings"
	"unicode"
)

// startRow moves to an empty row, and marks output before it that has no line end. The editor can't ask
// for the column of the cursor, so it writes one full row: after a row with output, that ends on the next
// row, and otherwise on the same one, where the prompt replaces it.
func (s *session) startRow() {
	s.write("\x1b[7m%\x1b[m" + strings.Repeat(" ", s.editor.Width()-1) + "\r")
}

// draw replaces the prompt and the line on the screen, and puts the cursor in its place.
func (s *session) draw() {
	var output strings.Builder
	if s.cursorRow > 0 {
		fmt.Fprintf(&output, "\x1b[%dA", s.cursorRow)
	}
	output.WriteString("\r\x1b[J" + s.prompt + printable(s.line))

	width := s.editor.Width()
	end := locate(s.prompt+s.line, width)
	if end.column == 0 && end.row > 0 {
		// The terminal stays on a full row until the next character.
		output.WriteString("\r\n")
	}
	cursor := locate(s.prompt+s.line[:s.cursor], width)
	if rows := end.row - cursor.row; rows > 0 {
		fmt.Fprintf(&output, "\x1b[%dA", rows)
	}
	output.WriteString("\r")
	if cursor.column > 0 {
		fmt.Fprintf(&output, "\x1b[%dC", cursor.column)
	}
	s.write(output.String())
	s.cursorRow = cursor.row
}

// leave writes text after the line and starts a new drawing area below it. The text ends with a new row.
func (s *session) leave(text string) {
	s.moveTo(len(s.line))
	s.write(text)
	s.cursorRow = 0
}

// position is a place on the screen, counted from the start of the prompt.
type position struct {
	row, column int
}

// locate returns the position after text on a screen with the given number of columns.
func locate(text string, width int) position {
	var p position
	for _, char := range printable(text) {
		columns := columnCount(char)
		if p.column+columns > width {
			p = position{row: p.row + 1}
		}
		p.column += columns
		if p.column == width {
			p = position{row: p.row + 1}
		}
	}
	return p
}

// printable replaces control characters with a form such as ^I, so that they can't move the cursor.
func printable(text string) string {
	if strings.IndexFunc(text, unicode.IsControl) < 0 {
		return text
	}
	var result strings.Builder
	for _, char := range text {
		switch {
		case char < ' ' || char == 0x7f:
			result.WriteString("^" + string(char^0x40))
		case unicode.IsControl(char):
			result.WriteRune(unicode.ReplacementChar)
		default:
			result.WriteRune(char)
		}
	}
	return result.String()
}

// formatColumns arranges names in rows of equal columns. Each row ends with a new line.
func formatColumns(names []string, width int) string {
	const gap = 2
	columnWidth := 0
	for _, name := range names {
		columnWidth = max(columnWidth, textWidth(name)+gap)
	}
	perRow := max(1, width/columnWidth)
	var output strings.Builder
	for i, name := range names {
		output.WriteString(printable(name))
		if (i+1)%perRow == 0 || i == len(names)-1 {
			output.WriteString("\r\n")
		} else {
			output.WriteString(strings.Repeat(" ", columnWidth-textWidth(name)))
		}
	}
	return output.String()
}

func textWidth(text string) int {
	width := 0
	for _, char := range printable(text) {
		width += columnCount(char)
	}
	return width
}

// isMark reports whether a character shares the columns of the character before it.
func isMark(char rune) bool {
	return unicode.In(char, unicode.Mn, unicode.Me, unicode.Cf)
}

// wideCharacters take two columns. The table has the common blocks of Unicode's East Asian Width.
var wideCharacters = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x1100, Hi: 0x115f, Stride: 1},
		{Lo: 0x2e80, Hi: 0x303e, Stride: 1},
		{Lo: 0x3041, Hi: 0xa4cf, Stride: 1},
		{Lo: 0xac00, Hi: 0xd7a3, Stride: 1},
		{Lo: 0xf900, Hi: 0xfaff, Stride: 1},
		{Lo: 0xfe30, Hi: 0xfe6f, Stride: 1},
		{Lo: 0xff00, Hi: 0xff60, Stride: 1},
		{Lo: 0xffe0, Hi: 0xffe6, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0x1f300, Hi: 0x1f64f, Stride: 1},
		{Lo: 0x1f680, Hi: 0x1f6ff, Stride: 1},
		{Lo: 0x1f900, Hi: 0x1faff, Stride: 1},
		{Lo: 0x20000, Hi: 0x3fffd, Stride: 1},
	},
}

func columnCount(char rune) int {
	switch {
	case isMark(char):
		return 0
	case unicode.Is(wideCharacters, char):
		return 2
	default:
		return 1
	}
}
