---
name: browser
description: Browser automation for AI agents. Use when the user needs to interact with websites or test/verify a web app — navigating, filling forms, clicking buttons, extracting data, taking screenshots, responsive/mobile testing, or automating any browser task. In-App Browser (iab) drives Alma's artifact Preview panel for localhost/local-app testing the user can watch; PinchTab for fresh public-web automation; Chrome Relay for the user's existing browser tabs.
allowed-tools:
  - Bash
  - Read
---

# Browser Skill

Three engines, pick the right one:

| Engine | When to Use | How |
|--------|-------------|-----|
| **In-App Browser (iab)** | Driving the browser in Alma's artifact **Preview** panel — localhost/private-LAN apps, generated HTML, side-by-side preview, or whenever the user explicitly asks for the sidebar browser. The user sees exactly what you drive. | `alma iab` CLI |
| **PinchTab** | Fresh automation, scraping, form filling, stealth browsing, any task on the public web that doesn't need the user's existing login | `pinchtab` CLI |
| **Chrome Relay** | Reading/interacting with tabs the user already has open, using their existing cookies/logins | `alma browser` CLI |

**Default for "test/check/verify my app", "open localhost:XXXX", a private-LAN URL, or an explicit request to use the sidebar browser:** use the In-App Browser. It IS the Preview panel the user is looking at, so navigating and clicking there shows them the interaction live. Prefer it over PinchTab/Chrome Relay whenever the target is a local/private URL (`localhost`, `127.0.0.1`, `::1`, `file://`, RFC1918 addresses such as `192.168.x.x`/`10.x.x.x`) or the current Preview tab.

## In-App Browser (iab — Preview panel)

The in-app browser is the Electron `<webview>` in Alma's artifact Preview panel, driven directly via the Chrome DevTools Protocol. The user can watch (and take over) the same page. There is normally one Preview panel open; if more than one, pass `--workspace <id>` (get ids from `alma iab status`).

The Preview panel must be open and showing a page (Start a preview server or enter a URL). If `alma iab status` lists nothing, ask the user to open the Preview panel, or navigate it with `alma iab goto <url>`.

### Core workflow: Navigate → inspect → interact → re-check

```bash
alma iab status                       # Is an in-app browser open? what URL?
alma iab goto http://localhost:3000   # Navigate the Preview panel
alma iab read-dom                     # Snapshot interactive elements (role/name/box)
alma iab read                         # Visible text (url/title/text)
alma iab screenshot                   # Save viewport PNG to OS temp, print its path
```

Prefer `read-dom` and `read`; they are compact and work with text-only models. Take a screenshot only when visual layout or canvas content is necessary. The command saves a real PNG to the OS temporary directory by default. **Never redirect screenshot Base64 into the project and never create `.b64` screenshot files.** Use `--out <path>` only when the user explicitly needs a saved artifact; `--base64` is an advanced interoperability escape hatch and must not be used in an agent turn.

Only pass the resulting PNG to `Read` when the active model supports image input or Alma has a configured vision fallback. If image understanding is unavailable, do not screenshot/retry in a loop: continue through DOM/text inspection and state the visual limitation plainly. A navigation timeout or unreachable private host is a terminal observation for that attempt—report it instead of repeatedly reopening, screenshotting, or guessing what the page shows.

### Interact — prefer the Playwright-facade locators

`alma iab locator '<json>'` runs a Playwright-style locator chain + a terminal action against the real DOM. Shape: `{ "steps": [ {"m":"<locator>","args":[...]} ... ], "action": {"m":"<action>","args":[...]} }`.

Locators: `locator(css)`, `getByRole(role,{name,exact})`, `getByText(text,{exact})`, `getByLabel`, `getByPlaceholder`, `getByTestId`, plus refiners `first`, `last`, `nth(i)`, `filter({hasText})`, `visible`.
Actions: `click`, `dblclick`, `fill(text)`, `type(text)`, `press(key)`, `check`, `uncheck`, `selectOption(value)`, `textContent`, `innerText`, `getAttribute(name)`, `count`, `isVisible`, `isEnabled`, `boundingBox`, `waitFor({state,timeoutMs})`.

```bash
# Click the "Sign in" button
alma iab locator '{"steps":[{"m":"getByRole","args":["button",{"name":"Sign in"}]}],"action":{"m":"click"}}'

# Fill the email field by label, then submit
alma iab locator '{"steps":[{"m":"getByLabel","args":["Email"]}],"action":{"m":"fill","args":["a@b.com"]}}'
alma iab locator '{"steps":[{"m":"getByRole","args":["textbox",{"name":"Email"}]}],"action":{"m":"press","args":["Enter"]}}'

# Wait for a result, then read its text
alma iab locator '{"steps":[{"m":"getByText","args":["Welcome"]}],"action":{"m":"waitFor","args":[{"state":"visible","timeoutMs":8000}]}}'
alma iab locator '{"steps":[{"m":"locator","args":[".toast"]},{"m":"first"}],"action":{"m":"textContent"}}'
```

Quick convenience commands (CSS selector) when a full locator is overkill:

```bash
alma iab click "#submit"
alma iab type "input[name=q]" "hello" --enter
alma iab eval "document.title"
alma iab scroll down 600
```

### Responsive / mobile emulation

```bash
alma iab viewport 390 844 --mobile     # iPhone-ish: device metrics + touch
alma iab viewport 768 1024             # tablet (no touch)
alma iab viewport reset                # back to normal 1280x720
```

### Verify-after-change loop

When the user changes code for a local app without hot reload, reload before verifying:

```bash
alma iab reload
alma iab read-dom        # or screenshot — confirm the change rendered
```

### Files: upload, download, export

```bash
# Upload — set a file input's files directly (no OS file dialog)
alma iab upload 'input[type=file]' /abs/path/photo.png            # one or many files
alma iab upload '#avatar' /abs/a.png /abs/b.png

# Download a URL using the page's own (logged-in) cookies
alma iab download https://example.com/report.csv --out ~/Downloads/report.csv
alma iab download-media 'video'                                   # download an element's media (img/video/audio/a[href])

# Export the current page to a file
alma iab export pdf --out ~/Downloads/page.pdf                    # pdf | html | mhtml | md
alma iab export md                                                # -> ~/Downloads/<title>.md

# Export a Google Workspace doc (must be on a docs.google.com tab, logged in)
alma iab export-gsuite pdf                                        # docs: pdf|docx|odt|rtf|txt|html|epub|md
alma iab export-gsuite xlsx                                       # sheets: xlsx|ods|csv|tsv|pdf ; slides: pptx|odp|pdf|txt
```

Upload uses `DOM.setFileInputFiles`, so it works even when clicking the input would pop a native OS dialog we can't drive. File paths must be absolute.

### Background fetch (logged-in) — read pages without touching the Preview panel

`alma iab fetch` loads URLs in hidden windows on the **same logged-in session** as the Preview browser (so it carries cookies imported via the profile picker), extracts title + visible text, and prints JSON. Great for pulling several pages behind a login without disturbing what the user sees.

```bash
alma iab fetch https://app.example.com/orders https://app.example.com/invoices
alma iab fetch https://example.com/article --html            # include raw HTML too
```

### JavaScript dialogs (alert / confirm / prompt / beforeunload)

By default a page's `alert()`/`confirm()`/`prompt()` are not automatically answered. Arm dialog handling before an action that triggers one:

```bash
alma iab dialog watch --auto accept       # auto-accept every dialog (or --auto dismiss)
alma iab dialog watch                      # capture but hold each dialog for manual handling
alma iab dialog get                        # inspect the pending dialog {type,message,defaultPrompt}
alma iab dialog accept "prompt answer"     # accept (optionally supply prompt text)
alma iab dialog dismiss                    # cancel
alma iab dialog stop                       # stop capturing (dialogs behave natively again)
```

While watching without `--auto`, an unhandled dialog blocks the page until you `accept`/`dismiss` it.

### Clipboard

```bash
alma iab clipboard read                    # {text, hasImage, image_base64?}
alma iab clipboard write "text to paste"
```

### Coordinate (CUA) + dom_cua input — when CSS/locators aren't enough

Pixel-precise input via CDP, plus a node-id modality that clicks the center of a snapshotted element. Coordinates are viewport CSS pixels (match a `screenshot`).

```bash
# CUA: raw coordinate mouse/keyboard
alma iab cua click 320 210
alma iab cua double-click 320 210
alma iab cua move 100 100
alma iab cua scroll 400 300 0 600           # x y deltaX deltaY
alma iab cua type "hello"                    # types at the current focus
alma iab cua keypress Enter
alma iab cua keypress Control+c              # modifiers: control/ctrl/alt/shift/meta/cmd

# dom_cua: snapshot refs, then act by ref (clicks the element's box center)
alma iab get-visible-dom                     # -> [{ref:"e1", role, name, box:{x,y,w,h}}, ...]
alma iab dom-click e5
alma iab dom-type e3 "user@example.com"
```

Prefer the Playwright-facade locators for normal DOM work; reach for `cua`/`dom_cua` for canvas apps, drag interactions, or elements the locator engine can't target.

### Reuse a browser login (profiles) + browsing history

The Preview browser runs in a persistent session you can pre-load with a real browser's cookies (also available as a key button in the Preview toolbar). List profiles and read history:

```bash
alma iab profiles                            # Chrome/Edge/Brave/Arc… profiles on disk
alma iab history --limit 50                   # recent history from the default profile
alma iab history --source chrome --query github
```

Importing a profile's cookies is done from the Preview toolbar's key button (macOS asks for Keychain access once). After importing, `alma iab reload` so logins take effect.

### Picture-in-Picture — float the preview on top

Pop the in-app browser into a small always-on-top window (visible across Spaces and over full-screen apps) so the user can watch you drive the page while working in another app — no switching back to Alma. Same idea as Codex's Computer Use "Picture in Picture".

```bash
alma iab pip show       # float an always-on-top mirror of the preview
alma iab pip hide
alma iab pip toggle
alma iab pip status
```

Also toggleable from the Preview toolbar (the picture-in-picture button). The mirror is view-only (it reflects navigations/clicks you drive via the other iab commands). It keeps updating even when Alma is in the background.

### Raw CDP (escape hatch)

```bash
alma iab cdp Page.getLayoutMetrics
alma iab cdp Emulation.setEmulatedMedia '{"media":"screen","features":[{"name":"prefers-color-scheme","value":"dark"}]}'
```

### Safety

The In-App Browser drives real pages, so follow the same confirmation rules as any browser action: confirm before submitting forms with external side effects, purchases, deletions, sending messages, or transmitting sensitive data. Local dev pages and read-only navigation do not need confirmation.

## PinchTab (Primary Engine)

PinchTab is a standalone HTTP server that controls Chrome via accessibility tree refs. 12MB Go binary, zero dependencies, token-efficient.

### Installation

```bash
# macOS / Linux
curl -fsSL https://pinchtab.com/install.sh | bash

# Or via npm
npm install -g pinchtab
```

### Setup

PinchTab server must be running. Start it in the background if needed:

```bash
# Check if already running, install if missing
which pinchtab || curl -fsSL https://pinchtab.com/install.sh | bash
curl -s http://localhost:9867/health 2>/dev/null || pinchtab &
```

### Core Workflow

Every PinchTab automation follows: Navigate → Snapshot → Interact → Re-snapshot

```bash
# 1. Navigate
pinchtab nav https://example.com

# 2. Get interactive elements (refs like e1, e2...)
pinchtab snap -i -c

# 3. Interact using refs
pinchtab click e5
pinchtab fill e3 "user@example.com"
pinchtab press e7 Enter

# 4. Re-snapshot after any page change
pinchtab snap -i
```

### Essential Commands

```bash
# Navigation
pinchtab nav <url>                    # Navigate to URL
pinchtab nav <url> --new              # Open in new tab

# Snapshot (get element refs)
pinchtab snap -i                      # Interactive elements only (recommended)
pinchtab snap -i -c                   # Include cursor-interactive elements
pinchtab snap                         # Full accessibility tree

# Interaction (use refs from snap)
pinchtab click e1                     # Click element
pinchtab fill e2 "text"               # Clear field and type
pinchtab type e2 "text"               # Type without clearing
pinchtab press e1 Enter               # Press key
pinchtab select e3 "option"           # Select dropdown option

# Text extraction (token-efficient ~800 tokens/page)
pinchtab text                         # Extract readable text

# Screenshots
pinchtab screenshot                   # Take screenshot (JPEG)
pinchtab screenshot --full            # Full page screenshot

# JavaScript
pinchtab eval 'document.title'        # Run JS in page context

# Tab management
pinchtab tabs                         # List tabs
pinchtab tab close <tabId>            # Close tab

# Multi-instance (parallel browsing)
pinchtab instances                    # List instances
pinchtab instances create --profile=work  # Create isolated instance
```

### Ref Lifecycle

Refs (e1, e2...) are invalidated when the page changes. ALWAYS re-snapshot after:
- Clicking links/buttons that navigate
- Form submissions
- Dynamic content loading (modals, dropdowns)

```bash
pinchtab click e5              # Navigates to new page
pinchtab snap -i               # MUST re-snapshot
pinchtab click e1              # Now use new refs
```

### Profile Persistence (Login Once, Reuse)

```bash
# Start with a named profile — cookies/sessions persist
pinchtab --profile myapp nav https://app.example.com/login
pinchtab snap -i
pinchtab fill e1 "user@example.com"
pinchtab fill e2 "password123"
pinchtab click e3

# Next time, the profile remembers the login
pinchtab --profile myapp nav https://app.example.com/dashboard
```

### Stealth Mode

PinchTab patches navigator.webdriver, spoofs UA, hides automation flags:

```bash
# Stealth is on by default, check status
pinchtab stealth-status
```

### Batch Actions

```bash
# Multiple actions in one call
pinchtab action --batch '[{"kind":"fill","ref":"e1","value":"user@example.com"},{"kind":"fill","ref":"e2","value":"pass123"},{"kind":"click","ref":"e3"}]'
```

## Chrome Relay (Fallback — User's Real Browser)

Use when you need the user's existing Chrome tabs, cookies, and login sessions.

```bash
# Check connection
alma browser status

# List user's open tabs
alma browser tabs

# Read content from an existing tab
alma browser read <tabId>

# Interact with existing tabs
alma browser click <tabId> <cssSelector>
alma browser type <tabId> <cssSelector> "text" [--enter]
alma browser eval <tabId> "javascript code"
alma browser screenshot [tabId]
alma browser read-dom <tabId>          # List interactive elements
alma browser scroll <tabId> <up|down> [amount]
alma browser goto <tabId> <url>
alma browser open [url]                # New tab
alma browser back <tabId>
alma browser forward <tabId>
```

## Decision Guide

- Need to scrape/automate a site from scratch? → PinchTab
- Need stealth to avoid bot detection? → PinchTab
- Need to read what the user is currently looking at? → Chrome Relay
- Need the user's existing login session? → Chrome Relay (or PinchTab with saved profile if you've logged in before)
- Need parallel sessions? → PinchTab (multi-instance)
- Need token efficiency? → PinchTab (text extraction ~800 tokens vs screenshots ~10k tokens)
