package interp

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/thirathawat/small-shell/internal/syntax"
)

// expandArgs expands words to arguments. A word can become any number of them: spaces in the value of
// a variable separate arguments, and wildcards stand for the names of files.
func (s *Shell) expandArgs(words []syntax.Word) ([]string, error) {
	var args []string
	for i, word := range words {
		// The parser didn't see that the words after it are assignments.
		if i > 0 && len(args) > 0 && args[0] == "export" && !words[0].IsLiteral("export") {
			return nil, errors.New("export: must be written out, not come from a variable")
		}
		if word.IsAssignment {
			text, err := s.expandText(word)
			if err != nil {
				return nil, err
			}
			args = append(args, text)
			continue
		}
		fields, err := s.splitWord(word)
		if err != nil {
			return nil, err
		}
		for _, field := range fields {
			paths, err := s.findPaths(field)
			if err != nil {
				return nil, err
			}
			if len(paths) == 0 {
				paths = []string{field.text()}
			}
			args = append(args, paths...)
		}
	}
	return args, nil
}

// expandText expands a word to exactly one argument, without looking for files.
func (s *Shell) expandText(word syntax.Word) (string, error) {
	var text strings.Builder
	for _, part := range word.Parts {
		value, err := s.partValue(part)
		if err != nil {
			return "", err
		}
		text.WriteString(value)
	}
	return text.String(), nil
}

func (s *Shell) partValue(part syntax.Part) (string, error) {
	switch part.Kind {
	case syntax.Variable:
		return s.value(part.Text)
	case syntax.Status:
		return strconv.Itoa(s.status), nil
	case syntax.Home:
		if home := s.variables["HOME"]; home.isSet {
			return home.value, nil
		}
		return "~", nil
	default:
		return part.Text, nil
	}
}

// field is an argument before the expansion of wildcards.
type field []fieldChar

type fieldChar struct {
	// char is one character, or one byte that isn't valid UTF-8.
	char string
	// isLiteral is set if the character can't be a wildcard, because it was quoted.
	isLiteral bool
}

func (f field) text() string {
	var text strings.Builder
	for _, c := range f {
		text.WriteString(c.char)
	}
	return text.String()
}

// splitWord expands a word and splits it at the spaces that come from variables outside quotes. A word
// with only empty variables has no fields.
func (s *Shell) splitWord(word syntax.Word) ([]field, error) {
	var fields []field
	var current field
	hasField := false
	for _, part := range word.Parts {
		value, err := s.partValue(part)
		if err != nil {
			return nil, err
		}
		isSplit := !part.Quoted && part.Kind != syntax.Text
		hasField = hasField || !isSplit
		for value != "" {
			_, size := utf8.DecodeRuneInString(value)
			char := value[:size]
			value = value[size:]
			if isSplit && strings.Contains(" \t\n", char) {
				if hasField {
					fields = append(fields, current)
				}
				current, hasField = nil, false
				continue
			}
			current = append(current, fieldChar{char: char, isLiteral: part.Quoted})
			hasField = true
		}
	}
	if hasField {
		fields = append(fields, current)
	}
	return fields, nil
}
