package interp

import (
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
)

// findPaths returns the paths that match a field with wildcards, in order. It returns none if the field
// has no wildcards or nothing matches.
func (s *Shell) findPaths(f field) ([]string, error) {
	hasWildcard := false
	var steps []step
	for start := 0; start <= len(f); {
		end := start
		for end < len(f) && f[end].char != "/" {
			end++
		}
		step, err := newStep(f[start:end])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.text(), err)
		}
		hasWildcard = hasWildcard || step.pattern != ""
		steps = append(steps, step)
		start = end + 1
	}
	if !hasWildcard {
		return nil, nil
	}

	paths := []string{""}
	for i, step := range steps {
		var next []string
		for _, parent := range paths {
			if i > 0 {
				parent += "/"
			}
			next = append(next, s.follow(parent, step)...)
		}
		paths = next
	}
	paths = slices.DeleteFunc(paths, func(path string) bool {
		_, err := os.Lstat(s.resolve(path))
		return err != nil
	})
	slices.Sort(paths)
	return paths, nil
}

// follow returns the paths that a step leads to from parent, which is empty or ends with a slash. It
// doesn't check that the path of a step without wildcards exists.
func (s *Shell) follow(parent string, step step) []string {
	if step.pattern == "" {
		return []string{parent + step.text}
	}
	entries, err := os.ReadDir(s.resolve(parent + "."))
	if err != nil {
		return nil // As in other shells, a directory that can't be read has no matches.
	}
	var paths []string
	for _, entry := range entries {
		name := entry.Name()
		isHidden := strings.HasPrefix(name, ".") && !strings.HasPrefix(step.pattern, "\\.")
		if isMatch, err := path.Match(step.pattern, name); err == nil && isMatch && !isHidden {
			paths = append(paths, parent+name)
		}
	}
	return paths
}

// step is the part of a field between slashes.
type step struct {
	text string
	// pattern is the step in the syntax of path.Match, or empty if the step has no wildcards.
	pattern string
}

func newStep(f field) (step, error) {
	f = f.withoutEscapes()
	var pattern strings.Builder
	hasWildcard := false
	for i := 0; i < len(f); i++ {
		char := f[i].char
		switch {
		case f[i].isLiteral || !strings.Contains("*?[", char):
			pattern.WriteString("\\" + char)
		case char == "[":
			length := bracketLength(f[i:])
			if length == 0 {
				pattern.WriteString("\\[")
				continue
			}
			bracket, err := bracketPattern(f[i : i+length])
			if err != nil {
				return step{}, err
			}
			pattern.WriteString(bracket)
			hasWildcard = true
			i += length - 1
		default:
			pattern.WriteString(char)
			hasWildcard = true
		}
	}
	if !hasWildcard {
		return step{text: f.text()}, nil
	}
	return step{text: f.text(), pattern: pattern.String()}, nil
}

// withoutEscapes applies the backslashes that come from variables. The parser already applied those in
// the program, so they only matter for wildcards.
func (f field) withoutEscapes() field {
	var chars field
	for i := 0; i < len(f); i++ {
		char := f[i]
		if char.char == "\\" && !char.isLiteral && i+1 < len(f) {
			i++
			char = fieldChar{char: f[i].char, isLiteral: true}
		}
		chars = append(chars, char)
	}
	return chars
}

// bracketLength returns the length of the bracket expression that f starts with, such as [a-z], or 0 if
// the bracket is never closed. A closing bracket that comes first is an ordinary character.
func bracketLength(f field) int {
	first := 1
	if first < len(f) && f[first].isNegation() {
		first++
	}
	for i := first + 1; i < len(f); i++ {
		if f[i].char == "]" && !f[i].isLiteral {
			return i + 1
		}
	}
	return 0
}

func (c fieldChar) isNegation() bool {
	return !c.isLiteral && c.char == "!"
}

// bracketPattern converts a complete bracket expression to the syntax of path.Match.
func bracketPattern(f field) (string, error) {
	var pattern strings.Builder
	pattern.WriteString("[")
	chars := f[1 : len(f)-1]
	if chars[0].char == "^" && !chars[0].isLiteral {
		// Shells disagree on whether this is a negation.
		return "", errors.New("write [!...] instead of [^...]")
	}
	if chars[0].isNegation() {
		pattern.WriteString("^")
		chars = chars[1:]
	}
	rangeEnd := -1
	for i, c := range chars {
		// The end of a range can't start another one, as in [a-b-c].
		isRange := c.char == "-" && !c.isLiteral && i > rangeEnd+1 && i < len(chars)-1
		if isRange {
			rangeEnd = i + 1
		}
		if c.char == "[" && !c.isLiteral && i < len(chars)-1 && strings.Contains(":.=", chars[i+1].char) {
			return "", errors.New("character classes are not supported")
		}
		if !isRange {
			pattern.WriteString("\\")
		}
		pattern.WriteString(c.char)
	}
	return pattern.String() + "]", nil
}
