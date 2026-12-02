package editor

import (
	"strings"
	"testing"
)

// shellKinds maps each space-separated word of line (lexed in state) to
// the kind of the token holding its first byte, and gives the next state.
func shellKinds(t *testing.T, line string, state uint64) (map[string]TokenKind, uint64) {
	t.Helper()
	lang := LanguageNamed("bash")
	if lang == nil {
		t.Fatal("no shell language")
	}
	toks, next := lang.Tokenizer.Tokenize(line, state, nil)
	kindAt := func(i int) TokenKind {
		for _, tk := range toks {
			if i < tk.End {
				return tk.Kind
			}
		}
		return TokenKind(255)
	}
	got := map[string]TokenKind{}
	for i := 0; i < len(line); {
		if line[i] == ' ' {
			i++
			continue
		}
		j := strings.IndexByte(line[i:], ' ')
		if j < 0 {
			j = len(line) - i
		}
		w := line[i : i+j]
		// a word's own parts: a path's segments, a flag's letters
		for _, part := range strings.FieldsFunc(w, func(r rune) bool { return strings.ContainsRune("/.~=\"()", r) }) {
			k := strings.Index(line[i:], part)
			if _, ok := got[part]; !ok {
				got[part] = kindAt(i + k)
			}
		}
		i += j
	}
	return got, next
}

// A shell line colours its command's name and leaves arguments, flags and
// paths plain: no word is a variable, and a path's parts after a dot are
// not properties.
func TestShellCommandWords(t *testing.T) {
	got, next := shellKinds(t, `security add-generic-password -a "alma-signing" -s x \`, 0)
	if got["security"] != TokenFunction {
		t.Errorf("command name: %v, want function", got["security"])
	}
	for _, w := range []string{"add-generic-password", "-a", "-s", "x"} {
		if k := got[w]; k != TokenText {
			t.Errorf("%q: %v, want text", w, k)
		}
	}
	if got["alma-signing"] != TokenString {
		t.Errorf("string: %v", got["alma-signing"])
	}
	// The continuation line goes on with the same command.
	got, _ = shellKinds(t, `  ~/Library/Keychains/login.keychain-db`, next)
	for _, w := range []string{"Library", "Keychains", "login", "keychain-db"} {
		if k := got[w]; k != TokenText {
			t.Errorf("path part %q: %v, want text", w, k)
		}
	}
	got, _ = shellKinds(t, `  cmdlike arg`, next)
	if got["cmdlike"] != TokenText {
		t.Errorf("continued line's first word: %v, want text", got["cmdlike"])
	}
	// After a pipe or then, a new command starts; after export, a name.
	got, _ = shellKinds(t, `cat f | security query -w && foo`, 0)
	if got["security"] != TokenFunction || got["foo"] != TokenFunction || got["query"] != TokenText {
		t.Errorf("pipe: %v", got)
	}
	got, _ = shellKinds(t, `export ALMA_PASS="$(security x)"`, 0)
	if got["export"] != TokenKeyword || got["ALMA_PASS"] != TokenText {
		t.Errorf("export: %v", got)
	}
	got, _ = shellKinds(t, `echo $HOME`, 0)
	if got["$HOME"] != TokenVariable {
		t.Errorf("$HOME: %v", got["$HOME"])
	}
}
