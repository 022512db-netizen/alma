---
name: computer-use
description: macOS desktop automation — click, type, scroll, and screenshot other apps (Notes, Music, Notion, Slack…) without stealing the user's cursor or frontmost app. Use when the user asks Alma to interact with a native Mac app. AX-based; not for web pages (use the `browser` skill for those).
allowed-tools:
  - Bash
  - Read
---

# Computer Use Skill (macOS)

Drives native macOS apps through the **Accessibility API** (`AXUIElementPerformAction`).
Clicks and key presses are dispatched as AX actions, **never as synthetic HID events**, so:

- the user's mouse pointer does not move;
- the frontmost app does not change (keyboard focus stays with the user);
- the user can keep working while Alma acts in the background.

This skill is macOS only. For web pages, use the **browser** skill instead.

**Virtual cursor.** Before each click / type / scroll, a small animated lens
glides to the target element and pulses on action. It is a transparent,
click-through overlay window — it does not block the user and does not move
their real cursor. It exists purely so the user can see where Alma is
working. Pass `--no-cursor` on any action to suppress it, or run
`alma cu lens off` to disable globally for the session.

## Core workflow

Always follow: **snap → pick a ref → act → (maybe re-snap)**.

You do not operate on pixel coordinates. `snap` returns a list of elements with opaque refs (`e1`, `e2`, …) — pass those to `click`, `type`, `press`, `scroll`.

```bash
# 1. See what apps are running; pick a bundle id or PID.
alma cu apps

# 2. Snapshot the app's focused window (or all apps' windows with --window=ID).
alma cu snap com.apple.Notes

# 3. Act on elements by ref.
alma cu click e7
alma cu type e12 "Meeting notes"
alma cu press e15 Enter

# 4. When the UI changes (a dialog opens, a page navigates), re-snap.
alma cu snap com.apple.Notes
```

## Permission gate (required once)

First use shows a system dialog asking the user to trust **Alma Computer Use**
(not "Alma" itself — it is a separate signed helper).

```bash
# Check current status:
alma cu doctor

# If accessibility: NOT granted → trigger the dialog:
alma cu grant
# → instruct the user to open
#    System Settings → Privacy & Security → Accessibility
#    and enable "Alma Computer Use", then re-run doctor.
```

For `alma cu shot` the helper also needs **Screen & System Audio Recording**
permission (checked separately). If screenshots fail with `sc_not_granted`,
ask the user to enable it in the same Privacy & Security panel.

## Commands (full reference)

```bash
alma cu status                             Helper bundle path + platform
alma cu doctor                             Perms + daemon health
alma cu grant                              Trigger AX permission dialog

alma cu apps [--json]                      List running regular apps
alma cu windows <bundle|pid>               AX windows of an app (id, title, bounds, focused)

alma cu snap <bundle|pid> [--window=ID] [--depth=N] [--all] [--json]
    Snapshot the focused window (or the specified one) and return refs.
    --depth defaults to 6.  --all includes non-interactive elements
    (labels, containers); default is interactive-only for a tight token budget.

alma cu click <ref>                        AXPress (falls back to AXPick / AXConfirm)
alma cu type <ref> <text> [--append]       Set AXValue (default: replace)
alma cu press <ref> <key>                  key ∈ Enter | Escape | Space | Increment | Decrement | ShowMenu
alma cu scroll <ref> <up|down|left|right> [--pages=N]
alma cu raise <bundle|pid> [--window=ID]   Raise the window (does NOT activate the app)
alma cu shot <bundle|pid> [--window=ID] [--out=PATH] [--max-width=N]
    Capture a single window via ScreenCaptureKit. Writes a JPEG.
alma cu lens <on|off|toggle>               Virtual-cursor overlay visibility
alma cu shutdown                           Stop the helper daemon
```

Action flags shared by click / type / press / scroll:
- `--no-cursor` hides the lens for that one action (useful in tight loops).

## Common patterns

### 1. Create a note in Apple Notes

```bash
alma cu apps | grep -i notes          # find the bundle id: com.apple.Notes
alma cu snap com.apple.Notes          # refs for the window
# Scan the output for an "AXButton" titled "New Note" or similar:
alma cu click e4
alma cu snap com.apple.Notes          # re-snap; the new note's text area will be a new ref
alma cu type e9 "Meeting on 2026-04-19"
```

### 2. Start a track in Music.app

```bash
alma cu snap com.apple.Music
# find the play button ref, then:
alma cu click e3
```

### 3. Capture a window to show the user what you are looking at

```bash
alma cu shot com.apple.Notes --out=/tmp/alma-notes.jpg --max-width=1024
# Then Read /tmp/alma-notes.jpg to verify before acting.
```

## Important behaviors and limits

- **No cursor movement, no focus change.** AX actions are routed directly to
  the target element via the accessibility server; the user's cursor position
  and frontmost app are untouched.
- **`raise` ≠ `activate`.** `alma cu raise` brings a window to the top of its
  app's window list via `kAXRaiseAction`, but does not make that app frontmost.
  Do not try to "focus" an app to use it — just act on it in the background.
- **Refs are scoped to the last `snap`.** Refs become stale when the UI changes
  (dialog opens, list reorders, app switches view). On `ref_stale` or
  `element_not_found`, re-run `snap` and re-pick the ref.
- **Electron / Chromium apps** (Slack, Notion desktop, VS Code) hide most of
  their AX tree by default. The helper sets `AXEnhancedUserInterface` on
  first snapshot to expose it. This reverts when the daemon exits.
- **Not supported in v1**:
  - Global keyboard shortcuts (Cmd-S, Cmd-Tab, etc.) — AX has no direct action for modifier keys.
  - Drag and drop, multi-touch gestures.
  - Pixel-based clicks. Everything goes through the AX tree; if a control has
    no AX representation (bare Canvas, custom-drawn game UI), this skill cannot
    reach it. Use the `browser` skill for web, or ask the user to do it.
- **Windows and Linux**: not implemented — the skill returns
  `unsupported_platform`. Prefer the `browser` skill on those platforms.

## Troubleshooting

| Symptom                              | Cause / Fix                                                                 |
|--------------------------------------|------------------------------------------------------------------------------|
| `helper_missing`                     | Run `pnpm build:computer-use` (dev) or reinstall Alma (production).         |
| `ax_not_granted`                     | `alma cu grant`, then enable "Alma Computer Use" in Accessibility settings. |
| `sc_not_granted` (on `shot`)         | Enable "Alma Computer Use" in Screen & System Audio Recording settings.     |
| `app_not_found`                      | App is not running; launch it first (`open -b com.apple.Notes`).            |
| `ref_stale` / `element_not_found`    | Re-run `alma cu snap <app>`; refs are invalidated on every new snapshot.    |
| `action_unsupported`                 | The element does not expose AXPress. Snap its parent and look for the real button. |
| Element snap looks empty on Slack/VS Code | Re-run `snap` once — the first snap enables `AXEnhancedUserInterface` and the tree grows on the second snap. |
