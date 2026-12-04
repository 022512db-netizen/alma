# AGENTS.md

Read `CLAUDE.md`: it is the rulebook for every agent in this repository,
not only Claude Code. The rule agents break most:

## The desktop UI is `desktop-native/`; the Electron UI is retired

- The Alma desktop app users run (0.4.491 and later) is the native app in
  `desktop-native/` (Go + MyGo). Every desktop UI change goes there.
- The browser Web UI of `alma-server` is the same native app built for
  browsers (`desktop-native/main_js.go`, GOOS=js GOARCH=wasm): `pnpm
  build:web` builds it into `desktop-native/build/web`, and every package
  stages it as `resources/web` (`cmd/almapack/web.go`).
- `src/` (the React renderer) is **frozen**. The desktop app does not load
  it; a desktop change made there ships to nobody.
- A PR that touches `src/` must say `[web-ui]` in its title or description,
  or the **Frozen Electron UI** check fails.
- `electron/` is the backend (`alma-server`). Its Electron shell
  (`main.ts`, `preload.ts`, windows, IPC) is retired: don't fix or extend it.

## Credit who reported it

A fix or feature that came from someone's report names them, so the
contributors wall (alma.now/docs/contributors) credits them on the next
regeneration (`node scripts/contributors/cli.mjs`):

- Put `(Discord: name)`, `(X: @handle)` or `(GitHub: alma-releases#N)` at the
  end of the subject, or a body line `Reported by <name> on <platform>.`
  Several reporters: `(Discord: Kano, tangcuyu)`.
- A patch someone sent: `Co-authored-by: Name <their public GitHub noreply address>`.
- Names only, as they appear publicly. Never an email of a reporter.
- A credit left out of an old commit goes in
  `scripts/contributors/contributors-credits.txt` as `<sha> <name> on <platform>`.
