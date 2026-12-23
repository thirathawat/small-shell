package syntax

import "strings"

// doubleQuoteSpecials are the characters that keep a meaning inside double quotes.
const doubleQuoteSpecials = "\"\\$`"

// wordContext says where a word is, which decides where ~ stands for the home directory.
type wordContext int

const (
	inCommand wordContext = iota
	// inAssignment also expands ~ after each colon, as in PATH=~/bin:~/go/bin.
	inAssignment
)

// wordDelimiters end a word unless they are quoted.
const wordDelimiters = " \t\n;&|<>()"

func (p *parser) isAtWordEnd() bool {
	return p.isAtEnd() || strings.IndexByte(wordDelimiters, p.peek()) >= 0
}

// parseWord parses the word at the current position. The word is empty if a delimiter is there.
func (p *parser) parseWord(context wordContext) (Word, error) {
	var word Word
	for !p.isAtWordEnd() {
		switch c := p.peek(); c {
		case '\\':
			p.position++
			if p.isAtEnd() {
				return Word{}, ErrIncomplete
			}
			word.add(Part{Text: p.source[p.position : p.position+1], Quoted: true})
			p.position++
		case '\'':
			p.position++
			quoted, _, isClosed := strings.Cut(p.source[p.position:], "'")
			if !isClosed {
				return Word{}, ErrIncomplete
			}
			word.add(Part{Text: quoted, Quoted: true})
			p.position += len(quoted) + len("'")
		case '"':
			if err := p.parseDoubleQuotes(&word); err != nil {
				return Word{}, err
			}
		case '$', '`':
			if err := p.parseExpansion(&word, false); err != nil {
				return Word{}, err
			}
		case '~':
			canBeHome := len(word.Parts) == 0 || context == inAssignment && word.endsWithColon()
			p.position++
			if !canBeHome {
				word.add(Part{Text: "~"})
				continue
			}
			if leadingName(p.source[p.position:]) != "" {
				return Word{}, unsupportedError("~ with a user name")
			}
			if p.isHomeEnd(context) {
				word.add(Part{Kind: Home, Quoted: true})
			} else {
				word.add(Part{Text: "~"})
			}
		default:
			word.add(Part{Text: p.takeUntil(wordDelimiters + "\\'\"$`~")})
		}
	}
	return word, nil
}

// isHomeEnd reports whether the current position, right after a ~, ends what the ~ applies to.
func (p *parser) isHomeEnd(context wordContext) bool {
	return p.isAtWordEnd() || p.peek() == '/' ||
		context == inAssignment && p.peek() == ':'
}

// parseDoubleQuotes adds the text in double quotes at the current position to word.
func (p *parser) parseDoubleQuotes(word *Word) error {
	p.position++
	word.add(Part{Text: "", Quoted: true})
	for !p.isAtEnd() {
		switch c := p.peek(); c {
		case '"':
			p.position++
			return nil
		case '\\':
			p.position++
			if p.isAtEnd() {
				return ErrIncomplete
			}
			if strings.IndexByte(doubleQuoteSpecials, p.peek()) >= 0 {
				word.add(Part{Text: p.source[p.position : p.position+1], Quoted: true})
				p.position++
			} else {
				word.add(Part{Text: "\\", Quoted: true})
			}
		case '$', '`':
			if err := p.parseExpansion(word, true); err != nil {
				return err
			}
		default:
			word.add(Part{Text: p.takeUntil(doubleQuoteSpecials), Quoted: true})
		}
	}
	return ErrIncomplete
}

// parseExpansion adds what the $ or ` at the current position stands for to word.
func (p *parser) parseExpansion(word *Word, isQuoted bool) error {
	if p.peek() == '`' {
		return unsupportedError("`")
	}
	p.position++
	hasBrace := p.skip("{")
	part, ok := p.parseParameter()
	part.Quoted = isQuoted
	if hasBrace {
		if p.isAtEnd() {
			return ErrIncomplete
		}
		if !ok || !p.skip("}") {
			return unsupportedError("${} with anything but a variable name")
		}
	}
	if ok {
		word.add(part)
		return nil
	}
	if !p.isAtEnd() {
		next := p.peek()
		if strings.IndexByte("([@*#$!-0123456789", next) >= 0 || !isQuoted && (next == '\'' || next == '"') {
			return unsupportedError("$" + string(next))
		}
	}
	word.add(Part{Text: "$", Quoted: isQuoted})
	return nil
}

// parseParameter parses what can follow $ or ${: a variable name or a question mark.
func (p *parser) parseParameter() (part Part, ok bool) {
	if p.skip("?") {
		return Part{Kind: Status}, true
	}
	name := leadingName(p.source[p.position:])
	p.position += len(name)
	return Part{Kind: Variable, Text: name}, name != ""
}

// add adds a part to the word. It joins text to text before it that has the same quoting.
func (w *Word) add(part Part) {
	if last := len(w.Parts) - 1; last >= 0 && part.Kind == Text &&
		w.Parts[last].Kind == Text && w.Parts[last].Quoted == part.Quoted {
		w.Parts[last].Text += part.Text
		return
	}
	w.Parts = append(w.Parts, part)
}

// endsWithColon reports whether the word ends with a colon that isn't quoted.
func (w *Word) endsWithColon() bool {
	last := len(w.Parts) - 1
	return last >= 0 && w.Parts[last].Kind == Text && !w.Parts[last].Quoted &&
		strings.HasSuffix(w.Parts[last].Text, ":")
}

// unquotedText returns the text of a word that has no quotes and needs no expansion, or "".
func (w *Word) unquotedText() string {
	if len(w.Parts) == 1 && w.Parts[0].Kind == Text && !w.Parts[0].Quoted {
		return w.Parts[0].Text
	}
	return ""
}

// IsLiteral reports whether the word is the given text, with or without quotes.
func (w *Word) IsLiteral(text string) bool {
	for _, part := range w.Parts {
		rest, ok := strings.CutPrefix(text, part.Text)
		if part.Kind != Text || !ok {
			return false
		}
		text = rest
	}
	return text == ""
}
