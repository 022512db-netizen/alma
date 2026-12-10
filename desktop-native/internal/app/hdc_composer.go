package app

// The message box under the chat (origin herdr/Composer.tsx): text and
// attachments kept per pane while the window lasts (the text across
// restarts too), the agent's "/" commands, Claude Code's suggestion as a
// chip over the box, uploads to the agent's computer, and the key strip.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	hdcMaxAtts = 6
	hdcMaxFile = 30_000_000
)

// hdcAtt is an attachment: path is "" while it uploads.
type hdcAtt struct {
	id    string
	thumb ui.ImageSource
	data  []byte // an image's bytes, for marking it up
	name  string // "" for a pasted image
	path  string
}

// hdcDraft is what's typed and attached but not sent, and the composer's
// own state, per host:pane.
type hdcDraft struct {
	text  string
	saved string
	atts  []*hdcAtt

	sending bool
	err     string
	// interrupt: ⌘Enter while the agent works — stop it, then send,
	// rather than queue behind the running turn.
	interrupt bool

	// The "/" list: the agent's own commands (asked for once per agent),
	// the row picked, and the text Esc closed it at.
	own    []herdr.SlashCommand
	ownFor string
	ownAt  time.Time // when ownFor's list was asked for (SWR's 60s dedupe)
	// The "$" list: codex's skills, asked for as own is.
	mentions    []herdr.SlashCommand
	mentionsFor string
	mentionsAt  time.Time
	// Codex's models for the model chip's menu (hdcCodexModelMenu), asked
	// for as own is.
	codexModels    []herdr.AgentModelOption
	codexModelsFor string
	codexModelsAt  time.Time
	sel            int
	hov            int
	scroll         bool
	closed         bool
	closedAt       string
	pop            cmpHover

	caret int // set the caret here next frame; -1: leave it
	focus bool

	// cite: the passage Quote or Reply put over the text (hdc_cite.go);
	// citeShown, the last one, while its card folds away.
	cite, citeShown *hdcCite
	// quote: lines of a file the dock's preview quoted (hd_quote.go),
	// over the text as Alma's quote card.
	quote *tkQuote
}

var hdcAttSeq int

// The send arrow and the remove ×, at strokeWidth 2.5.
var (
	hdciArrowUpBold = lucideStroke(`<path d="m5 12 7-7 7 7"></path><path d="M12 19V5"></path>`, "2.5")
	hdciXBold       = lucideStroke(`<path d="M18 6 6 18"></path><path d="m6 6 12 12"></path>`, "2.5")
)

func hdcDraftKey(key string) string { return "herdr.composer.draft:" + key }

func (s *hdcState) draft(key string) *hdcDraft {
	d := s.drafts[key]
	if d == nil {
		d = &hdcDraft{caret: -1, hov: -1}
		var text string
		if artPrefGet(hdcDraftKey(key), &text) {
			d.text, d.saved = text, text
		}
		s.drafts[key] = d
		if s.draftProbe != nil {
			delete(s.draftProbe, key)
		}
	}
	return d
}

// hasDraft reports whether key ("hostID:paneID") currently holds an unsent
// Herdr composer draft without hitting prefs on every sidebar frame.
func (s *hdcState) hasDraft(key string) bool {
	if d := s.drafts[key]; d != nil {
		return strings.TrimSpace(d.text) != "" || len(d.atts) > 0 || d.quote != nil
	}
	if s.draftProbe == nil {
		s.draftProbe = map[string]bool{}
	}
	if has, ok := s.draftProbe[key]; ok {
		return has
	}
	var text string
	has := artPrefGet(hdcDraftKey(key), &text) && strings.TrimSpace(text) != ""
	s.draftProbe[key] = has
	return has
}

// hdcFile is a file to attach: read from disk, or pasted.
type hdcFile struct {
	name string
	data []byte
	mime string
	size int64
	path string // read when attached
}

// hdcAttach is attach: a pasted image goes up unnamed, anything else under
// its own name, which the agent sees.
func (a *App) hdcAttach(ps *hdcPaneSt, d *hdcDraft, files []hdcFile) {
	d.err = ""
	room := hdcMaxAtts - len(d.atts)
	if len(files) > room {
		files = files[:max(0, room)]
	}
	for _, f := range files {
		if f.path != "" {
			st, err := os.Stat(f.path)
			switch {
			case err == nil && st.IsDir(), err == nil && st.Size() == 0:
				// Nothing to send, and a dropped folder looks the same.
				d.err = i18n.T("herdr.composer.empty", "{{name}} is empty.", "name", f.name)
				continue
			case err != nil:
				d.err = err.Error()
				continue
			case st.Size() > hdcMaxFile:
				d.err = i18n.T("herdr.composer.tooBig", "{{name}} is over 30 MB.", "name", f.name)
				continue
			}
			f.size = st.Size()
		} else {
			if f.size > hdcMaxFile {
				d.err = i18n.T("herdr.composer.tooBig", "{{name}} is over 30 MB.", "name", f.name)
				continue
			}
			if f.size == 0 {
				d.err = i18n.T("herdr.composer.empty", "{{name}} is empty.", "name", f.name)
				continue
			}
		}
		if f.mime == "" {
			f.mime = cmpMediaType(f.name)
		}
		image := strings.HasPrefix(f.mime, "image/")
		name := f.name
		if image && (f.name == "" || f.name == "image.png") && f.path == "" {
			name = ""
		}
		a.hdcUpload(ps, d, f, name, image, "")
	}
}

// hdcUpload is upload: the attachment shows at once (in place of replace,
// if set) and fills in its path when the computer has it.
func (a *App) hdcUpload(ps *hdcPaneSt, d *hdcDraft, f hdcFile, name string, image bool, replace string) {
	hdcAttSeq++
	att := &hdcAtt{id: "att-" + strconv.Itoa(hdcAttSeq), name: name}
	if image && f.data != nil {
		att.thumb, _ = ui.DecodeImage(f.data)
		att.data = f.data
	}
	placed := false
	if replace != "" {
		for i, x := range d.atts {
			if x.id == replace {
				d.atts[i], placed = att, true
				break
			}
		}
	}
	if !placed {
		if len(d.atts) >= hdcMaxAtts {
			return
		}
		d.atts = append(d.atts, att)
	}
	b := ps.sel.Backend
	go func() {
		data := f.data
		var err error
		if data == nil {
			data, err = os.ReadFile(f.path)
		}
		var thumb ui.ImageSource
		if err == nil && image && att.thumb == nil {
			thumb, _ = ui.DecodeImage(data)
		}
		path := ""
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			path, err = b.Upload(ctx, data, f.mime, name)
			cancel()
		}
		a.update(func() {
			if err != nil {
				d.atts = hdcDropAtt(d.atts, att.id)
				d.err = err.Error()
				return
			}
			if thumb != nil {
				att.thumb, att.data = thumb, data
			}
			att.path = path
		})
	}()
}

func hdcDropAtt(list []*hdcAtt, id string) []*hdcAtt {
	out := list[:0:0]
	for _, x := range list {
		if x.id != id {
			out = append(out, x)
		}
	}
	return out
}

func (a *App) hdcAttachPaths(ps *hdcPaneSt, d *hdcDraft, paths []string) {
	files := make([]hdcFile, 0, len(paths))
	for _, p := range paths {
		files = append(files, hdcFile{name: filepath.Base(p), path: p, mime: cmpMediaType(p)})
	}
	a.hdcAttach(ps, d, files)
}

// hdcClipFiles is the clipboard's files; tests replace it, as c3ClipRead.
var hdcClipFiles = func() ([]string, error) { return mygo.Clipboard.ReadFiles() }

// hdcPaste takes files, or an image, off the clipboard: Composer's onPaste
// attaches clipboardData.files whenever there are any, text or not.
func (a *App) hdcPaste(ps *hdcPaneSt, d *hdcDraft, text string) bool {
	if files, err := hdcClipFiles(); err == nil && len(files) > 0 {
		a.hdcAttachPaths(ps, d, files)
		return true
	}
	f, ok := c3HdcClipImage() // c3_herdr.go: PNG, else any other image/*
	if !ok {
		return false
	}
	a.hdcAttach(ps, d, []hdcFile{f})
	return true
}

// hdcSend is send: the message shows in the chat and the box empties at
// once; on success the chat hears of it, on failure the message leaves
// the chat and goes back in the box.
func (a *App) hdcSend(ps *hdcPaneSt, d *hdcDraft, message string, onSent func(string)) {
	ps.newID = "" // read: you answer it (hdc_newline.go)
	if message == "" {
		return
	}
	if d.sending {
		// Return again before the last send has gone: kept in the box.
		a.showToast(i18n.T("herdr.dock.stillSending", "The last message is still being sent. Send this one when it's through."))
		return
	}
	d.sending, d.err = true, ""
	interrupt := d.interrupt
	d.interrupt = false
	text, atts := d.text, d.atts
	d.text, d.atts, d.caret = "", nil, 0
	a.hdcPrompt(ps, message, interrupt, func(err error) {
		d.sending = false
		if err != nil {
			d.err = err.Error()
			if d.text == "" && len(d.atts) == 0 {
				d.text, d.atts, d.caret = text, atts, utf8.RuneCountInString(text)
			}
			return
		}
		onSent(message)
	})
}

// hdcPrompt sends message to the pane's agent: shown in the chat at once
// (taken back if it fails), done on the UI thread with the result. It
// leaves the composer alone, so a send that comes from elsewhere (the
// dock's Create PR, Fix with AI) keeps what is being typed.
func (a *App) hdcPrompt(ps *hdcPaneSt, message string, interrupt bool, done func(error)) {
	b, pane := ps.sel.Backend, ps.sel.Pane.ID
	// Shown the moment it's sent (chat_sending.go), even in a new chat
	// whose agent has written no transcript yet. A slash command isn't:
	// it shows as its echo or on the terminal.
	store, pending := a.hdcSt().store, ""
	if store != nil && store.Backend == b && store.PaneID == pane && !strings.HasPrefix(strings.TrimSpace(message), "/") {
		pending = store.Send(message)
		ps.following, ps.wheelLeft = true, false
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		if interrupt {
			// The Stop button's Esc, and a moment for the turn to end.
			_ = b.SendKeys(ctx, pane, "esc")
			if !hdcSleep(ctx, 300*time.Millisecond) {
				err := ctx.Err()
				cancel()
				a.update(func() {
					if pending != "" {
						store.Unsend(pending)
					}
					done(err)
				})
				return
			}
		}
		err := b.Prompt(ctx, pane, message)
		cancel()
		a.update(func() {
			if herdr.AgentBlocked(err) {
				err = a.hdcBlockedError(ps, err)
			}
			if pending != "" {
				if err != nil {
					store.Unsend(pending)
				} else {
					store.Sent(pending)
				}
			}
			done(err)
		})
	}()
}

// hdcBlockedError: the agent waits on the person, so herdr refused the
// message. Its words ("t13 is blocked (permission)") say nothing to the
// user: the line says who waits and where to answer, and the question
// comes up over the composer even while the screen reads as finished
// (X: @_Orion0o).
func (a *App) hdcBlockedError(ps *hdcPaneSt, err error) error {
	ps.refused = true
	ae := &herdr.ChatAgentError{Code: "agent_blocked"}
	ae.Msg = i18n.T("herdr.composer.blocked", "{{name}} is waiting for you to confirm an action. Answer it above first.", "name", ps.sel.Pane.AgentName())
	return ae
}

// hdcCanSend: nothing still uploading, and something to send.
func (d *hdcDraft) canSend() bool {
	if d.sending {
		return false
	}
	for _, x := range d.atts {
		if x.path == "" {
			return false
		}
	}
	return strings.TrimSpace(d.text) != "" || len(d.atts) > 0 || d.quote != nil
}

// hdcJoinMessage combines uploaded attachment paths (quoting ones with spaces)
// and trimmed composer text into the prompt sent to an agent.
func hdcJoinMessage(atts []*hdcAtt, text string) string {
	var parts []string
	for _, x := range atts {
		if x.path == "" {
			continue
		}
		if strings.Contains(x.path, " ") {
			parts = append(parts, `"`+x.path+`"`)
		} else {
			parts = append(parts, x.path)
		}
	}
	if t := strings.TrimSpace(text); t != "" {
		parts = append(parts, t)
	}
	return strings.Join(parts, " ")
}

// hdcSubmit quotes a path with a space in it, so it stays one path.
func (a *App) hdcSubmit(ps *hdcPaneSt, d *hdcDraft, onSent func(string)) {
	if herdr.IsRewindCommand(d.text) && len(d.atts) == 0 && hdcRewindable(ps.sel) {
		// Alma's own /rewind (hdc_rewind.go), not the agent's terminal one.
		d.text, d.caret, d.interrupt = "", 0, false
		a.hdcOpenRewind(a.hdcSt(), ps, "")
		return
	}
	if d.sending && strings.TrimSpace(d.text) != "" {
		// Return again before the last send has gone: kept in the box.
		a.showToast(i18n.T("herdr.dock.stillSending", "The last message is still being sent. Send this one when it's through."))
		d.interrupt = false
		return
	}
	if !d.canSend() {
		d.interrupt = false
		return
	}
	typed, box := d.text, ps.key
	cite, quote := d.cite, d.quote
	sent := onSent
	onSent = func(msg string) {
		hdcHistory.Add(box, typed) // Up brings it back (composer_history.go)
		if cite != nil && d.cite == cite {
			d.cite = nil
		}
		if quote != nil && d.quote == quote {
			d.quote = nil
		}
		sent(msg)
	}
	msg := hdcJoinMessage(d.atts, d.text)
	if cite != nil { // hdc_cite.go: the passage as a Markdown quote in front
		msg = hdcCiteSend(cite.ct.Text, msg)
		hdcCiteSent(ps, cite)
	}
	if quote != nil { // hd_quote.go: the file's lines, quoted in front
		msg = hdQuoteSend(quote, msg)
	}
	a.hdcSend(ps, d, msg, onSent)
}

func (a *App) hdcComposer(c *ui.Context, p *theme.Palette, s *hdcState, ps *hdcPaneSt, st herdr.ChatState, showScreen func()) {
	sel := ps.sel
	pane := sel.Pane
	d := s.draft(ps.key)
	dark := p.Dark
	onSent := func(msg string) {
		if pane.CommandShowsOnScreen(msg) {
			showScreen()
		} else {
			a.hdcEchoIfUnrecorded(s, ps, msg)
		}
		ps.suggestion = ""
		ps.sent++
		ps.following, ps.wheelLeft = true, false
	}
	suggestion := ps.suggestion
	if pane.AgentStatus == "working" || pane.AgentStatus == "blocked" {
		suggestion = ""
	}

	// The "/" list, while the message is just a command name.
	agent := herdr.SlashAgent(pane.Agent, pane.SessionAgent)
	builtins := herdr.BuiltinSlashCommands(agent)
	query, asked := "", false
	if len(d.atts) == 0 {
		query, asked = herdr.SlashQuery(d.text)
	}
	if asked && agent != "" && len(builtins) > 0 && (d.ownFor != agent || time.Since(d.ownAt) >= time.Minute) {
		d.ownFor, d.ownAt = agent, time.Now()
		b, paneID := sel.Backend, pane.ID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			own := b.Commands(ctx, paneID, agent)
			cancel()
			a.update(func() {
				if d.ownFor == agent {
					d.own = own
				}
			})
		}()
	}
	var matches []herdr.SlashCommand
	if asked {
		matches = herdr.MatchSlashCommands(herdr.MergeSlashCommands(builtins, d.own), query)
	}
	// The "$" list: codex's skills, while a "$name" is typed at the end, as
	// codex's own composer lists them (Discord: xsw).
	mQuery, mAt, mAsked := "", 0, false
	if !asked && agent == "codex" && len(d.atts) == 0 {
		mQuery, mAt, mAsked = herdr.MentionQuery(d.text)
	}
	if mAsked && (d.mentionsFor != agent || time.Since(d.mentionsAt) >= time.Minute) {
		d.mentionsFor, d.mentionsAt = agent, time.Now()
		b, paneID := sel.Backend, pane.ID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			list := b.Mentions(ctx, paneID, agent)
			cancel()
			a.update(func() {
				if d.mentionsFor == agent {
					d.mentions = list
				}
			})
		}()
	}
	sigil := "/"
	if mAsked {
		sigil, matches = "$", herdr.MatchSlashCommands(d.mentions, mQuery)
	}
	if d.closed && d.closedAt != d.text {
		d.closed = false
	}
	commandsOpen := len(matches) > 0 && !d.closed
	if d.sel >= len(matches) {
		d.sel = 0
	}
	pick := func(cmd herdr.SlashCommand) {
		if mAsked {
			d.text = d.text[:mAt] + "$" + cmd.Name + " "
		} else {
			d.text = "/" + cmd.Name + " "
		}
		d.caret, d.focus = utf8.RuneCountInString(d.text), true
	}

	if ps.focusComposer {
		ps.focusComposer, d.focus = false, true
	}
	a.hdcRedirect(c, ps, d) // hdc_typefocus.go: typing in the messages goes here

	col := ui.Column(c.Key("hdc-composer")).FillWidth().Gap(6.5)
	dragging := col.FileDragOver()
	if files := col.DroppedFiles(); len(files) > 0 {
		a.hdcAttachPaths(ps, d, files)
	}
	if dd, ok := ui.Drop[bdTextDrag](col); ok && dd.text != "" { // bd_dock.go: a board card → its text
		d.text = bdJoinText(d.text, dd.text)
		d.caret, d.focus = utf8.RuneCountInString(d.text), true
	} else if _, ok := ui.DragOver[bdTextDrag](col); ok {
		dragging = true
	}
	col.Children(func() {
		// AnimatePresence: a chip going away fades out over LEAVE.
		var sugs []string
		if suggestion != "" && d.text == "" && len(d.atts) == 0 && d.cite == nil && d.quote == nil {
			sugs = []string{suggestion}
		}
		for _, k := range hdcKeepOn(c, col, sugs, func(s string) string { return s }, hdcLeaveD) {
			r := hdcRise(c, "sug-"+k.Key, 6, hdcEnterD, true, func() {
				a.hdcSuggestion(c, p, ps, d, k.V, onSent)
			})
			if o := r.AnimateWith(hdcExitKey{}, 1-boolf(k.Leaving), hdcLeaveD, hdcEaseOut); o < 1 {
				r.Opacity(o).IgnoreInput(true)
			}
		}
		if d.err != "" {
			ui.Text(c.Key("err"), d.err).FontSize(12).TextColor(p.Destructive).Padding(0, 3.25).TextAlign(ui.Start).FillWidth()
		}
		if q := d.quote; q != nil { // hd_quote.go: the preview's quote, as Alma's composer shows it
			a.tkQuoteCardOf(c, p, q, 0, func() { d.quote, d.focus = nil, true })
		}
		card := ui.Column(c.Key("card")).FillWidth()
		cardR := n1ConcentricRadius(c, card.Bounds(), 14) // concentric with the window's corner
		card.Radius(cardR)
		focused := card.FocusWithin()
		bg := p.Background
		if dark {
			bg = p.Foreground.Alpha(.04)
		}
		ring := float32(.5)
		lift := float32(.04)
		if focused {
			ring, lift = 1, .06
		}
		card.Background(bg).Shadow(0, 0, 0, ring, p.Border).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, lift))
		w3Composer(card) // w3_retro.go: under a retro theme the field is the well, as Alma's composer
		if dragging {
			card.Border(1, p.Foreground.Alpha(.4)).BorderStyle(ui.BorderDashed)
		}
		card.Children(func() {
			// gl_composer_glow.go: the accent arc runs round the field while the agent works
			glEdgeOverlay(c, p, cardR, pane.AgentStatus == "working" && !dragging)
			// hdc_xmas.go: snow piling on the card's top edge, as on Alma's composer.
			ui.Box(c.Key("hdc-snow")).Absolute().Top(-14).Left(-4).Right(-4).Height(42).PassThrough().Children(func() {
				a.cvSnowAccumulation(c, p, "hdc-composer", cvSnowPilingRounded, cardR, 1, true)
			})
			anchor := ui.Box(c.Key("slash-anchor")).Absolute().Top(0).Left(0).Size(0, 0).PassThrough()
			a.hdcSlashPicker(c, p, d, anchor, matches, commandsOpen, sigil, pick)
			if d.cite != nil {
				d.citeShown = d.cite
			}
			hdcReveal(c, "cite", d.cite != nil, func() { // hdc_cite.go
				if cs := d.citeShown; cs != nil {
					a.hdcCitePending(c, p, ps, d, cs)
				}
			})
			hdcReveal(c, "atts", len(d.atts) > 0, func() {
				ui.ScrollHorizontal(c.Key("atts-scroll")).FillWidth().Children(func() {
					row := ui.Row(c.Key("atts-row")).Gap(6.5).Padding(9.75, 9.75, 0, 9.75)
					// popLayout: a removed tile fades and shrinks out (LEAVE)
					// as the ones after it slide over on SPRING.
					kept := hdcKeepOn(c, row, d.atts, func(x *hdcAtt) string { return x.id }, hdcLeaveD)
					keys := make([]string, 0, len(kept))
					for _, k := range kept {
						if !k.Leaving {
							keys = append(keys, k.Key)
						}
					}
					flip := hdcFlipOn(c, row, keys, false)
					row.Children(func() {
						for _, k := range kept {
							a.hdcAttTile(c.Key(k.Key), p, ps, d, k.V, k.Leaving, row, flip)
						}
					})
					flip.Done()
				})
			})
			ph := a.leadHerdrPlaceholder(i18n.T("herdr.composer.placeholder", "Message {{name}}", "name", pane.AgentName()), sel) // lead_ui.go
			ta := ui.TextAreaBase(c.Key("ta"), &d.text).Lines(1, 9).MinHeight(44).FillWidth().
				Placeholder(ph).Label(ph).
				PlaceholderColor(p.MutedForeground.Alpha(.6)).TextColor(p.Foreground).FontSize(textBody).LineHeight(1.5). // Alma's message size; Font Size zooms both
				Padding(9.75, 13, 3.25, 13).Background(ui.Transparent).BorderWidth(0).
				OnPaste(func(t string) bool { return a.hdcPaste(ps, d, t) }).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Composing() {
						return false
					}
					st, en := k.Selection()
					if a.ux1HerdrPromptKey(ps, k.Key, k.Mods, k.Text()) { // 1–9 / Esc answer the agent's question (ux1_keys.go)
						return true
					}
					if s, ok := hdcHistory.Step(ps.key, k.Key, k.Mods, k.Text(), st, en); ok { // composer_history.go
						k.SetText(s)
						d.text, d.caret = s, utf8.RuneCountInString(s)
						return true
					}
					if commandsOpen {
						n := len(matches)
						switch {
						// PromptsPicker: Ctrl+N / Ctrl+P move too, and Enter
						// picks whatever the modifiers.
						case k.Key == ui.KeyDown || k.Key == ui.KeyTab && k.Mods&ui.Shift == 0 || k.Key == ui.KeyN && k.Mods == ui.Ctrl:
							d.sel, d.scroll = (d.sel+1)%n, true
							return true
						case k.Key == ui.KeyUp || k.Key == ui.KeyTab || k.Key == ui.KeyP && k.Mods == ui.Ctrl:
							d.sel, d.scroll = (d.sel-1+n)%n, true
							return true
						case k.Key == ui.KeyEnter:
							pick(matches[d.sel])
							k.SetText(d.text)
							return true
						case k.Key == ui.KeyEscape:
							d.closed, d.closedAt = true, k.Text()
							return true
						}
					}
					if k.Key == ui.KeyEnter && k.Mods&ui.Shift == 0 {
						d.text = k.Text()
						d.interrupt = a.hdcInterrupts(k.Mods&ui.Cmd != 0, pane.AgentStatus == "working")
						a.hdcSubmit(ps, d, onSent)
						return true
					}
					return false
				})
			w3Field(ta) // w3_retro.go: the sunken field, as Alma's composer
			if d.caret >= 0 {
				ta.SetTextSelection(d.caret, d.caret)
				d.caret = -1
			}
			if d.focus {
				ta.Focus()
				d.focus = false
			}
			ui.Row(c.Key("tools")).FillWidth().AlignItems(ui.Center).Gap(3.25).Padding(0, 6.5, 6.5, 6.5).Children(func() {
				attach := ghostIcon{w: 22.75, radius: 11.375, icon: 13, fg: p.Foreground, disabled: len(d.atts) >= hdcMaxAtts}.
					build(c.Key("attach"), p, hdciPaperclip, i18n.T("herdr.composer.attach", "Attach files"))
				if attach.Clicked() && len(d.atts) < hdcMaxAtts && a.win != nil {
					win := a.win
					go func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Multiple: true})
						if err != nil || len(paths) == 0 {
							return
						}
						a.update(func() { a.hdcAttachPaths(ps, d, paths) })
					}()
				}
				a.hdcOngoingButton(c, p, ps.sel, ps) // hd_ongoing.go: set a goal or a loop
				onModel, onCompact := a.hdcQuickCommands(ps, pane, builtins, onSent)
				var modelMenu func(m *ui.Menu)
				if onModel != nil && herdr.SlashAgent(pane.Agent, pane.SessionAgent) == "claude" {
					// A new session has no settings yet: the menu still offers the aliases.
					ms := st.Settings
					if ms == nil {
						ms = &herdr.AgentSettings{}
					}
					modelMenu = a.hdcClaudeModelMenu(ps, d, ms, onCompact, onSent)
				} else if onModel != nil && herdr.SlashAgent(pane.Agent, pane.SessionAgent) == "codex" {
					ms := st.Settings
					if ms == nil {
						ms = &herdr.AgentSettings{}
					}
					a.hdcFetchCodexModels(ps, d)
					modelMenu = a.hdcCodexModelMenu(ps, d, ms, onModel, onCompact, onSent, showScreen)
				}
				hdcComposerInfo(c, p, st.Settings, onModel, modelMenu) // hdc_sessioninfo.go: model · effort, the mode
				ui.Box(c.Key("spacer")).Grow(1)
				hdcContextMeter(c, p, st.Settings, onCompact)
				a.hdcSendButton(c, p, d, pane.AgentStatus == "working", func() {
					d.interrupt = a.hdcInterrupts(false, pane.AgentStatus == "working")
					a.hdcSubmit(ps, d, onSent)
				})
			})
		})
	})

	if d.text != d.saved {
		d.saved = d.text
		if d.text != "" {
			artPrefSet(hdcDraftKey(ps.key), d.text)
		} else {
			hdcPrefDel(hdcDraftKey(ps.key))
		}
	}
}

// hdcInterrupts is whether a send stops the working agent first rather
// than queue behind its turn: Settings → Chat → Follow-up (Steer) picks
// it for Enter and the button, as in Alma's chats; ⌘Enter does the other.
func (a *App) hdcInterrupts(cmdEnter, working bool) bool {
	return working && cmdEnter != a.followUpSteerDefault()
}

// hdcSendButton: a 28px dark circle with the arrow, a spinner while it
// sends; faint when there's nothing to send. While the agent works its
// tooltip tells of ⌘Enter, which stops the turn before sending (with
// Follow-up set to Steer, Enter and the button already do).
func (a *App) hdcSendButton(c *ui.Context, p *theme.Palette, d *hdcDraft, working bool, submit func()) {
	can := d.canSend()
	b := ui.ButtonBase(c.Key("send")).Size(22.75, 22.75).Radius(9999).Justify(ui.Center).AlignItems(ui.Center).
		Label(i18n.T("herdr.composer.send", "Send"))
	if working && !a.followUpSteerDefault() {
		b.Tooltip(i18n.T("herdr.composer.interruptHint", "{{keys}} stops the agent and sends", "keys", kbLabel("Cmd+Enter")))
	}
	// disabled:opacity-100: its own faint look, not Disabled's half
	// opacity (mygo's ownAlpha); clicks check can.
	if !can {
		b.Cursor(ui.CursorDefault)
	}
	bg, fg := p.Foreground, p.Background
	switch {
	case !can:
		bg, fg = p.Foreground.Alpha(.08), p.MutedForeground
	case b.Hovered():
		bg = p.Foreground.Alpha(.85)
	}
	b.Background(bg).Transition(colorFade(150 * time.Millisecond))
	sc := b.AnimateWith(dimKey{}, 1-.1*boolf(can && b.Pressed()), 150*time.Millisecond, hdcEaseOut)
	if sc != 1 {
		b.Scale(sc, sc)
	}
	b.Children(func() {
		if d.sending {
			hdcSpin(c, 11.375, fg)
		} else {
			ui.Icon(c, hdciArrowUpBold).Size(11.375, 11.375).TextColor(fg)
		}
	})
	if b.Clicked() && can {
		submit()
	}
}

// hdcSuggestion is the suggestion chip: a click sends it, the context menu
// sends it or puts it in the box to edit first.
func (a *App) hdcSuggestion(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, d *hdcDraft, suggestion string, onSent func(string)) {
	b := ui.ButtonBase(c.Key("chip")).FillWidth().AlignItems(ui.Center).Gap(6.5).Radius(12).Padding(6.5, 11.375).
		Tooltip(i18n.T("herdr.composer.suggestionHint", "Click to send. Right-click to edit first.")).Label(suggestion) // a plain <button disabled>: no dimming; clicks check sending
	bg := p.Background
	if p.Dark {
		bg = p.Foreground.Alpha(.04)
	}
	b.Background(bg).Shadow(0, 0, 0, .5, p.Border)
	fg := p.Foreground.Alpha(.8)
	if b.Hovered() {
		fg = p.Foreground
	}
	fg = fadeColor(b, fgKey{}, fg, 150*time.Millisecond)
	sc := b.AnimateWith(dimKey{}, 1-.01*boolf(b.Pressed()), 150*time.Millisecond, hdcEaseOut)
	if sc != 1 {
		b.Scale(sc, sc)
	}
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("herdr.composer.send", "Send")).Chosen() {
			a.hdcSend(ps, d, suggestion, onSent)
		}
		if m.Item(i18n.T("herdr.composer.edit", "Edit")).Chosen() {
			d.text = suggestion
			d.caret, d.focus = utf8.RuneCountInString(suggestion), true
		}
	})
	b.Children(func() {
		ui.Icon(c, hdciSparkles).Size(11.375, 11.375).TextColor(p.MutedForeground).Shrink(0)
		ui.Text(c, suggestion).FontSize(13).LineHeight(1.4).TextColor(fg).MaxLines(2).Ellipsis("…").Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start)
		ui.Box(c.Key("go")).Size(13, 13).Radius(9999).Background(p.Foreground.Alpha(.07)).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
			Children(func() {
				ui.Icon(c, hdciArrowUpBold).Size(9.75, 9.75).TextColor(p.MutedForeground)
			})
	})
	if b.Clicked() && !d.sending {
		a.hdcSend(ps, d, suggestion, onSent)
	}
}

// hdcAttTile is one attachment: an image's thumbnail (a click marks it
// up) or a file's name, a spinner while it uploads, × on hover.
func (a *App) hdcAttTile(c *ui.Context, p *theme.Palette, ps *hdcPaneSt, d *hdcDraft, x *hdcAtt, leaving bool, row ui.Element, flip *hdcFlip) {
	tile := ui.Box(c).Shrink(0)
	hdcMoPlay(tile, hdcMoTile, leaving, flip.Held(x.id), true)
	// popLayout: a leaving tile is out of the flow at once, over where it
	// stood; the others slide over (layout="position", SPRING).
	if leaving {
		hdcPopOut(tile, row, true)
	} else {
		flip.Item(tile, x.id, true, 6.5)
	}
	hovered := tile.Hovered()
	tile.Children(func() {
		if x.thumb != nil {
			b := ui.ButtonBase(c.Key("thumb")).Size(45.5, 45.5).Radius(radiusXl).Border(1, p.Border.Alpha(.6)).Clip().
				Label(i18n.T("herdr.annotate.action", "Annotate")).Disabled(x.path == "")
			szTitleTip(c, p, b, i18n.T("herdr.annotate.action", "Annotate")) // z6: title=, the system tooltip
			if x.path != "" {
				b.Cursor(ui.CursorPointer)
			}
			b.Children(func() {
				ui.Image(c, x.thumb).Absolute().Left(0).Top(0).Right(0).Bottom(0).Fit(ui.Cover)
			})
			if b.Clicked() && x.path != "" {
				a.e1AnnotateAtt(ps, x) // e1_annotate.go: AnnotateDialog
			}
		} else {
			name := x.name
			if name == "" {
				name = i18n.T("herdr.composer.file", "File")
			}
			ui.Column(c.Key("file")).Size(84, 45.5).Radius(radiusXl).Background(p.Muted.Alpha(.6)).Padding(0, 4.875).Gap(3.25).
				Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, hdciFileText).Size(13, 13).TextColor(p.MutedForeground)
				ui.Text(c, name).FontSize(10.5).TextColor(p.Foreground).SingleLine().Ellipsis("…").FillWidth().TextAlign(ui.Center)
			})
		}
		if x.path == "" {
			ui.Box(c.Key("busy")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(radiusXl).Background(p.Background.Alpha(.5)).
				Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				hdcSpin(c, 13, p.Foreground)
			})
		}
		rm := ui.ButtonBase(c.Key("rm")).Absolute().Top(-4.875).Right(-4.875).Size(18, 18).Radius(9999).
			Background(p.Foreground.Alpha(.75)).Justify(ui.Center).AlignItems(ui.Center).Label(i18n.T("herdr.composer.remove", "Remove"))
		o := rm.AnimateWith(dimKey{}, boolf(hovered), hoverDuration, twDefault)
		rm.Opacity(o)
		if o <= 0 {
			rm.PassThrough()
		}
		rm.Children(func() {
			ui.Icon(c, hdciXBold).Size(9.75, 9.75).TextColor(p.Background)
		})
		if rm.Clicked() {
			d.atts = hdcDropAtt(d.atts, x.id)
		}
	})
}

// hdcAnnotateAtt marks up an attached image in the lightbox; the result
// takes the attachment's place.
func (a *App) hdcAnnotateAtt(ps *hdcPaneSt, x *hdcAtt) {
	u := hdcImageURL(ps.sel.Backend, x.path)
	if x.data != nil && x.thumb != nil {
		// The bytes are here already: the lightbox needn't fetch them.
		if s := a.gw(); s.full[u] == nil || s.full[u].failed {
			w, h := ui.ImageSize(x.thumb)
			s.full[u] = &gwPic{src: x.thumb, data: x.data, w: w, h: h}
		}
	}
	hdcLbChats[u] = ps.key
	hdcLbReplace[u] = x.id
	a.gwOpenLightboxAnnotate([]api.GwImage{{ID: u, MediaType: "image/png", URL: u}}, 0)
}

// hdcSlashPicker is the PromptsPicker of the agent's commands, over the box.
// sigil is what the names are typed after: "/" for commands, "$" for
// codex's skills.
func (a *App) hdcSlashPicker(c *ui.Context, p *theme.Palette, d *hdcDraft, anchor ui.Element, matches []herdr.SlashCommand, open bool,
	sigil string, pick func(herdr.SlashCommand)) {
	if !open && !d.pop.open && !d.pop.pres.leaving {
		d.pop.pres.shown(false)
		return
	}
	d.pop.top = true
	if open && !d.pop.pres.was {
		d.sel, d.scroll = 0, true
	}
	d.pop.open = open
	a.cmpCard(c, p, anchor, &d.pop, 320, 8, func(panel ui.Element) {
		panel.KeepFocus()
		ui.Column(c).Radius(radiusMd).Border(1, p.Border).Background(p.Popover).Clip().Children(func() {
			title := i18n.T("chat.commands", "Commands")
			if sigil == "$" {
				title = i18n.T("chat.skills.title", "Skills")
			}
			ui.Text(c, title).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground).Padding(4.875, 6.5)
			ui.Scroll(c).MaxHeight(240).Padding(3.25).Children(func() {
				hov := -1
				for i, cmd := range matches {
					it := cmpSlashItem{kind: cmpSlashACP, id: cmd.Name, name: cmd.Name, label: sigil + cmd.Name,
						desc: strings.Join(strings.Fields(cmd.Description), " "), hint: strings.TrimSuffix(strings.TrimPrefix(cmd.Hint, "<"), ">")}
					row := ui.ButtonBase(c.Key("c-"+cmd.Name)).Gap(6.5).Padding(4.875, 6.5).Radius(radiusSm).AlignItems(ui.Center).Label(it.label)
					if row.Hovered() {
						hov = i
					}
					switch {
					case i == d.sel:
						row.Background(p.Foreground.Alpha(0.1))
					case row.Hovered():
						row.Background(p.Foreground.Alpha(0.05))
					}
					row.Transition(colorFade(150 * time.Millisecond)).Children(func() {
						ui.Icon(c, luTerminal).Size(14, 14).TextColor(p.MutedForeground).Shrink(0)
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							a.tkSlashLabel(c, p, it)
							ui.Text(c, it.desc).FontSize(textXs).LineHeight(lhXs).TextColor(cmpGray500).MaxLines(1).Ellipsis("…").Margin(1.625, 0, 0, 0)
						})
					})
					if i == d.sel && d.scroll {
						row.ScrollIntoView()
						d.scroll = false
					}
					if row.Clicked() {
						pick(cmd)
					}
				}
				if hov != d.hov {
					if hov >= 0 {
						d.sel = hov
					}
					d.hov = hov
				}
			})
		})
	})
	if open && !d.pop.open {
		// Escape or a press outside closed it.
		d.closed, d.closedAt = true, d.text
	}
}

// hdcQuickCommands are the tool row's shortcuts to the agent's own /model
// and /compact, when its "/" list has them and it isn't busy with a turn
// or a question; nil for one it hasn't. They send the command as typing
// it would (Discord: -。-).
func (a *App) hdcQuickCommands(ps *hdcPaneSt, pane herdr.ChatPane, builtins []herdr.SlashCommand, onSent func(string)) (onModel, onCompact func()) {
	if ps.sel == nil || ps.sel.Backend == nil || pane.AgentStatus == "working" || pane.AgentStatus == "blocked" {
		return nil, nil
	}
	send := func(cmd string) func() {
		return func() {
			a.hdcPrompt(ps, cmd, false, func(err error) {
				if err != nil {
					a.showError(err.Error())
					return
				}
				onSent(cmd)
			})
		}
	}
	for _, b := range builtins {
		switch b.Name {
		case "model":
			onModel = send("/model")
		case "compact":
			onCompact = send("/compact")
		}
	}
	return onModel, onCompact
}

// hdcFetchCodexModels asks the computer for Codex's models (its catalog,
// what its own picker lists) once every few minutes.
func (a *App) hdcFetchCodexModels(ps *hdcPaneSt, d *hdcDraft) {
	b := ps.sel.Backend
	key := ps.sel.Backend.HostID
	if d.codexModelsFor == key && time.Since(d.codexModelsAt) < 5*time.Minute {
		return
	}
	d.codexModelsFor, d.codexModelsAt = key, time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		list := b.AgentModels(ctx, "codex")
		cancel()
		a.update(func() {
			if d.codexModelsFor == key && list != nil {
				d.codexModels = list
			}
		})
	}()
}

// hdcCodexModelMenu is Codex's /model as a menu, as Claude Code's is
// (hdcClaudeModelMenu): its models and reasoning levels, sent as
// "/model <slug> --reasoning=<level>", which codex takes without opening its
// picker. A bare /model put codex's own list on the terminal, so the chip
// turned the chat into the terminal (Discord: Miracle-). When codex doesn't
// say it switched (an older codex takes no argument), the terminal shows
// what it said; "More…" still opens codex's own picker.
func (a *App) hdcCodexModelMenu(ps *hdcPaneSt, d *hdcDraft, st *herdr.AgentSettings, onModel, onCompact func(), onSent func(string), showScreen func()) func(m *ui.Menu) {
	switchTo := func(model, effort string) {
		b, paneID := ps.sel.Backend, ps.sel.Pane.ID
		cmd := herdr.CodexModelCommand(model, effort)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			before, _ := b.Screen(ctx, paneID, false)
			a.update(func() {
				a.hdcPrompt(ps, cmd, false, func(err error) {
					if err != nil {
						a.showError(err.Error())
						return
					}
					ps.sent++
					ps.following, ps.wheelLeft = true, false
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						ok := false
						for i := 0; i < 6 && !ok; i++ {
							if !hdcSleep(ctx, 400*time.Millisecond) {
								break
							}
							if after, err := b.Screen(ctx, paneID, false); err == nil {
								ok = herdr.CodexModelSwitched(before, after)
							}
						}
						a.update(func() {
							if !ok {
								showScreen()
								return
							}
							name := model
							for _, m := range d.codexModels {
								if strings.EqualFold(m.ID, model) {
									name = m.Name()
								}
							}
							if effort != "" {
								name += " · " + i18n.T("herdr.info.effort."+effort, hdcEfforts[effort])
							}
							a.showToast(i18n.T("herdr.info.model", "Model: {{model}}", "model", name))
						})
					}()
				})
			})
		}()
	}
	return func(m *ui.Menu) {
		cur := strings.ToLower(strings.TrimSpace(st.Model))
		m.Item(i18n.T("herdr.info.modelSection", "Model")).Disabled(true)
		listed := false
		for _, md := range d.codexModels {
			on := cur != "" && strings.ToLower(md.ID) == cur
			listed = listed || on
			if m.Item(md.Name()).Radio(on).Chosen() && !on {
				switchTo(md.ID, "")
			}
		}
		if !listed && st.Model != "" {
			m.Item(st.Model).Radio(true)
		}
		if st.Model != "" {
			m.Separator()
			m.Item(i18n.T("herdr.info.effortSection", "Thinking effort")).Disabled(true)
			for _, lv := range herdr.CodexEfforts {
				on := st.Effort == lv
				if m.Item(i18n.T("herdr.info.effort."+lv, hdcEfforts[lv])).Radio(on).Chosen() && !on {
					switchTo(st.Model, lv)
				}
			}
		}
		m.Separator()
		if m.Item(i18n.T("herdr.info.moreModels", "More in Codex…")).Chosen() {
			onModel() // codex's own picker, on the terminal
		}
		if onCompact != nil {
			if m.Item(i18n.T("herdr.info.compactLabel", "Compact context")).Chosen() {
				onCompact()
			}
		}
	}
}

// hdcClaudeModelMenu is Claude Code's /model and /effort a click away, as
// the phone's brain menu has them: a bare /model opens Claude's own picker
// in the terminal, which the chat doesn't show, so the model chip seemed to
// do nothing (Discord: edc). Custom model… puts "/model " in the box for
// an ID the provider takes.
func (a *App) hdcClaudeModelMenu(ps *hdcPaneSt, d *hdcDraft, st *herdr.AgentSettings, onCompact func(), onSent func(string)) func(m *ui.Menu) {
	send := func(cmd string) {
		a.hdcPrompt(ps, cmd, false, func(err error) {
			if err != nil {
				a.showError(err.Error())
				return
			}
			onSent(cmd)
		})
	}
	return func(m *ui.Menu) {
		m.Item(i18n.T("herdr.info.modelSection", "Model")).Disabled(true)
		for _, ch := range st.ModelChoices() {
			it := m.Item(ch.Name).Radio(ch.Checked)
			if ch.Argument == "" {
				it.Disabled(true)
			}
			if it.Chosen() && ch.Argument != "" && !ch.Checked {
				send("/model " + ch.Argument)
			}
		}
		if m.Item(i18n.T("herdr.info.customModel", "Custom model…")).Chosen() {
			d.text = "/model "
			d.caret, d.focus = utf8.RuneCountInString(d.text), true
		}
		m.Separator()
		m.Item(i18n.T("herdr.info.effortSection", "Thinking effort")).Disabled(true)
		effort := st.CurrentEffort()
		for _, lv := range herdr.ClaudeEfforts {
			if m.Item(i18n.T("herdr.info.effort."+lv, hdcEfforts[lv])).Radio(effort == lv).Chosen() && effort != lv {
				send("/effort " + lv)
			}
		}
		if onCompact != nil {
			m.Separator()
			if m.Item(i18n.T("herdr.info.compactLabel", "Compact context")).Chosen() {
				onCompact()
			}
		}
	}
}
