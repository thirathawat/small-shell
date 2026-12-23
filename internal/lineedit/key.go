package lineedit

import (
	"io"
	"unicode/utf8"
)

// keyCode says what a key does.
type keyCode int

const (
	keyUnknown keyCode = iota
	keyText
	keyEnter
	keyTab
	keyInterrupt
	// keyEOF ends the input if the line is empty, and otherwise deletes a character.
	keyEOF
	keyBackspace
	keyDelete
	keyDeleteToStart
	keyDeleteToEnd
	keyDeleteWord
	keyClear
	keyUp
	keyDown
	keyRight
	keyLeft
	keyHome
	keyEnd
)

// key is a key that the user pressed. Only keyText has text.
type key struct {
	code keyCode
	text string
}

// controlKeys maps the bytes that terminals send for control characters.
var controlKeys = map[byte]keyCode{
	'\r': keyEnter,
	'\n': keyEnter,
	'\t': keyTab,
	0x7f: keyBackspace,

	control('A'): keyHome,
	control('B'): keyLeft,
	control('C'): keyInterrupt,
	control('D'): keyEOF,
	control('E'): keyEnd,
	control('F'): keyRight,
	control('H'): keyBackspace,
	control('K'): keyDeleteToEnd,
	control('L'): keyClear,
	control('N'): keyDown,
	control('P'): keyUp,
	control('U'): keyDeleteToStart,
	control('W'): keyDeleteWord,
}

// sequenceKeys maps the last byte of an escape sequence.
var sequenceKeys = map[byte]keyCode{
	'A': keyUp,
	'B': keyDown,
	'C': keyRight,
	'D': keyLeft,
	'F': keyEnd,
	'H': keyHome,
}

// numberedKeys maps the number in an escape sequence that ends with ~.
var numberedKeys = map[string]keyCode{
	"1": keyHome,
	"3": keyDelete,
	"4": keyEnd,
	"7": keyHome,
	"8": keyEnd,
}

const escape = 0x1b

// control returns the byte that a terminal sends for a letter with the Control key.
func control(letter byte) byte {
	return letter & 0x1f
}

func readKey(input io.Reader) (key, error) {
	first, err := readByte(input)
	if err != nil {
		return key{}, err
	}
	if first == escape {
		return readSequence(input)
	}
	if first < ' ' || first == 0x7f {
		return key{code: controlKeys[first]}, nil
	}

	text := []byte{first}
	for !utf8.FullRune(text) {
		next, err := readByte(input)
		if err != nil {
			return key{}, err
		}
		text = append(text, next)
	}
	return key{code: keyText, text: string(text)}, nil
}

// readSequence reads the rest of a key that sends an escape character, such as ESC [ 3 ~ or ESC O H.
func readSequence(input io.Reader) (key, error) {
	kind, err := readByte(input)
	if err != nil || kind != '[' && kind != 'O' {
		return key{}, err
	}
	var parameters []byte
	for {
		next, err := readByte(input)
		if err != nil {
			return key{}, err
		}
		if next == '~' {
			return key{code: numberedKeys[string(parameters)]}, nil
		}
		if next >= '@' {
			return key{code: sequenceKeys[next]}, nil
		}
		parameters = append(parameters, next)
	}
}

func readByte(input io.Reader) (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(input, b[:])
	return b[0], err
}
