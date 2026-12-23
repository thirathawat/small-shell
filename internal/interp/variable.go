package interp

import (
	"bufio"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/thirathawat/small-shell/internal/syntax"
)

type variable struct {
	value string
	// isSet is false for a variable that only has isExported, from exporting it before its first value.
	isSet bool
	// isExported is set if programs get the variable in their environment.
	isExported bool
}

// unsupportedVariables have a meaning in other shells but not here. Setting them would silently have no
// effect, and other shells give most of them a value.
var unsupportedVariables = []string{"CDPATH", "IFS", "LINENO", "OPTIND", "PPID", "PS1", "PS2", "PS4"}

// assign sets a variable that the user names.
func (s *Shell) assign(a assignment) error {
	if slices.Contains(unsupportedVariables, a.name) {
		return unsupportedError(a.name)
	}
	s.setVariable(a.name, a.value)
	return nil
}

// value returns the value of a variable that the user names. It is empty if the variable isn't set.
func (s *Shell) value(name string) (string, error) {
	v := s.variables[name]
	if !v.isSet && slices.Contains(unsupportedVariables, name) {
		return "", unsupportedError(name)
	}
	return v.value, nil
}

func (s *Shell) setVariable(name, value string) {
	s.variables[name] = variable{value: value, isSet: true, isExported: s.variables[name].isExported}
}

// restoreVariable returns a function that gives a variable the state that it has now.
func (s *Shell) restoreVariable(name string) (restore func()) {
	old, exists := s.variables[name]
	return func() {
		if exists {
			s.variables[name] = old
		} else {
			delete(s.variables, name)
		}
	}
}

// environment returns the exported variables in the form NAME=value.
func environment(variables map[string]variable) []string {
	var entries []string
	for name, v := range variables {
		if v.isExported && v.isSet {
			entries = append(entries, name+"="+v.value)
		}
	}
	return entries
}

// export passes variables on to programs, after setting those in the form NAME=value. Without
// arguments, it prints the exported variables as commands.
func (s *Shell) export(args []string, output *bufio.Writer) error {
	if len(args) == 0 || len(args) == 1 && args[0] == "-p" {
		return s.printExported(output)
	}
	if err := rejectOptions(args); err != nil {
		return err
	}
	for _, arg := range args {
		name, value, hasValue := strings.Cut(arg, "=")
		if !syntax.IsName(name) {
			return invalidNameError(arg)
		}
		if hasValue {
			if err := s.assign(assignment{name: name, value: value}); err != nil {
				return err
			}
		} else if _, err := s.value(name); err != nil {
			return err
		}
		v := s.variables[name]
		v.isExported = true
		s.variables[name] = v
	}
	return nil
}

func (s *Shell) printExported(output *bufio.Writer) error {
	for _, name := range slices.Sorted(maps.Keys(s.variables)) {
		v := s.variables[name]
		// The environment can have names that the shell can't read back.
		if !v.isExported || !syntax.IsName(name) {
			continue
		}
		line := "export " + name
		if v.isSet {
			line += "='" + strings.ReplaceAll(v.value, "'", `'\''`) + "'"
		}
		if _, err := fmt.Fprintln(output, line); err != nil {
			return err
		}
	}
	return nil
}

func (s *Shell) unset(args []string, _ *bufio.Writer) error {
	if err := rejectOptions(args); err != nil {
		return err
	}
	for _, name := range args {
		if !syntax.IsName(name) {
			return invalidNameError(name)
		}
		delete(s.variables, name)
	}
	return nil
}

func unsupportedError(name string) error {
	return statusError{fmt.Errorf("%s: not supported", name), misuseStatus}
}

func invalidNameError(text string) error {
	return statusError{fmt.Errorf("%s: not a valid name", text), misuseStatus}
}
