package interp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestComplete(t *testing.T) {
	dir := t.TempDir()
	for path, mode := range map[string]os.FileMode{
		"bin/tool-one": 0o755, "bin/tool-two": 0o755, "bin/tool-data": 0o644, "bin/ex": 0o755, "bin/echo": 0o755,
		"work/notes.txt": 0o644, "work/run.sh": 0o755, "work/dir/file": 0o644, "work/.hidden": 0o644,
		"work/a b$.txt": 0o644, "work/it's": 0o644, "work/กี่": 0o644, "work/กี้": 0o644, "work/new\nline": 0o644,
		"home/docs/x": 0o644,
	} {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(dir, "bin")+":/missing")
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Chdir(filepath.Join(dir, "work"))
	shell, err := New()
	if err != nil {
		t.Fatal(err)
	}

	tests := map[string]struct {
		insert string
		names  []string
	}{
		"ech":                    {insert: "o "},
		"ex":                     {names: []string{"ex", "exit", "export"}},
		"tool-":                  {names: []string{"tool-one", "tool-two"}},
		"too":                    {insert: "l-", names: []string{"tool-one", "tool-two"}},
		"tool-d":                 {},
		"echo | typ":             {insert: "e "},
		"":                       {},
		"notes":                  {},
		"./n":                    {},
		"./r":                    {insert: "un.sh "},
		"d":                      {},
		"./d":                    {insert: "ir/"},
		"cat n":                  {insert: "otes.txt "},
		"cat ./n":                {insert: "otes.txt "},
		"cat < n":                {insert: "otes.txt "},
		"cat dir/":               {insert: "file "},
		"cat " + dir + "/work/n": {insert: "otes.txt "},
		"cat x":                  {},
		"cat missing/x":          {},
		"cat .":                  {insert: "hidden "},
		"cat a":                  {insert: `\ b\$.txt `},
		`cat a\ `:                {insert: `b\$.txt `},
		`cat "a`:                 {insert: ` b\$.txt" `},
		`cat 'a`:                 {insert: ` b$.txt' `},
		"cat it":                 {insert: `\'s `},
		"cat 'it":                {insert: `'\''s' `},
		`cat "di`:                {insert: `r/`},
		"cat ~/d":                {insert: "ocs/"},
		"cat ก":                  {insert: "ี", names: []string{"กี่", "กี้"}},
		"cat กี":                 {names: []string{"กี่", "กี้"}},
		"cat ":                   {names: []string{"a b$.txt", "dir/", "it's", "notes.txt", "run.sh", "กี่", "กี้"}},
		"cat $HOME/d":            {},
	}
	for text, want := range tests {
		insert, names := shell.Complete(text)
		if insert != want.insert || insert == "" && !slices.Equal(names, want.names) {
			t.Errorf("Complete(%q) = %q, %q, want %q, %q", text, insert, names, want.insert, want.names)
		}
	}
}
