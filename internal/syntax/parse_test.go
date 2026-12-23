package syntax

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// format writes a program in a compact form that shows how the parser read it. Quoted text is in
// single quotes, what expansion replaces is in braces, and each argument, assignment, and redirection
// is in brackets.
func format(program Program) string {
	var statements []string
	for _, statement := range program {
		var text strings.Builder
		for _, pipeline := range statement.Pipelines {
			text.WriteString(map[Condition]string{Always: "", OnSuccess: " && ", OnFailure: " || "}[pipeline.Condition])
			var commands []string
			for _, command := range pipeline.Commands {
				commands = append(commands, formatCommand(command))
			}
			text.WriteString(strings.Join(commands, " | "))
		}
		if statement.Background {
			text.WriteString(" &")
		}
		statements = append(statements, text.String())
	}
	return strings.Join(statements, " ; ")
}

func formatCommand(command Command) string {
	var text strings.Builder
	for _, assignment := range command.Assignments {
		fmt.Fprintf(&text, "[%s:=%s]", assignment.Name, formatWord(assignment.Value))
	}
	for _, arg := range command.Args {
		fmt.Fprintf(&text, "[%s]", formatWord(arg))
	}
	for _, r := range command.Redirections {
		switch r.Operator {
		case Input:
			fmt.Fprintf(&text, "[%d<%s]", r.Descriptor, formatWord(r.Path))
		case Truncate:
			fmt.Fprintf(&text, "[%d>%s]", r.Descriptor, formatWord(r.Path))
		case Append:
			fmt.Fprintf(&text, "[%d>>%s]", r.Descriptor, formatWord(r.Path))
		case Duplicate:
			fmt.Fprintf(&text, "[%d>&%d]", r.Descriptor, r.Source)
		}
	}
	return text.String()
}

func formatWord(word Word) string {
	var text strings.Builder
	if word.IsAssignment {
		text.WriteString("assign ")
	}
	for _, part := range word.Parts {
		if part == (Part{Quoted: true}) && len(word.Parts) > 1 {
			continue // Quotes add an empty part, which matters only if there is no other.
		}
		value := map[PartKind]string{Text: part.Text, Variable: "{" + part.Text + "}", Status: "{?}", Home: "{~}"}[part.Kind]
		if part.Quoted {
			value = "'" + value + "'"
		}
		text.WriteString(value)
	}
	return text.String()
}

func TestParse(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"", ""},
		{" \t\n", ""},
		{"echo  hello\tworld ", "[echo][hello][world]"},
		{"echo hi # note", "[echo][hi]"},
		{"# note", ""},
		{"echo a#b", "[echo][a#b]"},

		{"a; b;", "[a] ; [b]"},
		{"a\nb", "[a] ; [b]"},
		{"a && b || c", "[a] && [b] || [c]"},
		{"a &&\n\n b", "[a] && [b]"},
		{"a | # note\n b|c", "[a] | [b] | [c]"},
		{"a & b", "[a] & ; [b]"},
		{"a | b &", "[a] | [b] &"},

		{`echo 'a  $b\'c`, `[echo]['a  $b\'c]`},
		{`echo "a \" \\ \$ \x"`, `[echo]['a " \ $ \x']`},
		{`echo a\ b\*`, `[echo][a' 'b'*']`},
		{`echo "" ''`, `[echo]['']['']`},
		{"echo a\\\nb \\\n c", "[echo][ab][c]"},
		{"echo \"a\\\nb\"", "[echo]['ab']"},
		{"echo 'a\nb'", "[echo]['a\nb']"},
		{"echo 'a\\\nb'", "[echo]['a\\\nb']"},
		{"echo $A\\\nB $\\\nC", "[echo][{AB}][{C}]"},
		{"echo x 2\\\n>f", "[echo][x][2>f]"},
		{"echo ~\\\n/a", "[echo]['{~}'/a]"},
		{"A\\\n=\\\n~", "[A:='{~}']"},
		{"a &\\\n& b", "[a] && [b]"},
		{"echo a\\\n#b # c\\\necho d", "[echo][a#b] ; [echo][d]"},
		{"echo a\\ #'b\\\nc'", "[echo][a' '#'b\\\nc']"},
		{"echo \\\\\nb", "[echo]['\\'] ; [b]"},
		{"echo *.txt '*'", "[echo][*.txt]['*']"},
		{"echo ไทย", "[echo][ไทย]"},

		{`echo $A${B}c "$D" '$E'`, `[echo][{A}{B}c]['{D}']['$E']`},
		{`echo $A_1-b`, `[echo][{A_1}-b]`},
		{`echo $? "${?}"`, `[echo][{?}]['{?}']`},
		{`echo $ a$ "$" $% "$'"`, `[echo][$][a$]['$'][$%]['$'']`},

		{"echo ~ ~/a a~ '~' ~:", "[echo]['{~}']['{~}'/a][a~]['~'][~:]"},
		{"A=1 B= echo C=2", "[A:=1][B:=][echo][C=2]"},
		{"A=~/x:~:'~'", "[A:='{~}'/x:'{~}':'~']"},
		{`A=\:~:~`, "[A:=':'~:'{~}']"},
		{"1A=1", "[1A=1]"},
		{"'A'=1", "['A'=1]"},
		{"export A=$B C D=~", "[export][assign A={B}][C][assign D='{~}']"},
		{"'export' A=$B", "['export'][assign A={B}]"},
		{`\export A=~`, "['e'xport][assign A='{~}']"},
		{`e"x"port A=~`, "[e'x'port][assign A='{~}']"},
		{"echo export A=$B", "[echo][export][A={B}]"},

		{"a <in >out", "[a][0<in][1>out]"},
		{"a>out 2>>log b", "[a][b][1>out][2>>log]"},
		{"a 1>>x 0<y", "[a][1>>x][0<y]"},
		{"a >x 2>&1", "[a][1>x][2>&1]"},
		{"a >&2", "[a][1>&2]"},
		{"a 2 >x b2>y", "[a][2][b2][1>x][1>y]"},
		{"> x", "[1>x]"},
		{"> x if", "[if][1>x]"},
		{"echo if 'if'", "[echo][if]['if']"},
		{"'if' a", "['if'][a]"},
		{"echo { } !", "[echo][{][}][!]"},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			program, err := Parse(tt.source)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tt.source, err)
			}
			if got := format(program); got != tt.want {
				t.Errorf("Parse(%q) = %s, want %s", tt.source, got, tt.want)
			}
		})
	}
}

func TestParseKeepsPipelineText(t *testing.T) {
	source := "  sleep 1 |  cat &  echo 'b' && d; c # note"
	program, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse(%q) error = %v", source, err)
	}
	var got []string
	for _, statement := range program {
		for _, pipeline := range statement.Pipelines {
			got = append(got, pipeline.Text)
		}
	}
	if want := []string{"sleep 1 |  cat", "echo 'b'", "d", "c"}; !slices.Equal(got, want) {
		t.Errorf("Parse(%q) pipeline texts = %q, want %q", source, got, want)
	}
}

func TestParseIncomplete(t *testing.T) {
	for _, source := range []string{"echo 'a", `echo "a`, `echo "a\`, "echo a\\", "a |", "a &&", "a || # note", "a | b &&\n", "echo ${A", "echo \"${A", "echo ${"} {
		if _, err := Parse(source); !errors.Is(err, ErrIncomplete) {
			t.Errorf("Parse(%q) error = %v, want %v", source, err, ErrIncomplete)
		}
	}
}

func TestParseRejects(t *testing.T) {
	sources := []string{
		// Not valid in any shell.
		";", "a ;; b", "a & ; b", "| a", "a | | b", "a && ; b", "a )", "a >", "a > ; b", "a > >b", "a >2>b", "a >&2>b", "&",
		// Valid in sh, but not supported here.
		"if true", "i\\\nf true", "for x", "while a", "{ a", "! a", "case a", "in x", "(a)", "f() a", "a (b)",
		"echo $(a)", "echo `a`", "echo \"$(a)\"", "echo \"`a`\"", "echo $((1))",
		"echo $1", "echo $@", "echo $*", "echo $#", "echo $$", "echo $!", "echo $-", "echo $0", "echo $[1]",
		"echo ${A:-b}", "echo ${#A}", "echo ${1}", "echo ${}", "echo $'a'", `echo $"a"`,
		"cat <<E", "cat <<<a", "cat <>a", "cat <&3", "a >|b", "a >&-", "a >&3", "a 2>&1x", "a 3>b", "a 1<b", "a &>b", "a <(b)", "a >(b)",
		"echo ~root", "A=$(a)", "a >$(b)", "a && b &", "a || b &",
	}
	for _, source := range sources {
		if program, err := Parse(source); err == nil || errors.Is(err, ErrIncomplete) {
			t.Errorf("Parse(%q) = %s, error %v, want an error", source, format(program), err)
		}
	}
}

func TestIsName(t *testing.T) {
	tests := map[string]bool{"A": true, "_a1": true, "": false, "1A": false, "a-b": false, "ก": false}
	for text, want := range tests {
		if got := IsName(text); got != want {
			t.Errorf("IsName(%q) = %t, want %t", text, got, want)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, source := range []string{`A=~ b "$c"\ 'd' ${E}$? <f 2>&1 | g && h; i & # j`, "a \\\n|\n b", "export A=$B", "echo \xff"} {
		f.Add(source)
	}
	f.Fuzz(func(t *testing.T, source string) {
		program, err := Parse(source)
		if err != nil {
			return
		}
		for _, statement := range program {
			if len(statement.Pipelines) == 0 {
				t.Errorf("Parse(%q) has an empty statement", source)
			}
			for _, pipeline := range statement.Pipelines {
				again, err := Parse(pipeline.Text)
				if err != nil || len(again) != 1 {
					t.Errorf("Parse(%q) of pipeline text in %q = %s, error %v, want one statement", pipeline.Text, source, format(again), err)
				}
				for _, command := range pipeline.Commands {
					if len(command.Assignments)+len(command.Args)+len(command.Redirections) == 0 {
						t.Errorf("Parse(%q) has an empty command", source)
					}
				}
			}
		}
	})
}
