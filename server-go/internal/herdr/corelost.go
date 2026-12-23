package herdr

// Terminals that ended though nobody closed them.
//
// herdr-core starts a kept terminal's shell again when a signal or a
// restart took it, but a shell that ended with an exit code is over for it.
// Windows ends programs with one: an update of the Store's PowerShell
// (7.7.0 to 7.7.1) ended every open shell in the same second, with code 1.
// The snapshot has live terminals only, so 6 of a person's 8 workspaces were
// gone from Alma, though Herdr.app's window doc still held every one of
// their tabs (Discord: Taichi94). LostTerminals finds these, ReopenTerminal
// puts a new shell in a lost one's place, and the exit sweep (sleeplost.go)
// says which to open and puts their chats asleep.

import (
	"math"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// togetherMS: terminals that ended this close to each other were ended by
// one thing, not by a person typing exit in each.
const togetherMS = 2_000

// LostPane is a terminal on this computer that ended with an error, still in
// a tab.
type LostPane struct {
	PaneID string
	// Cwd is the folder it was started in.
	Cwd string
	// Together: another ended with it, within togetherMS.
	Together bool
}

// LostTerminals is the kept terminals of this computer that ended with an
// error code though nobody closed them (a closed one was killed, and a typed
// exit gives 0, or ends one alone), and whose tab is still in the window.
// None while Herdr.app is open: its window is the app's to keep.
func (s *CoreSource) LostTerminals() ([]LostPane, error) {
	r, err := s.client.Call("terminal.list", obj("all", true), 5*time.Second)
	if err != nil {
		return nil, err
	}
	var ended []*jsonx.Object
	l, _ := val(objOf(r), "terminals").([]any)
	for _, v := range l {
		t := objOf(v)
		if t == nil || val(t, "state") != "finished" || val(t, "reason") != "exited" || val(t, "keep") != true || MachineOf(addressOf(t)) != "" {
			continue
		}
		// 130 is a shell left with ctrl+c on its line.
		if code, ok := val(t, "exit_code").(float64); !ok || code == 0 || code == 130 {
			continue
		}
		ended = append(ended, t)
	}
	if len(ended) == 0 || s.appRunning() {
		return nil, nil
	}
	doc, err := s.Layout()
	if err != nil {
		return nil, err
	}
	laidOut := map[string]bool{}
	for _, sp := range spacesOf(doc) {
		tabs, _ := val(objOf(sp), "tabs").([]any)
		for _, tab := range tabs {
			for _, a := range terminalsIn(val(objOf(tab), "root"), nil) {
				laidOut[a] = true
			}
		}
	}
	at := func(t *jsonx.Object) float64 { ms, _ := val(t, "finished_ms").(float64); return ms }
	var out []LostPane
	for i, t := range ended {
		if !laidOut[addressOf(t)] {
			continue
		}
		cwd, _ := strAt(t, "cwd")
		p := LostPane{PaneID: coreID(addressOf(t)), Cwd: cwd}
		for j, other := range ended {
			if i != j && at(t) > 0 && math.Abs(at(t)-at(other)) <= togetherMS {
				p.Together = true
				break
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// ReopenTerminal starts a shell in cwd in the place an ended terminal has in
// its tab, so the tab, its name and its workspace are as they were; the
// pane's id is the new terminal's.
func (s *CoreSource) ReopenTerminal(paneID, cwd string) (pane, tabID, workspaceID string, err error) {
	old := fromCoreID(paneID)
	doc, err := s.Layout()
	if err != nil {
		return "", "", "", err
	}
	space, tab := tabHolding(spacesOf(doc), old)
	if tab == nil {
		return "", "", "", &RPCError{Code: "tab_not_found", Message: "no tab has " + paneID}
	}
	spaceName, tabName := jsonx.ToString(val(space, "id")), jsonx.ToString(val(tab, "id"))
	if cwd == "" || !isDir(cwd) {
		cwd = s.opts.Home
	}
	s.runBeforeLocalShell()
	// herdr.tab: a snapshot read before the window is written has it in its
	// tab too, not in a new one.
	r, err := s.client.Call("terminal.run", obj("argv", []any{}, "cwd", cwd, "keep", true, "labels", obj(SpaceLabel, spaceName, TabLabel, tabName)), 15*time.Second)
	if err != nil {
		return "", "", "", err
	}
	address := runAddress(r)
	put, err := s.editLayout(func(spaces []any) ([]any, any) {
		_, tab := tabHolding(spaces, old)
		if tab == nil {
			return spaces, false
		}
		return spaces, replaceTerminal(val(tab, "root"), old, address)
	})
	if err == nil && put != true {
		err = &RPCError{Code: "tab_not_found", Message: "the tab of " + paneID + " was closed"}
	}
	if err != nil {
		_, _ = s.client.Call("terminal.kill", obj("terminal", address), 15*time.Second)
		_, _ = s.client.Call("terminal.rm", obj("terminal", address), 5*time.Second)
		return "", "", "", err
	}
	return coreID(address), coreID(tabName), coreID(spaceName), nil
}

// tabHolding is the workspace and tab of the window a terminal is in.
func tabHolding(spaces []any, address string) (space, tab *jsonx.Object) {
	for _, v := range spaces {
		sp := objOf(v)
		tabs, _ := val(sp, "tabs").([]any)
		for _, tv := range tabs {
			t := objOf(tv)
			if firstIndex(terminalsIn(val(t, "root"), nil), address) >= 0 {
				return sp, t
			}
		}
	}
	return nil, nil
}

// replaceTerminal puts another terminal in the block that holds one, and
// answers whether it found it.
func replaceTerminal(node any, old, now string) bool {
	o := objOf(node)
	if o == nil {
		return false
	}
	if c := objOf(o.Val("content")); c != nil && c.Val("terminal") == any(old) {
		c.Set("terminal", now)
		return true
	}
	children, _ := o.Val("children").([]any)
	for _, ch := range children {
		if replaceTerminal(ch, old, now) {
			return true
		}
	}
	return false
}

// localCorePane is whether a pane is a Herdr Core terminal of this computer.
func localCorePane(id string) bool {
	return isCoreID(id) && !strings.Contains(id, "/")
}
