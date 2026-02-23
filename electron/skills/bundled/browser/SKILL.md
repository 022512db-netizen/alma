---
name: browser
description: Open a browser to interact with web pages. When Chrome Relay is connected, uses your real Chrome browser with existing sessions and logins. Otherwise opens a built-in browser window.
allowed-tools:
  - BrowserOpen
  - BrowserClick
  - BrowserType
  - BrowserScreenshot
  - BrowserRead
  - BrowserReadDom
  - BrowserBack
  - BrowserForward
  - BrowserReload
  - BrowserEval
  - BrowserClose
  - ChromeRelayListTabs
  - ChromeRelayNavigate
  - ChromeRelayClick
  - ChromeRelayType
  - ChromeRelayScreenshot
  - ChromeRelayRead
  - ChromeRelayReadDom
  - ChromeRelayEval
  - ChromeRelayScroll
  - ChromeRelayBack
  - ChromeRelayForward
---

# Browser Skill

Interact with web pages in real-time. There are two modes:

## Chrome Relay (Preferred)

If Chrome Relay is connected (check if `ChromeRelayListTabs` is available and returns results), **always prefer Chrome Relay tools**. They control the user's real Chrome browser with existing sessions, cookies, and logins — no need to log in again.

### Chrome Relay Tools

| Tool | Purpose |
|------|---------|
| `ChromeRelayListTabs` | List all open tabs in user's Chrome |
| `ChromeRelayNavigate` | Navigate a tab to a URL (or create new tab) |
| `ChromeRelayClick` | Click element by CSS selector |
| `ChromeRelayType` | Type text into input fields, optionally press Enter |
| `ChromeRelayScreenshot` | Take a screenshot of a tab |
| `ChromeRelayRead` | Get page content as clean markdown (preferred for reading text) |
| `ChromeRelayReadDom` | List interactive elements with CSS selector hints |
| `ChromeRelayEval` | Execute JavaScript in page context |
| `ChromeRelayScroll` | Scroll up or down |
| `ChromeRelayBack` | Go back in history |
| `ChromeRelayForward` | Go forward in history |

### Chrome Relay Workflow

1. **List tabs**: Use `ChromeRelayListTabs` to see what's open
2. **Navigate**: Use `ChromeRelayNavigate` with a tabId (or omit to create new tab)
3. **Discover**: Use `ChromeRelayReadDom` to find interactive elements with CSS selectors
4. **Read**: Use `ChromeRelayRead` to extract text content as markdown
5. **Interact**: Use `ChromeRelayClick`, `ChromeRelayType`, `ChromeRelayEval`
6. **Verify**: Use `ChromeRelayScreenshot` to verify your actions worked

## Built-in Browser (Fallback)

If Chrome Relay is NOT connected, use the built-in browser tools. This opens a separate browser window without the user's sessions.

### Built-in Browser Tools

| Tool | Purpose |
|------|---------|
| `BrowserOpen` | Open browser & navigate to URL (creates window if needed) |
| `BrowserClick` | Click element by CSS selector |
| `BrowserType` | Type text into input fields, optionally press Enter |
| `BrowserScreenshot` | Take a screenshot to see the current page |
| `BrowserRead` | Get page content as markdown (article extraction) |
| `BrowserReadDom` | List all interactive elements with CSS selectors |
| `BrowserBack` | Go back in browser history |
| `BrowserForward` | Go forward in browser history |
| `BrowserReload` | Reload the current page |
| `BrowserEval` | Execute JavaScript in the page context |
| `BrowserClose` | Close browser window |

### Built-in Browser Workflow

1. **Open**: Use `BrowserOpen` with a URL
2. **See**: Use `BrowserScreenshot` to see the page
3. **Discover**: Use `BrowserReadDom` to find interactive elements
4. **Read**: Use `BrowserRead` to get page content as markdown
5. **Interact**: Use `BrowserClick`, `BrowserType`, `BrowserEval`
6. **Navigate**: Use `BrowserBack`, `BrowserForward`, `BrowserReload`
7. **Verify**: Take another screenshot to verify
8. **Close**: Use `BrowserClose` when done

## When to Use This vs WebFetch/WebSearch

- **Use Browser/ChromeRelay** when you need to: fill forms, click buttons, navigate multi-step flows, log in, interact with web apps
- **Use WebFetch** when you just need to read a page's content (faster, no browser needed)
- **Use WebSearch** when you just need to search the web

## Finding Elements

To click or type, you need CSS selectors. Strategies:
- **Use ReadDom** (`ChromeRelayReadDom` or `BrowserReadDom`) — returns all interactive elements with CSS selector hints. This is the fastest way to discover what's on the page.
- Take a screenshot to visually understand the page layout
- Common selectors: `input[name="email"]`, `button[type="submit"]`, `a[href*="login"]`, `#search-input`, `.submit-btn`

## Tips

- **Prefer Chrome Relay** when available — it uses the user's real Chrome with all their logins
- For reading text content, prefer `ChromeRelayRead`/`BrowserRead` over screenshots
- Always take a **screenshot** after important interactions to verify they worked
- For Chrome Relay, use `ChromeRelayListTabs` first to find existing tabs before creating new ones
- For the built-in browser, **always close** when done to free resources
