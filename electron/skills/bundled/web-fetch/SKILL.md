---
name: web-fetch
description: Fetch and read web pages, APIs, and online content. Use when users share URLs or ask about web content.
allowed-tools:
  - Bash
  - WebFetch
description-zh: "读取网页、API 和在线内容"
description-ja: "Web ページ、API、オンラインのコンテンツを読み込む"
---

# Web Fetch Skill

Fetch web content using the best available method, in priority order:

## 1. WebFetch Tool (Primary — public pages)

```
WebFetch(url="https://example.com/article", prompt="Extract the main content")
```

- Renders pages in a hidden Electron window with JavaScript
- Good for public articles, docs, APIs, SPAs
- No login of its own

## 2. Sidebar browser (logged-in pages)

For pages behind a login (Twitter/X, GitHub, email, internal tools), read them through Alma's sidebar browser session, which keeps its cookies (and any the user imported from Chrome/Edge/Arc via the Preview toolbar's key button):

```bash
alma iab fetch "https://x.com/notifications"          # hidden, same logged-in session; doesn't disturb the user
alma iab goto "https://x.com/notifications"           # or open it visibly in the sidebar
alma iab read                                          # then read the visible page
```

If the page shows a login wall, ask the user to log in inside the sidebar browser or import their browser cookies — see the browser skill.

## 3. The user's own Chrome (`alma browser`)

When the sidebar browser can't get in (no login and the user can't import one), when the page is one the user already has open in Chrome, or when they ask for their Chrome. It works in tabs of your own behind the one they are looking at.

```bash
alma browser open "https://x.com/notifications"       # answers with the page
alma browser read                                      # the article as markdown
alma browser text                                      # all of its text
alma browser close
```

If it answers `EXTENSION_NOT_INSTALLED` or `EXTENSION_AWAY`, the chat shows the user a guide: say what you need their browser for and end your turn. Clicking and typing: see the browser skill.

## Tips

- **WebFetch first** for public pages; **sidebar browser** (`alma iab fetch` / `alma iab goto`) for logged-in pages.
- **The user's own Chrome** when the sidebar browser can't get in or the user asks for it.
- For Twitter/X: WebFetch can't see authenticated content — use `alma iab fetch` (sidebar session) and go to the user's Chrome if the sidebar isn't logged in and can't be.
