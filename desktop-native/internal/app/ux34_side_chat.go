package app

// T3Code's side chat (SideChatPane, `/side`): a question asked beside the
// thread, with all of its context, that does not land in it; Bring back
// hands the side chat's answer to the main thread with the next message
// there. Alma had Branch, which opens a copy in place of the thread and
// leaves the two apart. Now:
//
//   - `/side` in the composer, Side Chat in the palette, or ⌘⌥S opens the
//     thread's copy as a split pane on its right (the pane is a full
//     conversation, chatview_split.go); `/side <question>` also asks it;
//   - the pane's title row has Bring back: what was said in the side chat
//     (after the copied history) becomes a snippet reference in the main
//     thread's composer, and the pane closes;
//   - closing a side chat nobody wrote in deletes it; one with a
//     conversation stays in the sidebar like any branch;
//   - a side chat does not start another;
//   - text selected in a message has Ask in side chat in its pill
//     (messages_chrome_select.go): the side chat opens with the selection
//     quoted in its composer, for the question to follow.

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ux34Side is a side chat: its main thread and how many messages it was
// copied with.
type ux34Side struct {
	Parent string `json:"parent"`
	Base   int    `json:"base"`
}

const ux34Key = "alma:side-chats"

var (
	ux34Sides  map[string]*ux34Side
	ux34Prompt = map[string]string{} // a /side question waiting for its pane to load
	ux34Quote  = map[string]string{} // a quoted selection waiting for its pane's composer
	ux34Busy   = map[string]bool{}   // a main thread whose side chat is being made, or a side chat being brought back
	ux34SideRE = regexp.MustCompile(`(?i)^\s*/(?:side|btw)(?:\s+|$)`) // /btw as in Claude Code (Discord: xiaoyumuxi)
)

var piMessagesSquare = lucide(`<path d="M14 9a2 2 0 0 1-2 2H6l-4 4V4a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2z"></path><path d="M18 9h2a2 2 0 0 1 2 2v11l-4-4h-6a2 2 0 0 1-2-2v-1"></path>`)

func init() {
	palHooks["action:side-chat"] = func(a *App) { a.ux34Open(a.current, "") }
	paletteActions = append(paletteActions,
		paletteActionItem{id: "action:side-chat", labelKey: "settings.keybindings.sideChat.label", label: "Side Chat",
			keywords: []string{"side", "chat", "aside", "question", "branch", "fork", "btw"}, icon: piMessagesSquare, needsThread: true})
}

func ux34Load() map[string]*ux34Side {
	if ux34Sides == nil {
		ux34Sides = map[string]*ux34Side{}
		if s, ok := cvLocalGet(ux34Key); ok {
			_ = json.Unmarshal([]byte(s), &ux34Sides)
		}
	}
	return ux34Sides
}

func ux34Save() {
	b, _ := json.Marshal(ux34Load())
	cvLocalSet(ux34Key, string(b))
}

// ux34Of is threadID's side chat record, nil for a main thread.
func ux34Of(threadID string) *ux34Side { return ux34Load()[threadID] }

// ux34SideCommand reads a `/side` message: whether it is one, and its
// question.
func ux34SideCommand(text string) (string, bool) {
	loc := ux34SideRE.FindStringIndex(text)
	if loc == nil {
		return "", false
	}
	return strings.TrimSpace(text[loc[1]:]), true
}

// ux34Open opens parentID's side chat beside it, asking prompt when set.
func (a *App) ux34Open(parentID, prompt string) {
	a.ux34OpenThen(parentID, func(sideID string) { a.ux34Ask(sideID, prompt) })
}

// ux34AskSelection is the selection pill's Ask in side chat: parentID's
// side chat opens (or the open one takes it) with sel quoted in its
// composer and the caret under the quote.
func (a *App) ux34AskSelection(parentID, sel string) {
	sel = strings.TrimSpace(sel)
	if sel == "" {
		return
	}
	a.ux34OpenThen(parentID, func(sideID string) {
		ux34Quote[sideID] = ux34QuoteText(sel)
		a.ux34Ask(sideID, "")
	})
}

// ux34QuoteText is sel as a Markdown quote with a blank line under it.
func ux34QuoteText(sel string) string {
	lines := strings.Split(strings.TrimSpace(sel), "\n")
	for i, l := range lines {
		lines[i] = "> " + strings.TrimRight(l, " \t\r")
	}
	return strings.Join(lines, "\n") + "\n\n"
}

// ux34OpenThen opens parentID's side chat beside it, or finds the open
// one, and hands it to then.
func (a *App) ux34OpenThen(parentID string, then func(sideID string)) {
	if parentID == "" || a.client == nil {
		return
	}
	if ux34Of(parentID) != nil {
		a.showToast(i18n.T("chat.sideChat.noNesting", "Side chats cannot start side chats."))
		return
	}
	// One open at a time: the open one takes the question.
	for id, s := range ux34Load() {
		if s.Parent == parentID && a.cvSplitPaneOpen(id) {
			then(id)
			return
		}
	}
	ts := a.states[parentID]
	if ts == nil || ts.data == nil || len(ts.data.Messages) == 0 {
		a.showToast(i18n.T("chat.sideChat.needsMessage", "Side chats start after the first message."))
		return
	}
	if ux34Busy[parentID] {
		return
	}
	last := ts.data.Messages[len(ts.data.Messages)-1].ID
	title := ""
	if t := a.threadByID(parentID); t != nil {
		title = strings.TrimSpace(t.Title)
	}
	name := i18n.T("chat.sideChat.title", "Side chat · {{title}}", "title", title)
	if title == "" {
		name = i18n.T("chat.sideChat.label", "Side chat")
	}
	ux34Busy[parentID] = true
	cl, ctx := a.client, a.ctx
	go func() {
		tw, err := cl.BranchThreadTitled(ctx, parentID, last, name)
		a.update(func() {
			delete(ux34Busy, parentID)
			if err != nil {
				a.pushToast(toastError, i18n.T("chat.sideChat.failed", "Couldn't open the side chat"), err.Error())
				return
			}
			// The side chat asks the way its thread does: the level and
			// Fast picked there (the server copies the saved ones too).
			if e, ok := a.cmp.effort[parentID]; ok {
				a.cmp.effort[tw.ID] = e
			}
			if f := a.cmp.fast[parentID]; f != nil {
				v := *f
				a.cmp.fast[tw.ID] = &v
			}
			ux34Load()[tw.ID] = &ux34Side{Parent: parentID, Base: len(tw.Messages)}
			ux34Save()
			a.fetchThreads()
			a.cvSplitDrop(parentID, tw.ID, "right")
			then(tw.ID)
		})
	}()
}

// cvSplitPaneOpen reports whether threadID shows as a split pane.
func (a *App) cvSplitPaneOpen(threadID string) bool {
	a.cvSplitLoad()
	return cvSplitTreeOf(a.cvs.trees, threadID) != nil
}

// ux34Ask focuses the side chat's composer and, with a question, sends it
// once the pane has loaded the thread (ux34Pane).
func (a *App) ux34Ask(sideID, prompt string) {
	if prompt != "" {
		ux34Prompt[sideID] = prompt
	}
	k := sideID
	a.cmp.refFocus = &k
	if a.win != nil {
		a.win.Invalidate()
	}
}

// ux34Pane runs in a side chat's pane while it is the thread being built:
// the waiting question goes as soon as the copied history is there.
func (a *App) ux34Pane(ts *threadState) {
	if quote, ok := ux34Quote[ts.id]; ok && ts.data != nil {
		delete(ux34Quote, ts.id)
		d := a.draft[ts.id]
		if strings.TrimSpace(d) != "" {
			d = strings.TrimRight(d, " \t\r\n") + "\n\n"
		} else {
			d = ""
		}
		d += quote
		a.draft[ts.id] = d
		k := ts.id
		a.cmp.caret, a.cmp.caretKey, a.cmp.refFocus = len([]rune(d)), ts.id, &k
	}
	q, ok := ux34Prompt[ts.id]
	if !ok || ts.data == nil || a.generating[ts.id] {
		return
	}
	delete(ux34Prompt, ts.id)
	a.cmpSubmit(ts.id, q)
}

// ux34Transcript is what the side chat added after its copied history,
// as the main thread's model will read it.
func ux34Transcript(msgs []api.Message) (text, question, lastID string) {
	var b strings.Builder
	for i := range msgs {
		m := &msgs[i]
		t := strings.TrimSpace(messageText(m))
		if t == "" || recoveryInjected(m) {
			continue
		}
		who := "Assistant"
		if m.Role() == "user" {
			who = "User"
			if question == "" {
				question = t
			}
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(who + ": " + t)
		lastID = m.ID
	}
	return b.String(), question, lastID
}

// ux34Added is what sideID added after the copied history.
func (a *App) ux34Added(sideID string) []api.Message {
	s, ts := ux34Of(sideID), a.states[sideID]
	if s == nil || ts == nil || ts.data == nil || len(ts.data.Messages) <= s.Base {
		return nil
	}
	return ts.data.Messages[s.Base:]
}

// ux34BringBack puts the side chat into its main thread's composer as a
// snippet reference and closes the pane.
func (a *App) ux34BringBack(sideID string) {
	s := ux34Of(sideID)
	if s == nil || ux34Busy[sideID] || a.client == nil {
		return
	}
	text, q, lastID := ux34Transcript(a.ux34Added(sideID))
	if text == "" {
		return
	}
	name, _ := clipChars(strings.SplitN(q, "\n", 2)[0], 40)
	label := cmpRefLabel(i18n.T("chat.sideChat.refLabel", "Side chat: {{question}}", "question", name))
	ux34Busy[sideID] = true
	cl, ctx, parent := a.client, a.ctx, s.Parent
	go func() {
		snip, err := cl.MsgCreateSnippet(ctx, sideID, lastID, text, label)
		a.update(func() {
			delete(ux34Busy, sideID)
			if err != nil {
				a.showError(msgErrText(err))
				return
			}
			a.cvSplitClose(sideID)
			a.msgInsertRef(parent, label, snip.URI)
			a.showSuccess(i18n.T("chat.sideChat.broughtBack", "Side chat brought back"),
				i18n.T("chat.sideChat.broughtBackDesc", "The main thread gets it with your next message there."))
		})
	}()
}

// ux34Close is the pane's close for a side chat: one nobody wrote in is
// deleted, as it was only ever a view of its main thread.
func (a *App) ux34Close(sideID string) {
	a.cvSplitClose(sideID)
	if ux34Of(sideID) == nil || a.generating[sideID] || len(a.ux34Added(sideID)) > 0 || ux34Prompt[sideID] != "" {
		return
	}
	if ts := a.states[sideID]; ts == nil || ts.data == nil {
		return // never loaded: nothing says it is empty
	}
	delete(ux34Load(), sideID)
	ux34Save()
	a.removeThread(sideID)
	if cl := a.client; cl != nil {
		ctx := a.ctx
		go func() { _ = cl.DeleteThread(ctx, sideID) }()
	}
}

// ux34Header draws Bring back in a side chat pane's title row.
func (a *App) ux34Header(c *ui.Context, p *theme.Palette, sideID string) {
	if ux34Of(sideID) == nil {
		return
	}
	ready := len(a.ux34Added(sideID)) > 0 && !a.generating[sideID] && !ux34Busy[sideID]
	label := i18n.T("chat.sideChat.bringBack", "Bring back")
	b := ui.ButtonBase(c.Key("ux34-bring-back")).Shrink(0).Padding(1.6, 6.5).Radius(radiusMd).Label(label)
	fg := p.MutedForeground
	if !ready {
		fg = fg.Alpha(0.5)
	} else if b.Hovered() {
		b.Background(rowHover(p))
		fg = p.Foreground
	}
	b.Transition(colorFade(150 * time.Millisecond)).Children(func() {
		ui.Text(c, label).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(fg)
	})
	if ready && b.Clicked() {
		a.ux34BringBack(sideID)
	}
}
