# AGENTS.md

Read `CLAUDE.md`: it is the rulebook for every agent in this repository,
not only Claude Code. The rule agents break most:

## The desktop UI is `desktop-native/`; the Electron UI is retired

- The Alma desktop app users run (0.4.491 and later) is the native app in
  `desktop-native/` (Go + MyGo). Every desktop UI change goes there.
- `src/` (the React renderer) is **frozen**. The desktop app does not load
  it; a desktop change made there ships to nobody. It is kept only for the
  browser Web UI of `alma-server` (`web/`, `pnpm build:web`) and the project
  handoff page (`connected.html`, `pnpm build:connected`).
- A PR that touches `src/` must say `[web-ui]` in its title or description,
  or the **Frozen Electron UI** check fails.
- `electron/` is the backend (`alma-server`). Its Electron shell
  (`main.ts`, `preload.ts`, windows, IPC) is retired: don't fix or extend it.
