package server

// G153: GET /api/boards/by-pane/:paneId for a chat a card started, while
// the Node child is idle. G152 answered the chats no card started; a chat
// that came from a board still woke Node every twenty seconds to be told
// its card, its board and how its agent is doing. That is byPane() then
// cardWithBoard(): the card read from boards.json and its chat's state
// from herdr's snapshot, which Go holds. A card In progress or about to
// start is still Node's (boardsIdleLoad defers), so none needs you.

import "github.com/yetone/alma/server-go/internal/jsonx"

// boardByPaneView is byPane(id): ok false where Node is to answer.
func (s *Server) boardByPaneView(boards, cards []*jsonx.Object, id string) (*jsonx.Object, bool) {
	return boardByPaneIdle(boards, cards, id, func() (map[string]*jsonx.Object, bool) {
		rt := s.herdrRT
		if rt == nil || rt.Hub == nil {
			return nil, false // herdr on Node: its panes are Node's
		}
		var snap *jsonx.Object
		if rt.Hub.Online() {
			snap = rt.Hub.CurrentSnapshot()
		}
		return herdrPanesIdle(snap)
	})
}

// boardByPaneIdle is byPane(id) with panes() as given.
func boardByPaneIdle(boards, cards []*jsonx.Object, id string, panesOf func() (map[string]*jsonx.Object, bool)) (*jsonx.Object, bool) {
	// The latest started of the cards whose chat is the pane, the first
	// of those started together (a stable sort, newest first).
	var card *jsonx.Object
	best := ""
	for _, c := range cards {
		chat, _ := jsonx.AsObject(c.Val("chat"))
		if chat == nil || chat.Val("paneId") != id {
			continue
		}
		started := ""
		if v := c.Val("startedAt"); v != nil {
			str, isStr := v.(string)
			if !isStr || !isoMillisG151.MatchString(str) {
				return nil, false // localeCompare of other values: Node's
			}
			started = str
		}
		if card == nil || started > best {
			card, best = c, started
		}
	}
	o := jsonx.NewRecord(2)
	if card == nil {
		o.Set("card", nil)
		o.Set("board", nil)
		return o, true
	}
	// cardWithBoard(card.id): findCard looks the id up again.
	cid, isStr := card.Val("id").(string)
	if !isStr || jsonx.TrimJS(cid) != cid {
		return nil, false
	}
	for _, c := range cards {
		if c.Val("id") == cid {
			if c != card {
				return nil, false // an earlier card with that id
			}
			break
		}
	}
	panes, ok := panesOf()
	if !ok {
		return nil, false
	}
	var board *jsonx.Object
	for _, b := range boards {
		if b.Val("id") == card.Val("boardId") {
			board = b
			break
		}
	}
	if board == nil {
		return nil, false // load() keeps no such card
	}
	o.Set("card", boardCardViewIdle(card, panes))
	o.Set("board", boardViewIdle(board, cards, nil))
	return o, true
}

// boardCardViewIdle is cardView(c, panes) for a card with a chat (panes
// nil: herdr offline, the chat's state unknown rather than gone).
func boardCardViewIdle(c *jsonx.Object, panes map[string]*jsonx.Object) *jsonx.Object {
	chat, _ := jsonx.AsObject(c.Val("chat"))
	v := c.Clone()
	v.Delete("chat")
	if c.Val("attachments") == nil {
		v.Set("attachments", []any{})
	}
	var status any = "unknown"
	var pane *jsonx.Object
	if panes != nil {
		pid, _ := chat.Val("paneId").(string)
		pane = panes[pid]
		if pane == nil || !jsonx.Truthy(pane.Val("agent")) {
			status = "gone"
		} else if as := pane.Val("agent_status"); jsonx.Truthy(as) {
			status = as
		}
	}
	cv := chat.Clone()
	cv.Set("status", status)
	if pane != nil {
		title := pane.Val("turn_title")
		if !jsonx.Truthy(title) {
			title = pane.Val("terminal_title_stripped")
		}
		if jsonx.Truthy(title) {
			cv.Set("title", title)
		}
	}
	v.Set("chat", cv)
	v.Set("needsYou", status == "blocked" && c.Val("column") == "doing")
	return v
}
