package refs

import (
	"log"
	"net/http"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// kindMeta is a REFERENCE_KIND_META entry (shared/lib/references/core.ts)
// without its modelHint, in listReferenceKinds' order (by order).
type kindMeta struct {
	kind, label string
	order       int
	prefixes    []string
	scope       string
}

var kindMetas = []kindMeta{
	{"date", "Date", 5, []string{"date", "日期", "时间"}, "global"},
	{"scratch", "Temporary reference", 8, []string{"scratch", "ref", "参考", "临时", "临时参考", "一時参照"}, "global"},
	{"file", "File", 10, []string{"file", "f", "path", "文件", "ファイル"}, "project"},
	{"project", "Project", 20, []string{"project", "proj", "workspace", "ws", "项目", "工作区", "プロジェクト"}, "global"},
	{"host", "Host", 30, []string{"host", "vps", "server", "ssh", "env", "主机", "服务器", "ホスト"}, "global"},
	{"agent", "Subagent", 40, []string{"agent", "subagent", "sub", "a", "子代理", "子智能体", "子agent", "智能体", "サブエージェント", "エージェント", "субагент", "агент"}, "global"},
	{"task", "Task", 45, []string{"task", "run", "子任务", "タスク", "задача"}, "global"},
	{"skill", "Skill", 50, []string{"skill", "s", "技能", "スキル"}, "global"},
	{"prompt", "Prompt", 60, []string{"prompt", "rule", "p", "提示词", "提示", "プロンプト"}, "global"},
	{"thread", "Thread", 70, []string{"thread", "chat", "t", "会话", "线程", "对话", "スレッド"}, "global"},
	{"message", "Message", 80, []string{"message", "msg", "m", "消息", "メッセージ"}, "thread"},
	{"artifact", "Artifact", 85, []string{"artifact", "art", "制品", "アーティファクト"}, "thread"},
	{"tool", "Tool Call", 86, []string{"tool", "call", "工具", "工具调用", "ツール", "ツール呼び出し"}, "thread"},
	{"snippet", "Snippet", 90, []string{"snippet", "quote", "sel", "片段", "引用", "スニペット"}, "thread"},
	{"mission", "Mission", 100, []string{"mission", "任务", "ミッション"}, "thread"},
	{"plan", "Plan", 110, []string{"plan", "计划", "プラン"}, "project"},
	{"mcp", "MCP Server", 120, []string{"mcp", "MCP 服务", "MCP服务", "MCP サーバー", "MCPサーバー"}, "global"},
	{"model", "Model", 130, []string{"model", "llm", "模型", "モデル"}, "global"},
	{"provider", "Provider", 132, []string{"provider", "服务商", "プロバイダー"}, "global"},
	{"memory", "Memory", 140, []string{"memory", "mem", "记忆", "メモリ"}, "global"},
	{"cron", "Scheduled Task", 145, []string{"cron", "schedule", "routine", "定时任务", "定时", "予約タスク"}, "global"},
	{"module", "Module", 150, []string{"module", "mod", "settings", "模块", "モジュール"}, "global"},
	{"mail", "Email", 155, []string{"mail", "email", "邮件", "メール"}, "global"},
	{"rearview", "Rearview", 160, []string{"rearview", "rv", "倒后镜", "リアビュー"}, "global"},
	{"bundle", "Record Bundle", 164, []string{"bundle", "bun", "记录束", "束", "記録バンドル"}, "global"},
	{"crystal", "Crystal", 165, []string{"crystal", "cry", "结晶", "晶", "結晶"}, "global"},
}

// GET /api/refs/kinds: listReferenceKinds. Every kind has a provider (the
// built-ins and scratch are registered when the API is set up).
func (s *Service) kinds(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	list := make([]any, 0, len(kindMetas))
	for _, k := range kindMetas {
		pre := make([]any, len(k.prefixes))
		for i, p := range k.prefixes {
			pre[i] = p
		}
		list = append(list, obj("kind", k.kind, "label", k.label, "prefixes", pre, "order", k.order, "scope", k.scope, "available", true))
	}
	httpx.JSON(w, r, 200, obj("kinds", list))
	return nil
}

// GET /api/refs/date-calendar: readCalendarDateSources' checks, and its
// answer off macOS. On macOS the read runs the CalTool helper app, which
// Node launches.
func (s *Service) dateCalendar(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, ok := query(r)
	if !ok {
		return errDefer
	}
	id, _ := qstr(q, "rangeId")
	rng, valid, deferred := parseRangeID(id)
	if deferred {
		return errDefer
	}
	if !valid {
		httpx.Error(w, r, 400, "Valid absolute date range required")
		return nil
	}
	if d := rng.endAt - rng.startAt; d <= 0 || d > 366*dayMs {
		httpx.Error(w, r, 422, "Read valid calendar ranges of at most one year at a time")
		return nil
	}
	if runtime.GOOS == "darwin" {
		return errDefer
	}
	httpx.JSON(w, r, 200, obj("status", "unsupported", "events", []any{}, "error", "Connect a calendar plugin on this host; native Calendar is macOS-only."))
	return nil
}

// ---- inline references ------------------------------------------------

// inlineRef is an InlineReference: a materialised `@[label](alma://…)`
// token, its canonical URI and kind.
type inlineRef struct {
	label, uri, kind string
}

// jsSpace is a JS regex \s.
func jsSpace(c rune) bool {
	switch c {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return c >= 0x2000 && c <= 0x200a
}

// matchInline is matchInlineReferenceAt for text[i] == '@': INLINE_TOKEN_RE
// (/^@\[([^\]\n]{1,200})\]\((alma:\/\/[^\s()]+)\)/) on the next 4400 UTF-16
// units, then parseReferenceUri. n is the token's byte length.
func matchInline(text string, i int) (ref inlineRef, n int, ok bool) {
	rest := text[i:]
	if !strings.HasPrefix(rest, "@[") {
		return ref, 0, false
	}
	j := 2
	units := 2
	labelUnits := 0
	for j < len(rest) && rest[j] != ']' {
		c, sz := utf8.DecodeRuneInString(rest[j:])
		if c == '\n' {
			return ref, 0, false
		}
		u := 1
		if c > 0xFFFF {
			u = 2
		}
		labelUnits += u
		if labelUnits > 200 {
			return ref, 0, false
		}
		j += sz
	}
	if labelUnits == 0 || !strings.HasPrefix(rest[j:], "](alma://") {
		return ref, 0, false
	}
	label := rest[2:j]
	units += labelUnits + 2
	j += 2
	uStart := j
	for j < len(rest) {
		c, sz := utf8.DecodeRuneInString(rest[j:])
		if c == '(' || c == ')' || jsSpace(c) {
			break
		}
		if c > 0xFFFF {
			units += 2
		} else {
			units++
		}
		j += sz
	}
	raw := rest[uStart:j]
	if len(raw) == len("alma://") || j >= len(rest) || rest[j] != ')' || units+1 > 4400 {
		return ref, 0, false
	}
	canon, kind, pok := ParseURI(raw)
	if !pok {
		return ref, 0, false
	}
	return inlineRef{label: label, uri: canon, kind: kind}, j + 1, true
}

// extractInline is extractInlineReferences: the tokens in document order.
func extractInline(text string) []inlineRef {
	var out []inlineRef
	for i := 0; i < len(text); {
		at := strings.IndexByte(text[i:], '@')
		if at < 0 {
			break
		}
		at += i
		if ref, n, ok := matchInline(text, at); ok {
			out = append(out, ref)
			i = at + n
		} else {
			i = at + 1
		}
	}
	return out
}

// uiMessageText is messageText.ts uiMessageText: the text parts joined by
// newlines, empty ones dropped. ok=false for a text Node would String() from
// something other than a string.
func uiMessageText(msg any) (string, bool) {
	m, isObj := jsonx.AsObject(msg)
	if !isObj {
		return "", true
	}
	parts, isArr := m.Val("parts").([]any)
	if !isArr {
		return "", true
	}
	var texts []string
	for _, p := range parts {
		po, isObj := jsonx.AsObject(p)
		if !isObj || po.Val("type") != "text" {
			continue
		}
		switch t := po.Val("text").(type) {
		case nil:
		case string:
			if t != "" {
				texts = append(texts, t)
			}
		default:
			return "", false
		}
	}
	return strings.Join(texts, "\n"), true
}

// ---- POST /api/refs/reindex -------------------------------------------

// reindex is the per-thread reindex (reindexThreadReferences): every row of
// the thread, oldest first, gets its message-sourced links rewritten from
// its text, and the answer counts the distinct references found. The full
// reindex (no threadId) walks prompt/memory/skill bodies on disk and stays
// in Node.
func (s *Service) reindex(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	threadID, _ := bstr(b.Val("threadId"))
	if threadID == "" {
		s.trees.clear() // G324: invalidateFileTreeCache(), then Node's reindex
		return errDefer
	}
	db := s.db("chat_messages", "reference_links")
	if db == nil {
		return errDefer
	}
	ctx := r.Context()
	rows, err := db.QueryContext(ctx, `SELECT id, thread_id, slot_id, message FROM chat_messages WHERE thread_id = ? ORDER BY timestamp ASC`, threadID)
	if err != nil {
		return errDefer
	}
	type msgRow struct {
		id, thread, slot, from string
		role                   any
		uris                   []string
		byURI                  map[string]inlineRef
	}
	var msgs []msgRow
	count := 0
	scan := func() bool {
		defer rows.Close()
		for rows.Next() {
			var id, thread, raw string
			var slot *string
			if err := rows.Scan(&id, &thread, &slot, &raw); err != nil {
				return false
			}
			// Lone surrogates survive in a JS string but not in Go's.
			if hasSurrogateEscape([]byte(raw)) || !utf8.ValidString(raw) {
				return false
			}
			v, err := jsonx.Parse([]byte(raw))
			if err != nil {
				return false // drizzle's JSON.parse throws: Node's 500
			}
			text, tok := uiMessageText(v)
			if !tok {
				return false
			}
			m := msgRow{id: id, thread: thread, slot: id, byURI: map[string]inlineRef{}}
			if slot != nil && *slot != "" {
				m.slot = *slot
			}
			m.from = FormatURI("thread", m.thread, "message", m.slot)
			for _, t := range extractInline(text) {
				if t.uri == m.from {
					continue // a message pointing at its own slot
				}
				if _, seen := m.byURI[t.uri]; !seen {
					m.byURI[t.uri] = t
					m.uris = append(m.uris, t.uri)
				}
			}
			if len(m.uris) > 0 {
				// The role is bound only with links: a string or null binds,
				// undefined (or anything else) throws inside Node's
				// transaction, which a role-less message never reaches here.
				mo, _ := jsonx.AsObject(v)
				role := mo.Val("role")
				if _, isStr := role.(string); !isStr {
					return false
				}
				m.role = role
			}
			count += len(m.uris)
			msgs = append(msgs, m)
		}
		return rows.Err() == nil
	}
	if !scan() {
		return errDefer
	}
	for _, m := range msgs {
		if err := s.replaceMessageLinks(r, m.id, m.thread, m.slot, m.role, m.from, m.uris, m.byURI); err != nil {
			log.Printf("[References] indexMessageReferences failed: %v", err)
		}
	}
	httpx.JSON(w, r, 200, obj("threadId", threadID, "links", count))
	return nil
}

// replaceMessageLinks is indexMessageReferences' write: with no references,
// deleteReferenceLinksForMessage (errors swallowed) and then an empty
// replaceReferenceLinks; otherwise the message-sourced edges from the slot
// are replaced in one transaction.
func (s *Service) replaceMessageLinks(r *http.Request, msgID, thread, slot string, role any, from string, uris []string, byURI map[string]inlineRef) error {
	db := s.db()
	ctx := r.Context()
	if len(uris) == 0 {
		db.ExecContext(ctx, `DELETE FROM reference_links WHERE message_id = ?`, msgID)
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM reference_links WHERE from_uri = ? AND source = ?`, from, "message"); err != nil {
		tx.Rollback()
		return err
	}
	for _, u := range uris {
		t := byURI[u]
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			from, u, t.kind, t.label, thread, msgID, slot, role, "message", now); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// InlineRef is one extractInlineReferences token: its label, canonical URI
// and kind.
type InlineRef struct{ Label, URI, Kind string }

// ExtractInline is extractInlineReferences for another package (B72's
// project-card consult).
func ExtractInline(text string) []InlineRef {
	var out []InlineRef
	for _, r := range extractInline(text) {
		out = append(out, InlineRef{Label: r.label, URI: r.uri, Kind: r.kind})
	}
	return out
}

// StripInline is stripInlineReferences(text) with its default render:
// each token becomes @label.
func StripInline(text string) string {
	var b strings.Builder
	cursor := 0
	for i := 0; i < len(text); {
		at := strings.IndexByte(text[i:], '@')
		if at < 0 {
			break
		}
		at += i
		if ref, n, ok := matchInline(text, at); ok {
			b.WriteString(text[cursor:at])
			b.WriteString("@" + ref.label)
			cursor = at + n
			i = cursor
		} else {
			i = at + 1
		}
	}
	b.WriteString(text[cursor:])
	return b.String()
}

// UIMessageText is uiMessageText for another package; ok=false where Node
// would String() a non-string text.
func UIMessageText(msg any) (string, bool) { return uiMessageText(msg) }

// Clip is registry.ts clip(text, max); ok=false for a cut through a
// surrogate pair.
func Clip(text string, max int) (string, bool) { return clip(text, max) }
