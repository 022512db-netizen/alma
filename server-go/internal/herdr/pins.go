package herdr

// GET and PUT /api/herdr/pins, the chats pinned to the top of the agents
// list, in pin order (HerdrPins in electron/herdr/pins.ts): one list per
// computer, so the desktop, the phone and every other client of it show
// the same pins. Go owns the list and its file,
// <DataDir>/herdr/pinned-tabs.json (a bare array of tab ids); every change
// is pushed to Node (PinsChanged), which sends it to the clients on
// /ws/herdr as {"type":"pins"} and to each socket that connects.

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// PinsChanged hands the new list to Node's herdr service
// (nodebridge.Client.HerdrPins).
type PinsChanged func(ctx context.Context, tabs []string) error

type pinState struct {
	mu     sync.Mutex
	loaded bool
	tabs   []string
}

func (s *Service) pinsFile() string { return filepath.Join(s.dir(), "pinned-tabs.json") }

// cleanPins is HerdrPins.clean: strings only, each once, none empty.
func cleanPins(a []any) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, x := range a {
		if s, ok := x.(string); ok && s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// loadPins is HerdrPins.read: anything but an array is no pins. It
// reports false for a file Go would read differently (lone surrogates).
func (s *Service) loadPins() bool {
	p := &s.pins
	if p.loaded {
		return true
	}
	p.tabs = []string{}
	if b, err := os.ReadFile(s.pinsFile()); err == nil {
		if hasSurrogateEscape(b) {
			return false
		}
		if v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(b))); err == nil {
			if a, ok := v.([]any); ok {
				p.tabs = cleanPins(a)
			}
		}
	}
	p.loaded = true
	return true
}

func (s *Service) pinList() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("tabs", stringsAny(s.pins.tabs))
	return o
}

func (s *Service) getPins(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	s.pins.mu.Lock()
	defer s.pins.mu.Unlock()
	if !s.loadPins() {
		return httpx.ErrDefer
	}
	httpx.JSON(w, r, http.StatusOK, s.pinList())
	return nil
}

// putPins is PUT /api/herdr/pins: {tab} pins it last (one already pinned
// keeps its place), or unpins it with pinned false; {tabs} replaces the
// whole list. A body express would read differently (not JSON, an array,
// lone surrogates, compressed, too big) is left to Node.
func (s *Service) putPins(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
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
	tab, _ := o.Val("tab").(string)
	all, isList := o.Val("tabs").([]any)
	if tab == "" && !isList {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "tab or tabs is required")
		return nil
	}
	s.pins.mu.Lock()
	defer s.pins.mu.Unlock()
	if !s.loadPins() {
		return httpx.ErrDefer
	}
	next := s.pins.tabs
	if tab != "" {
		at := -1
		for i, id := range next {
			if id == tab {
				at = i
			}
		}
		pinned := o.Val("pinned") != false
		switch {
		case pinned && at < 0:
			next = append(append([]string{}, next...), tab)
		case !pinned && at >= 0:
			next = append(append([]string{}, next[:at]...), next[at+1:]...)
		}
	} else {
		next = cleanPins(all)
	}
	httpx.JSON(w, r, http.StatusOK, s.savePins(next))
	return nil
}

// savePins keeps next as the list, in its file and with Node; the list as
// GET answers it. The caller holds s.pins.mu.
func (s *Service) savePins(next []string) *jsonx.Object {
	s.pins.tabs = next
	list := s.pinList()
	// A write that fails keeps the pins for this run only.
	if err := os.MkdirAll(s.dir(), 0o755); err == nil {
		_ = os.WriteFile(s.pinsFile(), jsonx.Marshal(list.Val("tabs")), 0o644)
	}
	// The clients on /ws/herdr hear it from Node; a client that hangs up
	// must not leave them behind.
	if s.PinsChanged != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.PinsChanged(ctx, next); err != nil {
			log.Printf("herdr: telling Node about the pins failed: %v", err)
		}
	}
	return list
}

// unpin is pins.set(tab, false) when the tab is pinned.
func (s *Service) unpin(tab string) {
	s.pins.mu.Lock()
	defer s.pins.mu.Unlock()
	if !s.loadPins() {
		return
	}
	at := slices.Index(s.pins.tabs, tab)
	if at < 0 {
		return
	}
	s.savePins(slices.Delete(slices.Clone(s.pins.tabs), at, at+1))
}
