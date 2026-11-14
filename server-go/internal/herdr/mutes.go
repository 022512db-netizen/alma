package herdr

// B77: GET and PUT /api/herdr/mutes, the workspaces and tabs whose agents
// don't buzz the phone (HerdrMutes in electron/herdr/mutes.ts). Go owns the
// list and its file, <DataDir>/herdr/muted-workspaces.json; Node's herdr
// service still decides each alert from its own copy (mutes.has), so every
// change is pushed there (MutesChanged) after the file is written.

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// MutesChanged hands the new list to Node's herdr service
// (nodebridge.Client.HerdrMutes).
type MutesChanged func(ctx context.Context, workspaces, tabs []string) error

type muteState struct {
	mu         sync.Mutex
	loaded     bool
	workspaces map[string]bool
	tabs       map[string]bool
}

func (s *Service) mutesFile() string { return filepath.Join(s.dir(), "muted-workspaces.json") }

// loadMutes is HerdrMutes.read: a missing or unreadable file is no mutes,
// and the file from before tabs could be muted is the workspaces alone.
// It reports false for a file Go would read differently (lone surrogates).
func (s *Service) loadMutes() bool {
	m := &s.mutes
	if m.loaded {
		return true
	}
	m.workspaces, m.tabs = map[string]bool{}, map[string]bool{}
	if b, err := os.ReadFile(s.mutesFile()); err == nil {
		if hasSurrogateEscape(b) {
			return false
		}
		if v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(b))); err == nil {
			switch t := v.(type) {
			case []any:
				addStrings(m.workspaces, t)
			case *jsonx.Object:
				if a, ok := t.Val("workspaces").([]any); ok {
					addStrings(m.workspaces, a)
				}
				if a, ok := t.Val("tabs").([]any); ok {
					addStrings(m.tabs, a)
				}
			}
		}
	}
	m.loaded = true
	return true
}

func addStrings(set map[string]bool, a []any) {
	for _, x := range a {
		if s, ok := x.(string); ok {
			set[s] = true
		}
	}
}

// sortedKeys is [...set].sort(): UTF-16 code unit order.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return utf16Less(out[i], out[j]) })
	return out
}

func utf16Less(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

func (s *Service) muteList() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("workspaces", stringsAny(sortedKeys(s.mutes.workspaces)))
	o.Set("tabs", stringsAny(sortedKeys(s.mutes.tabs)))
	return o
}

func stringsAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func (s *Service) getMutes(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	s.mutes.mu.Lock()
	defer s.mutes.mu.Unlock()
	if !s.loadMutes() {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, s.muteList())
	return nil
}

// putMutes is PUT /api/herdr/mutes: {tab} or {workspace}, muted unless
// muted is false. A body express would read differently (not JSON, an
// array, lone surrogates, compressed, too big) is left to Node.
func (s *Service) putMutes(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	o := jsonx.NewObject() // express.json leaves {} for no body
	if len(body) > 0 || over {
		if hasSurrogateEscape(body) || !utf8.Valid(body) {
			return httpx.ErrDefer
		}
		var ok bool
		if o, ok = httpx.JSONBody(r, body, over); !ok {
			return httpx.ErrDefer
		}
	}
	muted := o.Val("muted") != false
	tab, _ := o.Val("tab").(string)
	ws, _ := o.Val("workspace").(string)
	if tab == "" && ws == "" {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "workspace or tab is required")
		return nil
	}
	s.mutes.mu.Lock()
	defer s.mutes.mu.Unlock()
	if !s.loadMutes() {
		return httpx.ErrDefer
	}
	set, id := s.mutes.workspaces, ws
	if tab != "" {
		set, id = s.mutes.tabs, tab
	}
	if muted {
		set[id] = true
	} else {
		delete(set, id)
	}
	list := s.muteList()
	// A write that fails keeps the choice for this run only.
	if err := os.MkdirAll(s.dir(), 0o755); err == nil {
		_ = os.WriteFile(s.mutesFile(), jsonx.Marshal(list), 0o644)
	}
	// Node's alerts read their own copy; a client that hangs up must not
	// leave it behind.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.MutesChanged(ctx, sortedKeys(s.mutes.workspaces), sortedKeys(s.mutes.tabs)); err != nil {
		log.Printf("herdr: telling Node about the mutes failed: %v", err)
	}
	httpx.JSON(w, r, http.StatusOK, list)
	return nil
}
