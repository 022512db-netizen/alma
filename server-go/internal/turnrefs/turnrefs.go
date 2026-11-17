// Package turnrefs is go-bridge(turnrefs): buildReferencedObjectsContext of
// electron/references/context.ts in Go — the <referenced_objects> block a
// turn carries when its messages @-mention objects or its project pins some.
// Node POSTs {threadId, messages} (the turn's messages, role and text parts
// only) to Path and gets {"result": text} or {"fallback": reason}.
//
// Go resolves the thread, message and snippet kinds; a turn that mentions
// or pins any other kind is Node's, as is anything Node's resolver would
// answer with a "Resolve failed" card (a JSON column drizzle cannot parse)
// and any thread whose read would repair or refresh its active path.
package turnrefs

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/threadshttp"
	"github.com/yetone/alma/server-go/internal/workspaces"
)

const (
	Path = "/__alma_go/turn/refs"
	Env  = "ALMA_GO_TURN_REFS_URL"

	maxCurrent  = 24
	maxEarlier  = 16
	summaryMax  = 600
	missingText = "This object no longer exists (deleted, renamed or moved)."
)

var errNode = errors.New("turnrefs: node")

// ChildEnv adds the bridge URL to the Node child's environment;
// ALMA_NODE_TURN_REFS=1 keeps the block in Node.
func ChildEnv(env []string, url string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, Env+"=") {
			out = append(out, kv)
		}
	}
	if os.Getenv("ALMA_NODE_TURN_REFS") != "1" {
		out = append(out, Env+"="+url)
	}
	return out
}

type mention struct{ uri, label string }

// plan is planReferencedObjects: the latest user message's mentions, then
// the earlier user/assistant messages' (most recent first).
func plan(messages []any) (current, earlier []mention, err error) {
	role := func(m any) any {
		o, _ := jsonx.AsObject(m)
		if o == nil {
			return nil
		}
		return o.Val("role")
	}
	text := func(m any) ([]refs.InlineRef, error) {
		t, ok := refs.UIMessageText(m)
		if !ok {
			return nil, errNode
		}
		return refs.ExtractInline(t), nil
	}
	last := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if role(messages[i]) == "user" {
			last = i
			break
		}
	}
	seen := map[string]bool{}
	if last >= 0 {
		toks, err := text(messages[last])
		if err != nil {
			return nil, nil, err
		}
		for _, t := range toks {
			if !seen[t.URI] {
				seen[t.URI] = true
				current = append(current, mention{t.URI, t.Label})
			}
		}
	}
	for i := len(messages) - 1; i >= 0 && len(earlier) < maxEarlier; i-- {
		if i == last {
			continue
		}
		if r := role(messages[i]); r != "user" && r != "assistant" {
			continue
		}
		toks, err := text(messages[i])
		if err != nil {
			return nil, nil, err
		}
		for _, t := range toks {
			if seen[t.URI] {
				continue
			}
			seen[t.URI] = true
			earlier = append(earlier, mention{t.URI, t.Label})
			if len(earlier) >= maxEarlier {
				break
			}
		}
	}
	if len(current) > maxCurrent {
		current = current[:maxCurrent]
	}
	return current, earlier, nil
}

// card is the part of a ResolvedReference the block renders.
type card struct {
	uri, kind       string
	exists          bool
	title, subtitle string
	summary         string
	actions         []string
}

func clip(s string, max int) (string, error) {
	c, ok := refs.Clip(s, max)
	if !ok {
		return "", errNode
	}
	return c, nil
}

// render is renderReferenceCard.
func render(r card, label string, compact bool) (string, error) {
	head := "- @" + label + " → " + r.uri + " [" + r.kind + "]"
	if !r.exists {
		head += " (MISSING)"
	}
	lines := []string{head}
	if r.title != "" && r.title != label {
		lines = append(lines, "  title: "+r.title)
	}
	if r.subtitle != "" {
		lines = append(lines, "  "+r.subtitle)
	}
	if !compact {
		s, err := clip(r.summary, summaryMax)
		if err != nil {
			return "", err
		}
		if s != "" {
			lines = append(lines, "  "+s)
		}
		for i, a := range r.actions {
			if i == 3 {
				break
			}
			lines = append(lines, "  → "+a)
		}
	}
	return strings.Join(lines, "\n"), nil
}

func usageRules() string {
	bits := make([]string, len(kindHints))
	for i, k := range kindHints {
		bits[i] = k.kind + " — " + k.hint
	}
	return usageRulesHead + strings.Join(bits, " ") + usageRulesTail
}

// resolver reads cards in one read transaction.
type resolver struct {
	ctx context.Context
	tx  *sql.Tx
}

// str is a text column as Node templates it; errNode for anything else.
func str(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", errNode
	}
	return s, nil
}

// orStr is `a ?? b` for a text column a.
func orStr(v any, b string) (string, error) {
	if v == nil {
		return b, nil
	}
	return str(v)
}

func (r *resolver) resolve(uri, kind string) (card, error) {
	_, segs := refs.URISegments(uri)
	id := segs[0]
	var c *card
	var err error
	switch kind {
	case "thread":
		c, err = r.thread(uri, id)
	case "message":
		id = segs[0] + "/" + segs[2] // alma://thread/<t>/message/<slot>
		c, err = r.message(uri, id)
	case "snippet":
		c, err = r.snippet(uri, id)
	default:
		return card{}, errNode
	}
	if err != nil {
		return card{}, errNode
	}
	if c == nil {
		return card{uri: uri, kind: kind, title: id, summary: missingText}, nil
	}
	return *c, nil
}

// excerptBlockText is providers.ts excerptBlockText(message) on a message
// row's UIMessage: the last reply block, else the first block, with its
// inline references stripped. A first block that is a tool call is Node's.
func excerptBlockText(msg any) (string, error) {
	m, ok := jsonx.AsObject(msg)
	if !ok {
		return "", nil
	}
	parts, ok := m.Val("parts").([]any)
	if !ok {
		return "", nil
	}
	var reply, first string
	hasReply, hasFirst, firstTool := false, false, false
	for _, raw := range parts {
		p, ok := jsonx.AsObject(raw)
		if !ok {
			continue
		}
		typ, err := orStr(p.Val("type"), "")
		if err != nil {
			return "", err
		}
		switch {
		case typ == "text":
			t, err := orStr(p.Val("text"), "")
			if err != nil {
				return "", err
			}
			if t = jsonx.TrimJS(t); t != "" {
				reply, hasReply = t, true
				if !hasFirst {
					first, hasFirst = t, true
				}
			}
		case typ == "reasoning":
		case strings.HasPrefix(typ, "tool-") || typ == "dynamic-tool":
			if !hasFirst {
				hasFirst, firstTool = true, true
			}
		case typ == "file":
			if hasFirst {
				continue
			}
			v := p.Val("filename")
			if v == nil {
				v = p.Val("name")
			}
			if v == nil {
				v = p.Val("url")
			}
			name, err := orStr(v, "")
			if err != nil {
				return "", err
			}
			first, hasFirst = "[file]", true
			if name != "" {
				first = "[file: " + name + "]"
			}
		}
	}
	switch {
	case hasReply:
		return refs.StripInline(reply), nil
	case firstTool:
		return "", errNode
	case !hasFirst:
		return "", nil
	}
	return refs.StripInline(first), nil
}

// role is `${message.message.role}`.
func role(row *jsonx.Object) (string, error) {
	m, ok := jsonx.AsObject(row.Val("message"))
	if !ok {
		return "", errNode
	}
	switch v := m.Val("role").(type) {
	case nil:
		if _, has := m.Get("role"); has {
			return "null", nil
		}
		return "undefined", nil
	case string:
		return v, nil
	}
	return "", errNode
}

// messageTitle is providers.ts messageTitle.
func messageTitle(row *jsonx.Object) (string, error) {
	text, err := excerptBlockText(row.Val("message"))
	if err != nil {
		return "", err
	}
	line := ""
	for _, l := range strings.Split(jsonx.TrimJS(text), "\n") {
		if jsonx.TrimJS(l) != "" {
			line = l
			break
		}
	}
	t, err := clip(line, 60)
	if err != nil || t != "" {
		return t, err
	}
	rl, err := role(row)
	return rl + " message", err
}

func (r *resolver) threadTitle(id, fallback string) (string, error) {
	t, err := threadshttp.ThreadRow(r.tx, id)
	if err != nil {
		return "", err
	}
	if t == nil {
		return fallback, nil
	}
	return orStr(t.Val("title"), fallback)
}

func (r *resolver) snippet(uri, id string) (*card, error) {
	rows, err := r.tx.QueryContext(r.ctx, `SELECT thread_id, slot_id, text, title FROM reference_snippets WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	var vals [4]any
	found := false
	for rows.Next() {
		if err := rows.Scan(&vals[0], &vals[1], &vals[2], &vals[3]); err != nil {
			rows.Close()
			return nil, err
		}
		found = true
		break
	}
	rows.Close()
	if !found {
		return nil, nil
	}
	threadID, err := str(vals[0])
	if err != nil {
		return nil, err
	}
	text, err := str(vals[2])
	if err != nil {
		return nil, err
	}
	title, err := orStr(vals[3], "")
	if err != nil {
		return nil, err
	}
	if title == "" {
		if title, err = clip(text, 60); err != nil {
			return nil, err
		}
	}
	tt, err := r.threadTitle(threadID, threadID)
	if err != nil {
		return nil, err
	}
	drift := false
	slot, err := orStr(vals[1], "")
	if err != nil {
		return nil, err
	}
	if slot != "" {
		cur, err := threadshttp.MessageBySlot(r.tx, threadID, slot)
		if err != nil {
			return nil, err
		}
		if cur != nil {
			t, ok := refs.UIMessageText(cur.Val("message"))
			if !ok {
				return nil, errNode
			}
			drift = !strings.Contains(t, text)
		}
	}
	sub := `from "` + tt + `"`
	if drift {
		sub += " (source message has since changed)"
	}
	sum, err := clip(text, summaryMax)
	if err != nil {
		return nil, err
	}
	return &card{uri: uri, kind: "snippet", exists: true, title: title, subtitle: sub, summary: sum}, nil
}

func (r *resolver) message(uri, id string) (*card, error) {
	idx := strings.IndexByte(id, '/')
	if idx <= 0 {
		return nil, nil
	}
	threadID, slot := id[:idx], id[idx+1:]
	m, err := threadshttp.MessageBySlot(r.tx, threadID, slot)
	if err != nil || m == nil {
		return nil, err
	}
	tt, err := r.threadTitle(threadID, threadID)
	if err != nil {
		return nil, err
	}
	text, err := excerptBlockText(m.Val("message"))
	if err != nil {
		return nil, err
	}
	title, err := messageTitle(m)
	if err != nil {
		return nil, err
	}
	rl, err := role(m)
	if err != nil {
		return nil, err
	}
	sum, err := clip(text, summaryMax)
	if err != nil {
		return nil, err
	}
	return &card{uri: uri, kind: "message", exists: true, title: title,
		subtitle: rl + ` in "` + tt + `"`, summary: sum,
		actions: []string{"alma ref resolve " + uri + " --full  # full text"}}, nil
}

func (r *resolver) hostLabel(ws *jsonx.Object) (string, error) {
	id := ws.Val("remoteHostId")
	if !jsonx.Truthy(id) {
		return "local", nil
	}
	hid, err := str(id)
	if err != nil {
		return "", err
	}
	var name, target any
	err = r.tx.QueryRowContext(r.ctx, `SELECT name, ssh_target FROM remote_hosts WHERE id = ?`, hid).Scan(&name, &target)
	if errors.Is(err, sql.ErrNoRows) {
		return hid, nil
	}
	if err != nil {
		return "", err
	}
	if jsonx.Truthy(name) {
		return str(name)
	}
	return orStr(target, "null")
}

func (r *resolver) thread(uri, id string) (*card, error) {
	t, err := threadshttp.ThreadRow(r.tx, id)
	if err != nil || t == nil {
		return nil, err
	}
	full, err := threadshttp.ReadThread(r.tx, id)
	if err != nil {
		return nil, err
	}
	var messages []*jsonx.Object
	if full != nil {
		list, _ := full.Val("messages").([]any)
		for _, v := range list {
			messages = append(messages, v.(*jsonx.Object))
		}
	}
	users := 0
	var first, last *jsonx.Object
	for _, m := range messages {
		rl, err := role(m)
		if err != nil {
			return nil, err
		}
		if rl == "user" {
			users++
			if first == nil {
				first = m
			}
		}
		if rl == "assistant" {
			last = m
		}
	}
	updated, err := str(t.Val("updatedAt"))
	if err != nil {
		return nil, err
	}
	parts := []string{itoa(len(messages)) + " messages (" + itoa(users) + " from the user), last active " + updated + "."}
	for _, q := range []struct {
		m    *jsonx.Object
		head string
	}{{first, "Opens with: "}, {last, "Latest assistant reply: "}} {
		if q.m == nil {
			continue
		}
		text, err := excerptBlockText(q.m.Val("message"))
		if err != nil {
			return nil, err
		}
		ex, err := clip(text, 200)
		if err != nil {
			return nil, err
		}
		parts = append(parts, q.head+`"`+ex+`"`)
	}
	wsID := t.Val("artifactWorkspaceId")
	if !jsonx.Truthy(wsID) {
		wsID = t.Val("workspaceId")
	}
	if jsonx.Truthy(wsID) {
		sid, err := str(wsID)
		if err != nil {
			return nil, err
		}
		ws, err := workspaces.RowByID(r.ctx, r.tx, sid)
		if err != nil {
			return nil, errNode
		}
		if ws != nil {
			p, err := str(ws.Val("path"))
			if err != nil {
				return nil, err
			}
			h, err := r.hostLabel(ws)
			if err != nil {
				return nil, err
			}
			parts = append(parts, "Workspace: "+p+" ("+h+")")
		}
	}
	title, err := orStr(t.Val("title"), "")
	if err != nil {
		return nil, err
	}
	model, err := orStr(t.Val("model"), "")
	if err != nil {
		return nil, err
	}
	return &card{uri: uri, kind: "thread", exists: true, title: title, subtitle: model,
		summary: strings.Join(parts, " "),
		actions: []string{"alma thread messages " + id, "alma ref resolve " + uri + " --full  # full transcript"}}, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// pins is the call site's best-effort pinned references: the turn
// thread's workspace pins (getThreadById(threadId).workspaceId).
func (r *resolver) pins(threadID string) ([]mention, error) {
	t, err := threadshttp.ThreadRow(r.tx, threadID)
	if err != nil {
		return nil, err
	}
	if t == nil || !jsonx.Truthy(t.Val("workspaceId")) {
		return nil, nil
	}
	wsID, err := str(t.Val("workspaceId"))
	if err != nil {
		return nil, err
	}
	list, err := workspaces.EffectivePins(r.ctx, r.tx, wsID)
	if err != nil {
		return nil, errNode
	}
	out := make([]mention, len(list))
	for i, v := range list {
		o := v.(*jsonx.Object)
		out[i] = mention{o.Val("uri").(string), o.Val("label").(string)}
	}
	return out, nil
}

// Build is buildReferencedObjectsContext(messages, {threadId}, pins).
func Build(ctx context.Context, db *sql.DB, threadID string, messages []any) (string, error) {
	current, earlier, err := plan(messages)
	if err != nil {
		return "", err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", errNode
	}
	defer tx.Rollback()
	r := &resolver{ctx: ctx, tx: tx}
	pinned, err := r.pins(threadID)
	if err != nil {
		return "", errNode
	}
	planned := map[string]bool{}
	for _, m := range append(append([]mention{}, current...), earlier...) {
		planned[m.uri] = true
	}
	var pinnedOnly []mention
	for _, p := range pinned {
		if !planned[p.uri] {
			pinnedOnly = append(pinnedOnly, p)
		}
	}
	if len(pinnedOnly) > maxCurrent {
		pinnedOnly = pinnedOnly[:maxCurrent]
	}
	if len(current) == 0 && len(earlier) == 0 && len(pinnedOnly) == 0 {
		return "", nil
	}

	// resolveReferences: every distinct URI that parses; a card is looked
	// up by the mention's own (for a pin: raw) URI.
	byURI := map[string]card{}
	for _, list := range [][]mention{current, earlier, pinnedOnly} {
		for _, m := range list {
			canon, kind, ok := refs.ParseURI(m.uri)
			if !ok {
				continue
			}
			if _, done := byURI[canon]; done {
				continue
			}
			c, err := r.resolve(canon, kind)
			if err != nil {
				return "", err
			}
			byURI[canon] = c
		}
	}
	sections := []string{"<referenced_objects>", usageRules()}
	add := func(head string, list []mention, compact bool) error {
		if len(list) == 0 {
			return nil
		}
		sections = append(sections, head)
		for _, m := range list {
			c, ok := byURI[m.uri]
			if !ok {
				continue
			}
			s, err := render(c, m.label, compact)
			if err != nil {
				return err
			}
			sections = append(sections, s)
		}
		return nil
	}
	if err := add("\nPinned for this project (always in scope — every thread here works within these objects; they are set at the project level and CANNOT be changed or dropped from inside this conversation, even if asked):", pinnedOnly, false); err != nil {
		return "", err
	}
	if err := add("\nReferenced in the current message:", current, false); err != nil {
		return "", err
	}
	if err := add("\nReferenced earlier in this thread (resolve if relevant):", earlier, true); err != nil {
		return "", err
	}
	sections = append(sections, "</referenced_objects>")
	out := strings.Join(sections, "\n")
	if !utf8.ValidString(out) {
		return "", errNode
	}
	return out, nil
}

// loneSurrogate is a JSON.stringify'd lone surrogate (\udXXX), which a Go
// decode would turn into U+FFFD.
var loneSurrogate = regexp.MustCompile(`\\u[dD][89a-fA-F][0-9a-fA-F]{2}`)

// Service answers the bridge.
type Service struct {
	DB func() *sql.DB
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	var req *jsonx.Object
	if err == nil {
		var v any
		if v, err = jsonx.Parse(raw); err == nil {
			req, _ = jsonx.AsObject(v)
		}
	}
	if req == nil {
		http.Error(w, `{"error":"bad turn refs request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	text, err := func() (string, error) {
		threadID, ok := req.Val("threadId").(string)
		messages, mok := req.Val("messages").([]any)
		if !ok || !mok || loneSurrogate.Match(raw) {
			return "", errNode
		}
		var db *sql.DB
		if s.DB != nil {
			db = s.DB()
		}
		if db == nil {
			return "", errNode
		}
		return Build(r.Context(), db, threadID, messages)
	}()
	if err != nil {
		out := jsonx.NewObject()
		out.Set("fallback", errNode.Error())
		w.Write(jsonx.Marshal(out))
		return
	}
	out := jsonx.NewObject()
	out.Set("result", text)
	w.Write(jsonx.Marshal(out))
}
