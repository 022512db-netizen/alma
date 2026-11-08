# src/ — frozen

This is the retired Electron renderer. **The Alma desktop app does not load
it**: the desktop UI is `desktop-native/` (Go + MyGo) since 0.4.491. A
desktop change made here ships to nobody.

It is kept only because two web builds still come from it:

- the browser Web UI of `alma-server` (`web/`, `pnpm build:web`);
- the project handoff page (`connected.html`, `pnpm build:connected`).

Change it only for those, and put `[web-ui]` in the PR's title or
description; otherwise the **Frozen Electron UI** check fails. See the top
of `CLAUDE.md`.
