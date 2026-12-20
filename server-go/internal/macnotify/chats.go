package macnotify

import (
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The chats (a group, or a person) an app's notifications came from, so
// each one seen can be switched off on its own under its app (Discord:
// tangcuyu: per-source switches picked from what came in, besides the
// typed name filters).

// SeenChat is a chat an app's notifications came from since Alma started.
type SeenChat struct {
	Name  string
	Count int
}

// seenChatCap is how many chats an app keeps.
const seenChatCap = 40

// ChatName is the chat a notification belongs to: its title (a group's or
// a person's name in chat apps).
func ChatName(n Notification) string { return strings.TrimSpace(n.Title) }

// ChatKey is a chat as routing.mutedChats stores it: "<app id>:<name>".
func ChatKey(bundleID, name string) string {
	return strings.ToLower(strings.TrimSpace(bundleID)) + ":" + strings.ToLower(strings.TrimSpace(name))
}

// AddChat counts one notification from the chat named name.
func (e *SeenApp) AddChat(name string) {
	if name == "" {
		return
	}
	for i := range e.Chats {
		if strings.EqualFold(e.Chats[i].Name, name) {
			e.Chats[i].Count++
			return
		}
	}
	if len(e.Chats) < seenChatCap {
		e.Chats = append(e.Chats, SeenChat{Name: name, Count: 1})
	}
}

// DropMutedChats leaves out the notifications from chats switched off.
func DropMutedChats(b Batch, muted []string) Batch {
	if len(muted) == 0 {
		return b
	}
	off := make(map[string]bool, len(muted))
	for _, k := range muted {
		off[strings.ToLower(k)] = true
	}
	items := make([]Notification, 0, len(b.Items))
	for _, n := range b.Items {
		if name := ChatName(n); name != "" && off[ChatKey(b.BundleID, name)] {
			continue
		}
		items = append(items, n)
	}
	if len(items) == len(b.Items) {
		return b
	}
	b.Items = items
	return b
}

// SeenAppJSON is one entry of the overview's notifications.apps.
func SeenAppJSON(a SeenApp) *jsonx.Object {
	e := jsonx.NewObject()
	e.Set("bundleId", a.BundleID)
	e.Set("app", a.App)
	e.Set("count", float64(a.Count))
	e.Set("lastAt", a.LastAt)
	chats := append([]SeenChat(nil), a.Chats...)
	sort.SliceStable(chats, func(i, j int) bool { return chats[i].Count > chats[j].Count })
	list := []any{}
	for _, c := range chats {
		o := jsonx.NewObject()
		o.Set("name", c.Name)
		o.Set("count", float64(c.Count))
		list = append(list, o)
	}
	e.Set("chats", list)
	return e
}
