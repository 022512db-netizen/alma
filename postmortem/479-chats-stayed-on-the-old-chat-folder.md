# 479: Chats stayed on the old chat folder after it was moved

Date: 2026-12-25 · Area: server-go (workspaces), desktop settings · Reported by aLezy (Discord #bug-report)

## What people saw

A chat without a project keeps its files in `<chat folder>/<day>/<slug>`,
by default under `~/Documents/Alma`. Somebody short of space on the system
drive moved that folder to another drive and pointed Alma at it with
`alma config set general.sessionWorkspaceRoot <path>`, the only way there
was. New chats went to the new place. Every older chat still looked for its
files in the old one, and the next command in such a chat made the old
folder again, empty.

## Why

The setting is only read when a chat's folder is first made. The chat's row
in `workspaces` keeps the absolute path, and nothing looked at it again when
the setting changed. A turn that finds its working folder missing makes it
(so that a command has somewhere to run), which hid that the files were
elsewhere.

## Fix

- `workspaces.FollowRoot`: a chat's row is pointed at
  `<chat folder set now>/<day>/<slug>` when that folder exists and the old
  one is gone, or is there again with no file in it. It runs when the
  setting changes, when the server starts, and for the chat at hand when a
  turn starts, so either order of moving and setting works.
- It never moves or deletes a file, and leaves alone: a chat whose old
  folder still holds files, one whose new folder isn't there, projects,
  remote folders, and a folder another chat already uses. The empty folders
  made before the fix stay on disk.
- Settings → Projects → Advanced has "Chat folder", with the folder picker,
  beside "Worktree folder".
- Settings → Data → Cloud Sync has a folder button by the path. A folder
  picked while sync is off goes with Enable; while it is on, the next
  snapshot is written there at once. A `snapshot.json` that isn't Alma's is
  not replaced: the snapshot goes to `AlmaSync` inside that folder.

Paths written out in old messages are text and still name the old place.

## Lessons

- A setting that decides where things are made also decides where people
  think they are. When it changes, ask what the rows made before it say.
- Making a missing folder again is right for a scratch folder and wrong for
  one that held files: look for where it went first.

## Tests

- `server-go/internal/workspaces/followroot_test.go`
- `server-go/contract/ct_chat_folder_moved_test.go` (moved then set, set
  then moved; the old folders don't come back)
- `desktop-native/internal/app/settings_worktrees_dir_test.go`
