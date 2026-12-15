package herdr

// GET and PUT /api/herdr/pins, the chats and workspaces pinned to the top
// of the agents list, in pin order (HerdrPins in electron/herdr/pins.ts):
// one list per computer, so the desktop, the phone and every other client
// of it show the same pins. Go owns the lists and their files,
// <DataDir>/herdr/pinned-tabs.json and <DataDir>/herdr/pinned-workspaces.json
// (each a bare array of ids); every change is pushed to Node (PinsChanged),
// which sends it to the clients on /ws/herdr as {"type":"pins"} and to each
// socket that connects.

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

// PinsChanged hands the new lists to Node's herdr service
// (nodebridge.Client.HerdrPins).
type PinsChanged func(ctx context.Context, tabs, workspaces []string) error

type pinState struct {
	mu         sync.Mutex
	loaded     bool
	tabs       []string
	workspaces []string
}

func (s *Service) pinsFile() string   { return filepath.Join(s.dir(), "pinned-tabs.json") }
func (s *Service) wsPinsFile() string { return filepath.Join(s.dir(), "pinned-workspaces.json") }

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

func readPinFile(file string) ([]string, bool) {
	out := []string{}
	if b, err := os.ReadFile(file); err == nil {
		if hasSurrogateEscape(b) {
			return nil, false
		}
		if v, err := jsonx.Parse([]byte(jsonx.DecodeUTF8(b))); err == nil {
			if a, ok := v.([]any); ok {
				out = cleanPins(a)
			}
		}
	}
	return out, true
}

// loadPins is HerdrPins.read: anything but an array is no pins. It
// reports false for a file Go would read differently (lone surrogates).
func (s *Service) loadPins() bool {
	p := &s.pins
	if p.loaded {
		return true
	}
	tabs, ok := readPinFile(s.pinsFile())
	if !ok {
		return false
	}
	workspaces, ok := readPinFile(s.wsPinsFile())
	if !ok {
		return false
	}
	p.tabs = tabs
	p.workspaces = workspaces
	p.loaded = true
	return true
}

func (s *Service) pinList() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("tabs", stringsAny(s.pins.tabs))
	o.Set("workspaces", stringsAny(s.pins.workspaces))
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

func togglePinID(list []string, id string, pinned bool) []string {
	at := slices.Index(list, id)
	switch {
	case pinned && at < 0:
		return append(append([]string{}, list...), id)
	case !pinned && at >= 0:
		return append(append([]string{}, list[:at]...), list[at+1:]...)
	default:
		return list
	}
}

// putPins is PUT /api/herdr/pins: {tab} or {workspace} pins it last (one
// already pinned keeps its place), or unpins it with pinned false; {tabs} or
// {workspaces} replaces that whole list. A body express would read differently
// (not JSON, an array, lone surrogates, compressed, too big) is left to Node.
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
	allTabs, isTabsList := o.Val("tabs").([]any)
	ws, _ := o.Val("workspace").(string)
	allWs, isWsList := o.Val("workspaces").([]any)
	hasTab := tab != "" || isTabsList
	hasWs := ws != "" || isWsList
	if !hasTab && !hasWs {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "tab, tabs, workspace, or workspaces is required")
		return nil
	}
	s.pins.mu.Lock()
	defer s.pins.mu.Unlock()
	if !s.loadPins() {
		return httpx.ErrDefer
	}
	pinned := o.Val("pinned") != false
	nextTabs := s.pins.tabs
	if tab != "" {
		nextTabs = togglePinID(nextTabs, tab, pinned)
	} else if isTabsList {
		nextTabs = cleanPins(allTabs)
	}
	nextWs := s.pins.workspaces
	if ws != "" {
		nextWs = togglePinID(nextWs, ws, pinned)
	} else if isWsList {
		nextWs = cleanPins(allWs)
	}
	httpx.JSON(w, r, http.StatusOK, s.savePins(nextTabs, nextWs, hasTab, hasWs))
	return nil
}

// savePins keeps nextTabs and nextWs as the lists, in their files and with
// Node; returns the list as GET answers it. The caller holds s.pins.mu.
func (s *Service) savePins(nextTabs, nextWs []string, writeTabs, writeWs bool) *jsonx.Object {
	s.pins.tabs = nextTabs
	s.pins.workspaces = nextWs
	list := s.pinList()
	// A write that fails keeps the pins for this run only.
	if err := os.MkdirAll(s.dir(), 0o755); err == nil {
		if writeTabs {
			_ = os.WriteFile(s.pinsFile(), jsonx.Marshal(list.Val("tabs")), 0o644)
		}
		if writeWs {
			_ = os.WriteFile(s.wsPinsFile(), jsonx.Marshal(list.Val("workspaces")), 0o644)
		}
	}
	// The clients on /ws/herdr hear it from Node; a client that hangs up
	// must not leave them behind.
	if s.PinsChanged != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.PinsChanged(ctx, nextTabs, nextWs); err != nil {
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
	s.savePins(slices.Delete(slices.Clone(s.pins.tabs), at, at+1), s.pins.workspaces, true, false)
}
