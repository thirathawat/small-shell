package syntax

import "strings"

// LastWord is the word at the end of a line that the user is still typing.
type LastWord struct {
	// Text is the word without quotes. If IsInHome is set, it starts at the slash after ~.
	Text     string
	IsInHome bool
	// Quote is the quote that isn't closed yet, or 0.
	Quote byte
	// IsCommand is set if the word is in the place of a command name.
	IsCommand bool
}

// ParseLastWord returns the word that ends at the end of text, which is empty after a space. It reports
// false if the word has a meaning that depends on more than its text, such as a variable.
func ParseLastWord(text string) (word LastWord, ok bool) {
	hasCommand := false // The current command has a name.
	isTarget := false   // The word is the file of a redirection.
	hasQuotes, hasExpansion := false, false
	start := 0
	var content strings.Builder
	endWord := func(end int) {
		name, _, hasEqualsSign := strings.Cut(content.String(), "=")
		isAssignment := !hasQuotes && hasEqualsSign && IsName(name)
		if end > start && !isTarget && !isAssignment {
			hasCommand = true
		}
		isTarget = isTarget && end == start
		hasQuotes, hasExpansion = false, false
		start = end + 1
		content.Reset()
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case word.Quote != 0 && c == word.Quote:
			word.Quote = 0
		case word.Quote == '\'':
			content.WriteByte(c)
		case c == '$' || c == '`':
			hasExpansion = true
		case c == '\\':
			i++
			if i == len(text) {
				return LastWord{}, false
			}
			if word.Quote == '"' && strings.IndexByte(doubleQuoteSpecials, text[i]) < 0 {
				content.WriteByte(c)
			}
			content.WriteByte(text[i])
			hasQuotes = true
		case word.Quote == '"':
			content.WriteByte(c)
		case c == '\'' || c == '"':
			word.Quote = c
			hasQuotes = true
		case c == '#' && i == start:
			return LastWord{}, false
		case c == ' ' || c == '\t':
			endWord(i)
		case c == '&' && i > 0 && text[i-1] == '>':
			start = i + 1
		case strings.IndexByte("\n;&|(", c) >= 0:
			endWord(i)
			hasCommand, isTarget = false, false
		case c == '<' || c == '>':
			if strings.Trim(content.String(), "012") != "" {
				endWord(i)
			}
			content.Reset()
			start = i + 1
			isTarget = true
		default:
			content.WriteByte(c)
		}
	}
	word.Text = content.String()
	word.IsCommand = !hasCommand && !isTarget
	if strings.HasPrefix(text[start:], "~/") {
		word.Text, word.IsInHome = word.Text[1:], true
	}
	return word, !hasExpansion
}

// Quote writes text so that the shell reads it as it is, inside the given open quote or outside quotes
// if it is 0.
func Quote(text string, openQuote byte) string {
	special := " ;&|<>()$`\"'\\*?[]#~={}!"
	switch openQuote {
	case '\'':
		return strings.ReplaceAll(text, "'", `'\''`)
	case '"':
		special = doubleQuoteSpecials
	}
	var quoted strings.Builder
	for _, char := range []byte(text) {
		if strings.IndexByte(special, char) >= 0 {
			quoted.WriteByte('\\')
		}
		quoted.WriteByte(char)
	}
	return quoted.String()
}
