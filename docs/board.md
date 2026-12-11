# Boards — herdr chats scheduled from a kanban board

A board is a list of coding tasks (cards) in four fixed columns. Each card
that is started runs in its own herdr chat (`alma herdr new`), and the board
follows that chat: the card moves by itself as the chat works and stops. The
person writes cards, drags them, reviews and accepts; Alma opens the chats
and keeps the board current. The personal agent drives the same boards
through `alma board` (skill `board`).

## Columns

| id | en | zh | means |
| --- | --- | --- | --- |
| `todo` | To do | 待办 | not started |
| `doing` | In progress | 进行中 | its herdr chat is working, or waits on the user (`needsYou`) |
| `review` | Review | 待验收 | its chat stopped: the person checks the result |
| `done` | Done | 完成 | accepted |

Rules the server applies (clients never do these themselves):

- A card moved into `doing` that has no live chat is **started**: a new herdr
  chat is opened in the card's (else the board's) workspace/folder with the
  card's title and body as the task. If that fails the card goes back to
  `todo` with `error` set.
- **The chat knows its board.** Under the task, after
  `\n\n---\n[Board context]` (`BOARD_CONTEXT_MARKER`), the first message
  says which card and board it is (ids and names), its column, the board's
  other open cards (To do / In progress / Review, ids and titles), where it
  runs, and the `alma board` commands it may use (`card`, `show`,
  `move <card> review`, `add` for sub-tasks). A `send` to the live chat gets
  one line of the same context under the marker. Clients show the text before
  the marker as the message and fold the rest away.
- The card's chat starts working → the card moves to `doing` (from `review`).
- The chat stops (a finished turn, held 4 s) → the card moves to `review`,
  with `lastReply` (the chat's final words, clipped).
- The chat waits on a prompt (`blocked`) → stays in `doing`, `needsYou: true`.
- The chat is closed → `chat.status` is `gone`; the card stays where it is.
- `done` and `todo` are only ever set by a person (or the personal agent).
- **Auto-run**: a board with `parallel` > 0 keeps that many cards in `doing`:
  whenever fewer are there, the top `todo` card is started. A new board has
  `parallel` 5 (auto-run on); 0 means cards start only when moved (or run) by
  hand. Clients show auto-run as a switch and, while it is on, a stepper for
  how many run at once (1–20): off sends `parallel: 0`, on sends the count
  (the board's earlier non-zero value, else 5, until it is changed).

## REST (server on :23001, also through the relay)

All bodies are JSON. Errors: `{ "error": { "code", "message" } }` (HTTP 400/404,
502 when herdr is down).

```
GET    /api/boards                      → { boards: Board[] }          (each with counts)
POST   /api/boards                      { name, workspace?, cwd?, agent?, parallel?, follow?, project? } → { board }
GET    /api/boards/:boardId             → { board: Board, cards: Card[] }   (cards in column, then order; :boardId = id or name)
GET    /api/boards/cards/:cardId        → { card, board }               (card with its history)
GET    /api/boards/by-pane/:paneId      → { card, board }               (the card herdr pane :paneId works on; both null when none)
PATCH  /api/boards/:boardId             { name?, workspace?, cwd?, agent?, parallel?, follow?, project? } → { board }
DELETE /api/boards/:boardId             → { ok: true }                 (its cards too; chats are left alone)

POST   /api/boards/:boardId/cards       { title, body?, column?, workspace?, cwd?, agent?, attach?: [id] } → { card, error? }
PATCH  /api/boards/cards/:cardId        { title?, body?, column?, index?, workspace?, cwd?, agent?, attach?: [id], detach?: [id] } → { card, error? }
DELETE /api/boards/cards/:cardId        → { ok: true }
POST   /api/boards/cards/:cardId/run    { pane? } → { card, error? }   start now (a new chat, or continue free chat `pane`)
POST   /api/boards/cards/:cardId/send   { text } → { card, error? }    send its chat a follow-up ("not yet: …"); card → doing

POST   /api/boards/attachments?name=<file name>   raw bytes (any Content-Type, ≤ 50 MB) → { attachment }   (staged, see Attachments)
GET    /api/boards/cards/:cardId/attachments/:attachmentId[?thumb=256|512|1024]   the file (thumb: a JPEG of an image, long side ≤ that)
```

Bodies that start work may carry `thread_id` (the CLI sends `ALMA_THREAD_ID`):
that conversation follows the chats they start. `error` beside a `card` means
the card could not be started and is back in `todo`.

`index` is the position in the target column (0 = top); omitted = bottom when
the column changes, unchanged otherwise. A PATCH that moves a card into
`doing` may come back with `error` (it could not be started) and the card in
`todo`.

### Board

```json
{
  "id": "b_k3x9q2", "name": "Alma 0.5",
  "workspace": "alma", "cwd": "/Users/me/code/alma", "agent": "claude",
  "parallel": 2, "follow": false,
  "createdAt": "2026-11-24T10:00:00.000Z", "updatedAt": "…",
  "counts": { "todo": 3, "doing": 2, "review": 1, "done": 7, "needsYou": 1 }
}
```

- `workspace` / `cwd`: where its cards' chats open (a herdr workspace id,
  label or folder / a folder). Either may be absent; a card may override.
- `agent`: `claude` | `codex` | `pi`, absent = the user's coding agent setting.
- `follow`: the personal agent follows every chat the board starts (it is told
  each time one stops, answers it or moves the card on).
- `projectDir`: the project folder whose `.alma/boards.json` keeps the board
  too (below); absent = only Alma's own file. Requests set it with
  `project: true` (into the project of the board's place) or `false` (out).

### Card

```json
{
  "id": "c_7hd2ma", "boardId": "b_k3x9q2",
  "title": "Fix login timeout", "body": "The login form …",
  "column": "doing", "order": 0,
  "workspace": null, "cwd": null, "agent": null,
  "chat": { "paneId": "w2:p31", "workspaceId": "w2", "workspace": "alma", "agent": "claude",
            "status": "working", "title": "Raising the timeout to 30s" },
  "needsYou": false,
  "lastReply": null, "error": null,
  "createdAt": "…", "updatedAt": "…", "startedAt": "…", "finishedAt": null
}
```

- `chat` is absent until the card is started. `chat.status` is herdr's live
  status of that pane: `working` | `blocked` | `done` | `idle` | `unknown`, or
  `gone` when the pane no longer exists. `chat.title` is the pane's current
  turn title when known.
- Opening the card's chat = opening herdr pane `chat.paneId` the way the app
  already opens a herdr chat. From a herdr chat back to its card's board:
  `GET /api/boards/by-pane/:paneId`.
- `history` (only from `GET /api/boards/cards/:cardId` and `by-pane`, never in
  a board's card list): up to 40 events, oldest first,
  `{ at, event: created|moved|started|sent|attached|detached|error, from?, to?, paneId?, note? }`.
- `attachments`: always a list (empty for a card without files), oldest first,
  `{ id: "a_…", name, path, kind: "image"|"file", bytes, mime?, addedAt }`.

### Attachments

A card holds up to 30 files (images, PDFs, anything), each ≤ 50 MB. They live on
the computer the server runs on, in `<userData>/boards/<boardId>/attachments/<cardId>/<name>`
(`path` is that absolute path; a second file of the same name gets `name-2.ext`).

- **Upload first, then claim.** A client sends the bytes to
  `POST /api/boards/attachments?name=…` and gets `{ attachment: { id, name, kind, bytes, mime? } }`,
  waiting in `<userData>/boards/.staging/` (dropped after a day unclaimed). The card's
  POST or PATCH names it in `attach: [id]`, which moves it into the card's folder. So a
  new card arrives with its files: auto-run can never start it before they are there.
  A bad or already-claimed id fails the whole request (400) and changes nothing.
- `detach: [id]` on a PATCH removes files (and deletes them from disk). Deleting a card or
  board deletes its folder.
- A pasted image comes without a name: the server names it from its bytes
  (`image.png`, `image.jpg`, …) and gives a name with no image extension one.
- **The chat gets them by path.** `taskText(card)` — the task a card's chat is sent,
  and the text above the board context — ends with
  `Attached files (N) — open each by its absolute path; look at the images:` and one
  `` - `<path>` (image|file, <size>) `` line per file. A board's herdr is always the herdr
  of the computer the server runs on (`boardHerdrHost`), and files always travel as bytes
  (the CLI and the apps upload them; nothing sends a client's own path), so those paths are
  on the agent's own computer, also when the CLI or the desktop talks to another computer's
  Alma (the tunnel's `/api/alma-remote/…` prefix carries the upload unchanged). Files added
  after a chat started are not sent to it by themselves: `alma board send` (or a new start) does.
- Clients show `?thumb=` for an image on the card (the server falls back to the file itself
  when it can't draw one, e.g. HEIC) and open the file for a full view.

## Boards in a project

A board can be kept in its project, to share it through git: `project: true`
(the "Store in project" switch in a board's settings, `alma board new …
--project`, `alma board set … --project on`) writes it to
`<project>/.alma/boards.json` as well as to Alma's own `boards.json`.

- **The project** is the board's folder (`cwd`), else the folder of its herdr
  workspace (the workspace's repo, else the folder most of its panes are in).
  It must be a folder on this computer and not the home folder or `/`; else
  the request is a 400. A board with neither has no switch.
- **The file holds what a team shares**: per board `id`, `name`, `agent`,
  `model`, `pause`, `archiveDone`, `createdAt`, `updatedAt` and `cards`; per
  card `id`, `title`, `body`, `column`, `order`, `agent`, `model`,
  `createdAt`, `updatedAt`, `startedAt`, `finishedAt`. Keys are sorted,
  boards and cards are sorted by id (byte order), indents are two spaces and
  it ends in a newline, so the same board is the same bytes on every computer
  and a change is a small diff:

  ```json
  {
    "boards": [
      {
        "cards": [
          { "body": "…", "column": "todo", "createdAt": "…", "id": "c_4m2k8p", "order": 0, "title": "Port the API", "updatedAt": "…" }
        ],
        "createdAt": "…",
        "id": "b_k3x9q2",
        "name": "Alma 0.5",
        "updatedAt": "…"
      }
    ],
    "version": 1
  }
  ```

  (cards are written one key per line; shortened here.)
- **What only this computer knows stays in Alma's own file**, keyed by the same
  ids, and never goes in the project: the board's `workspace`, `cwd`,
  `parallel` (auto-run: a pull never starts chats on a teammate's computer),
  `follow` and `projectDir`; a card's chat, `lastReply`, `error`, `history`,
  attachments (paths on this disk), `workspace` and `cwd`. Alma's own file
  still has every board and card in full, so an older Alma reads it as before.
- **Changes are picked up**: the file is read again when its modified time or
  size changes, at the next request and on the board's tick (a few seconds),
  so a `git pull`, a branch switch or a hand edit shows up. The file wins for
  what it shares. A board or card that is no longer in it is hidden, not
  deleted: its chat, history and files stay, and it is back when the file has
  it again (switching back to the branch). A file that is not JSON (a merge
  conflict) is left alone, neither read nor written, until it is fixed. A
  project folder that is not there (a drive not mounted) leaves its boards as
  they were.
- **Writes** go to the file only when what it would say changes (no churn
  from reading), through a temporary file and a rename. The last board taken
  out removes the file, and `.alma` when nothing else is in it.
- **Finding boards**: Alma looks for `.alma/boards.json` in the projects of the
  boards it keeps there, in the folder of every herdr workspace, and in every
  board's `cwd`. A board there it does not know yet shows up, kept in that
  project, with its folder as `cwd`, auto-run off (`parallel` 0) and not
  followed. Turn auto-run on per computer.
- **Several checkouts of one repo** (worktrees) each have their own file. A
  board is kept in the first one Alma saw it in; the same board in another
  checkout's file is written back there as it is.
- **Moving in and out keeps every card**: into a project writes the board and
  its cards there (the boards already in the file stay); out of it
  (`project: false`) removes it from the file and keeps it, cards, chats and
  history, in Alma's own file. Changing the place of a board kept in a project
  moves it to the new place's project. Deleting the board removes it from the
  file.

## Live updates

`/ws/threads` broadcasts `{ "type": "board_changed", "data": { "boardId": "b_…" } }`
(`boardId` absent = the board list changed). Clients refetch what they show.

## Boards on another computer

A board lives on the computer whose herdr runs its chats. When the desktop's
herdr sidebar shows a remembered computer, Boards there are that computer's
own (its Alma's `/api/boards`, through the tunnel's whole-API prefix
`/api/alma-remote/<token>/<host>`), kept apart from this computer's; a card's
chat opens on that computer. Its `board_changed` goes to its own
`/ws/threads`, so the desktop refetches the board shown every 4 s instead.
Phones already talk to one computer at a time: they show that computer's.

## CLI (`alma board`)

```
alma board                                   boards, with counts
alma board new "<name>" [--workspace W | --cwd DIR] [--agent A] [--parallel N (default 5)] [--follow] [--project]
alma board show <board>                      its cards by column (board = id or name)
alma board card [<card>]                     one card in full: board, column, chat, history, other open cards
                                             (no id, inside a herdr chat: the card that chat works on)
alma board add <board> "<title>" [--body "…"] [--attach FILE]… [--run]   (--attach uploads the file to the card)
alma board move <card> <todo|doing|review|done> [--index N]
alma board run <card> [--pane P]             start it now
alma board send <card> "<follow-up>"         send its chat more work; back to doing
alma board edit <card> [--title T] [--body B] [--workspace W] [--cwd DIR] [--agent A] [--attach FILE]… [--detach ID]…
alma board rm <card>
alma board delete <board>
alma board set <board> [--parallel N] [--follow on|off] [--project on|off] [--workspace W] [--cwd DIR] [--agent A] [--name N]
```
