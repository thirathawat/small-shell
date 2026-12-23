package syntax

import "testing"

func TestParseLastWord(t *testing.T) {
	command := func(text string) LastWord { return LastWord{Text: text, IsCommand: true} }
	tests := map[string]LastWord{
		"":               command(""),
		"  ec":           command("ec"),
		"echo ":          {},
		"echo a b":       {Text: "b"},
		"a; ec":          command("ec"),
		"a && ec":        command("ec"),
		"a|ec":           command("ec"),
		"a & ec":         command("ec"),
		"A=1 ec":         command("ec"),
		"A=1 'B'=2 ec":   {Text: "ec"},
		"echo A=1 ec":    {Text: "ec"},
		"cat <f":         {Text: "f"},
		"> f":            {Text: "f"},
		"> f ec":         command("ec"),
		"a 2>&1 b":       {Text: "b"},
		`echo a\ b`:      {Text: "a b"},
		`echo 'a b`:      {Text: "a b", Quote: '\''},
		`echo "a \"b`:    {Text: `a "b`, Quote: '"'},
		`echo 'a 'b`:     {Text: "a b"},
		`echo "a"; "b`:   {Text: "b", Quote: '"', IsCommand: true},
		"echo ~/a":       {Text: "/a", IsInHome: true},
		"echo ~":         {Text: "~"},
		"echo '~/a":      {Text: "~/a", Quote: '\''},
		"echo $A b":      {Text: "b"},
		"2>f ec":         command("ec"),
		"echo \"$A\"; b": command("b"),
		"echo a#b":       {Text: "a#b"},
		"A=~/b":          {Text: "A=~/b", IsCommand: true},
	}
	for text, want := range tests {
		got, ok := ParseLastWord(text)
		if !ok || got != want {
			t.Errorf("ParseLastWord(%q) = %+v, %t, want %+v, true", text, got, ok, want)
		}
	}
}

func TestParseLastWordRejects(t *testing.T) {
	for _, text := range []string{"echo $A/b", `echo "$A/b`, "echo `a", "echo # a", "#a", `echo a\`, `echo "a\`} {
		if got, ok := ParseLastWord(text); ok {
			t.Errorf("ParseLastWord(%q) = %+v, true, want false", text, got)
		}
	}
}
