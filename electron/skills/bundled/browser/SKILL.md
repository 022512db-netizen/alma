---
name: browser
description: Control the user's real Chrome browser with existing sessions, cookies, and logins via Chrome Relay. Use for form filling, clicking buttons, navigating multi-step flows, logging in, and any task requiring web interaction.
allowed-tools:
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

Control the user's real Chrome browser via Chrome Relay. This gives you access to their existing sessions, cookies, and logins — no need to log in again.

## Available Tools

| Tool | Purpose |
|------|---------|
| `ChromeRelayListTabs` | List all open tabs in user's Chrome |
| `ChromeRelayNavigate` | Navigate a tab to a URL, or omit tabId to create a new tab |
| `ChromeRelayClick` | Click element by CSS selector |
| `ChromeRelayType` | Type text into input fields, optionally press Enter |
| `ChromeRelayRead` | Get page content as clean markdown — preferred for reading text |
| `ChromeRelayReadDom` | List interactive elements (buttons, links, inputs) with CSS selector hints |
| `ChromeRelayScreenshot` | Take a screenshot — use only when visual layout matters |
| `ChromeRelayEval` | Execute JavaScript in page context |
| `ChromeRelayScroll` | Scroll up or down by pixel amount |
| `ChromeRelayBack` | Go back in history |
| `ChromeRelayForward` | Go forward in history |

## Workflow

1. **List tabs**: `ChromeRelayListTabs` to see what's already open
2. **Navigate**: `ChromeRelayNavigate` with a tabId, or omit to create a new tab
3. **Discover**: `ChromeRelayReadDom` to find interactive elements with CSS selectors
4. **Read**: `ChromeRelayRead` to extract text content as markdown
5. **Interact**: `ChromeRelayClick`, `ChromeRelayType`, `ChromeRelayEval`
6. **Verify**: `ChromeRelayScreenshot` to confirm your actions worked

## When to Use This vs WebFetch/WebSearch

- **Use this skill** when you need to: fill forms, click buttons, navigate multi-step flows, log in, interact with web apps, or read a page the user already has open
- **Use WebFetch** when you just need to read a public page's content (faster, no browser needed)
- **Use WebSearch** when you just need to search the web

## Finding Elements

To click or type, you need CSS selectors:
- **Use `ChromeRelayReadDom`** — returns all interactive elements with CSS selector hints. Fastest way to discover what's on the page.
- Take a screenshot to visually understand the layout
- Common selectors: `input[name="email"]`, `button[type="submit"]`, `a[href*="login"]`, `#search-input`, `.submit-btn`

## Example: Search on a Site

```
1. ChromeRelayListTabs()                    → find existing tab or...
2. ChromeRelayNavigate(url: "https://example.com")  → open new tab
3. ChromeRelayReadDom(tabId: 123)           → find the search input selector
4. ChromeRelayType(tabId: 123, selector: "input[name='q']", text: "query", pressEnter: true)
5. ChromeRelayRead(tabId: 123)              → read search results
```

## Example: Multi-Step Form

```
1. ChromeRelayNavigate(url: "https://example.com/register")
2. ChromeRelayReadDom(tabId: 123)           → discover form fields
3. ChromeRelayType(tabId: 123, selector: "#name", text: "John Doe")
4. ChromeRelayType(tabId: 123, selector: "#email", text: "john@example.com")
5. ChromeRelayClick(tabId: 123, selector: "button[type='submit']")
6. ChromeRelayScreenshot(tabId: 123)        → verify submission
```

## Tips

- Use `ChromeRelayListTabs` first to find existing tabs — don't create unnecessary new tabs
- For reading text content, prefer `ChromeRelayRead` over `ChromeRelayScreenshot`
- Always verify important actions with `ChromeRelayScreenshot`
- For advanced interactions (dropdowns, scrolling to specific elements), use `ChromeRelayEval`
