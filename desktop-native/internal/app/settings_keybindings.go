package app

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Keybindings section (KeybindingSettings.tsx): the eleven shortcuts,
// each recorded by clicking its field and pressing the keys, cleared or
// reset one by one or all at once, and a tips card. The values live in
// settings.keybindings and are saved with the window's Save, as the
// renderer's onUpdate does; the main window reads them back (kbSShortcut).

func init() { settingsPages["keybindings"] = (*App).settingsKeybindings }

// kbSConfig is one keybindingConfigs entry. key and descKey are empty
// where the renderer hardcodes the English label (quickChat,
// searchThreads).
type kbSConfig struct {
	id, key, label, desc string
	mac, other           string // defaultValue on darwin and elsewhere
}

var kbSConfigs = []kbSConfig{
	{"newChatThread", "newChatThread", "New Chat Thread", "Create a new chat thread", "Cmd+N", "Ctrl+N"},
	{"newChatWithoutProject", "newChatWithoutProject", "New Chat Without Project", "Start a new chat with no project, whatever the default is", "Cmd+Alt+N", "Ctrl+Alt+N"},
	{"newLocalChat", "newLocalChat", "New Local Chat", "Start a new chat in the open chat's project, on its own checkout rather than a worktree", "Cmd+Shift+N", "Ctrl+Shift+N"},
	{"quickChat", "", "Quick Chat", "Open quick chat overlay window", "Cmd+Shift+Space", "Ctrl+Shift+Space"},
	{"searchThreads", "", "Open Search", "Open thread search modal", "Cmd+F", "Ctrl+F"},
	{"sendMessage", "sendMessage", "Send Message", "Send the current message", "Enter", "Enter"},
	{"openSettings", "openSettings", "Open Settings", "Open the settings window", "Cmd+,", "Ctrl+,"},
	{"toggleSidebar", "toggleSidebar", "Toggle Sidebar", "Show or hide the sidebar", "Cmd+B", "Ctrl+B"},
	{"toggleArtifacts", "toggleArtifacts", "Toggle Workspace Panel", "Open or close the panel with the terminal, changes and preview", "Cmd+Alt+B", "Ctrl+Alt+B"},
	{"toggleTerminal", "toggleTerminal", "Toggle Terminal", "Open the panel on Terminal, or close it", "Cmd+J", "Ctrl+J"},
	{"toggleDiff", "toggleDiff", "Toggle Changes", "Open the panel on Changes, or close it", "Cmd+D", "Ctrl+D"},
	{"togglePreview", "togglePreview", "Toggle Preview", "Open the panel on Preview, or close it", "Cmd+Shift+J", "Ctrl+Shift+J"},
	{"filePicker", "filePicker", "Find File", "Open Files in the workspace panel with the filter focused; Enter opens the first match", "Cmd+P", "Ctrl+P"},
	{"branchPicker", "branchPicker", "Switch Branch", "Open the workspace's branch picker to find, switch or create a branch", "Cmd+Shift+G", "Ctrl+Shift+G"},
	{"projectSearch", "projectSearch", "Search in Project", "Search the contents of the chat's workspace", "Cmd+Shift+F", "Ctrl+Shift+F"},
	{"toggleWhisper", "toggleWhisper", "Toggle Voice Input", "Start or stop voice recording", "Cmd+Shift+V", "Ctrl+Shift+V"},
	{"nextThread", "nextThread", "Next Thread", "Switch to the next chat thread", "Ctrl+Tab", "Ctrl+Tab"},
	{"previousThread", "previousThread", "Previous Thread", "Switch to the previous chat thread", "Ctrl+Shift+Tab", "Ctrl+Shift+Tab"},
	{"goBack", "goBack", "Back", "Return to the previous page in history", "Cmd+[", "Ctrl+["},
	{"goForward", "goForward", "Forward", "Go to the next page in history", "Cmd+]", "Ctrl+]"},
	{"stashPrompt", "stashPrompt", "Stash Message", "Put the message being written aside, or bring it back", "Cmd+S", "Ctrl+S"},
	{"commandPalette", "commandPalette", "Command Palette", "Open or close the command palette", "Cmd+K", "Ctrl+K"},
	{"modelPicker", "modelPicker", "Choose Model", "Open the composer's model menu", "Cmd+Shift+M", "Ctrl+Shift+M"},
	{"reasoningEffort", "reasoningEffort", "Reasoning Effort", "Step to the next reasoning level", "Cmd+Shift+E", "Ctrl+Shift+E"},
	{"favoriteThread", "favoriteThread", "Favorite Thread", "Add the open thread to Favorites, or take it out", "Cmd+Shift+P", "Ctrl+Shift+P"},
	{"themePicker", "themePicker", "Choose Theme", "Try the color themes on the window as you move through them", "Cmd+Alt+A", "Ctrl+Alt+A"},
	{"cycleTheme", "cycleTheme", "Cycle Theme", "Switch between Light, Dark and System", "Cmd+Alt+Shift+A", "Ctrl+Alt+Shift+A"},
	{"openInEditor", "openInEditor", "Open in Editor", "Open the chat's workspace in your editor", "Cmd+O", "Ctrl+O"},
	{"workspacePicker", "workspacePicker", "Select Project", "Open the composer's project picker", "Cmd+Shift+X", "Ctrl+Shift+X"},
	{"openUsage", "openUsage", "Open Usage", "Open Settings at Usage: tokens and cost", "Cmd+U", "Ctrl+U"},
	{"copyThreadReference", "copyThreadReference", "Copy Thread Reference", "Copy the open thread as a reference to paste into another chat", "Cmd+Alt+C", "Alt+Shift+C"},
	{"copyPRNumber", "copyPRNumber", "Copy PR Number", "Copy the number of the open chat's pull request, as #123", "Cmd+Shift+K", "Ctrl+Shift+K"},
	{"previousWorktree", "previousWorktree", "Previous Worktree", "Start a new chat in the worktree worked in most recently", "Cmd+Shift+L", "Ctrl+Shift+L"},
	{"regenerateTitle", "regenerateTitle", "Regenerate Title", "Name the open thread again from its conversation as it stands now", "Cmd+Alt+R", "Ctrl+Alt+R"},
	{"previousTurn", "previousTurn", "Previous Turn", "Scroll the open thread to the prompt before the one being read", "Cmd+Alt+ArrowUp", "Ctrl+Alt+ArrowUp"},
	{"nextTurn", "nextTurn", "Next Turn", "Scroll the open thread to the next prompt, or past the last to the end", "Cmd+Alt+ArrowDown", "Ctrl+Alt+ArrowDown"},
	{"sideChat", "sideChat", "Side Chat", "Ask a side question with the open thread's context, in a pane beside it", "Cmd+Alt+S", "Ctrl+Alt+S"},
	{"runAction", "runAction", "Run Action", "Run the open project's last action again in the dock's terminal", "Cmd+Shift+R", "Ctrl+Shift+R"},
	{"settleThread", "settleThread", "Mark Done and Next", "Mark the open thread Done and open the next one; again on a Done thread puts it back", "Cmd+Shift+S", "Ctrl+Shift+S"},
}

func (k kbSConfig) def() string {
	if runtime.GOOS == "darwin" {
		return k.mac
	}
	return k.other
}

func (k kbSConfig) name() (string, string) {
	if k.key == "" {
		return k.label, k.desc
	}
	return i18n.T("settings.keybindings."+k.key+".label", k.label), i18n.T("settings.keybindings."+k.key+".description", k.desc)
}

// kbSState is the section's state: which field records, and the Reset
// All confirmation in flight.
type kbSState struct {
	recording  string
	focusSeen  bool // the recording field has had the focus
	confirming bool
}

// kbSRecHold is the select id held open while a field records, so the
// window's Escape (close Settings) waits: the field takes Escape itself.
const kbSRecHold = "kbS-recording"

func (a *App) settingsKeybindings(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	st := pageState[kbSState](s, "kbS")
	T := i18n.T
	sStack(c, swCardGap, func() {
		// Header: Reset All, right-aligned.
		ui.Row(c).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			b := kbSOutlineIconButton(c.Key("kbS-reset-all"), p, siKbRotateCcw, T("settings.keybindings.resetAll", "Reset All"))
			if b.Clicked() && !st.confirming {
				a.kbSConfirmResetAll(st)
			}
		})
		sCard(c, p, func() {
			sH3(c, p, T("settings.keybindings.shortcuts", "Shortcuts"), 13)
			sStack(c, 13, func() {
				for _, k := range kbSConfigs {
					a.kbSRow(c.Key("kbS-"+k.id), p, st, k)
				}
			})
		})
		kbSTips(c, p)
	})
	hold := s.selState(kbSRecHold)
	hold.open = st.recording != ""
}

// kbSConfirmResetAll is handleResetAll's confirm(), as a native message
// box; on OK every binding goes back to its default.
func (a *App) kbSConfirmResetAll(st *kbSState) {
	st.confirming = true
	parent := a.sw.win
	go func() {
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:        parent,
			Type:          mygo.MessageQuestion,
			Message:       i18n.T("settings.keybindings.resetKeybindingConfirm", "Reset all keybindings to default values?"),
			Buttons:       []string{i18n.T("common.ok", "OK"), i18n.T("common.cancel", "Cancel")},
			DefaultButton: 0,
			CancelButton:  1,
		})
		a.update(func() {
			st.confirming = false
			if err != nil || r.Button != 0 {
				return
			}
			kb := map[string]any{}
			for _, k := range kbSConfigs {
				kb[k.id] = k.def()
			}
			a.sw.set("keybindings", kb)
		})
	}()
}

type kbSFieldKey struct{}

// kbSRow is one shortcut: its name and description on the left; the
// read-only field, Clear (when set) and Reset on the right.
func (a *App) kbSRow(c *ui.Context, p *theme.Palette, st *kbSState, k kbSConfig) {
	s := &a.sw
	T := i18n.T
	label, desc := k.name()
	value := s.str("keybindings." + k.id)
	recording := st.recording == k.id
	ui.Row(c).Padding(13).Radius(swCardRadius).Border(1, p.Border).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, label).FontSize(13).FontWeight(500).LineHeight(czDenLH()).TextColor(p.Foreground)
			ui.Text(c, desc).FontSize(textSm).LineHeight(lhSm).TextColor(p.MutedForeground)
		})
		ui.Row(c).Gap(6.5).AlignItems(ui.Center).Shrink(0).Children(func() {
			shown := value
			fg := p.Foreground
			switch {
			case recording:
				shown = T("settings.keybindings.pressKeys", "Press keys...")
			case value == "":
				shown = T("settings.keybindings.none", "None")
				fg = p.MutedForeground
			}
			f := ui.Box(c.Key("field")).Size(104, swControlH).Padding(0, 9.75).Radius(swCardRadius).Clip().
				Justify(ui.Center).AlignItems(ui.Center).Focusable().Label(label).Value(shown).Cursor(ui.CursorPointer).
				Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05))
			border := p.Input
			if p.Dark {
				f.Background(p.Input.Alpha(0.3))
			}
			if recording {
				border = ui.Hex("#3b82f6") // border-blue-500
				if p.Dark {
					f.Background(ui.RGBA(30, 58, 138, 0.3)) // dark:bg-blue-900/30
				} else {
					f.Background(ui.Hex("#eff6ff")) // bg-blue-50
				}
			}
			focused := f.Focused()
			if focused {
				// focus-visible:border-ring ring-[3px] ring-ring/50.
				border = p.Ring
				f.InsetShadow(0, 0, 0, 3, p.Ring.Alpha(0.5))
			}
			f.Border(1, border).Transition(colorFade(hoverDuration))
			if f.Clicked() && !recording {
				st.recording, st.focusSeen = k.id, false
			}
			if recording && st.focusSeen && !focused {
				// onBlur: the focus went elsewhere.
				st.recording, recording = "", false
			}
			if recording {
				if focused {
					st.focusSeen = true
				}
				f.Focus()
				// Escape cancels; the field takes it ahead of the window's
				// Escape (close Settings) and Cmd+S (save), which it records.
				if f.Shortcut(0, ui.KeyEscape) {
					st.recording = ""
				}
				if f.Shortcut(ui.Cmd, ui.KeyS) {
					a.kbSSet(k.id, kbSFormat(ui.Cmd, ui.KeyS))
					st.recording = ""
				}
				f.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind != ui.InputKeyDown || st.recording != k.id {
						return ev.Kind == ui.InputText && st.recording == k.id
					}
					switch ev.Key {
					case ui.KeyUnknown:
						return true // a modifier alone
					case ui.KeyEscape:
						st.recording = ""
						return true
					case ui.KeyBackspace, ui.KeyDelete:
						a.kbSSet(k.id, "")
						st.recording = ""
						return true
					}
					v := kbSFormat(ev.Mods, ev.Key)
					if v == "" {
						return true
					}
					a.kbSSet(k.id, v)
					st.recording = ""
					return true
				})
			}
			f.Children(func() {
				ui.Text(c, shown).FontSize(textSm).LineHeight(lhSm).TextColor(fg).NoWrap()
			})
			if value != "" {
				if kbSGhostIcon(c.Key("clear"), p, siKbX, T("settings.keybindings.clear", "Clear shortcut")).Clicked() {
					a.kbSSet(k.id, "")
				}
			}
			if kbSGhostIcon(c.Key("reset"), p, siKbRotateCcw, T("settings.keybindings.resetToDefault", "Reset to default")).Clicked() {
				a.kbSSet(k.id, k.def())
			}
		})
	})
}

// kbSSet is handleKeybindingUpdate: settings.keybindings[id] = v in the
// window's copy; quick chat's global shortcut is re-registered at once.
func (a *App) kbSSet(id, v string) {
	if id == "quickChat" {
		a.a2QuickChatLive(v) // a2_shortcuts.go
	}
	kb := map[string]any{}
	if cur, ok := a.sw.get("keybindings").(map[string]any); ok {
		for k, x := range cur {
			kb[k] = x
		}
	}
	kb[id] = v
	a.sw.set("keybindings", kb)
}

// kbSGhostIcon is Button variant="ghost" size="sm" around a 13px icon,
// text-muted-foreground hover:text-foreground: 29.9×26.
func kbSGhostIcon(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c).Size(29.9, 26).Radius(swCardRadius).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label)
	fg := p.MutedForeground
	if b.Hovered() {
		fg = p.Foreground
		if p.Dark {
			b.Background(p.Accent.Alpha(0.5))
		} else {
			b.Background(p.Accent)
		}
	}
	fg = fadeColor(b, fgKey{}, fg, hoverDuration)
	b.Transition(colorFade(hoverDuration))
	return b.Children(func() { ui.Icon(c, icon).Size(13, 13).TextColor(fg) })
}

// kbSOutlineIconButton is Button variant="outline" size="sm" with a
// leading 13px icon (mr-2) and its text: Reset All.
func kbSOutlineIconButton(c *ui.Context, p *theme.Palette, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c).Height(26).Padding(0, 9.75).Radius(swCardRadius).AlignItems(ui.Center).Label(label)
	outlineSurface(b, p)
	if !p.Dark && !b.Hovered() {
		b.Background(ui.Color{})
	}
	return b.Children(func() {
		ui.Icon(c, icon).Size(13, 13).TextColor(p.Foreground).Margin(0, 6.5, 0, 0)
		ui.Text(c, label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(p.Foreground).NoWrap()
	})
}

// kbSTips is the blue Tips card.
func kbSTips(c *ui.Context, p *theme.Palette) {
	T := i18n.T
	border, bg, title, text := ui.Hex("#bfdbfe"), ui.Hex("#eff6ff").Alpha(0.9), ui.Hex("#1c398e"), ui.Hex("#193cb8")
	if p.Dark {
		border, bg, title, text = ui.RGBA(81, 162, 255, 0.4), ui.RGBA(43, 127, 255, 0.15), ui.Hex("#dbeafe"), ui.Hex("#dbeafe").Alpha(0.8)
	}
	ui.Column(c).Padding(swCardPad).Gap(swCardGap).Radius(swCardRadius).Border(1, border).Background(bg).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 1, 2, -1, ui.RGBA(0, 0, 0, 0.1)).Children(func() {
		ui.Text(c, T("settings.keybindings.tips.title", "Tips")).FontSize(13).FontWeight(500).LineHeight(czDenLH()).TextColor(title).Margin(0, 0, 6.5, 0)
		ui.Column(c).Gap(3.25).Children(func() {
			for _, k := range [][2]string{
				{"clickField", "Click on a keybinding field and press the desired key combination"},
				{"useModifiers", "Use Cmd (⌘) on macOS or Ctrl on Windows/Linux for system shortcuts"},
				{"escapeToCancel", "Press Escape while recording to cancel"},
				{"backspaceToClear", "Press Backspace or Delete while recording to clear the shortcut"},
				{"systemShortcuts", "Some system shortcuts may not be available or may be overridden"},
			} {
				ui.Text(c, "• "+T("settings.keybindings.tips."+k[0], k[1])).FontSize(textSm).LineHeight(lhSm).TextColor(text)
			}
		})
	})
}

// kbSKeyNames is event.key for each key, as handleKeyDown records it
// (single characters upper-cased).
var kbSKeyNames = map[ui.Key]string{
	ui.KeyEnter: "Enter", ui.KeyTab: "Tab", ui.KeySpace: "Space", ui.KeyInsert: "Insert",
	ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
	ui.KeyLeft: "ArrowLeft", ui.KeyRight: "ArrowRight", ui.KeyUp: "ArrowUp", ui.KeyDown: "ArrowDown",
	ui.KeyF1: "F1", ui.KeyF2: "F2", ui.KeyF3: "F3", ui.KeyF4: "F4", ui.KeyF5: "F5", ui.KeyF6: "F6",
	ui.KeyF7: "F7", ui.KeyF8: "F8", ui.KeyF9: "F9", ui.KeyF10: "F10", ui.KeyF11: "F11", ui.KeyF12: "F12",
	ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",", ui.KeyPeriod: ".", ui.KeySlash: "/",
	ui.KeySemicolon: ";", ui.KeyQuote: "'", ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]",
	ui.KeyBackslash: "\\", ui.KeyBackquote: "`", ui.KeyEscape: "Escape", ui.KeyBackspace: "Backspace",
	ui.KeyDelete: "Delete", ui.KeyContextMenu: "ContextMenu",
}

func init() {
	for i := 0; i < 10; i++ {
		kbSKeyNames[ui.Key0+ui.Key(i)] = string(rune('0' + i))
	}
	for i := 0; i < 26; i++ {
		kbSKeyNames[ui.KeyA+ui.Key(i)] = string(rune('A' + i))
	}
}

// kbSFormat is handleKeyDown's string: Cmd, Ctrl, Alt, Shift, then the
// key, joined by "+". Unlike event.key, a shifted character keeps its
// unshifted name (Shift+1, not Shift+!).
func kbSFormat(mods ui.Modifiers, key ui.Key) string {
	name, ok := kbSKeyNames[key]
	if !ok {
		return ""
	}
	var parts []string
	if mods&ui.Super != 0 {
		parts = append(parts, "Cmd")
	}
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	return strings.Join(append(parts, name), "+")
}

// kbSParse reads a binding back into modifiers and a key.
func kbSParse(v string) (ui.Modifiers, ui.Key, bool) {
	if v == "" {
		return 0, 0, false
	}
	parts := strings.Split(v, "+")
	if strings.HasSuffix(v, "++") { // the "+" key itself
		parts = append(parts[:len(parts)-2], "+")
	}
	var mods ui.Modifiers
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "Cmd", "Meta", "Command", "Super":
			mods |= ui.Super
		case "Ctrl", "Control":
			mods |= ui.Ctrl
		case "Alt", "Option":
			mods |= ui.Alt
		case "Shift":
			mods |= ui.Shift
		default:
			return 0, 0, false
		}
	}
	last := parts[len(parts)-1]
	if len([]rune(last)) == 1 {
		last = strings.ToUpper(last)
	}
	for k, n := range kbSKeyNames {
		if n == last {
			return mods, k, true
		}
	}
	return 0, 0, false
}

// kbSShortcut is c.Shortcut for the main window's configurable shortcut
// id: settings.keybindings[id] when set, the built-in mods+key when the
// setting is missing, and nothing when it was cleared ("") or does not
// parse.
func (a *App) kbSShortcut(c *ui.Context, id string, mods ui.Modifiers, key ui.Key) bool {
	if kb, ok := a.settingAt("keybindings").(map[string]any); ok {
		if v, ok := kb[id].(string); ok {
			m, k, ok := kbSParse(v)
			if !ok {
				return false
			}
			mods, key = m, k
		}
	}
	return c.Shortcut(mods, key)
}
