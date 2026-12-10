package herdrtranscript

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// isMachineMessage: harness records that open with a tag (a
// `<task-notification>`, an `<agent-message from="…">`), not a paste.
func isMachineMessage(text string) bool {
	m := reLeadingTag.FindStringSubmatch(text)
	return m != nil && m[1] != "pasted_content" && strings.Contains(text, "</"+m[1]+">")
}

// userItem is userItems' first item, nil for none.
func userItem(id, time, raw string, images []Image) *Item {
	items := userItems(id, time, raw, images)
	if len(items) == 0 {
		return nil
	}
	return items[0]
}

func userItems(id, time, raw string, images []Image) []*Item {
	text := trim(stripReminders(raw))
	if t := teammateItems(id, time, text); len(t) > 0 {
		return t
	}
	if c, ok := commandItems(id, time, text); ok {
		return c
	}
	if m := rePiSkill.FindStringSubmatch(text); m != nil {
		// The skill's text is pi's, not the user's: one line names it, what they typed follows.
		out := []*Item{{ID: id + ":skill", Kind: "notice", Time: time, Text: "/skill:" + m[1], Command: "input"}}
		if it := singleUserItem(id, time, trim(m[2]), images); it != nil {
			out = append(out, it)
		}
		return out
	}
	if it := singleUserItem(id, time, text, images); it != nil {
		return []*Item{it}
	}
	return nil
}

func teammateItems(id, time, text string) []*Item {
	if !reTeammateStart.MatchString(text) {
		return nil
	}
	var out []*Item
	for _, m := range reTeammate.FindAllStringSubmatch(text, -1) {
		attrs := map[string]string{}
		for _, a := range reAttr.FindAllStringSubmatch(m[1], -1) {
			attrs[a[1]] = a[2]
		}
		body := trim(m[2])
		summary := trim(attrs["summary"])
		from := trim(attrs["teammate_id"])
		if strings.HasPrefix(body, "{") {
			if v, ok := parseJSONString(body); ok {
				s := func(k string) string {
					if x, ok := get(v, k).(string); ok {
						return trim(x)
					}
					return ""
				}
				b := s("result")
				for _, k := range []string{"message", "content", "text", "summary", "reason"} {
					if b == "" {
						b = s(k)
					}
				}
				if b == "" {
					b = strings.ReplaceAll(s("type"), "_", " ")
				}
				body = b
				if summary == "" {
					summary = s("summary")
				}
				if from == "" {
					from = s("from")
				}
			}
		}
		if summary == body {
			summary = ""
		}
		iid := id
		if len(out) > 0 {
			iid = id + ":" + strconv.Itoa(len(out))
		}
		out = append(out, &Item{ID: iid, Kind: "teammate", Time: time, From: from, Summary: summary, Text: truncate(body, 8000)})
	}
	return out
}

func commandItems(id, time, text string) ([]*Item, bool) {
	name := reCommandName.FindStringSubmatch(text)
	printed := reCommandOut.FindStringSubmatch(text)
	if name == nil && printed == nil {
		return nil, false
	}
	out := []*Item{}
	if name != nil {
		cmd := trim(name[1])
		if cmd != "" && !strings.HasPrefix(cmd, "/") {
			cmd = "/" + cmd
		}
		if args := reCommandArgs.FindStringSubmatch(text); args != nil && trim(args[1]) != "" {
			cmd += " " + trim(args[1])
		}
		if cmd != "" {
			out = append(out, &Item{ID: id, Kind: "notice", Time: time, Text: cmd, Command: "input"})
		}
	}
	if printed != nil {
		body := stripANSI(printed[1])
		body = strings.ReplaceAll(body, "\r\n", "\n")
		body = strings.ReplaceAll(body, "\r", "\n")
		body = trimLineEnds(body)
		body = trimEnd(strings.TrimLeft(body, "\n"))
		if trim(body) != "" {
			oid := id
			if len(out) > 0 {
				oid = id + ":out"
			}
			out = append(out, &Item{ID: oid, Kind: "notice", Time: time, Text: truncate(body, 8000), Command: "output"})
		}
	}
	return out, true
}

func singleUserItem(id, time, text string, images []Image) *Item {
	if m := reTaskSummary.FindStringSubmatch(text); m != nil {
		return &Item{ID: id, Kind: "notice", Time: time, Text: trim(unescapeXML(m[1]))}
	}
	if m := reAnyTag.FindStringSubmatch(text); m != nil && strings.Contains(text, "</"+m[1]+">") {
		return nil
	}
	if strings.HasPrefix(text, "[Request interrupted") {
		return &Item{ID: id, Kind: "notice", Time: time, Text: "Interrupted"}
	}
	if text == "" && len(images) == 0 {
		return nil
	}
	it := &Item{ID: id, Kind: "user", Time: time, Text: text}
	if len(images) > 0 {
		it.Images = images
	}
	return it
}

// ToolSummary is toolSummary: the one line a tool call shows.
func ToolSummary(name string, input any) string {
	str := func(k string) string { s, _ := get(input, k).(string); return s }
	s := ""
	switch name {
	case "Bash":
		if s = str("description"); s == "" {
			s = str("command")
		}
	case "Read", "Edit", "Write", "MultiEdit", "NotebookEdit":
		if s = str("file_path"); s == "" {
			s = str("notebook_path")
		}
	case "Grep", "Glob":
		s = str("pattern")
	case "WebFetch":
		s = str("url")
	case "WebSearch":
		s = str("query")
	case "Agent", "Task":
		s = str("description")
	case "Skill":
		s = str("skill")
	default:
		for _, k := range []string{"description", "command", "query", "url", "path", "file_path", "pattern", "name", "prompt"} {
			if s = str(k); s != "" {
				break
			}
		}
	}
	return truncate(collapse(s), 160)
}

// summaryOrUndef is `toolSummary(...) || undefined`.
func summaryOrUndef(name string, input any) any { return orUndef(ToolSummary(name, input)) }

// trimInput: strings cut to 4000, arrays to 50 entries, nothing past depth
// 3; undefined (undef) for a value that is not an object.
func trimInput(input any) any {
	switch x := input.(type) {
	case *jsonx.Object:
		if x == nil {
			return undef
		}
		out := jsonx.NewObject()
		for _, k := range x.Keys() {
			setTrimmed(out, k, trimValue(x.Val(k), 0))
		}
		return out
	case []any:
		out := jsonx.NewObject() // Object.entries of an array
		for i, v := range x {
			setTrimmed(out, strconv.Itoa(i), trimValue(v, 0))
		}
		return out
	}
	return undef
}

// jsString is a value the TypeScript used as a string but isn't one, read
// leniently: a number or a boolean as JavaScript writes it, anything else
// as its JSON.
func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	if _, ok := v.(undefT); ok {
		return ""
	}
	return jsonx.MarshalString(v)
}

// setTrimmed is `out[k] = v`; `__proto__` would set the prototype instead.
func setTrimmed(out *jsonx.Object, k string, v any) {
	if k == "__proto__" {
		unsure()
	}
	if _, ok := v.(undefT); ok {
		return
	}
	out.Set(k, v)
}

func trimValue(v any, depth int) any {
	switch x := v.(type) {
	case string:
		return truncate(x, 4000)
	case []any:
		if depth > 3 {
			return "…"
		}
		if len(x) > 50 {
			x = x[:50]
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = trimValue(e, depth+1)
		}
		return out
	case *jsonx.Object:
		if x == nil {
			return nil
		}
		if depth > 3 {
			return "…"
		}
		out := jsonx.NewObject()
		for _, k := range x.Keys() {
			setTrimmed(out, k, trimValue(x.Val(k), depth+1))
		}
		return out
	}
	return v
}

// obj builds an object from key/value pairs, leaving out nil-as-undefined
// values passed as undef.
func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i < len(kv); i += 2 {
		if _, ok := kv[i+1].(undefT); ok {
			continue
		}
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// u is a JSON value read from a key: undefined when absent. Absent and
// null are both nil after get; the callers that must tell them apart use
// getU.
func getU(v any, k string) any {
	if o, ok := v.(*jsonx.Object); ok && o != nil {
		if x, ok := o.Get(k); ok {
			return x
		}
	}
	return undef
}

// orDefault is `v ?? def` for a value passed on as is.
func orDefault(v any, def any) any {
	if v == nil {
		return def
	}
	if _, ok := v.(undefT); ok {
		return def
	}
	return v
}

// PiTool is piTool: a pi tool call as the Claude Code tool it matches.
func PiTool(name string, args any) (string, any) {
	a := args
	if !isObj(a) {
		a = jsonx.NewObject()
	}
	edit := func(e any) *jsonx.Object {
		oldS := orDefault(getU(e, "oldText"), orDefault(getU(e, "old_string"), ""))
		newS := orDefault(getU(e, "newText"), orDefault(getU(e, "new_string"), ""))
		return obj("old_string", oldS, "new_string", newS)
	}
	g := func(k string) any { return getU(a, k) }
	switch name {
	case "bash":
		return "Bash", obj("command", g("command"), "timeout", g("timeout"))
	case "read":
		// omp's read also takes a URL.
		if path, ok := g("path").(string); ok && reHTTPURL.MatchString(path) {
			return "WebFetch", obj("url", path)
		}
		return "Read", obj("file_path", g("path"), "offset", g("offset"), "limit", g("limit"))
	case "write":
		return "Write", obj("file_path", g("path"), "content", g("content"))
	case "edit":
		// omp's hashline edit: a script headed by `[path#HASH]`; the text it
		// changed arrives with the result (piResultInput).
		if script, ok := get(a, "input").(string); ok && !truthy(get(a, "path")) && !truthy(get(a, "edits")) {
			var file any = undef
			if m := reHashlineHead.FindStringSubmatch(script); m != nil {
				file = m[1]
			}
			return "Edit", obj("file_path", file, "old_string", "", "new_string", "")
		}
		var edits []any
		if list, ok := g("edits").([]any); ok {
			for _, e := range list {
				edits = append(edits, edit(e))
			}
		} else {
			edits = []any{edit(a)}
		}
		if len(edits) == 1 {
			e := edits[0].(*jsonx.Object)
			return "Edit", obj("file_path", g("path"), "old_string", e.Val("old_string"), "new_string", e.Val("new_string"))
		}
		if edits == nil {
			edits = []any{}
		}
		return "MultiEdit", obj("file_path", g("path"), "edits", edits)
	case "grep":
		return "Grep", obj("pattern", g("pattern"), "path", g("path"), "glob", g("glob"))
	case "find":
		return "Glob", obj("pattern", g("pattern"), "path", g("path"))
	case "glob":
		// omp's glob puts the pattern in `path`.
		var path any = undef
		if truthy(get(a, "pattern")) {
			path = g("path")
		}
		return "Glob", obj("pattern", orDefault(g("pattern"), g("path")), "path", path)
	case "todo":
		// omp's todo sends changes; the list as it stands arrives with the
		// result (piResultInput).
		todos := []any{}
		if items, ok := g("items").([]any); ok {
			for _, x := range items {
				if c, ok := x.(string); ok {
					todos = append(todos, obj("content", c, "status", "pending"))
				}
			}
		}
		return "TodoWrite", obj("todos", todos)
	case "web_search":
		return "WebSearch", obj("query", g("query"))
	}
	return name, a
}

var (
	reHTTPURL      = regexp.MustCompile(`(?i)^https?://`)
	reHashlineHead = regexp.MustCompile(`^\[([^\]\n]+?)#[0-9A-Za-z]+\]`)
)

// piResultInput is piResultInput: a tool's input completed from its
// result's details, which omp gives (a hashline edit's old and new text,
// the todo list after the change). Nil when there is nothing to add.
func piResultInput(name string, input any, details any) any {
	if !truthy(details) || !isObj(details) {
		return nil
	}
	in, _ := input.(*jsonx.Object)
	// piTool's Edit input opens with these three keys, so the spread's
	// order is theirs, then the rest.
	rest := func(out *jsonx.Object) *jsonx.Object {
		if in != nil {
			for _, k := range in.Keys() {
				if !out.Has(k) {
					out.Set(k, in.Val(k))
				}
			}
		}
		return out
	}
	oldText, okOld := get(details, "oldText").(string)
	newText, okNew := get(details, "newText").(string)
	if name == "Edit" && okOld && okNew && !truthy(get(in, "old_string")) && !truthy(get(in, "new_string")) {
		var file any = undef
		if p, ok := get(details, "path").(string); ok && p != "" {
			file = p
		} else if in != nil && in.Has("file_path") {
			file = in.Val("file_path")
		}
		return rest(obj("file_path", file, "old_string", oldText, "new_string", newText))
	}
	if phases, ok := get(details, "phases").([]any); ok && name == "TodoWrite" {
		todos := []any{}
		for _, ph := range phases {
			tasks, ok := get(ph, "tasks").([]any)
			if !ok {
				continue
			}
			for _, t := range tasks {
				c, ok := get(t, "content").(string)
				if !ok {
					continue
				}
				status := "pending"
				if st, _ := get(t, "status").(string); st == "completed" || st == "in_progress" {
					status = st
				}
				todos = append(todos, obj("content", c, "status", status))
			}
		}
		out := jsonx.NewObject()
		if in != nil {
			for _, k := range in.Keys() {
				out.Set(k, in.Val(k))
			}
		}
		out.Set("todos", todos)
		return out
	}
	return nil
}

// piResultText is piResultText: omp's file read heads its text with
// `[path#HASH]` and numbers each line for the model; its details carry the
// text as the user sees it.
func piResultText(name, text string, details any) string {
	if name == "Read" && truthy(get(details, "rowPrefixes")) {
		if shown, ok := get(get(details, "displayContent"), "text").(string); ok {
			return shown
		}
	}
	return text
}

// CodexTool is codexTool: a Codex call as the Claude Code tool it matches.
func CodexTool(p any) (string, any) {
	shell := func(cmd, cwd any) (string, any) {
		var argv []string
		switch c := cmd.(type) {
		case []any:
			for _, x := range c {
				argv = append(argv, jsonx.ToString(x))
			}
		case string:
			argv = []string{c}
		}
		var command string
		if len(argv) >= 3 && reShell.MatchString(argv[0]) && strings.HasPrefix(argv[1], "-") {
			command = strings.Join(argv[2:], " ")
		} else {
			command = strings.Join(argv, " ")
		}
		return "Bash", obj("command", command, "cwd", cwd)
	}
	typ, _ := get(p, "type").(string)
	if typ == "local_shell_call" {
		action := get(p, "action")
		return shell(get(action, "command"), getU(action, "workdir"))
	}
	if typ == "custom_tool_call" {
		name := nz(get(p, "name"), "tool")
		in := orDefault(getU(p, "input"), "")
		if name == "apply_patch" {
			return name, obj("patch", in)
		}
		return name, obj("input", in)
	}
	var args any = jsonx.NewObject()
	rawArgs := getU(p, "arguments")
	src := "{}"
	if rawArgs != nil && rawArgs != any(undef) {
		s, ok := rawArgs.(string)
		if !ok {
			unsure()
		}
		src = s
	}
	if v, ok := parseJSONString(src); ok {
		if isObj(v) {
			args = v
		}
	} else {
		args = obj("arguments", rawArgs)
	}
	name := nz(get(p, "name"), "tool")
	if get(p, "name") != nil {
		switch name {
		case "shell", "container.exec":
			return shell(get(args, "command"), getU(args, "workdir"))
		case "exec_command":
			return shell(orDefault(getU(args, "cmd"), get(args, "command")), getU(args, "workdir"))
		}
	}
	return name, args
}
