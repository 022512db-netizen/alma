package turns

// SlashCommand in a Go turn: slashCommand.ts's /pwd, /ls, /cat and /todo in
// a local workspace. /todo lists the thread's todos from the Go server's
// store (internal/todos). Anything whose Node error text is not reproduced
// here (a readdir or readFile failure, a name that is not UTF-8) stays in
// Node.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// slashTokenize is slashCommand.ts tokenize.
func slashTokenize(s string) []string {
	var tokens []string
	var cur strings.Builder
	inQuotes := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			inQuotes = !inQuotes
		case c == ' ' && !inQuotes:
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// slashRun runs one command; todos is the turn's thread list
// (getTodosForThread), nil when the Go server holds none.
func slashRun(nw *nativeWorkspace, sc *nodebridge.TurnNativeSlash, todos func() []any, in *jsjson.Object) (any, error) {
	command := in.GetString("command")
	trimmed := jsTrim(command)
	if !strings.HasPrefix(trimmed, "/") {
		return nil, &nativeToolError{Msg: "Slash commands must start with /."}
	}
	tokens := slashTokenize(trimmed[1:])
	if len(tokens) == 0 {
		return nil, &nativeToolError{Msg: "Missing slash command name."}
	}
	name, rest := tokens[0], tokens[1:]
	result := func(success bool, output string) (any, error) {
		return jsjson.Obj("command", command, "success", success, "output", output), nil
	}
	arg := func() (string, bool) {
		if len(rest) == 0 {
			return "", false
		}
		return rest[0], true
	}
	switch name {
	case "pwd":
		r, err := filepath.Rel(nw.root, filepath.Clean(sc.DefaultRoot))
		if err != nil || !filepath.IsAbs(sc.DefaultRoot) {
			return nil, errNativeFallback
		}
		if r == "" {
			r = "."
		}
		return result(true, r)
	case "ls":
		p, ok := arg()
		if !ok {
			p = "."
		}
		resolved, err := nw.resolve(p)
		if err != nil {
			return nil, errNativeFallback
		}
		entries, err := globReadDir(resolved) // fs.readdir's order (G297)
		if err != nil {
			return nil, errNativeFallback
		}
		if len(entries) > 200 {
			entries = entries[:200]
		}
		lines := make([]string, len(entries))
		for i, e := range entries {
			if !utf8.ValidString(e.Name()) {
				return nil, errNativeFallback
			}
			kind := "-"
			if e.Type() == fs.ModeDir { // libuv files a reparse point (a symlink, a junction) as a link
				kind = "d"
			}
			lines[i] = kind + " " + e.Name()
		}
		return result(true, strings.Join(lines, "\n"))
	case "cat":
		p, ok := arg()
		if !ok {
			return result(false, "Usage: /cat <path>")
		}
		resolved, err := nw.resolve(p)
		if err != nil {
			return nil, errNativeFallback
		}
		st, err := os.Stat(resolved)
		if err != nil || !st.Mode().IsRegular() {
			return nil, errNativeFallback
		}
		data, err := os.ReadFile(resolved)
		if err != nil || !utf8.Valid(data) {
			return nil, errNativeFallback
		}
		out, ok := htmlmd.UTF16Prefix(string(data), 2000)
		if !ok {
			return nil, errNativeFallback
		}
		return result(true, out)
	case "todo":
		if todos == nil {
			return nil, errNativeFallback
		}
		out, ok := slashTodoList(todos())
		if !ok {
			return nil, errNativeFallback
		}
		return result(true, out)
	}
	if jsObjectProtoKeys[name] {
		return nil, errNativeFallback // handlers[name] finds Object.prototype
	}
	return result(false, "Unknown slash command: /"+name)
}

// slashTodoList is handleTodo: `- [${todo.status}] ${todo.content}` per
// item, or "Todo list is empty.". An item that is not an object stays in
// Node.
func slashTodoList(list []any) (string, bool) {
	if len(list) == 0 {
		return "Todo list is empty.", true
	}
	str := func(o *jsonx.Object, k string) string {
		v, has := o.Get(k)
		if !has {
			return "undefined"
		}
		return jsonx.ToString(v)
	}
	lines := make([]string, len(list))
	for i, it := range list {
		o, ok := jsonx.AsObject(it)
		if !ok {
			return "", false
		}
		lines[i] = "- [" + str(o, "status") + "] " + str(o, "content")
	}
	return strings.Join(lines, "\n"), true
}
