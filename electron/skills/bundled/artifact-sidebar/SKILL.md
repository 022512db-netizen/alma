---
name: artifact-sidebar
description: Drive Alma's Artifact Sidebar (the right-hand panel showing the current thread's workspace) as an agent. Use when you need to run/read the sidebar Terminal, bring up the live Preview of a web app you're building, or inspect/operate that Preview browser. The sidebar mirrors the thread's working directory, so the user watches everything you do live. Commands route to the current thread automatically via $ALMA_THREAD_ID.
allowed-tools:
  - Bash
  - Read
---

# Artifact Sidebar Skill

The Artifact Sidebar (right side of the app) is a live view of **this thread's workspace** — the same directory you write files into. It has tabs: **Files, Changes, Commit, Terminal, Preview, Tools**. It is fully drivable from the CLI, so you can operate it the way the user would, and they see it happen live.

All commands below target the current thread's workspace automatically via `$ALMA_THREAD_ID` (already set in your shell). Override with `--thread <id>`, `--workspace <id>`, or `--session <id>` when needed.

## Terminal — run & read the shared shell

`alma terminal` runs in (and reads) the sidebar's Terminal — the **same** terminal session the user sees, in the workspace directory. Use it when you want a command's effect to be visible to the user, to share shell state (cwd, env, a running dev server) across commands, or to read what's currently on screen.

```bash
alma terminal exec "npm install"          # run a command, wait, print its output; exits with the command's code
alma terminal exec "npm run build"        # compound commands work: exec "a && b || c"
alma terminal read                        # print the terminal scrollback (what the user is looking at)
alma terminal write $'\n'                 # send raw keystrokes (answer a prompt, send Enter/Ctrl-C)
alma terminal list                        # list sessions
alma terminal create --name agent         # make a new session (optional; exec auto-creates/reuses one)
```

- `exec` brackets your command so it returns **clean output + the real exit code** — check `$?` after it like any shell command.
- `exec` blocks until the command finishes (default 2-min cap; `--timeout <ms>` to change). For long-running/interactive processes (a dev server, a REPL), start them with `alma terminal write` and poll with `alma terminal read` instead.
- It's a real interactive shell: `cd`, exported vars, and background jobs persist between `exec` calls in the same session.

For one-off, non-visible commands, just use the normal `Bash` tool. Reach for `alma terminal` when the user benefits from seeing it, or when you need the sidebar shell's persistent state.

### Remote hosts (SSH) — which surface is which

To log into an `@host` for the user, create/reuse a sidebar Terminal and type the ssh command into it (`alma terminal create` then `alma terminal write 'ssh <target>\n'`, or just `alma terminal exec`). The dock switches to the Terminal tab automatically so the user SEES the session.

**Report the surface you actually used, and only that.** Creating a sidebar Terminal with an SSH session is NOT the same as opening Settings → Remote Hosts (the host management page) — never claim one when you did the other. If the user asked to *view or configure* the host rather than log in, point them at the host's `@` page (write `[hostname](alma://host/<id>)` in your reply) — it has buttons for both surfaces — or open Settings → Remote Hosts. Distinguish "the action ran" from "the goal surface the user asked for is open".

## Preview — bring up the live web preview

`alma preview` controls the Preview server for a web app/site in the workspace; `alma iab` then drives the rendered page.

```bash
alma preview detect                       # what kind of project is this? (vite / static / …)
alma preview start                        # start the dev/static server; prints the URL + status
alma preview status                       # status + URL
alma preview stop
```

After `alma preview start`, the Preview tab shows the app. **Proactively tell the user they can open the Preview tab to see it.** Then inspect/operate the page with the browser skill's in-app browser:

```bash
alma iab read-dom                         # interactive elements in the preview
alma iab read                             # visible text
alma iab eval "document.title"            # read data out of the running app
alma iab click <selector> / type ...      # operate the preview browser
alma iab screenshot                       # save visible viewport PNG to OS temp, print path
```

See the **browser** skill for the full `alma iab` reference (it's the same Preview `<webview>`, driven over CDP).

## Typical loop: build → preview → verify

```bash
# (write files into the workspace with Write/Edit as usual)
alma terminal exec "npm install && npm run build"   # build, see it in the sidebar terminal
alma preview start                                   # bring the app up; tell the user to open Preview
alma iab read-dom                                    # verify the UI rendered
alma iab eval "window.__APP_STATE__"                 # read runtime state to confirm behavior
```

This keeps everything inside the sidebar the user is already looking at — terminal output, the running preview, and your interactions with it — instead of happening invisibly.
