# Contributing to Alma

Thanks for helping. A few rules keep the codebase healthy:

- **Every UI is MyGo, in `desktop-native/`** (Go + Mygo): the desktop app
  and the browser Web UI (the same app built for wasm). There is no React UI.
- **iOS and Android stay in step.** A mobile feature or fix lands on both
  `ios-native/` and `android-native/`; iOS is the reference.
- **Thread message state has one rulebook.** Read the "Thread Message State"
  section of [CLAUDE.md](CLAUDE.md) and `postmortem/011*` before touching
  message reconciliation on any client.
- **Schema changes need a migration** in `electron/database-sqlite.ts`
  (`runMigrations()`), so existing databases keep working.
- **Check `postmortem/`** for reports on the area you are changing.
- **Skills, not built-in tools.** New agent capabilities are skills that call
  CLI commands (for example `alma browser`), not new built-in tools.

## Pull requests

1. Keep a PR to one change, with tests for the behavior it changes.
2. Run the tests listed in the [README](README.md#tests) for the parts you touched.
3. Commit messages follow Conventional Commits (`fix(desktop-native): …`,
   `feat(ios): …`) and say what the user sees.

By contributing you agree that your contribution is licensed under the
[MIT License](LICENSE).
