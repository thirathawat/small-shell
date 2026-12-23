// Package syntax parses the part of the POSIX shell language that small-shell supports.
//
// It reports an error for the rest of the language, so that a command never runs with a different
// meaning than it has in sh.
package syntax

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrIncomplete reports that a program ends in the middle of a statement, so more input can
// complete it.
var ErrIncomplete = errors.New("syntax error: unexpected end of input")

// reservedWords have a meaning in sh when they are the first word of a command.
var reservedWords = []string{
	"!", "{", "}", "case", "do", "done", "elif", "else", "esac", "fi", "for", "if", "in", "then", "until", "while",
}

// Parse parses the source of a program. If it returns ErrIncomplete, add a line end and the next line to
// the source and parse it again. A backslash before a final line end doesn't make a program incomplete.
func Parse(source string) (Program, error) {
	p := parser{source: joinContinuedLines(source)}
	var program Program
	for {
		p.skipLines()
		if p.isAtEnd() {
			return program, nil
		}
		statement, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		program = append(program, statement)
	}
}

// joinContinuedLines removes each backslash before a line end, and the line end, except in single quotes
// and comments. Doing this first lets a continuation split any token, as in sh.
func joinContinuedLines(source string) string {
	joined := make([]byte, 0, len(source))
	const comment = '#'
	var context byte // The quote or comment character that started the current text, or 0.
	isWordStart := true
	for i := 0; i < len(source); i++ {
		c := source[i]
		if c == '\\' && context != '\'' && context != comment && i+1 < len(source) {
			i++
			if source[i] != '\n' {
				joined = append(joined, c, source[i])
				isWordStart = false
			}
			continue
		}
		switch context {
		case 0:
			if c == '\'' || c == '"' || c == comment && isWordStart {
				context = c
			}
			isWordStart = strings.IndexByte(wordDelimiters, c) >= 0
		case comment:
			if c == '\n' {
				context, isWordStart = 0, true
			}
		case c:
			context = 0
		}
		joined = append(joined, c)
	}
	return string(joined)
}

// parser reads a source from position on.
type parser struct {
	source   string
	position int
	// commandEnd is the position after the last word or redirection.
	commandEnd int
}

func (p *parser) parseStatement() (Statement, error) {
	var statement Statement
	condition := Always
	for {
		pipeline, err := p.parsePipeline(condition)
		if err != nil {
			return Statement{}, err
		}
		statement.Pipelines = append(statement.Pipelines, pipeline)
		if p.skip("&&") {
			condition = OnSuccess
		} else if p.skip("||") {
			condition = OnFailure
		} else {
			break
		}
		p.skipLines()
	}

	switch {
	case p.isAtEnd(), p.skip("\n"), p.skip(";"):
		return statement, nil
	case p.startsWith("&>"):
		return Statement{}, unsupportedError("&>")
	case p.skip("&"):
		if len(statement.Pipelines) > 1 {
			return Statement{}, unsupportedError("& after && or ||")
		}
		statement.Background = true
		return statement, nil
	default:
		return Statement{}, p.unexpectedError()
	}
}

func (p *parser) parsePipeline(condition Condition) (Pipeline, error) {
	pipeline := Pipeline{Condition: condition}
	start := p.position
	for {
		command, err := p.parseCommand()
		if err != nil {
			return Pipeline{}, err
		}
		pipeline.Commands = append(pipeline.Commands, command)
		if p.startsWith("||") || !p.skip("|") {
			pipeline.Text = p.source[start:p.commandEnd]
			return pipeline, nil
		}
		p.skipLines()
	}
}

func (p *parser) parseCommand() (Command, error) {
	var command Command
	isExport := false
	for {
		p.commandEnd = p.position
		p.skipBlanks()
		if p.isAtEnd() || strings.IndexByte("\n;&|)", p.peek()) >= 0 {
			break
		}
		if p.peek() == '(' {
			return Command{}, unsupportedError("(")
		}
		if length := p.redirectionLength(); length > 0 {
			redirection, err := p.parseRedirection(length)
			if err != nil {
				return Command{}, err
			}
			command.Redirections = append(command.Redirections, redirection)
			continue
		}
		if len(command.Args) == 0 || isExport {
			if name, ok := p.skipAssignmentName(); ok {
				value, err := p.parseWord(inAssignment)
				if err != nil {
					return Command{}, err
				}
				if isExport {
					parts := append([]Part{{Text: name + "="}}, value.Parts...)
					command.Args = append(command.Args, Word{Parts: parts, IsAssignment: true})
				} else {
					command.Assignments = append(command.Assignments, Assignment{Name: name, Value: value})
				}
				continue
			}
		}
		word, err := p.parseWord(inCommand)
		if err != nil {
			return Command{}, err
		}
		if len(command.Args) == 0 {
			name := word.unquotedText()
			if len(command.Assignments)+len(command.Redirections) == 0 && slices.Contains(reservedWords, name) {
				return Command{}, unsupportedError(name)
			}
			isExport = word.IsLiteral("export")
		}
		command.Args = append(command.Args, word)
	}
	if len(command.Assignments)+len(command.Args)+len(command.Redirections) > 0 {
		return command, nil
	}
	if p.isAtEnd() {
		return Command{}, ErrIncomplete
	}
	return Command{}, p.unexpectedError()
}

// redirectionLength returns the length of the redirection operator at the current position, with the
// descriptor before it, or 0 if there is none.
func (p *parser) redirectionLength() int {
	rest := p.source[p.position:]
	operator := strings.TrimLeft(rest, "0123456789")
	length := len(operator) - len(strings.TrimLeft(operator, "<>&|"))
	if length == 0 || operator[0] == '&' || operator[0] == '|' {
		return 0
	}
	return len(rest) - len(operator) + length
}

func (p *parser) parseRedirection(length int) (Redirection, error) {
	text := p.source[p.position : p.position+length]
	p.position += length
	if !p.isAtEnd() && p.peek() == '(' {
		return Redirection{}, unsupportedError(text + "(")
	}
	var redirection Redirection
	switch text {
	case "<", "0<":
		redirection = Redirection{Descriptor: 0, Operator: Input}
	case ">", "1>":
		redirection = Redirection{Descriptor: 1, Operator: Truncate}
	case "2>":
		redirection = Redirection{Descriptor: 2, Operator: Truncate}
	case ">>", "1>>":
		redirection = Redirection{Descriptor: 1, Operator: Append}
	case "2>>":
		redirection = Redirection{Descriptor: 2, Operator: Append}
	case ">&", "1>&":
		redirection = Redirection{Descriptor: 1, Operator: Duplicate}
	case "2>&":
		redirection = Redirection{Descriptor: 2, Operator: Duplicate}
	default:
		return Redirection{}, unsupportedError(text)
	}

	p.skipBlanks()
	if p.isAtWordEnd() || p.redirectionLength() > 0 {
		return Redirection{}, fmt.Errorf("syntax error: missing file name after %s", text)
	}
	word, err := p.parseWord(inCommand)
	if err != nil {
		return Redirection{}, err
	}
	if redirection.Operator != Duplicate {
		redirection.Path = word
		return redirection, nil
	}
	switch word.unquotedText() {
	case "1":
		redirection.Source = 1
	case "2":
		redirection.Source = 2
	default:
		return Redirection{}, unsupportedError(text + " with anything but 1 or 2")
	}
	return redirection, nil
}

// skipAssignmentName moves past the NAME= at the current position and returns the name.
func (p *parser) skipAssignmentName() (name string, ok bool) {
	name = leadingName(p.source[p.position:])
	if name == "" || !strings.HasPrefix(p.source[p.position+len(name):], "=") {
		return "", false
	}
	p.position += len(name) + len("=")
	return name, true
}

// IsName reports whether text is a valid name for a variable.
func IsName(text string) bool {
	return text != "" && leadingName(text) == text
}

// leadingName returns the longest variable name at the start of text.
func leadingName(text string) string {
	for i, c := range []byte(text) {
		isLetter := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && (!isDigit || i == 0) {
			return text[:i]
		}
	}
	return text
}

// skipLines moves past blanks, comments, and line ends.
func (p *parser) skipLines() {
	for {
		p.skipBlanks()
		if !p.skip("\n") {
			return
		}
	}
}

// skipBlanks moves past spaces, tabs, and a comment.
func (p *parser) skipBlanks() {
	for p.skip(" ") || p.skip("\t") {
	}
	if p.startsWith("#") {
		p.takeUntil("\n")
	}
}

func (p *parser) skip(prefix string) bool {
	if !p.startsWith(prefix) {
		return false
	}
	p.position += len(prefix)
	return true
}

func (p *parser) startsWith(prefix string) bool {
	return strings.HasPrefix(p.source[p.position:], prefix)
}

func (p *parser) isAtEnd() bool {
	return p.position == len(p.source)
}

// takeUntil moves to the first of the delimiters after the current byte, or to the end, and returns the
// text before it. The current position must not be the end.
func (p *parser) takeUntil(delimiters string) string {
	text := p.source[p.position:]
	if end := strings.IndexAny(text[1:], delimiters); end >= 0 {
		text = text[:1+end]
	}
	p.position += len(text)
	return text
}

// peek returns the byte at the current position, which must not be the end.
func (p *parser) peek() byte {
	return p.source[p.position]
}

func (p *parser) unexpectedError() error {
	return fmt.Errorf("syntax error: unexpected %c", p.peek())
}

func unsupportedError(text string) error {
	return fmt.Errorf("%s is not supported", text)
}
