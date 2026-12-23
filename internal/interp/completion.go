package interp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thirathawat/small-shell/internal/syntax"
)

// Complete completes the last word of text as the name of a command or a file. It returns what to add to
// the text, which is empty if the possible names have nothing more in common.
func (s *Shell) Complete(text string) (insert string, names []string) {
	word, ok := syntax.ParseLastWord(text)
	if !ok {
		return "", nil
	}
	dir, prefix := "", word.Text
	if slash := strings.LastIndex(word.Text, "/"); slash >= 0 {
		dir, prefix = word.Text[:slash+1], word.Text[slash+1:]
	}
	switch {
	case !word.IsCommand || dir != "":
		names = s.fileNames(word, dir, prefix)
	case prefix != "":
		names = s.commandNames(prefix)
	}
	if len(names) == 0 {
		return "", nil
	}

	insert = syntax.Quote(commonPrefix(names)[len(prefix):], word.Quote)
	if len(names) == 1 && !strings.HasSuffix(names[0], "/") {
		if word.Quote != 0 {
			insert += string(word.Quote)
		}
		insert += " "
	}
	return insert, names
}

// fileNames returns the names in a directory that start with prefix. A slash follows the names of
// directories.
func (s *Shell) fileNames(word syntax.LastWord, dir, prefix string) []string {
	path := s.resolve(dir + ".")
	if word.IsInHome {
		path = s.variables["HOME"].value + dir
	}
	var names []string
	for _, name := range readNames(path, prefix) {
		// A symbolic link counts as what it points to.
		info, err := os.Stat(filepath.Join(path, name))
		switch {
		case err == nil && info.IsDir():
			names = append(names, name+"/")
		case !word.IsCommand || checkExecutable(filepath.Join(path, name)) == nil:
			names = append(names, name)
		}
	}
	return names
}

// commandNames returns the names of builtins and programs that start with prefix.
func (s *Shell) commandNames(prefix string) []string {
	var names []string
	for name := range builtins {
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	for _, dir := range searchDirs(s.variables["PATH"].value) {
		dir = s.resolve(filepath.Join(dir, "."))
		for _, name := range readNames(dir, prefix) {
			if checkExecutable(filepath.Join(dir, name)) == nil {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// readNames returns the names in a directory that start with prefix, in order. It leaves out hidden
// files unless prefix asks for them, and names that can't be typed on a line. A directory that can't be
// read has none.
func readNames(dir, prefix string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		isHidden := strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".")
		if strings.HasPrefix(name, prefix) && !isHidden && !strings.ContainsFunc(name, unicode.IsControl) {
			names = append(names, name)
		}
	}
	return names
}

// commonPrefix returns the longest text that all names start with, without splitting a character.
func commonPrefix(names []string) string {
	prefix := names[0]
	for _, name := range names[1:] {
		for !strings.HasPrefix(name, prefix) {
			_, size := utf8.DecodeLastRuneInString(prefix)
			prefix = prefix[:len(prefix)-size]
		}
	}
	return prefix
}
