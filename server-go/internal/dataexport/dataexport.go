// Package dataexport is the Go port of GET /api/data/export
// (electron/server.ts exportAllData): a ZIP of one JSON file per included
// section, written as JSON.stringify(data, null, 2), in Node's entry order
// (providers, threads, promptApps, prompts, workspaces, mcpServers,
// customThemes, memories, settings, then manifest.json), DEFLATE level 9,
// streamed. threads.json is written one thread at a time, as Node's
// threadsJsonChunks does, so no history is held whole.
//
// The archive is content-identical to Node's, not byte-identical: JSZip and
// Go's flate produce different compressed bytes and entry headers. Every
// entry's uncompressed bytes match. Import (POST /api/data/import) stays in
// Node.
//
// Every section except the threads' messages is read before the response
// starts, so anything this port does not reproduce defers to Node before a
// byte is written:
//   - no database, a query this port's parser and Express's could read
//     differently, or memories included and Node's readiness unknown;
//   - a stored value Drizzle would hand over differently (dbrow's defers);
//   - a lone-surrogate escape in any JSON column of an included table
//     (JSON.parse keeps it, Go's decoder replaces it), a message stored as
//     a JSON string (its spread is per UTF-16 unit), or a message that is
//     not valid JSON (Node fails mid-stream);
//   - settings that are not a JSON object text Go parses the same way;
//   - an MCP server config spread Node would split into lone surrogates.
//
// A message row that fails to read mid-stream (it changed after the
// checks) aborts the connection, as Node's res.destroy does.
package dataexport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/customthemes"
	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/memories"
	"github.com/yetone/alma/server-go/internal/promptapps"
	"github.com/yetone/alma/server-go/internal/prompts"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/threadshttp"
	"github.com/yetone/alma/server-go/internal/workspaces"
)

// Group is the kill-switch name.
const Group = "data-export"

// Service serves the route.
type Service struct {
	DB func() *sql.DB
	// MemoryReady is memoryService.isReady() (nodebridge.MemoryReady).
	MemoryReady func(ctx context.Context) (bool, error)
	// Now is new Date(); time.Now when nil.
	Now func() time.Time
}

// Register adds the route.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/data/export", Group, false, s.export)
}

var errDefer = httpx.ErrDefer

// mcpTable is database-schema.ts mcpServers, Drizzle column order.
var mcpTable = &dbrow.Table{Name: "mcp_servers", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "registryId", Name: "registry_id", Kind: dbrow.Text},
	{Key: "name", Name: "name", Kind: dbrow.Text, NotNull: true},
	{Key: "description", Name: "description", Kind: dbrow.Text},
	{Key: "config", Name: "config", Kind: dbrow.JSON, NotNull: true},
	{Key: "enabled", Name: "enabled", Kind: dbrow.Bool, NotNull: true},
	{Key: "status", Name: "status", Kind: dbrow.Text, NotNull: true},
	{Key: "lastError", Name: "last_error", Kind: dbrow.Text},
	{Key: "installedAt", Name: "installed_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

// jsonColumns are the text({ mode: 'json' }) columns of each table the
// export reads.
var jsonColumns = map[string][]string{
	"providers":     {"models", "available_models", "acp_args", "acp_mcp_server_ids", "acp_model_mapping"},
	"chat_threads":  {"tools", "skill_ids", "metadata"},
	"chat_messages": {"message", "metadata"},
	"prompt_apps":   {"placeholders", "tools"},
	"custom_themes": {"base_30", "base_16"},
	"mcp_servers":   {"config"},
	"memories":      {"metadata"},
}

// loneEscapes reports whether a JSON column of table holds a \uD800-\uDFFF
// escape. JSON.stringify never escapes a paired surrogate, so in stored
// JSON one is a lone surrogate (or an escaped backslash before the text,
// which only makes this check conservative).
func loneEscapes(db *sql.DB, table string) (bool, error) {
	var conds []string
	for _, c := range jsonColumns[table] {
		conds = append(conds, `"`+c+`" GLOB '*\u[dD][89abcdefABCDEF]*'`)
	}
	var one int
	err := db.QueryRow(`SELECT 1 FROM "` + table + `" WHERE ` + strings.Join(conds, " OR ") + ` LIMIT 1`).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// query is req.query under Express's "simple" parser (querystring); inputs
// where Go's parser could disagree are left to Node.
func query(r *http.Request) (url.Values, bool) {
	raw := r.URL.RawQuery
	if strings.Count(raw, "&") >= 999 || strings.Contains(raw, ";") {
		return nil, false
	}
	v, err := url.ParseQuery(raw)
	if err != nil {
		return nil, false
	}
	for k, vs := range v {
		if !utf8.ValidString(k) {
			return nil, false
		}
		for _, s := range vs {
			if !utf8.ValidString(s) {
				return nil, false
			}
		}
	}
	return v, true
}

// includeSet is the handler's includeSet: one value is split on commas and
// trimmed; repeated values are taken as they are.
func includeSet(q url.Values) map[string]bool {
	set := map[string]bool{}
	vs := q["include"]
	switch {
	case len(vs) == 1:
		for _, p := range strings.Split(vs[0], ",") {
			if p = jsonx.TrimJS(p); p != "" {
				set[p] = true
			}
		}
	case len(vs) > 1:
		for _, p := range vs {
			set[p] = true
		}
	}
	return set
}

// Stringify2 is JSON.stringify(v, null, 2).
func Stringify2(v any) []byte {
	raw := jsonx.Marshal(v)
	var b bytes.Buffer
	if err := json.Indent(&b, raw, "", "  "); err != nil {
		return raw
	}
	return b.Bytes()
}

// spread is {...v}: an object's own keys, an array's or a string's indices
// (per UTF-16 unit), nothing for null, booleans and numbers. ok is false
// for a string with a character outside the BMP (its halves would be lone
// surrogates).
func spread(v any) (*jsonx.Object, bool) {
	switch x := v.(type) {
	case *jsonx.Object:
		return x.Clone(), true
	case []any:
		o := jsonx.NewObject()
		for i, e := range x {
			o.Set(strconv.Itoa(i), e)
		}
		return o, true
	case string:
		o := jsonx.NewObject()
		i := 0
		for _, r := range x {
			if r > 0xFFFF {
				return nil, false
			}
			o.Set(strconv.Itoa(i), string(r))
			i++
		}
		return o, true
	}
	return jsonx.NewObject(), true
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// stripPart is one parts/content item of stripLargeData.
func stripPart(p any) any {
	o, ok := p.(*jsonx.Object)
	if !ok {
		return p
	}
	switch o.Val("type") {
	case "image":
		if s, ok := o.Val("image").(string); ok && strings.HasPrefix(s, "data:") {
			c := o.Clone()
			c.Set("image", "[BASE64_IMAGE_STRIPPED]")
			return c
		}
	case "file":
		if s, ok := o.Val("data").(string); ok && utf16Len(s) > 10000 {
			c := o.Clone()
			c.Set("data", "[LARGE_DATA_STRIPPED]")
			return c
		}
	}
	return p
}

// stripLargeData is the handler's helper: base64 images and file data
// over 10000 UTF-16 units replaced in parts and content. A null item makes
// Node's map throw, and its catch answers the error object. ok is false
// when the spread cannot be reproduced.
func stripLargeData(message any) (*jsonx.Object, bool) {
	msg, ok := spread(message)
	if !ok {
		return nil, false
	}
	for _, key := range []string{"parts", "content"} {
		items, isArr := msg.Val(key).([]any)
		if !isArr {
			continue
		}
		out := make([]any, len(items))
		for i, p := range items {
			if p == nil {
				failed := jsonx.NewObject()
				failed.Set("error", "Failed to export message")
				if m, ok := message.(*jsonx.Object); ok {
					if role, has := m.Get("role"); has {
						failed.Set("role", role)
					}
				}
				return failed, true
			}
			out[i] = stripPart(p)
		}
		msg.Set(key, out)
	}
	return msg, true
}

// exportMessage is one element of an exported thread's messages.
func exportMessage(row *jsonx.Object) (*jsonx.Object, bool) {
	msg, ok := stripLargeData(row.Val("message"))
	if !ok {
		return nil, false
	}
	for _, kv := range [][2]string{
		{"_dbId", "id"}, {"_parentId", "parentId"}, {"_slotId", "slotId"}, {"_depth", "depth"},
		{"_metadata", "metadata"}, {"_createdAt", "createdAt"}, {"_updatedAt", "updatedAt"},
	} {
		msg.Set(kv[0], row.Val(kv[1]))
	}
	return msg, true
}

type entry struct {
	name string
	data []byte
}

// export is exportAllData.
func (s *Service) export(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s == nil || s.DB == nil || s.DB() == nil {
		return errDefer
	}
	db := s.DB()
	q, ok := query(r)
	if !ok {
		return errDefer
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	started := now().UTC()
	set := includeSet(q)
	include := func(k string) bool { return len(set) == 0 || set[k] }
	ctx := r.Context()

	check := func(tables ...string) error {
		for _, t := range tables {
			lone, err := loneEscapes(db, t)
			if err != nil || lone {
				return errDefer
			}
		}
		return nil
	}

	var before, after []entry
	var included []any
	add := func(list *[]entry, name string, v any) {
		*list = append(*list, entry{name + ".json", Stringify2(v)})
		included = append(included, name)
	}

	if include("providers") {
		if err := check("providers"); err != nil {
			return err
		}
		rows, err := providers.AllRows(ctx, db)
		if err != nil {
			return errDefer
		}
		out := make([]any, len(rows))
		for i, p := range rows {
			out[i] = p
		}
		add(&before, "providers", out)
	}

	var threads []any
	withThreads := include("threads")
	if withThreads {
		if err := check("chat_threads", "chat_messages"); err != nil {
			return err
		}
		var one int
		err := db.QueryRow(`SELECT 1 FROM "chat_messages" WHERE json_type("message") = 'text' LIMIT 1`).Scan(&one)
		if err != sql.ErrNoRows {
			return errDefer // a string message, or JSON SQLite cannot read
		}
		if threads, err = threadshttp.AllThreads(db); err != nil {
			return errDefer
		}
		included = append(included, "threads")
	}

	if include("promptApps") {
		if err := check("prompt_apps"); err != nil {
			return err
		}
		rows, err := promptapps.All(db)
		if err != nil {
			return errDefer
		}
		add(&after, "promptApps", rows)
	}
	if include("prompts") {
		rows, err := prompts.All(db)
		if err != nil {
			return errDefer
		}
		add(&after, "prompts", rows)
	}
	if include("workspaces") {
		rows, err := workspaces.AllForExport(ctx, db)
		if err != nil {
			return errDefer
		}
		add(&after, "workspaces", rows)
	}
	if include("mcpServers") {
		if err := check("mcp_servers"); err != nil {
			return err
		}
		rows, err := mcpTable.All(db, `ORDER BY "installed_at" DESC`)
		if err != nil {
			return errDefer
		}
		for _, v := range rows {
			row := v.(*jsonx.Object)
			c := row.Val("config")
			if !jsonx.Truthy(c) {
				row.Set("config", nil)
				continue
			}
			sp, ok := spread(c)
			if !ok {
				return errDefer
			}
			sp.Delete("env")
			row.Set("config", sp)
		}
		add(&after, "mcpServers", rows)
	}
	if include("customThemes") {
		if err := check("custom_themes"); err != nil {
			return err
		}
		rows, err := customthemes.All(db)
		if err != nil {
			return errDefer
		}
		add(&after, "customThemes", rows)
	}
	if include("memories") {
		if s.MemoryReady == nil {
			return errDefer
		}
		ready, err := s.MemoryReady(ctx)
		if err != nil {
			return errDefer
		}
		data := []any{}
		if ready {
			if err := check("memories"); err != nil {
				return err
			}
			rows, err := memories.All(db)
			if err != nil {
				return errDefer
			}
			for _, v := range rows {
				m := v.(*jsonx.Object)
				o := jsonx.NewObject()
				for _, k := range []string{"id", "content", "metadata", "threadId", "messageId", "createdAt", "updatedAt"} {
					if val, has := m.Get(k); has {
						o.Set(k, val)
					}
				}
				data = append(data, o)
			}
		}
		add(&after, "memories", data)
	}
	if include("settings") {
		data, err := storedSettings(db)
		if err != nil {
			return err
		}
		add(&after, "settings", data)
	}

	manifest := jsonx.NewObject()
	manifest.Set("version", 1.0)
	manifest.Set("exportedAt", started.Format("2006-01-02T15:04:05.000Z"))
	if included == nil {
		included = []any{}
	}
	manifest.Set("includedData", included)
	after = append(after, entry{"manifest.json", Stringify2(manifest)})
	log.Printf("[Export] included: %s", strings.Join(func() []string {
		out := make([]string, len(included))
		for i, v := range included {
			out[i], _ = v.(string)
		}
		return out
	}(), ", "))

	h := w.Header()
	httpx.Common(h)
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="alma-backup-`+now().UTC().Format("2006-01-02")+`.zip"`)
	w.WriteHeader(http.StatusOK)

	bw := bufio.NewWriterSize(w, 64<<10)
	zw := zip.NewWriter(bw)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})
	modified := now()
	create := func(name string) (io.Writer, error) {
		return zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: modified})
	}
	write := func(e entry) error {
		f, err := create(e.name)
		if err != nil {
			return err
		}
		_, err = f.Write(e.data)
		return err
	}
	for _, e := range before {
		if write(e) != nil {
			return nil // the client went away
		}
	}
	if withThreads {
		f, err := create("threads.json")
		if err != nil {
			return nil
		}
		if err := writeThreads(f, db, threads); err != nil {
			if err == errAbort {
				panic(http.ErrAbortHandler) // res.destroy: a failed download, not a short ZIP
			}
			return nil
		}
	}
	for _, e := range after {
		if write(e) != nil {
			return nil
		}
	}
	if zw.Close() == nil {
		_ = bw.Flush()
	}
	return nil
}

type abortError struct{}

func (abortError) Error() string { return "dataexport: abort" }

var errAbort error = abortError{}

// writeThreads is threadsJsonChunks(threads, exportThread): the bytes of
// JSON.stringify(allThreads, null, 2), one thread at a time.
func writeThreads(f io.Writer, db *sql.DB, threads []any) error {
	if len(threads) == 0 {
		_, err := io.WriteString(f, "[]")
		return err
	}
	for i, v := range threads {
		t := v.(*jsonx.Object).Clone()
		id, _ := t.Val("id").(string)
		rows, err := threadshttp.ThreadMessages(db, id)
		if err != nil {
			return errAbort
		}
		msgs := make([]any, len(rows))
		for j, m := range rows {
			o, ok := exportMessage(m.(*jsonx.Object))
			if !ok {
				return errAbort
			}
			msgs[j] = o
		}
		t.Set("messages", msgs)
		body := bytes.ReplaceAll(Stringify2(t), []byte("\n"), []byte("\n  "))
		sep := ",\n  "
		if i == 0 {
			sep = "[\n  "
		}
		if _, err := io.WriteString(f, sep); err != nil {
			return err
		}
		if _, err := f.Write(body); err != nil {
			return err
		}
	}
	_, err := io.WriteString(f, "\n]")
	return err
}

// storedSettings is the settings section: JSON.parse of the stored text,
// {} when there is none.
func storedSettings(db *sql.DB) (any, error) {
	var v any
	err := db.QueryRow(`SELECT "settings_data" FROM "app_settings" WHERE "id" = 'default'`).Scan(&v)
	if err == sql.ErrNoRows {
		return jsonx.NewObject(), nil
	}
	if err != nil {
		return nil, errDefer
	}
	if v == nil {
		return jsonx.NewObject(), nil
	}
	text, ok := v.(string)
	if !ok {
		if b, isBytes := v.([]byte); isBytes && utf8.Valid(b) {
			text = string(b)
		} else {
			return nil, errDefer
		}
	}
	if text == "" {
		return jsonx.NewObject(), nil
	}
	if loneSurrogate(text) {
		return nil, errDefer
	}
	parsed, err := jsonx.Parse([]byte(text))
	if err != nil {
		return nil, errDefer // Node warns and exports {}
	}
	return parsed, nil
}

func loneSurrogate(s string) bool {
	for i := 0; i+5 < len(s); i++ {
		if s[i] == '\\' && (s[i+1] == 'u') && (s[i+2] == 'd' || s[i+2] == 'D') && strings.ContainsRune("89abcdefABCDEF", rune(s[i+3])) {
			return true
		}
	}
	return false
}
