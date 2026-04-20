---
name: computer-use
description: macOS desktop automation — click, right-click, type, key combos, scroll, drag, and screenshot other apps (Notes, Music, Notion, Slack, 网易云音乐…). Works on apps with rich AX trees AND on apps that expose no AX (Qt, custom-drawn, AX-disabled) by falling back to pixel-coordinate CGEvent dispatch. Use when the user asks Alma to interact with a native Mac app. Not for web pages (use the `browser` skill for those).
allowed-tools:
  - Bash
  - Read
---

# Computer Use Skill (macOS)

Drives native macOS apps through two complementary paths:

1. **Accessibility API** (`AXUIElementPerformAction`) — when the app exposes a
   usable AX tree, we act on structured element refs. Tight token budget, no
   cursor movement, no focus steal.
2. **CGEvent physical dispatch** (mouse/keyboard at screen coordinates, routed
   via `CGEventPostToPid`) — when AX is empty/sparse, or you need a
   double-click, right-click, drag, or modifier key combo. Posted to the
   target pid so events land without requiring the window to become frontmost.

The Swift helper picks the right path for each action automatically. You can
override with `--strategy=physical|ax|auto`.

## Core workflow

Always start each turn with **`get_app_state`**. It returns the AX tree AND a
window screenshot in one round trip — refs for AX-reachable elements, plus a
visual anchor for pixel coordinates when AX is incomplete.

```bash
# 1. Discover an app. list_apps surfaces running AND recently-used apps.
alma cu list_apps

# 2. State (screenshot + AX tree). Call at the start of every assistant turn.
alma cu get_app_state com.apple.Music

# 3. Act. Either by ref (from the AX tree) or by pixel (from the screenshot).
alma cu click e7                              # ref — physical click at element bounds
alma cu click --pixel 820 420 --pid 4521      # pixel fallback
alma cu perform_secondary_action e12          # right-click / context menu
alma cu press_key cmd+shift+n --pid 4521      # xdotool-style combo
alma cu type_text "hello" --pid 4521          # keystroke input
alma cu drag 100 200 400 500 --pid 4521       # click-drag

# 4. Re-snap after the UI changes.
alma cu get_app_state com.apple.Music
```

## Permission gate (required once)

First use triggers the system dialog for **Alma Computer Use** (a separate
signed helper, not "Alma").

```bash
alma cu doctor          # Check Accessibility + Screen Recording
alma cu grant           # Trigger AX permission dialog if not granted
```

Screenshots additionally need **Screen & System Audio Recording** permission.
Errors surface as structured codes (`ax_not_granted`, `sc_not_granted`).

## Commands (full reference)

### Discovery

```bash
alma cu status                            Helper bundle path + platform
alma cu doctor                            Perms + daemon health
alma cu grant                             Trigger AX permission dialog
alma cu list_apps [--days=14] [--json]    Running + recently-used (w/ usage frequency)
alma cu apps [--json]                     Running apps only (legacy)
alma cu windows <bundle|pid>              AX windows of an app
```

### State (call once per turn)

```bash
alma cu get_app_state <bundle|pid> [--window=ID] [--depth=N] [--all]
                                          [--no-shot] [--shot-out=PATH] [--shot-max-width=N]
    AX tree + window screenshot in one shot. Elements list may be empty on
    apps with locked-down AX (网易云音乐, some games); the screenshot is
    still captured so you can point at pixel coordinates.

alma cu snap <bundle|pid> [--window=ID] [--depth=N] [--all]
    AX-tree-only (legacy — prefer get_app_state).
```

### Actions

```bash
alma cu click <ref> [--strategy=auto|physical|ax] [--button=left|right|middle] [--clicks=N]
    Click an element by ref. Strategy auto = CGEvent physical click if bounds
    are known, else AXPress. Double-click via --clicks=2.

alma cu click --pixel <x> <y> [--pid=N] [--button=...] [--clicks=N]
    Click at absolute screen coordinates. Use when AX doesn't expose the
    target. Pass --pid to route events directly to that app.

alma cu perform_secondary_action <ref>
alma cu perform_secondary_action --pixel <x> <y> [--pid=N]
    Right-click / context menu. Tries AXShowMenu first, falls back to
    CGEvent right-click at bounds.

alma cu drag <x1> <y1> <x2> <y2> [--pid=N] [--button=...]
    Mouse drag from one screen point to another (CGEvent only — AX has no
    drag action).

alma cu type <ref> <text> [--append]
    AX-scoped text replacement (set AXValue). Instant, no per-character
    keystrokes. Good for form fields, bad for apps that only listen on
    keystroke events.

alma cu type_text <text> [--pid=N]
    CGEvent keystroke typing. Works everywhere a human keyboard would,
    including non-US layouts and emoji. Target must have keyboard focus —
    click it first.

alma cu press <ref> <key>
    AX-scoped key action. key ∈ Enter | Escape | Space | Increment |
    Decrement | ShowMenu.

alma cu press_key <combo> [--pid=N]
    xdotool-style key combos via CGEvent. Examples:
        cmd+s            cmd+shift+t        ctrl+Left
        Return           Escape             Space
        F1 .. F12        cmd+opt+esc
    Modifiers: cmd|command|meta, ctrl|control, shift, opt|option|alt, fn.

alma cu set_value <ref> <value>
    Direct AXValue set. Good for sliders, steppers, combo boxes whose AX
    type accepts a non-string value.

alma cu scroll <ref> <up|down|left|right> [--pages=N]
    AX-based scroll. Falls back to no-op if the element isn't scrollable;
    re-snap the parent ScrollArea if so.
```

### Other

```bash
alma cu raise <bundle|pid> [--window=ID]    Raise window (doesn't activate app)
alma cu shot <bundle|pid> [--window=ID] [--out=PATH] [--max-width=N]
alma cu lens <on|off|toggle>                Virtual-cursor overlay visibility
alma cu shutdown                            Stop the helper daemon
```

Action flags shared across click / type / press / scroll / drag:
- `--no-cursor` hides the lens for that one action.

## Common patterns

### 1. Play "Listen Now" in Music.app

```bash
alma cu get_app_state com.apple.Music
# Scan for "Listen Now" row in the sidebar:
alma cu click e4
# Re-snap; pick a featured playlist card:
alma cu get_app_state com.apple.Music
alma cu click e22 --clicks=2        # double-click to start playback
```

See `playbooks/AppleMusic.md` for the full cheat sheet.

### 2. Drive an app with zero AX tree (网易云音乐)

```bash
alma cu list_apps | grep -i netease         # find pid / bundle
alma cu get_app_state com.netease.163music  # elements will be empty; screenshot captured
# Open the screenshot and find the "今日推荐" button coordinates (say 180, 340)
alma cu click --pixel 180 340 --pid $(pgrep -i netease | head -1)
alma cu press_key space --pid $(pgrep -i netease | head -1)   # play/pause
```

### 3. Save a document with Cmd-S

```bash
alma cu press_key cmd+s --pid 4521
```

### 4. Capture a window to inspect before acting

```bash
alma cu shot com.apple.Notes --out=/tmp/notes.jpg --max-width=1024
# Then Read /tmp/notes.jpg to verify before acting.
```

## App-specific playbooks

The `playbooks/` directory has per-app hints distilled from Codex's plugin and
extended for Chinese apps. Read them when driving any of these:

- `AppleMusic.md` — Music.app (sidebar/search/playback idioms)
- `Spotify.md` — Spotify desktop (Electron; needs AXEnhancedUserInterface)
- `Notion.md` — Notion (Electron; block editor quirks)
- `Clock.md` — Clock (alarms / timers via AX only)
- `Numbers.md` — Numbers.app spreadsheet edits
- `NetEaseMusic.md` — 网易云音乐 (Qt, zero AX tree — pixel-only playbook)

Include the relevant file in your context when you start driving that app.

## Important behaviors and limits

- **Two dispatch paths.** AX for refs, CGEvent for pixels. Both routed
  through `CGEventPostToPid` when a pid is available — events go straight
  into the target app's queue, bypassing global focus steal.
- **Focus-steal suppression.** If the frontmost app changes as a side effect
  of a CGEvent, the helper re-activates the original app within ~10ms. The
  user's flow is preserved.
- **Refs are scoped to the last snapshot.** Re-run `get_app_state` on
  `ref_stale` or `element_not_found`.
- **Electron / Chromium apps.** The helper sets both
  `AXEnhancedUserInterface` and `AXManualAccessibility` on first
  snapshot — some apps respond only to one. First snap may look thin; a
  second snap usually fills the tree.
- **Apps with no AX tree** (网易云音乐, many Qt builds, some games):
  `get_app_state` will return `elements: []` but still include the screenshot
  and a CGWindowList-derived window frame. Use `click --pixel` and
  `press_key`.
- **Not supported:**
  - Pixel clicks on apps that filter synthetic events via
    `kCGEventSourceUserData` (rare). Use AppleScript / URL scheme in that
    case.
  - Privileged system UI (Touch ID prompts, some System Settings panes) —
    macOS blocks synthetic input there by design.
  - Windows and Linux — the helper returns `unsupported_platform`. Use
    `browser` on those platforms.

## Troubleshooting

| Symptom                              | Cause / Fix                                                                 |
|--------------------------------------|------------------------------------------------------------------------------|
| `helper_missing`                     | Run `pnpm build:computer-use` (dev) or reinstall Alma.                      |
| `ax_not_granted`                     | `alma cu grant`, then enable "Alma Computer Use" in Accessibility.          |
| `sc_not_granted` (on `shot`/`get_app_state`) | Enable "Alma Computer Use" in Screen & System Audio Recording.       |
| `app_not_found`                      | App isn't running. Launch first (`open -b com.apple.Notes`).                |
| `ref_stale` / `element_not_found`    | Re-run `alma cu get_app_state <app>`.                                        |
| `action_unsupported`                 | Element has no AXPress. `--strategy=physical` will route through CGEvent at the element's bounds. |
| Element snap looks empty on Slack / VS Code / Electron | Re-run `get_app_state` once; `AXEnhancedUserInterface` takes a snap to take effect. |
| CGEvent clicks land but the app ignores them | Some apps require frontmost activation — `raise` the window first. |
