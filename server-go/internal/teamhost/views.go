package teamhost

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/jsurl"
	"github.com/yetone/alma/server-go/internal/mcpclient"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// The listener's channel reads (GET channels, a channel's messages,
// search) are read here from the team and chat tables. Each has its own
// kill switch, which sends it back through the bridge's view op (Node's
// TeamCore). What only Node knows stays there: whether a channel's turn is
// running (the busy op, threadBusy), and every read Node's
// getThreadWithMessages would repair (threadshttp.ReadThread defers).
const (
	ChannelsEnv = "ALMA_NODE_TEAM_HOST_CHANNELS"
	MessagesEnv = "ALMA_NODE_TEAM_HOST_MESSAGES"
	SearchEnv   = "ALMA_NODE_TEAM_HOST_SEARCH"
)

// viewInGo reports whether Go answers the view `what` (channels, messages,
// search): its switch is not set and the runtime reads in Go.
func (rt *Runtime) viewInGo(what string) bool {
	env := map[string]string{"channels": ChannelsEnv, "messages": MessagesEnv, "search": SearchEnv}[what]
	return env != "" && os.Getenv(env) != "1" && rt.goReads()
}

// teamFileRoute is core.ts TEAM_FILE_ROUTE.
const teamFileRoute = "/api/team/files/"

// viewErr is a TeamCore throw the route's try/catch answers.
type viewErr struct {
	status int
	msg    string
}

func (e *viewErr) Error() string { return e.msg }

// channelRow is service.ts toChannel; nil when there is no row.
func scanChannel(sc rowScanner) (*jsonx.Object, error) {
	var id, name, kind, created, archived any
	if err := sc.Scan(&id, &name, &kind, &created, &archived); err != nil {
		return nil, err
	}
	o := jsonx.NewObject()
	for _, kv := range []struct {
		k string
		v any
	}{{"threadId", id}, {"name", name}, {"kind", kind}, {"createdAt", created}, {"archivedAt", archived}} {
		switch x := kv.v.(type) {
		case string:
			o.Set(kv.k, jsonx.DecodeUTF8([]byte(x)))
		case nil:
			if kv.k != "archivedAt" && kv.k != "kind" {
				return nil, errDefer
			}
			o.Set(kv.k, nil)
		default:
			return nil, errDefer // a number or a BLOB is not a string in Node
		}
	}
	if o.Val("kind") == "thread" {
		o.Set("kind", "thread")
	} else {
		o.Set("kind", "channel")
	}
	return o, nil
}

const channelCols = `thread_id, name, kind, created_at, archived_at`

func listChannels(ctx context.Context, tx *sql.Tx) ([]*jsonx.Object, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+channelCols+` FROM team_channels ORDER BY created_at ASC`)
	if err != nil {
		return nil, errDefer
	}
	defer rows.Close()
	var out []*jsonx.Object
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, errDefer
		}
		out = append(out, c)
	}
	if rows.Err() != nil {
		return nil, errDefer
	}
	return out, nil
}

func (rt *Runtime) readTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	db, err := rt.db()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errDefer
	}
	defer tx.Rollback()
	return fn(tx)
}

// busy is TeamCore deps.isGenerating (threadBusy(id, 'team')) for each
// id: a running turn lives in Node's memory, so Node answers (op busy).
func (rt *Runtime) busy(ctx context.Context, ids []string) ([]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list := make([]any, len(ids))
	for i, id := range ids {
		list[i] = id
	}
	b := jsonx.NewObject()
	b.Set("op", "busy")
	b.Set("ids", list)
	out, err := rt.call(ctx, b)
	if err != nil {
		return nil, errDefer
	}
	got, ok := out.Val("busy").([]any)
	if !ok || len(got) != len(ids) {
		return nil, errDefer
	}
	res := make([]bool, len(ids))
	for i, v := range got {
		if res[i], ok = v.(bool); !ok {
			return nil, errDefer
		}
	}
	return res, nil
}

// channelsView is TeamCore.channelsView.
func (rt *Runtime) channelsView(ctx context.Context) ([]any, error) {
	var out []any
	var ids []string
	err := rt.readTx(ctx, func(tx *sql.Tx) error {
		chans, err := listChannels(ctx, tx)
		if err != nil {
			return err
		}
		for _, c := range chans {
			id := c.Val("threadId").(string)
			t, err := threadshttp.ThreadRow(tx, id)
			if err != nil {
				return errDefer
			}
			count := 0
			var last any
			if t != nil {
				// A primitive or an array has no activePath either.
				if meta, ok := jsonx.AsObject(t.Val("metadata")); ok {
					if path, ok := meta.Val("activePath").([]any); ok {
						count = len(path)
					}
				}
				last = t.Val("updatedAt")
				if c.Val("kind") == "thread" {
					c.Set("name", t.Val("title"))
				}
			}
			ids = append(ids, id)
			c.Set("generating", false)
			c.Set("messageCount", float64(count))
			c.Set("lastMessageAt", last)
			out = append(out, c)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	gen, err := rt.busy(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, v := range out {
		v.(*jsonx.Object).Set("generating", gen[i])
	}
	if out == nil {
		out = []any{}
	}
	return out, nil
}

// getChannel is service.ts getChannel.
func getChannel(ctx context.Context, tx *sql.Tx, id string) (*jsonx.Object, error) {
	c, err := scanChannel(tx.QueryRowContext(ctx, `SELECT `+channelCols+` FROM team_channels WHERE thread_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errDefer
	}
	return c, nil
}

// viewer turns rows into TeamCore.toView(enrich(m)).
type viewer struct {
	rt     *Runtime
	ctx    context.Context
	host   *jsonx.Object // {memberId:'organizer', name, avatar}, read once
	prefix string        // galleryFileNameFromUrl's
	// event: a broadcast message (onThreadEvent's toView, G283): no
	// renderer slim to defer to, and no metadata reads as {}.
	event bool
}

func (rt *Runtime) newViewer(ctx context.Context) (*viewer, error) {
	if rt.cfg.PublicPort <= 0 {
		return nil, errDefer
	}
	return &viewer{rt: rt, ctx: ctx, prefix: "http://localhost:" + strconv.Itoa(rt.cfg.PublicPort) + "/api/gallery/cache/"}, nil
}

func (v *viewer) organizer() (*jsonx.Object, error) {
	if v.host == nil {
		name, avatar, err := v.rt.hostIdentity(v.ctx)
		if err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		o.Set("memberId", "organizer")
		o.Set("name", name)
		o.Set("avatar", avatar)
		v.host = o
	}
	return v.host, nil
}

// view is toView(enrich(m)) for a getThreadWithMessages row (which
// carries enrich's metadata already). The renderer slim (a flat tool image
// output) is Node's.
func (v *viewer) view(row *jsonx.Object) (*jsonx.Object, error) {
	msg, ok := jsonx.AsObject(row.Val("message"))
	if !ok {
		return nil, errDefer
	}
	meta, ok := jsonx.AsObject(row.Val("metadata"))
	if !ok && v.event && !jsonx.Truthy(row.Val("metadata")) {
		meta, ok = jsonx.NewObject(), true
	}
	if !ok {
		return nil, errDefer
	}
	meta = meta.Clone()
	role, hasRole := msg.Get("role")
	if role == "user" && !jsonx.Truthy(meta.Val("teamAuthor")) {
		org, err := v.organizer()
		if err != nil {
			return nil, err
		}
		meta.Set("teamAuthor", org.Clone())
	}
	out := jsonx.NewObject()
	out.Set("id", row.Val("id"))
	out.Set("threadId", row.Val("threadId"))
	if hasRole {
		out.Set("role", role)
	}
	if parts, has := msg.Get("parts"); has {
		p, err := v.teamFileUrls(parts)
		if err != nil {
			return nil, err
		}
		out.Set("parts", p)
	}
	out.Set("timestamp", row.Val("timestamp"))
	out.Set("metadata", meta)
	return out, nil
}

// galleryFileName is server.ts galleryFileNameFromUrl.
func (v *viewer) galleryFileName(url string) (string, error) {
	if !strings.HasPrefix(url, v.prefix) {
		return "", nil
	}
	rest := url[len(v.prefix):]
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	name, ok := jsurl.DecodeURIComponent(rest)
	if !ok || strings.Contains(name, "\\") {
		return "", errDefer // it throws; path.basename on Windows
	}
	if name == "" || strings.Contains(name, "/") {
		return "", nil
	}
	return name, nil
}

// teamFileUrls is TeamCore.teamFileUrls; it also defers on a part the
// renderer slim would change.
func (v *viewer) teamFileUrls(parts any) (any, error) {
	list, ok := parts.([]any)
	if !ok {
		return parts, nil
	}
	next := make([]any, len(list))
	for i, part := range list {
		next[i] = part
		p, ok := jsonx.AsObject(part)
		if !ok {
			continue
		}
		if out, ok := jsonx.AsObject(p.Val("output")); ok && (out.Has("image_base64") || out.Has("image_cache_file")) {
			if t, _ := p.Val("type").(string); !v.event && (strings.HasPrefix(t, "tool-") || t == "dynamic-tool") {
				return nil, errDefer // slimMessageImagesForRenderer
			}
		}
		if url, isStr := p.Val("url").(string); isStr && p.Val("type") == "file" {
			name, err := v.galleryFileName(url)
			if err != nil {
				return nil, err
			}
			if name != "" {
				c := p.Clone()
				c.Set("url", teamFileRoute+mcpclient.EncodeURIComponent(name))
				next[i] = c
			}
			continue
		}
		out, ok := jsonx.AsObject(p.Val("output"))
		if !ok {
			continue
		}
		if url, isStr := out.Val("image_url").(string); isStr {
			name, err := v.galleryFileName(url)
			if err != nil {
				return nil, err
			}
			if name != "" {
				o := out.Clone()
				o.Set("image_url", teamFileRoute+mcpclient.EncodeURIComponent(name))
				c := p.Clone()
				c.Set("output", o)
				next[i] = c
			}
		}
	}
	return next, nil
}

// messagesView is TeamCore.messagesView for the raw :id param.
func (rt *Runtime) messagesView(ctx context.Context, raw string) ([]any, error) {
	id, ok := jsurl.DecodeURIComponent(raw)
	if !ok {
		return nil, errDefer // Express answers 400 itself
	}
	v, err := rt.newViewer(ctx)
	if err != nil {
		return nil, err
	}
	out := []any{}
	err = rt.readTx(ctx, func(tx *sql.Tx) error {
		c, err := getChannel(ctx, tx, id)
		if err != nil {
			return err
		}
		if c == nil {
			return &viewErr{404, "Not a team channel"}
		}
		t, err := threadshttp.ReadThread(tx, id)
		if err != nil {
			return errDefer
		}
		if t == nil {
			return nil
		}
		msgs, _ := t.Val("messages").([]any)
		for _, m := range msgs {
			view, err := v.view(m.(*jsonx.Object))
			if err != nil {
				return err
			}
			out = append(out, view)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// jsLower is String.prototype.toLowerCase where strings.ToLower is it:
// ok=false for İ (one code point to two) and Σ (final-sigma context).
func jsLower(s string) (string, bool) {
	if strings.ContainsAny(s, "İΣ") {
		return "", false
	}
	return strings.ToLower(s), true
}

// searchQuery is querystring.parse(rawQuery).q as a string (” for none
// or for a repeated key); ok=false where this port would not decode it as
// querystring does.
func searchQuery(raw string) (string, bool) {
	if strings.Count(raw, "&") >= 1000 {
		return "", false // maxKeys
	}
	q, n := "", 0
	for _, kv := range strings.Split(raw, "&") {
		if kv == "" {
			continue
		}
		k, val, _ := strings.Cut(kv, "=")
		key, ok := qsUnescape(k)
		if !ok {
			return "", false
		}
		if key != "q" {
			continue
		}
		if q, ok = qsUnescape(val); !ok {
			return "", false
		}
		n++
	}
	if n != 1 {
		return "", true
	}
	return q, true
}

// qsUnescape is querystring.unescape after '+' → ' ': decodeURIComponent,
// whose lenient fallback this port does not reproduce.
func qsUnescape(s string) (string, bool) {
	return jsurl.DecodeURIComponent(strings.ReplaceAll(s, "+", " "))
}

// search is TeamCore.search(query) (limit 50).
func (rt *Runtime) search(ctx context.Context, query string) ([]any, error) {
	q, ok := jsLower(jsonx.TrimJS(query))
	if !ok {
		return nil, errDefer
	}
	if q == "" {
		return []any{}, nil
	}
	v, err := rt.newViewer(ctx)
	if err != nil {
		return nil, err
	}
	type hit struct {
		view *jsonx.Object
		ts   string
	}
	var hits []hit
	err = rt.readTx(ctx, func(tx *sql.Tx) error {
		chans, err := listChannels(ctx, tx)
		if err != nil {
			return err
		}
		for _, c := range chans {
			t, err := threadshttp.ReadThread(tx, c.Val("threadId").(string))
			if err != nil {
				return errDefer
			}
			if t == nil {
				continue
			}
			name := c.Val("name")
			if c.Val("kind") == "thread" {
				name = t.Val("title")
			}
			msgs, _ := t.Val("messages").([]any)
			for _, mv := range msgs {
				m := mv.(*jsonx.Object)
				msg, ok := jsonx.AsObject(m.Val("message"))
				if !ok {
					return errDefer
				}
				var texts []string
				switch parts := msg.Val("parts").(type) {
				case []any:
					for _, p := range parts {
						s := ""
						if po, ok := jsonx.AsObject(p); ok && po.Val("type") == "text" {
							s, _ = po.Val("text").(string)
						}
						texts = append(texts, s)
					}
				default:
					if jsonx.Truthy(parts) {
						return errDefer // .map throws
					}
				}
				text, ok := jsLower(strings.Join(texts, "\n"))
				if !ok {
					return errDefer
				}
				if !strings.Contains(text, q) {
					continue
				}
				ts, ok := m.Val("timestamp").(string)
				if !ok || !isASCII(ts) {
					return errDefer // a JS comparison this port does not make
				}
				view, err := v.view(m)
				if err != nil {
					return err
				}
				view.Set("channelName", name)
				view.Set("channelKind", c.Val("kind"))
				hits = append(hits, hit{view, ts})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].ts > hits[j].ts })
	if len(hits) > 50 {
		hits = hits[:50]
	}
	out := make([]any, len(hits))
	for i, h := range hits {
		out[i] = h.view
	}
	return out, nil
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
