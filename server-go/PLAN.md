# server-go — Alma's backend in Go

Goal (user, 2026-11-08): 1) complete the server's tests; 2) rewrite the server
in Go — first the most-used library, then spread Go until it covers
everything; then test everything end to end.

Branch `server-go` (worktree ~/.cache/alma-native/wt/server-go, off origin/main).
Never keep multi-hour work in a session scratchpad.

## Layout

- `server-go/` — its own Go module `github.com/yetone/alma/server-go`, `go 1.26`
  (mac1/win/wsl have Go 1.26.8). Go code uses `any`, never `interface{}`.
- `server-go/internal/mockllm` — a deterministic fake LLM HTTP server
  (OpenAI chat/completions + responses, Anthropic messages, Google
  generateContent/streamGenerateContent; streaming + tool calls + reasoning +
  errors), scripted per test. Used by contract tests and by the Go `ai` port.
- `server-go/contract` — BLACK-BOX contract tests (build tag `contract`),
  one file per route group: `ct_<group>_test.go`. They talk HTTP/WS to
  `ALMA_CT_URL` only, never import server internals, so the same suite
  judges the Node server and the Go server. Every route in electron/server.ts
  (and routers it mounts) and every WebSocket channel/event gets coverage:
  status codes, response JSON shape (field names + types), side effects
  observable through other routes, WS broadcasts. Tests that need a real
  external service (Discord, Feishu, OAuth, Claude subscription, real
  computer-use/screen, simulators) assert the offline/error contract
  (validation errors, "not configured" responses) instead.
- `server-go/scripts/contract.sh [node|go]` — boots a sandboxed server
  (HOME + ALMA_DATA_DIR in a temp dir, own port), runs the suite, prints
  the server log tail on failure. Runs on mac1: `mac-run sh server-go/scripts/contract.sh node`.
- `server-go/ai` — Go port of the Vercel AI SDK subset Alma uses (the most
  imported library: `ai` 144 imports, @ai-sdk/* providers): language model
  interface, streamText/generateText, tool-call loop, UIMessage/parts,
  UI message stream (SSE) protocol, providers. Tests against mockllm and
  golden outputs captured from the TS SDK.
- `server-go/cmd/alma-server` — the Go server. Strangler: it owns the public
  port, serves the routes ported so far, reverse-proxies everything else
  (HTTP + WebSocket) to the Node server it starts on a private port.
  A route group moves to Go only when its contract tests pass against Go.

## Rules

- Contract tests must be green against Node FIRST (they define behavior);
  a test that reveals a Node bug documents current behavior and gets a
  `// NODE-BUG:` note, it is not "fixed" by changing expectations later.
- Shared state: both servers use the same SQLite DB (WAL). While a resource's
  WebSocket broadcasts are still emitted by Node, a Go write must make Node
  broadcast (internal endpoint) — clients must never miss an event. Thread
  message rules in CLAUDE.md (thread-state ledger, postmortem/011/012) apply.
- Heavy commands (go build/test, node, pnpm) run on mac1 via mac-run.
- Commit only your own files, explicit paths, never `git add -A`.

## How to add a contract test

The suite in `server-go/contract` (build tag `contract`) is black-box: it
talks to `ALMA_CT_URL` over HTTP and WebSocket only and never imports
server code, so the same tests judge Node and Go.

1. Put the test in `contract/ct_<group>_test.go` (group = the ROUTES.md
   group: threads, providers, settings, ...), starting with
   `//go:build contract`.
2. Use the helpers in `ct_helpers_test.go`:
   - `newClient(t)`: `c.get/post/put/patch/del(path, body)` returns a
     `ctResp`; `.Want(200)` asserts the status, `.Obj()/.Arr()/.JSON()`
     decode the body.
   - `assertShape(t, what, v, obj{"id": "string", "x?": "number|null",
     "kind": "exact value", "items": arr{obj{...}}})`: type names
     (string number bool object array null any, `|` unions) or an exact
     value; a `?` key may be absent; extra keys are allowed. `dig(v, "a", 0,
     "b")` walks JSON.
   - `wsDial(t, "/ws/threads")` records every message; take `m := ws.mark()`
     before acting, then `ws.waitFor(m, timeout, what, pred)`; `isType(...)`
     and `threadEvent(type, id)` are ready-made predicates. Broadcasts reach
     every client, so always match on your own resource's id.
   - Resources: `ctLLM(t)` starts a `mockllm` server; `ctProvider(t, c, llm,
     "custom"|"openai"|"anthropic"|"google")` registers a provider pointing at
     it and returns the `providerId:modelId` string; `ctThread(t, c, extra)`
     creates a thread; `ctPatchSettings(t, c, patch)` PUTs settings and
     restores the touched top-level keys. All of them clean up in
     `t.Cleanup`; create unique names with `uniq("ct")`.
   - Chat turns: `generate(t, ws, threadID, model, text)` sends
     `generate_response` over /ws/threads, `turnEvents(t, ws, mark,
     threadID)` waits for the end of the turn and returns that thread's
     events.
3. Script the LLM per test with `mockllm`: `llm.On(match, Reply)` (every
   matching request), `llm.Once(...)`, `llm.Enqueue(...)` or
   `llm.SetDefault(...)`. Prefer `On`/`Once` with
   `mockllm.MatchUserText("unique marker")`, because Alma makes side calls
   (provider test, title, memory) that would consume a FIFO queue. A
   `Reply` scripts text, reasoning, tool calls, usage, chunking, delays,
   HTTP errors (`Status`) and malformed streams. `llm.Requests()` and
   `llm.RequestsOf(kind)` show what Alma actually sent. Note: provider
   type `custom` always speaks /chat/completions; `openai` speaks
   /responses.
4. Declare every route the test exercises with a comment in the test body,
   exactly as ROUTES.md lists it:
   `// route: GET /api/threads/:id`, `// route: WS /ws/threads`. Then run
   `sh server-go/scripts/routes.sh` (plain shell plus perl, so it is fine
   to run locally) to regenerate `contract/ROUTES.md`, and commit it. An
   unknown route in a comment is reported on stderr. `routes.sh --check`
   fails when ROUTES.md is stale.
5. Run against Node (on mac1, never locally):
   `mac-run -C <worktree> sh server-go/scripts/contract.sh node`.
   `CT_RUN=TestThreads` narrows with `go test -run`, `CT_VERBOSE=1` adds
   `-v`, `CT_TIMEOUT` sets the go test timeout, `CT_PORT` sets the server
   port (default 23671). On failure the script prints the server log tail.
   `contract.sh go` runs the same suite against the Go server (in front of
   the same Node build) and `contract.sh go-proxy` against the Go server
   with every Go route switched off (`ALMA_GO_ROUTES=off`); all three must
   pass.
6. If Node's behaviour is a bug, assert what it does now and mark the test
   with `// NODE-BUG: <what is wrong>` (see Rules).

The Node build cache lives on mac1 in `~/.cache/alma-ct` (override with
`CT_CACHE`). mac-run wipes untracked output from its copy on every run,
so contract.sh rsyncs the repo (minus native/mobile/web dirs) into
`$CT_CACHE/tree`. It re-runs `pnpm install` and `rebuild:node` only when
package.json or pnpm-lock.yaml change, and `pnpm build:server` only when a
file in the synced tree changes (by mtime, size and name). `E2E_REBUILD=1` forces a rebuild, and
`rm -rf ~/.cache/alma-ct` on mac1 starts from scratch. A cold run takes
about 35 s; a warm one takes about 8 s from this Mac, about 2 s of which is
the tests. Each run boots a fresh server with a sandboxed HOME and
ALMA_DATA_DIR, and deletes them afterwards.

## The Go server (`cmd/alma-server`)

```
client ──► :ALMA_PORT  alma-server (Go)
              │  router.Registry: Go-owned routes (per group, kill switch)
              │  everything else ──► proxy.Proxy ──► 127.0.0.1:<private>
              │                                    node bin/server.mjs serve
              │  wshub.Channel: Go-owned WS, one upstream to Node's channel
              └─ nodebridge ──POST /__alma_go/* (per-launch secret)──► Node
```

- `alma-server` has the Node CLI's command line. It handles `serve` itself:
  it binds the public port (`--port`/`ALMA_PORT`, moving up from a taken
  port like Node does) and starts Node with `ALMA_LISTEN_PORT=<free
  loopback port>`. Every other command (`pair`, `status`, `chat`, ...)
  and every argument error runs `node <server.mjs> <args>` unchanged.
  Node keeps `ALMA_PORT` as the public port for URLs it hands out (relay,
  pairing, browser-relay config), and listens on `ALMA_LISTEN_PORT`.
- Env: `ALMA_NODE_SERVER` (server.mjs; default next to the binary, else
  `bin/server.mjs`), `ALMA_NODE_BIN`, `ALMA_NODE_PORT` (a fixed private
  port), and `ALMA_GO_ROUTES` (`all` by default; `off` = pure proxy;
  `settings,health` = only these groups; `-settings` = all but these).
- Child (`internal/nodechild`): the child gets a `--import` watchdog that
  exits when its stdin (a pipe held by Go) closes, so it dies with the
  Go server however that dies. On Linux it also gets Pdeathsig, and it runs
  in its own process group, which gets SIGTERM and then SIGKILL after 10s.
  A crash restarts it, with backoff from 0.5s doubling to 30s; the backoff
  resets after 60s up. Readiness means /api/health answers 200. Requests
  wait for readiness (up to 30s), then get 503.
- Proxy (`internal/proxy`): `httputil.ReverseProxy` with
  `FlushInterval: -1`, so every write flushes for SSE, chunked streams and
  long polls. WebSocket upgrades are spliced through. It keeps the
  client's Host and X-Forwarded-*, never compresses, and strips
  X-Alma-Go-Secret. The idle keep-alive time is 4s, under Node's 5s
  keepAliveTimeout. Node binds 127.0.0.1 only, so its loopback checks
  (`isLoopbackRequest`) still see only local callers.
- Middleware parity for Go routes: before a handler runs, `server.go`
  does what every Express route runs behind. A revoked `x-alma-device`
  gets 403 `{"error":"device_revoked"}`, or close 4403 on WebSocket. A
  phone request calls `nodebridge.PhoneSeen` for Remote Access presence.
  `httpx.Send` writes Express's headers (`X-Powered-By`, `ACAO *`, weak
  ETag, 304 on a fresh `If-None-Match`).

## Porting recipe (one route group)

1. **Contract first.** The group's `contract/ct_<group>_test.go` must be
   green against Node. Add the cases you will rely on: edge inputs,
   error statuses, WS events, side effects seen through other routes.
2. **Handler.** Put the code in `internal/<group>/`. Port the TS line by
   line and name the function it ports. Use `internal/jsonx`, never
   `encoding/json` maps, for anything you echo back: it keeps JS property
   order (integer keys first), number formatting, `JSON.stringify` escapes,
   truthiness and `Number()`/`String()` coercions. Write with
   `httpx.JSON/Error/NoContent` (`{"error": msg}` is Express's shape).
3. **Defer what you have not ported.** A handler returns `httpx.ErrDefer`
   before writing anything, and the request goes to Node with its body
   replayed (`router.Route.WantBody` buffers it). Defer on:
   - any input whose Node behavior you did not reproduce exactly: a
     non-JSON or oddly-encoded body, rows that do not parse, TypeErrors
     the TS would throw, missing tables from an older or newer schema
   - the DB not being open yet

   Deferring is always safe. Guessing is not.
4. **DB.** Use `Server.DB()`, which is shared, WAL, `busy_timeout(5000)`,
   and `_txlock=immediate`, so a `BeginTx` is `BEGIN IMMEDIATE`. It is nil
   until Node first answered health, because Node creates and migrates
   the schema. Never migrate from Go while Node runs. Read-modify-write
   goes in one immediate transaction. Node's better-sqlite3 calls are
   synchronous and usually not in a transaction, so a Node writer can still
   interleave with Go's between its own read and write. Keep each group's
   writes in one process (all Go, or all Node).
5. **Node's in-memory state.** If Node caches anything derived from what
   you write (settings → network/shell/agents caches, bots, relay), add a
   `POST /__alma_go/<what>` route in `setupGoBridgeRoutes`
   (electron/server.ts) and call it through `internal/nodebridge`
   synchronously, *before* broadcasting. A client reacting to the event
   must see Node already updated. The routes check `x-alma-go-secret`
   (`ALMA_GO_BRIDGE_SECRET`, random per launch, deleted from Node's
   env), and the Go front 404s `/__alma_go/*` from outside.
6. **WebSocket.** A Go-owned channel is a `wshub.Channel`:
   - It holds ONE upstream connection to Node's same channel and fans out
     everything Node still broadcasts on it to Go's clients.
   - Go's own events go out with `Channel.Broadcast`.
   - Client messages go to `OnClientMessage` and are never forwarded
     upstream unless you do it.
   - After an upstream reconnect (a Node restart), `OnUpstreamReconnect`
     re-sends state that clients may have missed.
   - Clients are accepted only while the upstream is up.
   - A slow client (1024 queued messages) is dropped, not waited for.
   - When Node broadcasts per client (it answers the sender only, or keeps
     per-socket state such as subscriptions), a shared upstream is wrong.
     Use a per-client upstream: dial Node for each Go client and pipe both
     ways, i.e. the plain proxy, until that state moves to Go.
7. **Register** in `server.New`: `r.Handle(method, path, group, wantBody,
   h)` / `r.HandleWS`. Matching is Express-style: case-insensitive, an
   optional trailing slash, and HEAD served by GET.
8. **Prove it**: `contract.sh node`, `contract.sh go`, `contract.sh
   go-proxy` all green on mac1; unit tests for the ported logic in
   `internal/<group>/*_test.go`; `go vet` clean.
9. **Kill switch**: if Go's version misbehaves in the field,
   `ALMA_GO_ROUTES=-<group>` hands the group back to Node with no
   rebuild.

### Next groups: threads / chat (read before starting)

These carry the P0 rules in CLAUDE.md (thread-state ledger,
postmortem/011 and 012). The Go side must not become a second source of
truth for a thread.

- The renderer's `threadStateLedger` reconciles *client* state. What it
  needs from the server: every live write is broadcast (`markLiveWrite`
  is client-side, keyed by message id), every deletion or rollback is
  broadcast so the client can `addTombstone`, and snapshots
  (`GET /api/threads/:id`) are always newer than the writes they
  include. A Go handler that writes messages must broadcast on
  /ws/threads in the same order Node does, after commit, with the same
  `reason` fields (`reason: 'reset'` for state resyncs — never a bare
  `thread_generating:false` as "turn finished").
- Generation (the AI SDK loop, `activeGenerations`, abort controllers)
  lives in one process. Do not split a thread's generation between Go and
  Node. Move `generate_response` / stop / retry / edit for all threads
  at once, once `server-go/ai` passes its golden tests. Until then
  /ws/threads is owned by Go but multiplexed onto Node's bridge socket
  (see "Design decision" below), never a shared broadcast-only upstream:
  Node replies to one client (snapshot, `error`) as well as broadcasting.
- Path replacement (retry, edit) must stay atomic: truncate, insert the
  replacement and append to activePath in ONE `BEGIN IMMEDIATE`
  transaction (rule 9). Never port `beginReplaceAtSlot` as two steps.
- Read-only routes (`GET /api/threads`, `GET /api/threads/:id`, search)
  are the safe first step. They only read, so ordering with Node's
  writers is just SQLite's snapshot isolation. Port them first, keeping
  Node's exact row-to-JSON mapping (jsonx, key order, null vs absent).
- Node keeps per-thread in-memory state: the generating set, queued
  messages, approval waits. A Go read route that reports it (e.g.
  `isGenerating`) must get it from Node through a bridge GET, or defer,
  until generation moves.

#### Design decision: how generation moves (port-chat, 2026-11-08)

Node's turn (`generateChatResponse`, ~6.6k lines, plus `getAIModel`)
does far more than call the model: context assembly (memories, skills,
workspace instructions, attachments), pre-request and mid-turn
compaction (`prepareStep`), tools from MCP / plugins / skills, ACP and
CLI agents, steering, supersede, empty-stream and Gemini retries,
auto-continue, inactivity watchdogs, throttled row writes and
`computeDeltas`, tracing, post-turn metadata and title generation. And
`broadcastThreadSync` itself has side effects (plugin hooks, goals,
recipes, crystal and brief scheduling on a non-reset
`isGenerating:false`, `compactingThreads`, backpressure).

Options:

- **A. Port the whole turn to Go at once.** It is the end state, but a
  multi-week big bang behind one switch, and every Node-only feature
  above (plugins, ACP, MCP, skills) would need a Go twin first.
  Rejected as the next step.
- **B. Go runs the stream; Node serves the rest over the bridge.** Go
  owns /ws/threads, the thread/message writes and the `streamText`
  loop. Node exposes `POST /__alma_go/turn/prepare` (messages, system
  prompt, tool schemas, model config), `/turn/tool` (execute one tool
  call, with progress events) and `/turn/finish` (post-turn hooks). Turns
  whose model `server-go/ai` does not serve (ACP / CLI agents, plugin
  providers, Copilot, anything USAGE.md defers) are delegated whole to
  Node. This is the target, but it needs `generateChatResponse` split
  into prepare / stream / finalize first (a P0-sensitive refactor of
  ~3k lines that run between the prompt build and the stream), and the
  ~3k lines of stream-time behavior (watchdogs, retries, auto-continue,
  steering, mid-turn compaction, deltas) ported. Doing prepare in Node
  but persisting in Go before that split would put one turn's writes in
  two processes, which ledger rule 2 and postmortem 011 forbid.
- **C. Go owns the sockets; every turn still runs wholly in Node (done
  now).** Go terminates /ws/threads (`internal/threads`): admission
  (revoked devices, 4403), the fan-out queues, slow-client drops and
  phone presence. Node sees one secret-authenticated bridge socket
  (`X-Alma-Go-Secret` on the dial; `handleGoThreadsBridge`): it is one
  more broadcast target, and it carries each client's
  `open` / `message` / `close` in `{"type":"__alma_go",...}` envelopes.
  Node answers per client with `send` (the `generating_snapshot`, `error`
  replies) and `close` (4001 when the paired phone is removed). A client
  joins the fan-out with its snapshot, so it sees exactly what a direct
  Node socket would: the snapshot, then every later broadcast, in Node's
  order (one ordered connection). Thread and message writes, the ledger
  broadcasts and all turns stay in Node, so nothing can split.

C is the cut taken now: zero risk to the ledger rules, and it moves the
socket plumbing B needs anyway. B follows in stages, each behind the
`threads` group switch (`ALMA_GO_ROUTES=-threads` returns to plain
proxying):

1. Split `generateChatResponse` in Node into `prepareTurn` /
   `streamTurn` / `finalizeTurn` with no behavior change (contract and
   e2e suites as the judge).
2. Add the bridge endpoints above, plus `/turn/broadcast-side-effects`
   so Node still runs what `broadcastThreadSync` triggers.
3. Go runs `streamTurn` for plain provider turns (OpenAI, Anthropic,
   Google, OpenAI-compatible) with no MCP or plugin tools. Everything
   else goes to Node through the bridge socket as today. One process owns
   a thread's turn from start to finish; `activeGenerations` becomes
   "owned by Go" or "owned by Node" per thread, and stop / steer route to
   the owner.
4. Widen the Go set as tool execution moves over.

Turns that run wholly in Node today: all of them (generate_response,
retry, regenerate, edit, steer, stop, model fallback, title
generation). HTTP thread/message routes stay proxied: `GET
/api/threads/:id` writes (image extraction, chronology broadcast,
artifact workspace repair), and the list routes report Node-memory state
(`isGenerating`), so they move with step 3.


### Remote groups (port-remote, 2026-11-08)

Ported to Go (each Go handler defers whatever it does not reproduce):

- `remote-hosts` CRUD (`internal/remotehosts/hosts.go`): GET/POST
  `/api/remote-hosts`, DELETE `/api/remote-hosts/:id`. Go is the only
  writer of `remote_hosts`. Node keeps each host's connection status and
  its remote daemon in memory; Go reads and drops them through
  `/__alma_go/remote-hosts-status` (`{ids}` → `{statuses}`, in order) and
  `/__alma_go/remote-hosts-dispose` (`{id}`), then broadcasts
  `remote_host_created` / `remote_host_deleted`. A bridge error defers the
  whole request to Node. `POST /:id/test` and `GET /:id/browse` (ssh
  transport, and test writes the status) stay in Node; `ssh-config` was
  already Go.
- `herdr` file routes (`internal/herdr`): `GET /api/herdr/image/:name`
  (send's headers; conditional and range requests defer), `GET
  /api/herdr/file`, `POST /api/herdr/upload` (whole and in parts). They
  touch only `$ALMA_DATA_DIR/herdr/{images,uploads,.partial}` and the
  asked-for file; Node keeps no state about them.
- `groups`: only the validation 400s. Every real call drives Node's
  Telegram bot and defers.
- `team` stage 1 (`internal/team`, port-remote-s1): the loopback GET
  routes — `status`, `channels`, `channels/:id/messages`, `files/:name`,
  `search`, `drafts`, `policy`, `members`, `host/invites`,
  `host/members`. Each is one bridge read, `POST /__alma_go/team-read`
  `{what, id?, name?, q?}` (`readTeamForGo` in electron/team/api.ts),
  whose answer always carries the scope at read time (`hosting`,
  `member`) and the view (`value`) only while hosting; a thrown view comes
  back as `error {status, message}` and is sent as `fail()` would. Go
  composes status (`{...hostSettings, ...hostStatus, port ??, ...}` in
  Node's key order) and host/members (`online`). Neither hosting nor a
  member: 409 `Not a member of any team`. A member's relayed GETs (the
  TeamClient talks to the host) defer, as does every bridge error and a
  status / drafts / host read that threw. Files: the host's gallery file
  is served with sendFile's headers (png/jpg/jpeg/gif/webp; other types,
  conditional/range requests, dot paths and Windows defer). Every team
  write stays in Node. `team-host` (`/`, `/invite`, `/api/team/me`,
  `/api/team/ping`) is served by Node's own member listener on its own
  port, which the Go front never sees, so it is untouched until stage 2.
- `mobile-relay` stage 1 (`internal/mobilerelay`, port-remote-s1): Go
  owns the `mobileRelay` settings section — `GET /status` and the config
  writes `enable`, `token`, `e2e`, `disable`, `regenerate`
  (retiredCodes: TTL 30 days, last 3). A write validates (400s), asks
  Node `POST /__alma_go/mobile-relay {sync:false}` first (a bridge error
  defers before anything is written), spreads the new section over the
  stored one in one BEGIN IMMEDIATE transaction (`settings.Service.Mutate`,
  under the Go settings lock; `undefined` fields drop out, keys keep
  their place), then `{sync:true}` makes Node run
  `syncMobileRelayFromSettings` + `syncTeamHostFromSettings` (Node stays
  the only one dialing the relay) and returns the live half of the
  status (`getMobileRelayLiveStatus`: autoDeviceName, state, lastError,
  connectedAt, phones, lanFirewall). Then `settings_updated` goes out on
  /ws/settings and Go answers with the config half (from the saved row:
  connectUrl, pairingLink, hasToken, accountEmail from the JWT payload)
  plus the live half. Status reads the same two halves. Deferred: a
  truthy non-object `mobileRelay`, a token payload segment Node's
  base64url decoder might read differently. Known race, as for PUT
  /api/settings: Node's own settings writers (oauth-callback, team host
  settings) are not in a transaction, so a Node read-modify-write that
  straddles a Go commit can drop it. Stay in Node: `connect-account` and
  `oauth-callback` (the OAuth state is in memory), `reconnect` (drives the
  live client), `lan-firewall/allow` (LAN direct), `DELETE phones/:id`
  (push registrations and phone sockets).

Stays in Node, each because it owns a live connection or in-memory state
(one owner per connection; moving any of these is a B-style cut):

- `team` / `team-host`: the team core (members, isHosting), the host
  listener on its own port, the TeamClient relay connection and
  `askTeamAlma` generation. Staging: (1) bridge reads of the team state
  so Go can answer the GET routes (done, above); (2) move the host listener as a unit
  (port + member sockets) behind a `team-host` switch; (3) the TeamClient
  relay moves only together with the mobile relay below, since both are
  relay connections.
- `mobile-relay`: the relay connection, its live status, the E2E
  responder, phone sockets and LAN direct. Staging: (1) Go serves the
  pure config reads/writes, notifying Node through a bridge call that
  reconnects the relay (Node stays the only connection owner) (done,
  above); (2) when
  the relay client is ported, flip ownership in one step: Node stops
  dialing (bridge `relay-release`), Go dials, with the switch
  `ALMA_GO_ROUTES=-mobile-relay` as the way back. Never both dialing.
- `handoff`: pending approvals and questions live in generation's memory
  (and the routes are mounted only when headless); they move with turns
  (see threads / chat stage 3).
- the rest of `herdr`: hub-backed routes (info, rpc, follow, tasks,
  transcripts), the mute and live-activity caches, the herdr WebSockets
  and `herdr-remote` (tunnel). They move with the hub connection, as one
  unit. (herdr-remote's answers in this server are Go's now; its tunnel
  is Electron's alone: see "herdr-remote in Go".)

#### B1 result: the turn split in Node (port-chat-b1, 2026-11-08)

`generateChatResponse` is now a retry shell around five `APIServer`
methods. The per-turn state that used to be closure variables lives on
two explicit objects, typed in `electron/chat-turn-context.ts`. There is
no behavior change, with one exception: `finalizeTurn` now runs one
microtask after the stream loop ends instead of inline (the `await
streamTurn()` return hop). No I/O and no macrotask can run in between,
so the broadcast and DB-write order is unchanged.

| Phase | Signature | Runs |
| --- | --- | --- |
| `prepareTurn` | `(threadId, model, userMessage, opts) → TurnContext` | once per turn: supersede / stop of the previous generation, save the user message, workspace, snapshot, `activeGenerations` entry |
| `prepareTurnRequest` | `(turn, attempt) → PreparedTurnRequest \| null` | once per attempt: provider and model resolution, tools, memories, skills, system prompt, pre-request compaction, vision input, model messages, provider options. `null` means the image-generation shortcut already ran the whole attempt |
| `streamTurn` | `(turn, attempt, prepared) → StreamTurnOutcome \| null` | the `streamText` loop. `null` means aborted (the abort path did its own cleanup and broadcast) |
| `finalizeTurn` | `(turn, attempt, prepared, outcome) → void` (sync) | final row write and metadata, `saveUsageRecord`, `persistLiveCompactionAtTurnEnd`, tracing finalize, the `isGenerating:false` broadcast, title scheduling, memory summarization, skill extraction |
| `finalizeTurnError` | `(turn, attempt, error) → void` (sync, may rethrow) | error rows and broadcasts. A rethrow hands the error to the retry shell |

What stays in `generateChatResponse`: `executeGeneration` (it builds a
`TurnAttempt`, resets `turn.perf.phaseMark` and calls the phases in
order) and `executeWithRetry` (empty-stream retries, retryable-error
backoff with a fresh `AbortController`, and token-limit compaction
recovery, which rewrites `turn.messages`). After them comes the `finally`
block, which holds the late-steering follow-up turn and the
still-generating safety net.

`TurnContext` (one per turn, shared by all attempts):

- **Read-only:** `threadId`, `model`, `opts`, `perf`, `perfPhase`,
  `refreshMessagesForRetry`, `thinkingBindingRejectionError`.
- **Fixed after `prepareTurn`:** `savedUserMessageId`, `workspacePath`,
  `workspaceHostId`, `snapshotPromise`.
- **Mutable across attempts:**
  - `messages`, rewritten by token-limit compaction and retry refresh;
  - `abortController`, replaced on each retry;
  - `capturedStreamError`;
  - `hasAttemptedTokenLimitCompaction`;
  - `systemPromptForRecovery`;
  - `thinkingDisabledForGeneration`;
  - `lastSentModelMessages`.

`TurnAttempt` (one per attempt):

- `sentImages`;
- `messageStorageId`, the assistant row once it exists;
- `retryReplacementStorageId`;
- `activeProviderId`.

`PreparedTurnRequest` holds 32 values. All of them are final when
`prepareTurnRequest` returns, except three that `streamTurn` re-binds
locally: `initialActiveTools`, `insertOptions` and
`hasCalledOtherToolsInSession`.

- **Serializable:** ids, the system prompt and its cached form, model
  messages, provider options, the context window and auto-compact
  settings, insert options, flags.
- **Process-local:**
  - `selectedTools` (AI SDK tools with `execute` closures);
  - `aiModel` and `summaryAiModel`;
  - `completionRecovery`;
  - `sanitizeStatelessResponseMessages`;
  - `provider`, which carries credentials.

`StreamTurnOutcome` holds `messageStorageId`, `uiMessageId`,
`liveCompaction`, `toolTimingTracker`, `firstTokenTimestamp`,
`lastStreamTimestamp`, `almaNotificationOverview`, `totalUsage`,
`allSteps` and `cacheWriteInputTokens`.

**Stream-time behaviors inside `streamTurn`** (all of these have to move
to Go together for B3):

- `prepareStep`:
  - mid-turn compaction (`MIN_STEPS_BETWEEN_COMPACTIONS`, a
    `persistCompactionResult` callback, a `broadcastThreadSync` of
    `compactingThreads`);
  - ToolSearch dynamic tool activation (`dynamicallyActivatedTools` →
    `activeTools`);
  - the Gemini AttemptCompletion reminder;
  - `rehydrateToolImagesForModel`;
  - `pendingMessagePartInjections` merge;
  - `generationTimerResetRefs` reset.
- The `withInactivityTimeout(coalesceLatest(stream))` watchdog.
- Throttled assistant-row writes (`updateMessageContent`,
  `inflightAssistantMessages`), `computeDeltas` broadcasts and
  `enrichMessageForBroadcast`.
- Subagent stream events (`handleSubagentStreamEvent`,
  `broadcastSubagentBashDelta`).
- Tracing: `agentTracingService.start`, `recordStep`, `recordError` and
  `finalize` (on the abort path).
- Steering fold-in: `pendingSteeringMessages` and `settleSteeredBubble`,
  plus the same-bubble continuation.
- Gemini AttemptCompletion retries (`completionRecovery`,
  `attemptCompletionRetryLoop`).
- ACP permission-denial continuation (at most 3).
- Auto-continue (`MAX_AUTO_CONTINUE`, `ALMA_MAX_AUTO_CONTINUE`, default
  10).
- The `LLM_EMPTY_STREAM` detection that throws to the retry shell.
- `threadTakenOverByAnotherGeneration` checks.
- The abort path: `markPartsStopped`, the stopped-row write and the
  `isGenerating:false` broadcast.

**Not in `streamTurn`:**

- Supersede and stop of a running turn: `prepareTurn`.
- Empty-stream, retryable and token-limit retries: the shell.
- The late steering follow-up: the shell's `finally`.

**Where `streamTurn` calls back into Node-only helpers:**

- `persistCompactionResult` and `fixedOverheadFor` / `wireRatioFor` /
  `rememberFixedOverhead` (compaction);
- `broadcastThreadSync` (17 sites);
- `persistUIMessageImages` and `extractAndPersistImages`;
- `persistGenerationFailureNoticeForAutomatedTurn`;
- `formatGenerationError`;
- through thrown errors, `thinkingBindingRejectionError` and
  `imageRejectionError` in `finalizeTurnError`.

**Turn kinds:**

- **Bypass `streamTurn`:**
  - Image-generation models: `prepareTurnRequest` calls
    `handleImageGenerationRequest` and returns `null`.
  - `/api/chat/completions`: its own `streamText`, not a thread turn.
  - Title and summary `generateText` calls.
- **Use `streamTurn` but cannot run in Go:**
  - ACP / CLI agents (`isAcpProvider`, `processACPFullStream`, ACP
    session tools);
  - plugin providers and Copilot (via `getAIModel`);
  - any turn with MCP, plugin or skill tools.

Every entry point (generate_response, retry, regenerate, edit,
steering-followup, team, cron, remote) goes through
`generateChatResponse`.

**The B2 contract** (Node serves; Go is the only caller):

- `POST /__alma_go/turn/prepare`
  - Body: `{threadId, model, userMessage, opts}`.
  - Node runs `prepareTurn` and `prepareTurnRequest` and keeps the
    `TurnContext` and `TurnAttempt` in a map keyed by a returned
    `turnId`.
  - It returns the serializable `PreparedTurnRequest` fields, plus:
    - tool schemas (name, description, JSON schema) for
      `selectedTools`;
    - `initialActiveTools`;
    - the resolved provider config without secrets (Go reads the
      credentials itself);
    - `savedUserMessageId` and `messageStorageId`.
  - It returns `{kind:'node'}` when the turn must stay in Node (see
    the kinds above). Go then delegates the whole turn.
  - `{kind:'done'}` means the image shortcut ran.
- `POST /__alma_go/turn/tool`
  - Body: `{turnId, toolCallId, toolName, input, messages}`.
  - It runs one `selectedTools[toolName].execute` with the AI SDK's
    options (`abortSignal` tied to the turn, `toolCallId`, `messages`).
  - It streams progress events (subagent deltas, bash deltas) back on
    the bridge socket and returns the output or a tool error.
  - Approval waits stay inside Node.
- `POST /__alma_go/turn/finish`
  - Body: `{turnId, outcome}`, where `outcome` is a `StreamTurnOutcome`
    with `toolTimingTracker` as plain data and `allSteps` as usage plus
    finish reasons. The other variant is `{turnId, error}`.
  - Node runs `finalizeTurn` or `finalizeTurnError`, then drops the
    turn.
- `POST /__alma_go/turn/broadcast-side-effects`
  - Body: `{threadId, payload}` for each Go-originated
    `broadcastThreadSync` (it carries `reason`).
  - Node runs the plugin hooks and the goal, recipe, crystal and brief
    scheduling that a non-reset `isGenerating:false` triggers,
    `compactingThreads` bookkeeping and backpressure, without sending
    anything to sockets.
- Go owns, for its turns:
  - the assistant row writes;
  - `markLiveWrite` and `addTombstone` semantics;
  - `computeDeltas`;
  - the watchdog;
  - auto-continue, steering fold-in and the Gemini retries;
  - `prepareStep` compaction. That needs `persistCompactionResult` in
    Go, or a `/turn/compact` endpoint.
- Ledger rules: one process owns a thread's turn from prepare to finish;
  `activeGenerations` records the owner; stop and steer route to it; a
  state reset broadcast carries `reason:'reset'`.

## B2 result

Node side: `electron/go-turn-bridge.ts` (`GoTurnBridge`, express-free,
tested in `electron/go-turn-bridge.test.ts`) plus a `GoTurnHost` in
`electron/server.ts` (`createGoTurnHost`), mounted by
`setupGoBridgeRoutes` only when the Go server launched Node (same
X-Alma-Go-Secret guard). Go side: typed client
`server-go/internal/nodebridge/turn.go` (`TurnPrepare`, `TurnTool`,
`TurnFinish`, `TurnSideEffects`), tested against a fake Node. Nothing
calls it: `TurnsEnabled()` (`ALMA_GO_TURNS=1`) is off and unused.

Changes to existing Node code (no behavior change for Node turns):
- `generateChatResponse` takes an optional 5th `adopted: AdoptedTurn`
  (chat-turn-context.ts). It skips `prepareTurn` and resumes the first
  attempt: `{prepared}` (null = image shortcut) goes to streamTurn,
  `{error}` goes to finalizeTurnError, `{thrown}` goes to the retry loop.
- Its `finally` body is now `settleTurnEnd(turn)` (late-steering
  follow-up plus the still-generating safety net); bridged turns call
  it on finish and stop.
- `broadcastThreadSync`'s in-process side effects are
  `applyThreadSyncSideEffects(type, data)`, which returns false for a
  suppressed channel-thread broadcast. The turn-end gate now runs before
  `JSON.stringify` rather than after.

How the endpoints behave:
- `prepare`
  - A side-effect-free `classifyTurn` runs first. It answers
    `{kind:'node', reason}` (Go delegates the whole turn) for:
    - a model-boundary violation, an unparsable model, a plugin
      provider, or a missing/disabled provider;
    - `acp`, or any provider type outside {openai, anthropic, google,
      custom};
    - `enabledMCPServerIds`;
    - tools on while any MCP, MCP-resource or plugin tool exists.
  - Otherwise it runs prepareTurn plus prepareTurnRequest (inside the
    turn's workspace), and a second `classifyPrepared` (ACP, the
    effective SDK type, any tool outside builtInTools plus `run_script`).
    A turn that fails there, or whose prepareTurnRequest throws, is
    ADOPTED: Node runs it to the end through `generateChatResponse(...,
    adopted)` and answers `{kind:'node', adopted:true}`. Go must do
    nothing more for it.
  - The image shortcut answers `{kind:'done'}`.
  - `kind:'go'` mirrors streamTurn's start: row id, the
    `inflightAssistantMessages` entry, `agentTracingService.start`, the
    subagent context, and a bash streaming context that broadcasts
    deltas but records approval decisions per toolCallId instead of
    writing the row. It returns the serializable PreparedTurnRequest
    fields (binary as base64), the public provider fields
    (id/name/type/baseURL/apiVersion/isResponseAPI/
    useMaxCompletionTokens/apiFormat/enabled, plus
    `hasCustomHeaders` — no apiKey, headers or account ids),
    `generationRequestedAtMs` (epoch), and `tools[]` with the JSON
    schema from `asSchema(inputSchema).jsonSchema`.
- `tool`
  - Validates the input with the tool's schema (defaults applied), then
    runs `execute` under the tool-hooks context and the workspace, with
    the turn's abort signal.
  - Answers `{output, modelOutput?, approvalDecision?}`,
    `{error, errorKind}` (no-such-tool / invalid-input / execution) or
    `{aborted:true}`.
  - A streaming (async-iterable) tool returns only its last value.
- `finish`
  - `{outcome}` runs finalizeTurn (epoch timestamps are converted back
    to the performance clock); a throw there goes to the error path.
  - `{error}` runs finalizeTurnError with a rebuilt Error carrying
    `message/name/code/statusCode/originalError`.
  - When finalizeTurnError rethrows (a retryable error), the turn is
    adopted into the retry shell and the answer is `{ok, adopted:true}`.
    Otherwise settleTurnEnd runs and the answer is `{ok:true}`.
  - The turn is always dropped.
- Stop and steer
  - prepareTurn registered the controller in `activeGenerations`, so
    stopGeneration (Stop, supersede) aborts it, and with it every
    in-flight tool. The bridge then (on setImmediate, after stop's own
    reset and broadcast) finalizes the trace as aborted, clears the
    stream-local maps (and, when no newer turn owns the thread, the
    per-thread contexts) and runs settleTurnEnd.
  - Later `tool`/`finish` calls answer `aborted`, and finalize does not
    run. The turn is forgotten after 60 s.
  - A turn with no bridge call for 30 min is stopped (stopGeneration if
    it still owns the thread) and dropped.
  - Steering is queued in `pendingSteeringMessages` as for any live turn.

**What B3 must do** (route real turns through it, behind `TurnsEnabled`):
1. In Go's generate_response: call TurnPrepare. On `node`/`done`
   forward or stop as today; on `go` run the stream with Go's ai client
   from `provider` plus the DB credentials, passing `modelMessages`,
   `systemWithCache`, `providerOptions`, `tools` and
   `initialActiveTools`. Call TurnTool per tool call and TurnFinish
   exactly once.
2. Row ownership: Go writes the assistant row
   (`messageStorageId`, `insertOptions`) and the deltas. Node still
   writes it in three places and they must be reconciled:
   - stopGeneration's markPartsStopped plus `stopped:true` (it runs
     before Go's last snapshot, so Go must write its final in-memory
     parts on `aborted`, then not overwrite `stopped`);
   - `pendingMessagePartInjections` / `alma send photo` splicing into
     `inflightAssistantMessages`;
   - `approvalDecision` (now returned by `tool`: Go must write it into
     the part).
3. Stop: Go learns of a stop from `aborted` answers and from the
   `generation_stopped` broadcast. It must cancel its own stream
   context on either. Node's stop also needs to reach Go when Go owns
   the socket (a Go-side stop handler must call Node's stopGeneration,
   or the controller is never aborted).
4. Steering: Go must drain `pendingSteeringMessages` at step
   boundaries. That needs a `/turn/steering` pull endpoint, or Go owns
   the queue. Late steers are handled by settleTurnEnd in Node.
5. The inactivity watchdog: Node's subagent and bash progress used to
   reset it (`generationTimerResetRefs`); Go must treat
   `tool_output_streaming` / `part_update` / subagent broadcasts for its
   turn as progress.
6. Tools whose results streamTurn interprets (ToolSearch activation,
   AttemptCompletion, Task/subagent message ids, run_script inner
   calls) need Go logic, as do preliminary (streaming) tool outputs.
7. Tracing: Go must report per-step `recordStep` and the final status
   (add it to finish, or a `/turn/trace` endpoint).
8. Retry semantics: an adopted retry restarts `emptyStreamRetryCount` at
   0 in Node, so a Go attempt does not count toward the 3 empty-stream
   retries.
9. Widening: the provider allowlist ({openai, anthropic, google,
   custom}) and the "no MCP/plugin tools anywhere" rule are deliberately
   narrow. Widen one provider type or tool family at a time, each with
   contract coverage.

## B3 design (approved 2026-11-09)

- Who writes what. Go runs the loop with server-go/ai and the openaicompat
  client, using the provider credentials from the DB. It computes the
  snapshots and the message_delta broadcasts itself. The row writes go
  through a new Node endpoint, /turn/row (first / stream / stopped / read).
  That way the stored rows and the message_added payload come out of
  Node's existing storage helpers unchanged. Node therefore stays the
  single row writer, so inflightAssistantMessages and markPartsStopped
  stay consistent.
- Ported to Go: the streaming delta tracker; stripping the
  <alma_notification> tag; the tool and reasoning duration annotations,
  plus applying bash approval decisions; the "visible output" and
  "cut-off tool call" checks; auto-continue, with the exact nudge texts;
  ToolSearch activation; the 1 s throttled row write; the inactivity
  watchdog.
- Ordering of broadcasts. Go and Node both broadcast on /ws/threads, so
  Go sends a `fence` on the bridge socket and waits for its echo before it
  broadcasts after any Node call. Without that, Node's bash streaming
  deltas could arrive after Go's tool result.
- Stop. Node tells Go with a new `turn_aborted` op on the bridge socket.
- Steering. Go asks Node through a new /turn/steering endpoint at each
  step boundary.
- Tool answers gain the broadcast-truncated output and any `alma send
  photo` parts. Recall memories are recorded on the Node side.
- The JS SDK deep-copies every snapshot. So Node re-sends tool_output_set
  on every snapshot for any tool part that has an output. Go has to
  reproduce that, not compare outputs by content.
- Narrow allowlist (Node answers kind:'node'): any provider type other
  than custom; Responses API, custom headers, extraBody,
  useMaxCompletionTokens or a proxy; run_script (programmatic tool calling
  on); Gemini or ACP; any turn where mid-turn compaction could fire; a
  large tool catalog with no initial active set (the PM-011 guard case);
  images or files in the model messages; retry turns; plus the existing
  MCP and plugin rules.
- Task stays in Go: Node's subagent broadcasts already pass through the
  bridge socket, and Go counts them as activity for the watchdog.
- Comparison test. The existing chat contract tests and the fake LLM
  server can drive it. The script already passes environment variables
  through, so `ALMA_GO_TURNS=1 sh server-go/scripts/contract.sh go` runs
  every chat turn through Go. Delta batching depends on timing, so the new
  test compares a normalized form against fixed expectations, and the
  same test must pass in node mode.

## B3 result

`ALMA_GO_TURNS=1` (Go server launched Node, i.e. go / go-proxy mode) now
streams eligible chat turns in Go. Off by default; with the flag unset
nothing changes. Node logs `[GoTurn] thread X: turn Y streams in Go`, Go
logs `[turns] go turn Y thread X started` / `finished`; a turn that stays
in Node logs `turn stays in Node (<reason>[, adopted])`.

Go side:
- `internal/turns` (new): `Runner` (turn_run → stream → /turn/finish),
  `tracker.go` (delta tracker, tool_output_set on every snapshot),
  `fetch.go` (SSE sniffing for the chatty tier, stream-usage fallback),
  `watchdog.go` (stream / tool / chatty tiers), `helpers.go`
  (<alma_notification> strip, duration annotations, approval decisions,
  visible-output / cut-off-tool-call checks, auto-continue nudges).
  Row writes are throttled to 1 s and go through /turn/row; steering is
  polled at step boundaries through /turn/steering; broadcasts go back
  over the bridge socket behind a `fence`.
- ToolSearch activation and the overflow-archive Read activation run in
  PrepareStep (`widenActiveTools`, with the Bash/Task companions).
- Every finished step is collected (`OnStepFinish`) and sent as
  `traceSteps` on /turn/finish; Node records them with
  `agentTracingService.recordStep` before finalize, so
  `/api/messages/:id/trace` has steps and stepCount.
- `threads/ws.go`: bridge ops `turn_run`, `turn_aborted`,
  `turn_activity`, `fence`. `server.go` wires `turns.New` only when
  `nodebridge.TurnsEnabled()`.

Node side (all marked `go-bridge(turns)`): `GoTurnBridge.begin` (+
async `classifyPrepared`; a throw adopts the turn as `classify-error`),
`/turn/row`, `/turn/steering`, Recall → usedMemories, injected parts on
tool answers, `capturedError` on finish, abort → `turn_aborted`,
Bash-stream / subagent activity → `turn_activity` (throttled to 1/s; it
also refreshes the bridge's 30-min idle), message_delta broadcasts from
Go feed `emitDebugDelta` (debug-SSE `source:"delta"` lines).
`contract.sh` gained `CT_LOG=<path>` (copies the sandbox server.log).

Deviations from the approved design:
- run_script is allowed. PTC is on by default, so excluding it excluded
  every turn. The script runs in Node through /turn/tool; its inner calls
  and `ptc_inner_call` broadcasts stay in Node.
- A partial initial active-tool set is allowed; Go widens it
  (ToolSearch / overflow Read). The large-catalog-without-initial-set
  guard (PM-011) stays.
- Activity is an explicit `turn_activity` op instead of Go inferring it
  from subagent broadcasts (Bash streaming does not broadcast through
  Go's view of the turn).
- No new normalized comparison test: the existing chat/thread/ws/messages
  contract tests run every eligible turn through Go under
  `ALMA_GO_TURNS=1` and pass unchanged, which is the stronger check.

Contract results (mac1): node, go, go-proxy all pass;
`ALMA_GO_TURNS=1 … go` passes with 26 turns started in Go; turns that
stayed in Node: 5 retry/edit, 1 prepare-error, 1 provider-unavailable
(all adopted or delegated as designed). Go unit tests pass on mac1 and
Windows (`./internal/... ./ai/...`).

Gaps (Node does these for its own turns; Go turns do not yet):
- Not ported: sanitizeStatelessResponseMessages, repairToolCall,
  repairUIMessageChunks, coalesceLatest, the thinking-signature binding
  ledger, recordRejection, refreshCacheMarkers per step,
  withStreamingFallback, withUniversalMultimodalInput, llmRequestHints
  and the per-turn SSE activity key header, raw SSE `source:"api"`
  debug lines, cacheWriteInputTokens (nil), the result.usage fallback.
- Trace steps arrive at finish, not live: a turn that Go aborts (stop,
  4 h max) records no steps (Node finalizes the op as aborted).
- Write-tool file touching is not mirrored.
- The inactivity timeout and the 4 h max abort only the Go loop; a Node
  tool already running keeps running until it notices the abort.
- Excluded by the allowlist (stay in Node): compaction-near turns, Gemini
  AttemptCompletion, ACP denial, retry/edit/regenerate, binary content,
  non-custom providers and the request-shape options above.

Risks / notes:
- message_added is sent even when the row already existed (idempotent
  on clients, but an extra event).
- Tool input is validated twice (Go schema check, then Node's tool).
- String lengths (truncation, previews) are bytes in Go vs UTF-16 units
  in Node; only matters at cut-off edges with non-ASCII text.
- awaiting `result.steps` has a 5 s timeout in Go; on timeout the outcome
  has no allSteps and turnEndReason falls back to the trace.
- claude-cli activity keys are irrelevant (never a custom provider).

## B4 design

Goal: close B3's gaps for every Go turn, then widen the allowlist one item
at a time (openai/anthropic, retry/edit, multimodal, request-shape
options, Responses API), each faithful to Node's streamTurn before it is
admitted. Gemini, ACP, Copilot, claude-subscription, plugin providers and
mid-turn compaction stay in Node.

Item 1 (every Go turn):
- Tool input validation happens once, in the SDK position. Each Go tool's
  Schema gets a Validate func that calls `POST /__alma_go/turn/validate
  {turnId, toolName, input}`; Node runs safeValidateTypes against the
  tool's real schema and answers `{success:true, value}` (wire form) or
  `{success:false, cause}`. Go wraps a failure as
  provider.TypeValidationError, so the error text matches the AI SDK's.
  /turn/tool then carries `validated:true` and Node skips its own check.
- repairToolCall: Go port of electron/tools/toolCallRepair.ts (key
  aliases, type coercion, enum case, WebFetch prompt fallback, tool-name
  aliases and namespace strip) set as StreamTextOptions.RepairToolCall.
- repairUIMessageChunks: iter.Seq2 filter between ToUIMessageStream and
  ReadUIMessageStream (open sets cleared on finish-step; a delta for an
  unopened id injects its -start; an -end for an unopened id is dropped
  with a "[StreamRepair]" log). coalesceLatest: not ported, on purpose
  (see B4 result).
- sanitizeStatelessResponseMessages: strip itemId from assistant
  non-reasoning, non-compaction parts of providers whose options have
  store:false; at turn start, each loop pass, and in PrepareStep.
- cacheWriteInputTokens from providerMetadata.anthropic
  .cacheCreationInputTokens; result.usage fallback when steps carry none.
- LLM fetch = Node's networkFetch with llmRequestHints: no retry, header
  timer from network.llmTimeout (Node's normalization and error text),
  settings.userAgent off loopback, request log lines to network-requests.log
  and the api SSE debug channel. The activity key is per turn by
  construction (the Go fetch wrapper is per turn).
- Raw SSE debug: Node sends `sse_debug_state {active}` on bridge connect
  and on change; while active Go sends `sse_debug {line}` per raw line, in
  stream order before the deltas it produced; Node calls emitSSEDebug.
- Live trace: OnStepFinish posts `/__alma_go/turn/trace {turnId, step}`;
  Node records it immediately (also after an abort while the turn is
  registered), so stopped / timed-out turns keep their steps.
- Abort propagation: finish carries `abortReason`
  ('inactivity_timeout'|'tool_execution_timeout'|'max_generation_time');
  Node finalizes the trace as aborted with that reason and aborts the
  turn's controller (running tools, bash, subagents) before error
  finalization. The 4 h cap also calls `/__alma_go/turn/abort` first so
  Node's tools stop at the same moment as Node's own watchdog.
- The "duplicate" message_added is left as is: Node's own stream path
  broadcasts the same events (see B4 result).
- Tracker lengths and slicing in UTF-16 code units, like JS strings.

Item 2 admission rule: goTurnStreamBlocker drops a `b3:` reason only when
Go reproduces the Node path for it, with a Go unit test and a contract
test that runs in node and go modes.

## B4 result

Item 1 is done as designed above (every Go turn). Additional fidelity
fixes found on the way:
- The chat model is server.ts `getAIModel`'s, not ai-model.ts's: the
  custom openai-chat case asks for no streamed usage and has no
  stream_options fallback, so Go's withStreamUsageFallback is gone.
- withUniversalMultimodalInput is ported (multimodal.go): dedupeToolCallIds
  + promoteToolResultImages on every request prompt, dedupeToolCallStream
  on every stream. getAIModel wraps every chat model with it.
- sentImages, the vision strip and the per-step cache-marker refresh
  (stepNumber > 0) run in PrepareStep in Node's wrapper order.
- coalesceLatest is deliberately not used. Node's snapshot loop body has
  no await, so its parked consumer resumes before the pump reads the next
  chunk and sees practically every snapshot; Node's coalescing only bounds
  readUIMessageStream's unbounded clone queue. Go's ReadUIMessageStream is
  pull-based (no queue), and a Go coalescer made fast streams skip their
  intermediate snapshots during the bridge round trips (text arrived as one
  part_add instead of text_append deltas — TestChatTurnStreamsAndPersists
  failed with ALMA_GO_TURNS=1). Iterating inline is the faithful form.

Item 2, admitted:
1. The `anthropic` provider type (createAnthropic, key/base URL from the
   DB, `anthropic-beta: interleaved-thinking-2025-05-14,
   fine-grained-tool-streaming-2025-05-14`; customHeaders are ignored as in
   getAIModel). Thinking-signature binding: Node computes the stale
   signatures of the handed-off history at prepare
   (`staleThinkingSignatures`, ledger.isStale against the turn's system
   prompt hash) and the current `thinkingDisabled`; Go's PrepareStep runs
   dropUnboundThinking after refreshCacheMarkers, logs the same
   `[ThinkingBinding]` line, switches thinking off for the rest of the turn
   when an open tool loop lost its thinking, and sends
   `{thinking:{type:'disabled'}}` per step. Finish carries
   `thinkingDisabled` and `lastSentModelMessages` (on error), so Node's
   thinkingBindingRejectionError / recordRejection path sees the same
   messages as after a Node stream. Tests: TestRunAnthropicTurn,
   TestDropUnboundThinking (turns), TestChatTurnAnthropicProvider
   (contract, node + go + go-proxy).

Item 2, not admitted (stopped here, each needs more than this stage):
- `openai` type → `b4:openai-responses-model`: getAIModel builds
  `openai(modelId)` (Responses API) for it; needs the Responses port and
  withHostedProviderTools first.
- Retry/edit (`b3:retry-or-edit`): needs the atomic path-replacement
  handoff (CLAUDE.md rule 9) between Node's replace slot and Go's 'first'
  row; not started.
- Multimodal (`b3:binary-content`): the wrapper is ported, but the
  history's file parts go through Node's text/DOCX conversion and the
  binary wire form; the handoff of those parts is not verified.
- Request shape (`b3:custom-headers`, `b3:model-headers`, `b3:extra-body`,
  `b3:max-completion-tokens`), Responses API (`b3:responses-api`,
  `b3:api-format:*`), Gemini, native context, large catalogs without an
  initial active set, models without function calling, near-compaction.

Known deviations of admitted turns:
- withHostedProviderTools is not ported. It only acts on provider-executed
  tool calls, which neither openai-chat custom providers nor the anthropic
  provider (Alma declares no Anthropic server tools) produce, so it is a
  no-op for admitted turns; it is required before the Responses API.
- Thinking binding: a ledger change by another turn while this one streams
  is not seen (Go uses the handoff snapshot); signatures recorded within the
  turn carry the same system prompt hash, so they are never stale.
- Signatures carried only in providerMetadata (not providerOptions) are not
  read by Go's model-message parse.
- The assistant's first row gets the same message_added sequence as on
  Node's stream path, which B3 flagged as a duplicate; it is Node-faithful,
  so it was left unchanged.

Verification (mac1, sequential): tsc (no errors in touched files);
vitest electron (only rtkInvocationShell, browserAppleScript fail);
server-go go vet + go test; contract node / go / go-proxy all pass;
`ALMA_GO_TURNS=1 … contract.sh go`: 28 turns stream in Go (B3: 26; the
two new ones are TestChatTurnAnthropicProvider's), 7 stay in Node —
5 × b3:retry-or-edit, 1 × prepare-error, 1 × provider-unavailable (both
adopted by Node, expected); TestWsWorkspaceFileWatch failed once under
load and passes alone. win-run go test ./internal/... ./ai/... passes.

Default-on readiness checklist:
- [x] Item 1 gaps closed for every Go turn.
- [x] custom openai-chat and anthropic provider types.
- [ ] Responses API + withHostedProviderTools (unlocks `openai`, custom
      responses providers).
- [ ] Retry/edit with an atomic replacement handoff.
- [ ] Multimodal history handoff.
- [ ] customHeaders / model headers / extraBody / useMaxCompletionTokens /
      proxy.
- [ ] Mid-turn compaction (prepareStep) — then drop `b3:near-compaction`.
- [ ] Gemini, ACP, Copilot, claude-subscription, plugin providers (or keep
      them in Node permanently and make default-on mean "everything else").
- [ ] A soak period with ALMA_GO_TURNS=1 on a real profile with no
      VanishGuard event.

## B5 design

Widen the Go-turn allow-list, in this order, each item only once it is
Node-faithful (stop at the first one that needs more than this stage).

1. Request shape. server.ts getAIModel (chat) is the reference, not
   ai-model.ts:
   - Model-level `customHeaders` / `extraBody` are NOT applied to chat
     turns (only ai-model.ts utility calls and image generation read them),
     so Go ignoring them is already faithful. Drop `b3:model-headers` /
     `b3:extra-body`; a contract test pins that neither reaches the model.
   - Provider `customHeaders` (custom type): JSON.parse of the DB string;
     a parse failure logs `Failed to parse custom headers:` and sends none.
     Go reads `custom_headers` from the providers row and passes the parsed
     object as the SDK provider's `headers` (openaicompat / openai /
     anthropic Settings.Headers). A value that is not a plain object of
     string values keeps the turn in Node (`b5:custom-headers-shape`), so
     Go never has to reproduce JS's coercion of numbers/arrays.
   - `useMaxCompletionTokens`: getAIModel's customFetch, as a Go fetch
     wrapper outside the network fetch: parse the body (JS-ordered JSON);
     if `max_tokens` is a key, add `max_completion_tokens` at the end, delete
     `max_tokens`, re-serialize; the request headers become
     `{...init.headers, ...customHeaders}` (object spread over the SDK's
     lowercase header record: equal keys overwrite, otherwise appended).
     Without `max_tokens` the request passes through untouched.
   - Proxy: LLMFetch reproduces Node's manual/none/env modes; the `system`
     mode (Chromium resolveProxy) is not reproducible in Go, so a turn whose
     proxy setting is `system` either resolves through a Node bridge call or
     stays in Node (`b5:system-proxy`) — decided at implementation.
2. Binary content. Node converts file parts (PDF/DOCX/text → text, vision
   strip/preprocess) before the handoff; the wire form sends bytes as
   base64 and URLs as hrefs. Go must parse those parts and run the SDK's
   download/media-type steps exactly; then drop `b3:binary-content`.
   Contract: an image and a PDF in history, request body asserted in both
   modes.
3. Responses API. Port withHostedProviderTools (electron/tools/
   hostedProviderTools.ts) as Go LanguageModelMiddleware on every Go turn
   model (getAIModel wraps every non-ACP model with it); hosted image
   results are persisted through Node (persistInlineDataUrlToCache) or an
   equivalent. dbModel gains: `openai` type → openai.New({apiKey, baseURL
   || undefined}).Responses(modelId) (gpt-5* logs `[openai] Using Responses
   API for model:`); custom `openai-responses` format (or isResponseAPI) →
   createOpenAI({apiKey, baseURL, headers}).responses; custom `anthropic`
   format → createAnthropic({apiKey, baseURL || undefined, headers}) with no
   beta header. providerOptions (`openai.store=false`, forced reasoning)
   already come from Node's prepare. Drop `b4:openai-responses-model`,
   `b3:responses-api`, `b3:api-format:*` for the ported formats.
4. Retry/edit. Node already owns the atomic replacement (rule 9):
   prepareTurn (shared with Go turns) stops the superseded turn, saves an
   edited user message with replaceAtMessageId, and prepare computes the
   retry insertOptions `{parentId, slotId, depth, appendToActivePath,
   replaceAtMessageId}`. Go's 'first' row op calls databaseService.addMessage
   with exactly those options, whose single SQLite transaction does
   beginReplaceAtSlot + insert + activePath append. beginStream sets
   attempt.retryReplacementStorageId, so finalizeTurnError's
   LLM_EMPTY_STREAM rollbackFailedReplacement runs for Go turns too. So the
   Go side needs no new write path; the item is admitted once contract
   tests show retry, edit and regenerate end in the same thread state in
   node and go modes (including the empty-stream rollback).

## B5 result

All four items are admitted. goTurnStreamBlocker now admits the `custom`
(every apiFormat), `anthropic` and `openai` provider types.

1. Request shape (`requestshape.go`).
   - Provider customHeaders:
     - Go parses the same JSON. The result becomes the SDK's `headers`
       for openai-chat, openai-responses and anthropic, with names
       lowercased so custom headers win over the SDK's own headers as
       they do in JS.
     - A value that is not a plain object of valid string headers stays in
       Node (`b5:custom-headers-shape`). Empty, unparsable and `null` values
       go to Go and mean no headers, as in Node. Node's prepare already
       logs the parse failure.
   - useMaxCompletionTokens: a fetch wrapper ports getAIModel's customFetch.
     - It renames max_tokens with JS-ordered JSON.
     - It spreads `{...init.headers, ...custom}` over the SDK's lowercase
       record, so a mixed-case custom name is sent twice and joined with
       ", ", as fetch's Headers does. The contract test pins this.
   - A model's customHeaders/extraBody are not read by chat getAIModel, so
     they are ignored in both modes. The contract test pins that neither
     reaches the model.
   - Proxy: manual/env/none behave as before (LLMFetch). These stay in Node:
     - `b5:system-proxy`: Chromium's resolveProxy has no Go equivalent.
     - `b5:proxy-port`: a non-integer port.
   - A custom provider with no baseURL stays in Node
     (`b5:custom-no-base-url`). The SDK would get `baseURL: ''`, and Go
     would fail differently.
2. Binary content. The handed-off file parts (data: URLs, Node's text
   conversion) produce the same request in both modes.
   TestB5BinaryContentHistory checks the image_url part and the converted
   text file. The `b3:binary-content` reason is dropped.
3. Responses API.
   - `ai/openai` now covers every hosted output item, provider-options
     validation and tool_search history. Its goldens come from
     @ai-sdk/openai 4.0.15: 52 cases, 28 of them new.
   - `hosted.go` ports withHostedProviderTools for both generate and
     stream:
     - xAI and freeform server calls are flagged and closed.
     - Held input chunks are released.
     - The finish reason settles to stop.
     - Hosted image results are persisted through the new
       `/__alma_go/turn/persist-image`, which calls Node's
       persistInlineDataUrlToCache.
   - dbModel builds these models:
     - `openai` → openai.New({apiKey, baseURL||default}).Responses.
     - custom `openai-responses` / isResponseAPI → Responses with headers.
     - custom `anthropic` → Messages with headers and no beta header.
   - The `[openai] Using Responses API` line is logged only by Node's
     prepare.
4. Retry/edit/regenerate. Node already owns the atomic replacement (rule
   9): Go's 'first' row write calls addMessage with the replaceAtMessageId
   insertOptions in one transaction. beginStream's retryReplacementStorageId
   lets LLM_EMPTY_STREAM's rollbackFailedReplacement run for Go turns.
   TestB5RetryEmptyStreamRollback covers an empty first attempt that rolls
   back before the retried answer takes the slot. The existing
   TestThreadFlow* retry/edit/regenerate tests now stream in Go.

Tests:
- Unit tests (`internal/turns/b5_test.go`): custom header parsing, the
  max-completion-tokens rewrite and header spread, and the hosted-tools
  sniff, rewrite and stream cases ported from hostedProviderTools.test.ts.
- `ai/openai` goldens.
- Contract tests (`ct_b5_turn_go_test.go`): the B5 header/max-tokens,
  OpenAI Responses, custom Responses, custom Anthropic, binary content and
  empty-stream retry cases.

Verification (mac1, sequential):
- tsc: clean.
- vitest electron: only rtkInvocationShell fails, a known mac1-env failure.
- go vet + go test ./...: pass.
- Contract node / go / go-proxy: all pass.
- `ALMA_GO_TURNS=1 … contract.sh go`: 50 turns stream in Go (B4: 28) and
  2 stay in Node, both expected: prepare-error (adopted) and
  provider-unavailable.
- win-run go test ./internal/... ./ai/...: passes.

Remaining kind:'node' reasons:
- `b3:provider-not-custom`: google and every other type.
- `b5:custom-headers-shape`, `b5:custom-no-base-url`, `b5:system-proxy`,
  `b5:proxy-port`.
- `b3:gemini`, `b3:native-context`, `b3:large-catalog`,
  `b3:no-function-calling`, `b3:near-compaction`.

Known deviations:
- Responses port gaps that only matter for things Alma never sends:
  provider-declared tools and their history forms.
- No fallback to a part's providerMetadata for itemId.
- zod and V8 error wording is not reproduced.
- A header case-collision fix in ai/openai points to the same bug in
  providerutils for the other providers (headers given per call that
  differ only in case). Alma passes no per-call headers that collide, but
  this has not been audited.

Default-on readiness checklist (updated):
- [x] Item 1 gaps closed for every Go turn.
- [x] custom openai-chat and anthropic provider types.
- [x] Responses API + withHostedProviderTools (`openai`, custom responses,
      custom anthropic format).
- [x] Retry/edit with an atomic replacement handoff (Node-owned, rule 9).
- [x] Multimodal history handoff.
- [x] customHeaders / model headers / extraBody / useMaxCompletionTokens /
      manual+env proxy (system proxy stays in Node).
- [ ] System proxy via a Node resolveProxy bridge call (or keep it in Node).
- [ ] Mid-turn compaction (prepareStep), then drop `b3:near-compaction`.
- [ ] Gemini, ACP, Copilot, claude-subscription, plugin providers (or keep
      them in Node permanently and make default-on mean "everything else").
- [ ] A soak period with ALMA_GO_TURNS=1 on a real profile with no
      VanishGuard event.

## B6 design

Admit the remaining kind:'node' reasons, in order, each only once Go is
Node-faithful. A reason that needs more than this stage stays, with its
cause written down.

1. Header case (done, 8c9a7507). `providerutils.CombineHeaders` drops an
   earlier key that differs only in case (JS normalizeHeaders: last write
   wins). Every provider's `headers()` merges `Settings.Headers` through it.
2. Provider types. dbModel mirrors server.ts getAIModel per type, with the
   same defaults (Node's prepare built its own aiModel, so the per-type
   `Using baseURL` log lines are already printed by Node):
   - google → google.New({apiKey, baseURL||default}).LanguageModel.
   - moonshot / volcengine / zai-coding-plan / ollama → openaicompat with
     getAIModel's name and default base URL (ollama: apiKey || 'ollama').
   - kimi-coding-plan → anthropic + beta header, default
     https://api.kimi.com/coding/v1 (effective type 'anthropic').
   - azure → resourceName from the base URL with getAIModel's regex;
     apiVersion undefined for isResponseAPI else apiVersion||2024-08-01-preview;
     deployment URLs unless isResponseAPI; .responses / .chat.
   - openrouter → Chat(modelId, {parallelToolCalls}); prepare's
     `disableParallelToolCalls` crosses the wire as a new field.
   - deepseek → deepseek.Chat for chat models. The DeepSeek Responses
     models (createDeepSeekResponsesFetch + makeDeepSeekResponsesStateless)
     stay in Node: `b6:deepseek-responses`.
   - cloudflare-ai-gateway → anthropic (+beta) / google / openai by the URL.
   - Stay in Node: aihubmix (metadata fetch + its own models), opencode-go,
     copilot, claude-subscription, acp, plugin providers.
   Gemini (`b3:gemini`): port streamTurn's AttemptCompletion handling when
   isGeminiTextModel and AttemptCompletion is a selected tool:
   stopWhen gains hasToolCall('AttemptCompletion'); prepareStep (step > 0,
   after ToolSearch widening) appends the reminder to the step messages
   under CompletionRecovery's step-reminder budget (3) once any step called
   another tool; after the stream (after steering, before auto-continue)
   the retry check with CompletionRecovery.shouldRetry appends response
   messages + reminder and continues in the same bubble (RowRead seed);
   same-bubble auto-continue is off for that config. Log lines verbatim.
3. Mid-turn compaction. The prepareStep compaction block moves into one
   Node method shared by streamTurn and a new bridge endpoint
   `/__alma_go/turn/compact`. Go calls it from prepareStep (step > 0, not
   native context, autoCompact on, contextWindow and a summary model
   present, spacing gate) with the step messages, the active tool names,
   the previous step's usage and tool messages, and its per-call state
   (lastCompactionStep, compactionRewroteModelList, turnStepsBeforeThisCall,
   streamCallIndex). Node does the estimate, broadcasts, compactModelMessages,
   persistCompactionResult (Node stays the single writer) or the live-only
   record, and the truncation fallback, and returns the new messages, the
   new state, the signatures to treat as stale (thinkingBindingLedger
   invalidate) and the liveCompaction for the outcome. Go keeps the
   watchdog alive with a 5 s heartbeat while it waits, and the step limit
   gains +1 after a compaction (allowOneExtraStepAfterCompaction).
   `b3:near-compaction` and `b3:native-context` (which only skips this) drop.
4. Other reasons:
   - `b3:large-catalog`: Node applies streamTurn's PM-011 guard
     (captureWarning + buildInitialActiveTools([])) to the prepared turn
     before the handoff, through the same helper streamTurn uses.
   - `b3:no-function-calling`: getAIModel wraps the model with
     @ai-sdk-tool/parser's hermesToolMiddleware; porting that library is
     more than this stage, so it stays.
   - `b5:system-proxy`, `b5:proxy-port`, `b5:custom-no-base-url`,
     `b5:custom-headers-shape`: decided at implementation (see B6 result).
5. Binary content: contract tests with a PDF and a DOCX in history assert
   the same request body in node and go modes.

## B6 result

Commits: 8c9a7507 (header case), 412b8d44 (design), 7e9fadf5 (provider
types + Gemini), 4013b172 (compaction, native context, large catalog),
565296bd (PDF/DOCX), plus this result.

1. Header case. Every provider's `headers()` merges through
   `providerutils.CombineHeaders`, which follows JS normalizeHeaders: the
   last write wins whatever its case. Each provider has a unit test.
2. Provider types (`internal/turns/providertypes.go`, typedModel):
   - Admitted: google, moonshot, volcengine, zai-coding-plan, ollama,
     kimi-coding-plan, deepseek (chat models), openrouter
     (parallelToolCalls), cloudflare-ai-gateway (anthropic / google /
     openai by URL). azure is ported (unit-tested) but not admitted;
     see `b6:azure` below.
   - Gemini's AttemptCompletion is ported: stopWhen, the prepareStep
     reminder under the 3-reminder budget, the same-bubble retry, and
     CompletionRecovery.
   - Contract tests: TestB6ChatProviderTypes, TestB6GatewayProviderTypes
     and TestB6GeminiAttemptCompletion.
   - Unit tests: TestTypedModelRequests (URL and auth per type, azure
     included) and TestCompletionRecovery.
3. Mid-turn compaction. streamTurn's prepareStep block is now
   `prepareStepCompaction` in server.ts (it moved; it was not rewritten),
   and Node turns call it too.
   - Go turns call it through `POST /__alma_go/turn/compact`, so Node
     stays the only writer of persistCompactionResult, the indicator row
     and the broadcasts.
   - Go (`internal/turns/compaction.go`) holds the closure state Node's
     streamTurn held: lastCompactionStep, allowOneExtraStep,
     rewroteModelList, liveCompaction, turnStepsBeforeThisCall and
     streamCallIndex. It resets that state per streamText call, applies
     the spacing gate, adds the +1 step limit, heartbeats the watchdog
     every 5 s and puts liveCompaction in the outcome.
   - The exchange has two phases. With the provider's usage known, the
     first call carries no messages. Node answers `need-messages` only
     when the trigger fires, and the second call (quiet: no duplicate
     measurement log, no rememberFixedOverhead) carries them.
   - Tests: TestMidTurnCompaction* (unit) and TestB6MidTurnCompaction
     (contract). The contract test seeds 5 turns, then reports 190k input
     tokens in a 200k window. Both modes compact the 4 oldest messages,
     persist 4 marks and 1 indicator, send the next step the summary plus
     the kept tail, and log the same numbers (190159 → 4871).
4. Other reasons:
   - `b3:native-context` dropped. It only skipped the client summariser,
     which Go skips too (UsesNativeContextManagement), and the
     providerOptions' contextManagement reaches the Go SDKs.
     TestB6NativeContextManagement covers Anthropic compact_20260112 and
     OpenAI Responses compaction.
   - `b3:large-catalog` dropped. guardActiveToolsInvariant (PM-011) runs
     in beginStream before the hand-off, as in streamTurn. It has no
     contract test, because building a catalog of more than 40 tools
     needs MCP fixtures.
   - Kept, with the reason for each:
     - `b3:no-function-calling`: getAIModel wraps the model in
       @ai-sdk-tool/parser's hermesToolMiddleware, which has not been
       ported (a library-sized port).
     - `b5:system-proxy`: needs Chromium resolveProxy, which would mean a
       per-request Node bridge call.
     - `b5:proxy-port`: a non-integer port.
     - `b5:custom-no-base-url`: the SDK gets `baseURL: ''` and fails in
       JS-specific ways.
     - `b5:custom-headers-shape`: header values that are not strings
       (JS coercion) or names that are not valid.
     - The last three are misconfigurations that only reach an error
       path, and Go would word the error differently.
     - `b6:deepseek-responses`: the DeepSeek Responses fetch rewrite and
       stateless wrapper are not ported.
     - `b6:azure`: typedModel ports it, and unit tests cover the URLs,
       api-version and api-key, but the contract mock cannot serve
       `https://<resource>.openai.azure.com`. Admitting it needs an
       injectable host (for example a test-only DNS override) for a
       node-vs-go request check.
     - `b6:provider-type:*`: aihubmix, opencode-go, copilot,
       claude-subscription, acp and plugin providers. Their ownership is a
       separate question.
5. PDF/DOCX. TestB6PdfDocxContent sends a PDF and a DOCX in the first
   message, then replays them in a second turn, for anthropic (document
   block), google (inlineData), openai (input_file) and moonshot (Node's
   saved-for-tools note). Every turn streams in Go in go mode.
   - The request bodies from a node run and a go run (CT_B6_DUMP) were
     diffed. After normalising timestamps and ids, they are identical
     except for the sandbox's temp directory in the system prompt.
6. Verification (mac1, run one after another; Windows through win-run):
   - tsc (tsconfig.node.json): clean.
   - vitest electron: only the known mac1-env failures
     (rtkInvocationShell, browserAppleScript) remain. The files that
     failed under load were rerun alone: 8 files, 166 tests, all pass. They
     include go-turn-bridge.test.ts, which now covers `/turn/compact`:
     null → -Infinity on the wire, the compacted result's state, 400, 404,
     and the aborted turn.
   - `go vet ./...` and `go vet -tags contract ./contract/`: clean.
     `go test ./...`: 56 packages ok.
   - Contract runs: node ok (151 s), go ok (131 s), go-proxy ok (160 s).
   - Switch-on (`ALMA_GO_TURNS=1 ... contract.sh go`): ok. 86 turns
     stream in Go and 2 stay in Node, both deliberate test cases:
     `provider-unavailable` and `prepare-error, adopted`. No b3/b5/b6
     reason fires anywhere in the suite.
   - win-run `go test ./internal/... ./ai/...`: 56 packages ok.

Remaining `kind:'node'` reasons: `b3:no-function-calling`,
`b5:system-proxy`, `b5:proxy-port`, `b5:custom-no-base-url`,
`b5:custom-headers-shape`, `b6:deepseek-responses`, `b6:azure`,
`b6:provider-type:*` (aihubmix, opencode-go, copilot, claude-subscription,
acp, plugin providers).

Known deviations and risks:
- Compaction over the bridge. When the trigger fires, the step's
  messages cross the wire as JSON, and binary file parts go as base64.
  That is a large body on image- or PDF-heavy threads. Node's token
  estimate gets the same parts, so the decision matches, but the
  round-trip costs time on top of the summary call.
- Every step that passes the spacing gate costs one extra local bridge
  round-trip, even when compaction does not fire. The call has no
  messages when usage is known.
- If a `/turn/compact` call fails, Go logs the failure and goes on
  without compacting that step. Node's in-process call cannot fail that
  way. The turn can then hit the provider's context limit where Node
  would have compacted.
- The PM-011 large-catalog guard has no contract test, only the shared
  Node code path.
- azure is unit-tested only, with no node-vs-go request check.
- For cloudflare-ai-gateway, the provider is picked by a substring of the
  base URL. This copies getAIModel, including its quirks.

Default-on readiness checklist (B6):
- [x] Item 1 gaps closed for every Go turn.
- [x] custom openai-chat and anthropic provider types.
- [x] Responses API + withHostedProviderTools.
- [x] Retry/edit with an atomic replacement handoff (Node-owned, rule 9).
- [x] Multimodal history handoff, plus PDF/DOCX request parity.
- [x] customHeaders / model headers / extraBody / useMaxCompletionTokens /
      manual+env proxy; header case fixed for every provider.
- [x] Mid-turn compaction (prepareStep) through `/turn/compact`;
      `b3:near-compaction` dropped. Native context management admitted.
- [x] google (Gemini AttemptCompletion), deepseek chat, openrouter,
      moonshot / volcengine / zai / ollama / kimi-coding-plan,
      cloudflare-ai-gateway.
- [ ] azure: an injectable host for the contract mock, then admit it.
- [ ] deepseek Responses models (fetch rewrite + stateless wrapper).
- [ ] No-function-calling models (hermesToolMiddleware port), or keep
      them in Node permanently.
- [ ] System proxy through a Node resolveProxy bridge call, or keep it in
      Node.
- [ ] Decide that copilot, claude-subscription, ACP, aihubmix,
      opencode-go and plugin providers stay in Node permanently, so that
      default-on means "everything else". The b5 misconfiguration reasons
      fall under the same decision.
- [ ] A soak period with ALMA_GO_TURNS=1 on a real profile, with no
      VanishGuard event and no `[AutoCompact:prepareStep] ... bridge call
      failed` lines.

## Threads HTTP

Package `internal/threadshttp`, group `threads-http`. It is wired with one
Register line in server.go and uses `DB` plus `Bridge.ThreadSync`. There are
no Node changes.

Routes now in Go:

| Route | Node handler |
| --- | --- |
| GET /api/threads | getThreads (`ids`, `fields=list`, `showExternal`) |
| POST /api/threads | createThread |
| PUT /api/threads/:id | updateThread |
| PUT /api/threads/:id/sidebar-pin | setThreadSidebarPin |
| GET /api/threads/:threadId/messages | getMessages (plain list and `page=1`) |
| GET /api/threads/:threadId/subagent-messages | getSubagentMessages |
| POST /api/messages/:messageId/switch-version | switchMessageVersion |
| DELETE /api/messages/:messageId | deleteMessage |
| GET /api/threads/:id/goal | getGoalApi (B8) |
| GET /api/threads/:id/loop | getLoopApi (B8) |
| GET /api/threads/:threadId/missions/:missionId/harness | getMissionHarnessTimeline (B8) |
| GET /api/threads/:threadId/file-writes | getThreadFileWrites (B8) |
| GET /api/threads/:threadId/diff-stats | getThreadDiffStats, cache upsert included (B8) |
| GET /api/threads/:threadId/traces | getThreadTraces (B8) |
| GET /api/messages/:messageId/trace | getMessageTrace, JSON and `format=tree` (B8) |

How Go stays the faithful single writer:
- No Node-memory state is reported. `isGenerating` is the column, which is
  also what Node returns from these routes.
- Each write is one BEGIN IMMEDIATE transaction on a connection with
  `foreign_keys` ON, as Node's connection has. Any SQL error rolls back and
  defers to Node, because the 500 text would be better-sqlite3's.
- Broadcasts go through `/__alma_go/refs-effect` →
  `broadcastThreadSync`. That keeps Node's side effects: the
  channel-mapped-thread filter, the `thread.created` plugin hook,
  personal-agent forwarding and teamCore forwarding. They are sent after
  the commit and before the response, in Node's order.
- Sidebar pin broadcasts the evicted thread first, then the target.
  `message_deleted {id, threadId}` is what clients turn into a
  ledger tombstone (`addTombstone`).
- Without a ThreadSync bridge, every write defers to Node.
- updateThread keeps the DB layer's semantics:
  - metadata merges into the stored value;
  - the activePath guard drops entries with no message row;
  - `skipUpdatedAt` is honoured;
  - `sidebarPinSlot` is stripped.
- switch-version runs selectVersion and its updateThread in one
  transaction. It returns the unfiltered newActive, as Node does.
  Sibling order is createdAt `localeCompare`; it is reproduced only for
  strict toISOString text and defers otherwise.
- deleteMessage runs in one transaction: the row, `gallery_images`,
  `messages_fts`, `reference_links` (the last two swallow errors, as Node
  does), and the thread's `updated_at`.

These inputs defer to Node before any write:
- `enableArtifacts` that needs a new artifact workspace (directory plus row).
- A body, or stored metadata that would be rewritten, containing a
  lone-surrogate escape.
- A non-string title or model.
- A truthy non-string `defaultWorkspaceId`.
- A project-config text longer than cleanText's limit.
- An unparsable settings or project_config JSON.
- An `id` key in a PUT body.
- An empty SET.
- A metadata value whose spread is a string or an array.
- A repeated query key, a `;`, or invalid UTF-8 in the query.

Routes left in Node, with their blockers:
- GET /api/threads/:id: getThreadWithMessages does lazy repair writes and
  a chronology `thread_updated` broadcast, repairs stale artifact
  workspaces, extracts images to disk (extractAndPersistImages), and
  slims messages with gallery lookups.
- DELETE /api/threads/:id, POST /api/threads/batch-delete, POST
  /api/channels/telegram/clear-inactive: they abort activeGenerations,
  clean up ACP sessions, kill terminal sessions, delete the diff-stats
  cache, and trash the orphaned workspace.
- POST /api/threads/archive: threadArchiver (Node service).
- POST /api/threads/:id/branch: buildBranchTitle and the
  getThreadWithMessages repair path.
- POST /api/threads/:id/activate: pluginManager.setActiveThreadId (Node
  memory).
- POST /api/threads/:id/switch: channelMappingService.setActiveThread.
- POST /api/threads/:id/compact: an LLM call.
- goal and loop PUT/DELETE: they start turns and own the loop scheduler
  (the GETs are in Go since B8).
- GET subagents/live: subagentAccumulators (Node memory).
- GET agent-crew: taskManager.getTask (Node memory) for each crew task.
- GET context-usage: model catalog and token estimation.
- POST /api/messages/:id/rollback: snapshot file restore.
- POST /api/messages/:id/reactions: JS emoji regex, enrichMessageForBroadcast
  and indexMessageTimeClues.
- These control generation and stay in Node by rule: notify,
  inject-test-message, send-photo, send-document, acp-commands, providers,
  and all of /api/chat/*.

Risks:
- `fields=list` uses `json_valid`/`json_remove` from Go's SQLite build
  (ncruces). Node uses better-sqlite3's. Both are recent SQLite, but they
  are two builds.
- The `ids=` list has no ORDER BY, and neither does Node's. Both return
  SQLite's scan order on the same file, but that order is not a contract.
- A broadcast that fails after the commit is logged, not retried. Node's
  own in-process broadcast cannot fail that way.
- Node's getWorkspaceById parses the whole workspace row, so a corrupt
  JSON column there makes createThread throw a 500. Go only checks that
  the row exists.
## B7 design

Admit turns that use MCP tools and the MCP resource tools. Go already owns
every MCP connection (`mcpclient.Manager`), so a Go turn runs those calls
in its own loop. Today Node's execute calls back into Go's
`/__alma_go/mcp`; a Go turn would make two hops to do one call.

What stays the same:
- Node still builds the tool set. Naming (`buildMCPToolId`), schemas
  (jsonSchemaToZod → JSON schema), the enabledMCPServerIds and auto
  selection, and the resource tools' presence all come from prepareTurn,
  as they do now. /turn/validate still runs the zod schema.
- Built-in and skill tools still run through /turn/tool. Plugin tools
  stay `kind:'node'` (`plugin-tools`).

Admission (server.ts, `go-bridge(turns) B7`): classifyTurn drops both
`mcp-tools` returns. classifyPrepared accepts a tool tagged with
`MCP_TOOL_META` (a symbol mcp-client.ts puts on getMCPToolSet's and
getMCPResourceToolSet's tools; wrapToolsWithHooks' spread keeps it).

Handoff (go-turn-bridge.ts). When mcpClientManager runs on the Go server:
- each MCP tool entry gains `mcp: {server, tool, safetyMode}`, and each
  resource tool entry gains `mcp: {resource: 'list'|'read', safetyMode}`.
  safetyMode is getToolResultSafetyMode(id) at prepare (the `_meta` /
  description directive override).
- the turn gains `mcpDirect: {timeoutMs, longTimeoutMs, maxTimeoutMs,
  overflow}` (ALMA_TOOL_TIMEOUT_*, ALMA_TOOL_OVERFLOW as Node read them),
  only when nothing in the wrapper would change the call. That means no
  tool.willExecute, tool.didExecute or tool.onError handlers, not the
  personal agent's main thread (noteToolCall), and not a personal
  background turn (gate). Otherwise MCP tools run through /turn/tool as
  before.

Go (`internal/turns/mcp.go`). An MCP call with `mcpDirect` is
wrapToolExecute + the MCP execute + toModelOutput:
1. visionToolBlockReason: a `/screenshot/i` name without visionInput
   returns the block text.
2. normalizeMCPToolArgs: healToolInput against the server's current
   inputSchema (Manager.View), kept only when it changed.
3. Manager.CallTool under resolveToolTimeoutMs. A timeout returns the
   wrapper's timeout text. A call error becomes
   `{__mcp_error: true, message}`. The turn's abort ends the call and the
   tool with "Generation stopped".
4. cleanToolResult, ported. Strings are measured in UTF-16 units, and the
   overflow spill writes into Node's OVERFLOW_DIR with the same name, hash
   and pruning.
5. Secret redaction: Go checks with a superset of containsSecret (the same
   patterns, case folding that is no narrower than JS). The masks register
   process-local secret refs in Node, so when Go finds a possible secret,
   or a cut would split a surrogate pair, the raw result goes to a new
   `/__alma_go/turn/tool-result`, where Node runs cleanToolResult and
   toModelOutput in the turn's context. The common path has no Node call.
6. toModelOutput, ported (error-text, content parts with text, file and
   resource, and the JSON text fallback).
7. Resource tools: mcp_list_resources from Manager.View (all servers when
   server_name is given, initialized ones otherwise), and mcp_read_resource
   from Manager.ReadResource, with the same strings and errors.
8. Rearview visits (✓ / !) are queued. They ride on the turn's next
   /turn/tool or /turn/finish (`rearview: [{tool, mark}]`), and Node
   visits them in the turn's context before it runs that tool or
   finalizes, so the chain is complete before end().

Deviations (documented, deliberate):
- The hook and personal checks are a snapshot taken at prepare. A plugin
  that registers a tool hook mid-turn takes effect from the next turn.
- A timeout or abort cancels the MCP request. Node raced it and left the
  request running until the SDK's 10-minute limit.
- No responsiveness-diagnostics ring entry for direct MCP calls.
- `alma send` injected parts are picked up on the next Node call, not
  after each MCP call.

Tests: Go unit tests with a fake MCP host (cleaner goldens, toModelOutput,
timeout, error, abort, resource tools, the fallback). Contract test
`ct_b7_mcp_turn_go_test.go` uses the stdio fixture with extra B7 tools
(image, embedded resource, long text that compacts and spills, isError, a
JSON-RPC error, a secret). It runs in node, go and go-proxy modes and
checks that the tool results in the next model request and the persisted
tool parts are the same in each.

## B7 result

Commits: fdff2fdb (design), plus this result.

1. Admission. classifyTurn no longer returns `mcp-tools`. classifyPrepared
   accepts tools tagged `MCP_TOOL_META` (getMCPToolSet,
   getMCPResourceToolSet). Plugin tools stay `plugin-tools`.
2. Handoff. go-turn-bridge tags MCP tools with
   `mcp: {server, tool, safetyMode}` and resource tools with
   `mcp: {resource, safetyMode}`. The turn carries `mcpDirect` (the tool
   timeouts and the overflow dir) only when `mcpDirectAllowed` holds: no
   tool.* plugin hooks, not the personal agent's main thread, and not a
   personal background turn. Without it, MCP calls go through /turn/tool as
   before.
3. Go (`internal/turns/mcp.go`) has the vision block, schema healing,
   CallTool under resolveToolTimeoutMs (timeout text, `__mcp_error`,
   abort), cleanToolResult (UTF-16 lengths, compaction, scaling, spill
   into Node's overflow dir with the same name and hash), toModelOutput,
   and mcp_list_resources / mcp_read_resource. Rearview ✓/! visits are
   queued and ride on the next /turn/tool, /turn/tool-result or
   /turn/finish.
4. Node fallback. `POST /__alma_go/turn/tool-result` runs cleanToolResult
   and toModelOutput in the turn's context. It is used when Go's
   containsSecret superset matches (the masks are Node secret refs), when a
   cut would split a surrogate pair, or when spilling has no overflow dir.
   In the contract run, it fires once per turn (the b7_secret call).
5. Parity fix in the Go AI SDK port. When a ToolResultContent file item is
   serialised, its key order now follows the JS object it came from:
   - "file": `{type, mediaType, filename, data}`
   - legacy "file-data": `{type, data, filename, mediaType}`
   - the others: `{type, data, mediaType}`

   This matters because a chat-completions tool message is the
   JSON.stringify of the content, so the order reaches the model.
   Before the fix, Go and Node sent different bytes for embedded resource
   blobs. `ToolResultContent.Order` (json:"-") carries the order, and
   TestToolResultFileKeyOrder covers it.
6. Marker truncation. When the scaled budget is shorter than Node's
   compaction marker, Node cuts the marker too (compactByChars slices to
   maxChars), so the spill path can be cut off. Go does the same.
   TestCleanerScalesDownAndSpills pins this.
7. Tests.
   - Unit, with the fakeMCP host: TestMCPDirect* (call, error, timeout,
     secret fallback, vision block, abort), TestMCPWithoutDirectGoesToNode,
     TestMCPResourceTools, TestMCPModelOutput, TestCleaner* and
     TestToolTimeouts.
   - vitest: go-turn-bridge.test.ts has a "B7 (direct MCP calls)" block,
     and toolHooks.mcpDirect.test.ts covers mcpDirectAllowed and
     toolTimeoutSettings.
   - Contract: TestB7MCPTurnChat (moonshot) and TestB7MCPTurnAnthropic
     (kimi-coding-plan). Each runs 14 parallel calls: echo, integer
     schema, image, embedded text/blob/link/audio, long ANSI/CRLF text
     that compacts and spills, empty, structured, isError, a JSON-RPC
     error, a secret, list resources, and read resource (text, blob,
     missing).
   - The tool results in the next model request and the persisted tool
     parts are compared against testdata/b7-mcp-turn.golden.json, which
     was taken from node mode. Only the server name, the overflow dir and
     the spill hash are normalised; the secret masks are deterministic.
8. Verification (mac1, run one after another; Windows through win-run):
   - tsc (tsconfig.node.json): clean.
   - vitest electron, under a mac1 load average of about 800 (simulators
     and an emulator were running): besides the known rtkInvocationShell
     and browserAppleScript failures, 7 files failed. The 5 that still
     failed on a plain rerun were rerun one at a time with long timeouts,
     and all pass: acp-turn-processes, cronService,
     skillsManager.bundledState, shellScratch and subagentDeltaTracker.
     fileWatcher.flood and herdr/core passed on the plain rerun.
   - `go vet ./...` and `go vet -tags contract ./contract/`: clean.
     `go test ./...`: 56 packages ok. The changed files are gofmt-clean.
   - Contract runs: node ok (153 s), go ok (135 s), go-proxy ok (165 s).
   - Switch-on (`ALMA_GO_TURNS=1 ... contract.sh go`): ok. 88 turns
     stream in Go (86 in B6, plus the 2 B7 turns), and 2 stay in Node, both
     deliberate test cases: `provider-unavailable` and
     `prepare-error, adopted`. There are 2 /turn/tool-result fallbacks, one
     per B7 turn (the secret).
   - win-run `go test ./internal/... ./ai/...`: 56 packages ok.
     TestCleanerScalesDownAndSpills now compares the spill path as it
     appears in JSON, since Windows backslashes are escaped there.

Remaining `kind:'node'` reasons: unchanged from B6, plus `plugin-tools`.
Turns that call MCP tools are now admitted.

Known deviations (from the design, confirmed):
- The hook and personal-agent checks are a snapshot taken at prepare.
- A timeout or abort cancels the MCP request. Node left it running.
- Direct MCP calls get no responsiveness-diagnostics ring entry.
- `alma send` injected parts are picked up on the next Node call.

Default-on readiness checklist (B7):
- [x] Everything checked in B6.
- [x] MCP tools and MCP resource tools (direct calls in Go, with a Node
      fallback for secrets and surrogate cuts).
- [ ] Plugin tools (`plugin-tools`): port the execution path, or keep them
      in Node.
- [ ] azure: an injectable host for the contract mock, then admit it.
- [ ] deepseek Responses models (fetch rewrite + stateless wrapper).
- [ ] No-function-calling models (hermesToolMiddleware port), or keep
      them in Node permanently.
- [ ] System proxy through a Node resolveProxy bridge call, or keep it in
      Node.
- [ ] Decide that copilot, claude-subscription, ACP, aihubmix,
      opencode-go and plugin providers stay in Node permanently, so that
      default-on means "everything else". The b5 misconfiguration reasons
      fall under the same decision.
- [ ] A soak period with ALMA_GO_TURNS=1 on a real profile, with real MCP
      servers, no VanishGuard event, and no `[GoTurn] rearview visits
      failed` or `toModelOutput failed` lines.

## B8 design

Port the remaining thread/message HTTP routes that Go can answer
byte-faithfully, into `internal/threadshttp` (group `threads-http`, same
single-writer rules as "Threads HTTP"). Generation-controlling and
Node-memory routes stay in Node.

To port (all DB-only; every value is a column or derived from columns):
- GET /api/threads/:id/goal, GET /api/threads/:id/loop — getGoal/getLoop
  read metadata.goal/.loop of the full Drizzle row (an unparsable JSON
  column defers: Node throws a 500). `active` = isGoalActive/isLoopActive.
- GET /api/threads/:threadId/file-writes — getDiffToolMessagesByThreadId
  (same SQL, LIKE prefilter, ORDER BY timestamp) and the operation log:
  previousContent tracking, String.prototype.replace substitution patterns
  (`$$ $& $\` $'`) and split/join on UTF-16 code units, stable
  localeCompare sort (only for strict toISOString stamps; otherwise defer).
- GET /api/threads/:threadId/diff-stats — thread row, cache row
  (thread_diff_stats_cache), recompute with UTF-16 lengths, and the cache
  upsert, all in one BEGIN IMMEDIATE transaction. No broadcast. Go becomes
  the only writer of that table's upserts (Node's deleteThread only deletes).
- GET /api/threads/:threadId/traces, GET /api/messages/:messageId/trace
  (JSON and `format=tree`) — agentTracingService reads agent_op_traces /
  agent_op_trace_steps only (no memory state). `limit` keeps
  `Math.min(Number(q) || 100, 500)`; a non-integer (Drizzle binds a REAL
  SQLite rejects) defers. The tree reproduces toFixed (round half up on the
  exact binary value), Math.round, JS `\s`, and UTF-16 slices.
- GET /api/threads/:threadId/missions/:missionId/harness — agent_missions +
  mission_sprints/sprint_contracts/sprint_evaluations rows.

Defer (before any write) on: an input whose JS coercion this port does not
reproduce (a non-string file_path/content/old_string/new_string where the
TS would call string methods, a null part, a non-iterable parts value), a
stored message carrying a lone-surrogate escape, a repeated query key, any
SQL/row-mapping error.

Left in Node (reason):
- GET /api/threads/:id — lazy repair writes + chronology broadcast,
  artifact workspace repair, image extraction to disk, gallery slimming.
- DELETE /api/threads/:id, POST batch-delete — abort activeGenerations,
  ACP session cleanup, terminal kill, workspace trash (generation control +
  Node memory).
- PUT/DELETE goal, PUT/DELETE loop — start turns / own loopingThreadIds and
  the loop timer; the goal evaluator writes goals from Node during turns.
  (Since B31 Go writes PUT goal and since B45 DELETE goal and PUT/DELETE
  loop; Node keeps the opening turn, the evaluator and the scheduler.)
- POST /api/messages/:id/reactions — Unicode Extended_Pictographic /
  Regional_Indicator tables (V8's ICU version), and message metadata is
  written by Node's live turn (ack reactions), so a second writer would race.
- GET agent-crew — taskManager.getTask (in-memory tasks) feeds every run.
- GET subagents/live — subagentAccumulators (Node memory only).
- GET context-usage — model catalog/capabilities + token estimation.
- branch / activate / switch / rollback / compact / archive — as in
  "Threads HTTP" (plugin memory, channel mapping service, snapshot restore,
  LLM call, archiver).

## B8 result

Ported to Go (`internal/threadshttp/b8.go`, registered from Register; no
Node changes): GET goal, GET loop, GET missions/:missionId/harness, GET
file-writes, GET diff-stats (cache upsert included, no broadcast), GET
traces, GET /api/messages/:messageId/trace (JSON and `format=tree`).

Differences from the design:
- diff-stats reads the thread, cache row and messages in one read
  snapshot, then upserts in its own BEGIN IMMEDIATE transaction. That is
  Node's read-compute-write sequence. A concurrent bump of updatedAt only
  makes the next read recompute.
- The lone-surrogate check is `message LIKE '%\ud%'` on the prefiltered
  rows. It is conservative: an escaped backslash followed by `ud` also
  defers.
- An Edit whose old_string/new_string is not a string defers in both
  routes. Node sometimes answers it (diff-stats with a null old_string and
  a line-count change), but its coercions are not ported.

Left in Node, with reasons: see "B8 design". GET /api/threads/:id,
DELETE thread and batch-delete, PUT/DELETE goal and loop, reactions,
agent-crew, subagents/live, context-usage, branch, activate, switch,
rollback, compact, archive.

Tests:
- Unit tests in `internal/threadshttp/b8_test.go`: goal/loop, harness
  ordering and keys, replace patterns, split/join, file-writes and its
  defers, diff-stats with its cache, toFixed/Math.round, traces limit,
  and the tree text.
- Contract tests in `contract/ct_threads_http_b8_go_test.go`, compared
  byte for byte where the output is deterministic.
- Contract results:
  - node: all pass except TestWsWorkspaceFileWatch, a file-watch timeout
    under mac1 load. It passes alone and does not touch these routes.
  - go: pass.
  - go-proxy: pass.
  - ALMA_GO_TURNS=1 go: pass, 90 "streams in Go".
- `go vet ./...` and `go test ./internal/... ./ai/...`: pass.
- ROUTES.md regenerated; `routes.sh --check` is clean.

## B9 design

Memories writes in Go (`internal/memories/writes.go`, group `memories`),
with Node still computing every embedding. Cron/heartbeat stay in Node
(reasons below).

Embeddings stay in Node. getEmbeddingProvider reads settings and
providers, generateEmbedding goes through networkFetch (proxy, retries) or
the local transformers.js model, and every error text is Node's. A new
bridge endpoint `POST /__alma_go/memory-embedding {text?}` runs
getEmbeddingProvider and then generateEmbedding(text). It answers:
- `{provider:false}`: no provider. The route answers its own 400.
- `{embedding:"<JSON.stringify(vector)>", dims}`: Go inserts this exact
  text into vec0, as Node's string-built SQL does.
- `{error:{details, text, restore}}`: the thrown value formatted the way
  each route's catch formats it (`e?.message || 'Unknown error'`,
  `e instanceof Error ? e.message : String(e)`, `e?.message ?? String(e)`).
- `{unusual:true}`: the vector is not an array of finite numbers. Go defers,
  and Node embeds again and answers.
Without `text`, it is a provider probe only (restore checks the provider
before it looks up the entry).

Ported, each write in one BEGIN IMMEDIATE transaction with foreign_keys ON:
- POST /api/memories (createMemory → addMemory). ready → content check →
  embed → ensureVectorTableDimensions (DROP/CREATE vec0 when it is empty),
  the row insert (an FK failure on threadId retries with null), the vec
  insert, then 201 with the row.
- PUT /api/memories/:id (updateMemory). It always re-embeds newContent, as
  both of Node's branches do. The metadata spread merge, the row update,
  then the vec UPDATE.
- DELETE /api/memories/:id (deleteMemory_). The vec row, then the row;
  204 or 404.
- DELETE /api/memories (clearMemories): `?threadId` (deleteMemoriesByThreadId,
  `{deleted}`) or all (`{message}`).
- POST /api/memories/archive/:id/restore. Provider probe →
  listArchive(200000) lookup → embed → restoreFromArchive (addMemory with
  the entry's fields, delete the archive row) → mergedTarget.

Defers, before any write:
- The memory service is not ready (bridge memory-status), so Node answers
  its own 503/500.
- A body that is not a JSON object, or that has a lone-surrogate escape.
- A truthy non-string threadId/messageId; metadata that is not
  undefined/null/plain object (or has `__proto__`).
- A non-nullish non-string PUT content (Node throws TypeError); stored
  metadata that is not an object.
- An id containing `'` or NUL. Node splices ids into SQL text, so these
  fail as SQL errors after a partial write.
- A repeated or odd query key.
- Any SQL error. Rolling back and deferring after an embedding means Node
  embeds once more. That is the only extra side effect, and it happens
  only on paths where Node answers a 500.

Left in Node:
- POST /api/memories/search (ported in B41, below).
- rebuild / cancel-rebuild. A long-running job with an AbortController and
  progress in Node memory, and /ws/memory progress events.
- sleep run / preview / cancel. memory-sleep-service owns the run state,
  the LLM merges and the /ws/memory events.
- All cron routes. CronService keeps jobs in memory with timers, retry
  timers, active isolated generations and run records, and mirrors them to
  ~/.config/alma/cron/jobs.json. Every mutation reschedules timers, and
  remove stops a running generation. Go writing jobs.json would race
  Node's saveJobsSync of its in-memory array. A "port" that calls a bridge
  to make Node mutate is the Node route with an extra hop.
- Heartbeat config/status. saveConfig merges into the service's in-memory
  config, and restart() re-arms its timer and WebSocket. status reports
  in-memory state.

## B9 result

Ported to Go (`internal/memories/writes.go`, group `memories`), each write
one BEGIN IMMEDIATE transaction with foreign_keys ON, embeddings computed
by Node through `POST /__alma_go/memory-embedding` (go-bridge(memories)):
- POST /api/memories
- PUT /api/memories/:id
- DELETE /api/memories/:id
- DELETE /api/memories
- POST /api/memories/archive/:id/restore

Every defer listed in the B9 design is in place. In a go-mode run of the
memories contract tests the server log has no deferral, and the
FK-retry warning comes from Go.

Left in Node (reasons in B9 design): POST /api/memories/search (B41 ports it), rebuild,
cancel-rebuild, sleep run/preview/cancel, every cron route (part 2 is
documentation only: CronService's in-memory jobs and timers own
jobs.json), and heartbeat config/status.

Tests:
- internal/memories/writes_test.go covers:
  - create: validation, no provider, embed failure, unusual vector,
    metadata defaults and key order, vec0 recreated at the embedding's
    dims, FK retry.
  - update: 404, metadata merge, re-embedding old content, embed failure.
  - delete, plus clear by thread and clear all.
  - restore: 404, embed failure, mergedTarget for llm_merge, the archive
    row removed, no provider.
  - defers: quoted id, not ready, bad types.
- contract/ct_memories_writes_go_test.go covers:
  - exact create/PUT bodies with key order.
  - an empty or blank PUT, which re-embeds once.
  - `{deleted:0}` and `{deleted:1}`.
  - exact restore body, then a second restore returning 404.
  - the PUT and restore 500s with a dead embedder.
- Results on mac1:
  - tsc and the vitest memory tests passed.
  - go vet passed, and go test ./internal/... ./ai/... passed.
  - The contract suite passed in node, go and go-proxy modes.
  - With ALMA_GO_TURNS=1 the suite passed, with 90 "streams in Go".
  - routes.sh --check is clean.

## B10 design

Work down the B7 default-on checklist, in order; each item is finished and
verified before the next. The default stays off and the soak item stays
open.

1. Plugin tools in Go turns. Go keeps the loop. A plugin tool's call goes
   to Node through the existing guarded `/__alma_go/turn/tool` (the same
   secret, turn registry and abort handling as built-in tools). There Node
   runs the tool object prepareTurn put in `selectedTools`: the
   wrapToolsWithHooks wrapper around convertPluginToolToAISDK's execute.
   So tool.willExecute / didExecute / onError, secret-ref restore,
   runWithToolTimeout, rearview, cleanToolResult (overflow store) and the
   turn's abortSignal are the same code a Node turn runs; the answer has
   the same `{output, modelOutput?, error?}` shape as every /turn/tool call.
   - pluginTools.ts tags each converted tool with
     `Symbol.for('alma.pluginTool')` (PLUGIN_TOOL_META; the hooks wrapper's
     spread keeps it), like B7's MCP_TOOL_META.
   - classifyTurn drops `plugin-tools`; classifyPrepared accepts tools
     tagged PLUGIN_TOOL_META (a pure helper `goTurnToolBlocker` in
     go-turn-bridge.ts, unit-tested).
   - Contract test: a fixture plugin (`tools:register`) with an echo tool,
     a tool whose result a `tool.didExecute` hook rewrites, a throwing tool
     and a long-output tool that spills; tool results in the next request
     and the persisted parts are compared with a node-mode golden in node,
     go and go-proxy.
2. azure. createAzure always targets `https://<resource>.openai.azure.com`.
   A test-only env `ALMA_TEST_AZURE_HTTP=1` (set by contract.sh for both
   servers) makes Node's getAIModel and Go's typedModel pass
   `baseURL: http://<resource>/openai` instead, so a base URL of
   `http://127.0.0.1:<port>` reaches the mock. Then `b6:azure` drops, with
   a contract test (chat deployments URL + api-version + api-key, and the
   Responses form) in all modes.
3. DeepSeek Responses models: port createDeepSeekResponsesFetch (request
   input reorder with JS-ordered JSON, SSE line translation, JSON body
   translation) and makeDeepSeekResponsesStateless (providerOptions.openai
   merge with forceReasoning / systemMessageMode / reasoningSummary:null /
   store:false) into internal/turns, with unit tests ported from
   deepseek-language-model.test.ts and a contract test; then drop
   `b6:deepseek-responses`.
4. System proxy. Node's SystemProxyDispatcher resolves per host (30 s
   cache, loopback direct). New `POST /__alma_go/turn/resolve-proxy {url}`
   answers `{uri|null}` from the same cache + resolveSystemProxy; Go's
   LLMFetch (proxy type `system`, non-loopback) asks it and dispatches
   through the returned http/https/socks5 proxy, or direct (with the
   preferIpv4 / custom-CA agent), as Node does; a failed bridge call goes
   direct, like Node's `.catch`. Then `b5:system-proxy` drops.
5. Record that copilot, claude-subscription, ACP, aihubmix, opencode-go,
   plugin providers and no-function-calling (hermes) models stay in Node
   permanently (approved), so default-on means "everything else".

## B10 result

Every B10 design item is done. The default is still off (`ALMA_GO_TURNS=1`
opts in).

1. Plugin tools (bd5b27cc). They are tagged `Symbol.for('alma.pluginTool')`
   (PLUGIN_TOOL_META) and run through `/__alma_go/turn/tool`, inside the same
   hooks wrapper a Node turn uses. `goTurnToolBlocker` (go-turn-bridge.ts)
   admits them, and the `plugin-tools` reason is gone.
2. azure (65ac8b1e). `ALMA_TEST_AZURE_HTTP=1` is a test-only hook: host
   `ct-mock-<port>.openai.azure.com` is sent to 127.0.0.1:<port> in both
   servers. `b6:azure` is gone. The contract test covers the deployment
   chat URL with api-version and api-key, and the Responses form.
3. DeepSeek Responses models (512c1d1a). The port is
   `internal/turns/deepseekresponses.go`:
   - input reorder;
   - reasoning_text → reasoning_summary_text in SSE and JSON;
   - the effort, `store:false` and `systemMessageMode:'system'` wrapper.
   The unit tests are ported from deepseek-language-model.test.ts, and
   mockllm gained `Reply.ReasoningText`. `b6:deepseek-responses` is gone.
4. System proxy (550c42ac).
   - Node: `POST /__alma_go/turn/resolve-proxy {url}` → `{uri|null}`, answered
     by `resolveSystemProxyFor` (network.ts). That is the dispatcher's own
     per-host cache (30 s) and resolveSystemProxy.
   - Go: `LLMFetchOptions.ResolveSystemProxy` (nodebridge `ResolveProxy`).
     For a non-loopback request with proxy type `system`, LLMFetch swaps in
     the http/https/socks5 proxy Node reports. With no answer, a failed
     call or an unparseable URI it goes direct, through the same transport
     (preferIpv4 / custom CA) as Node's `.catch`.
   - `b5:system-proxy` is gone.
   - Tests: providers TestLLMFetchSystemProxy (a CONNECT fake proxy) and
     TestProxySettingsFromURI; nodebridge TestResolveProxy;
     network-system-proxy.test.ts; and the contract test
     TestB10SystemProxyTurn. Its mock is loopback, so the contract test
     only checks that a system-proxy turn is admitted and runs the same in
     every mode.
5. Stays in Node permanently (decided). Default-on means "every turn not
   listed here":
   - provider types copilot, claude-subscription, acp, aihubmix and
     opencode-go, and plugin providers;
   - models without function calling (`b3:no-function-calling`); the
     hermesToolMiddleware path is not ported;
   - the b5 misconfiguration reasons (`b5:proxy-port` for a socks5 proxy,
     `b5:custom-headers-shape` for the header shapes Go cannot send as
     undici does: non-ASCII or `__proto__` spread names, values with control
     characters other than tab/CR/LF/NUL, lone surrogates, objects with their
     own toString/valueOf);
   - per-turn fallbacks that are not provider choices: model-boundary,
     invalid-model, provider-unavailable and prepare-error.

   Where eligibility is decided:
   - electron/server.ts `createGoTurnHost().classifyTurn` (pre-prepare:
     plugin provider, acp, `GO_TURN_PROVIDER_TYPES`);
   - `goTurnSdkTypes()` (the provider types Go builds; anything absent stays
     in Node);
   - `classifyPrepared` → go-turn-bridge.ts `goTurnToolBlocker` (tools) →
     server.ts `goTurnStreamBlocker` (b5 / b6 / b3 reasons).
   Go's side is internal/turns/providertypes.go.

Results on mac1:
- go vet ./... and go test ./internal/... ./ai/... passed.
- tsc passed. vitest passed 64/64 across go-turn-bridge,
  network-system-proxy, network-timeouts, deepseek-language-model and
  pluginTools.
- The contract suite passed in node, go and go-proxy modes after every item.
- routes.sh --check is clean. ROUTES.md was regenerated for server.ts line
  shifts; the `/__alma_go` routes are registered by variable path and are
  not listed.
- With ALMA_GO_TURNS=1 the suite passed. "streams in Go" went from 90 at
  B9 to 91 (plugin tools), 97 (azure), 100 (DeepSeek Responses) and
  **102** (system proxy). Two turns stay in Node, both fallbacks working
  as designed and unchanged since B9:
  - `provider-unavailable`: the model's provider is missing or disabled;
  - `prepare-error, adopted`: prepare threw, and Node took the turn.

Default-on readiness checklist (B10):
- [x] Everything checked in B7.
- [x] Plugin tools.
- [x] azure.
- [x] deepseek Responses models.
- [x] System proxy through a Node resolveProxy bridge call.
- [x] No-function-calling models stay in Node permanently.
- [x] copilot, claude-subscription, ACP, aihubmix, opencode-go, plugin
      providers and the b5 misconfiguration reasons stay in Node
      permanently, so default-on means "everything else".
- [ ] A soak period with ALMA_GO_TURNS=1 on a real profile, with real MCP
      servers, plugins and a system proxy, no VanishGuard event, and no
      `[GoTurn] rearview visits failed` or `toModelOutput failed` lines.
      After that, flip the default.

## B11 design

Classify every route group Go does not serve yet, then port the "port
now" ones (largest first, one group per commit), then the clearest
"port with bridge" ones. Counts are the routes still in Node at b132cebf
(ROUTES.md inventory vs `Registry.Routes()`): 477 of 733.

Verdicts:
- **port now** — the state is SQLite or a file only Go would write (or
  nobody writes while Go reads), Go can be byte-faithful, no Node cache
  to invalidate beyond the existing /ws/threads broadcast bridge.
- **port with bridge** — Go owns the route and the data; one small
  `/__alma_go/*` call does the Node-memory part (a cache drop, a runner
  resync, a live status).
- **stays in Node** — the group *is* a Node/Electron runtime; what would
  have to move first is named.

### Groups with nothing in Go

| group | routes | state | verdict |
|---|---:|---|---|
| iab (+iab-rtc-bridge, WS iab/iab-host/rtc) | 36 | Electron/native web views, CDP sessions, PiP frames | stays — the in-app browser host (native app or Electron) must move first |
| computer-use | 30 | native helper process, approvals + action log in Node memory | stays — the helper's lifecycle and the approval gate move first |
| activity-recorder | 21 | its own store opened lazily in Node, recorder/analyzer/embedder timers, Electron systemPreferences, LLM reports | stays — the services (start/stop, "not initialized" answers depend on them) move first |
| plugins | 20 | management in Go (B94, 14 routes); 6 runtime routes (ui-host, respond, commands, execute-command, progress/cancel, statusbar/execute) run plugin code | runtime routes stay — the plugin host |
| chrome-relay | 20 | WebSocket to the Chrome extension, token in Node | stays — the relay socket |
| tts | 16 | engines, model downloads, synth processes, SSE events | stays — the speech engines |
| personal | 12 | PersonalAgent (dispatch starts turns, routines, approvals, herdr follow) | stays — generation control |
| email | 11 | SQLite email_accounts / inbox_items; IMAP/SMTP runners in Node | **port now** (5): GET accounts, GET inbox, GET inbox/:id, PUT inbox/:id/status, PUT inbox/:id/draft. **with bridge** (3): accounts POST/PUT/DELETE (`emailChannelManager.syncRunners`). **stays** (3): accounts/test, :id/check, inbox/:id/send (IMAP/SMTP) |
| discord | 10 | discord.js client | stays — the bot client |
| feishu | 9 | lark-cli connect flow + sends in Go (B95, 8 routes); GET status reads the live bridge | status stays — the bot (event consumer) |
| cron | 8 | CronService in-memory jobs + timers own jobs.json (B9) | stays — the scheduler |
| pip | 7 | Electron/native PiP window | stays — the window host |
| terminal (+WS) | 6 | node-pty sessions | stays — the PTYs |
| rearview | 6 | JSONL ledger appended by Node turns with an in-memory count/meta | with bridge (a flush/count call); not this wave — low value |
| chat | 6 | send-photo/… go through bot clients; /api/chat/completions generates | stays — bots + generation |
| team-host | 5 | the team host's own HTTP server run by Node | stays — that server |
| claude-subscription | 5 | OAuth tokens + refresh over network + model caches | stays — token refresh/caches |
| support | 4 | supportService in-memory sessions, LLM replies | stays — sessions + LLM |
| system | 4 | font-list, installed-app icons (OS) | stays — OS APIs (Go could, but not byte-faithfully) |
| plugin-themes | 4 | themeManager (plugin-provided themes in memory) | stays — the plugin host |
| local-embeddings | 4 | transformers.js model + download progress in memory | stays — the model runtime |
| handoff (+WS) | 4 | relay responder's pending approvals/questions | stays — live turn state |
| mobile | 3 | SQLite mobile_push_devices (+revoked list); relay state in Node | **with bridge** (3): relay status from the existing `/__alma_go/mobile-relay` |
| tool-cookies | 3 | tool-cookies.json, cached in Node memory, read by WebFetch | **with bridge** (3): Go owns the file, a `/__alma_go/tool-cookies` call drops Node's cache |
| copilot | 3 | Copilot token store + model cache | stays — token exchange/caches |
| heartbeat | 3 | HeartbeatService in-memory config/timer (B9) | stays — the timer |
| agents | 3 | taskManager in-memory tasks; resume starts a run | stays — generation control |
| whisper | 3 | model files + in-memory download progress | stays — downloads |
| weixin | 3 | QR login + logout in Go (B95, 2 routes); GET status reads the live bridge | status stays — the bot (getupdates loop) |
| plugin-sign-in | 3 | pending sign-in prompts in memory | stays — plugin host |
| channels | 2 | SQLite channel_mappings | **port now** (1): GET /api/channels/:platform. stays (1): telegram/clear-inactive (deletes threads, reads activeGenerations) |
| data | 2 | every table + settings + files | export: port now in principle (read-only) but large; not this wave. import: stays (rewrites everything Node caches) |
| image, presentations, generative-ui | 5 | provider calls / LLM | stays — generation |
| proxy, anthropic-proxy | 3 | provider SDK proxying | stays — generation |
| tools | 2 | PTC tool registry (Node tool implementations) | stays — the tool runtime |
| worktrunk, simulators, window-capture, native-power | 7 | CLIs, simctl, native capture host, power assertions | stays — OS/process runtime |
| voice, reaction | 2 | act on bots / the live turn | stays — live turn |
| alma (vitals) | 1 | fatigue/emotion state in memory | stays — in-memory state |
| mcp (OAuth callback) | 1 | MCP OAuth flow in Node memory | stays — the flow |
| browser-relay | 1 | relay token (chromeRelayManager) | stays — the relay |
| herdr-remote (WS) | 1 | proxy runtime | Go answers it (see "herdr-remote in Go"); the tunnel is Electron's |
| ptc | 1 | ptc-stats.json written by Node's run_script | **port now** (read-only) |
| search | 1 | SQLite messages_fts + chat_threads/messages | **port now** (read-only) |
| test-workspace-route | 1 | constant | **port now** |

### Groups already partly in Go (what is left)

Earlier waves left these in Node with reasons in their sections; B11
re-checked them and keeps the verdicts: threads (20: generation control,
Node memory, B8), workspaces (23: preview servers, GitHub/LLM calls,
project-card LLM), team (17: host/relay runtime), herdr (17: herdr RPC
socket), crystal (14: crystal runtime), refs (10: indexer/time-clue
runtime), memories (9: B9), providers (6: OAuth/test calls), mcp-servers
(5: OAuth), mobile-relay (5: relay connection), bun (4: sandbox
processes), hooks (4: hook runner), settings (3: test-telegram/proxy),
project-suggestions (3: LLM revise / accept creates projects), and the
single-route leftovers (people/from-team, prompt-apps execute, todos POST,
tool-model test, usage stats/migration, thread-briefs backfill/config,
secrets keychain writes, remote-hosts browse/test, messages
reactions/rollback). WS channels: 21 still proxied, each a Node runtime
(terminal, iab, herdr, plugins, team, memory, skills, ...).

### Totals

- port now: 9 routes — email 5, search 1, channels 1, ptc 1,
  test-workspace-route 1 (+ data export, deferred for size).
- port with bridge: 12 — email accounts writes 3, mobile 3, tool-cookies
  3, rearview 6 (rearview not this wave). 
- stays in Node: everything else (~455 incl. partial groups).

### B11 order

1. email (port-now part), 2. search, 3. channels + ptc +
test-workspace-route, then with bridge: 4. mobile push-devices,
5. tool-cookies, 6. email accounts writes (if time).
Each: contract tests (node/go/go-proxy identical), Go unit tests,
defers before any write on inputs not reproduced exactly.

## B11 result

All 9 "port now" routes are in Go, one group per commit. No
"port with bridge" group was ported in this wave (see below).

| group | routes now in Go | commit |
|---|---|---|
| email | 5: GET /api/email/accounts, GET /api/email/inbox, GET /api/email/inbox/:id, PUT /api/email/inbox/:id/status, PUT /api/email/inbox/:id/draft | 958dcbdb |
| search | 1: GET /api/search/threads (İ/Σ lowercasing defers to Node; CJK queries are segmented in Go since the jieba port, see "jieba in Go") | 35636781 |
| channels | 1: GET /api/channels/:platform | 6f15f97f |
| ptc | 1: GET /api/ptc/stats (Node's load-time fallbacks defer) | 46a0289e |
| test-workspace-route | 1: GET /api/test-workspace-route | 5a917e9e |

A store fix, 01b3be97: the Wasm SQLite keeps FTS5 as a separate module,
and Go never registered it. So every `messages_fts` statement failed with
"no such module: fts5", and DELETE /api/messages/:id (already in Go)
silently left the deleted message in the search index. FTS5 is now
registered on every connection, and TestDriverHasFTS5 covers it.

Verdict table after B11:

| verdict | routes | status |
|---|---:|---|
| port now | 9 | all ported |
| port with bridge | 15 (email account writes 3, mobile 3, tool-cookies 3, rearview 6; the design's "12" left rearview out) | none ported |
| stays in Node | the rest (~453 incl. partial groups) | unchanged |

Why the bridge groups were not ported:
- **mobile:** POST /api/mobile/push-devices checks a revoked-token list
  that MobilePushService caches in Node memory (reset by
  revokePairedPhone). A Go writer would be a second writer beside that
  cache. GET alone is not worth a bridge round trip. Both wait for the
  pairing/revoke flow to move.
- **tool-cookies and email account writes:** each needs a new
  `/__alma_go/*` endpoint plus Node changes. They are left for a wave
  that also moves their caches.

Routes in Node: 477 → 468 of 733.

Tests (mac1, at 5a917e9e plus this section):
- `contract.sh node`: ok (54s).
- `contract.sh go`: ok (58s). The new groups are served by Go: none of
  their requests reach Node's request log.
- `contract.sh go-proxy`: ok (58s).
- `ALMA_GO_TURNS=1 contract.sh go`: ok, with 102 "streams in Go".
- `go vet ./...` clean. `go test ./internal/... ./ai/...`: 61 packages
  ok, exit 0.
- `routes.sh --check`: OK. 733 routes, 726 covered.
- New tests:
  - contract: TestSearchSeededFTS, TestChannelsListSeeded,
    TestCtPTCStatsSeeded, the email inbox seeds, the exact
    test-workspace-route body;
  - unit: email, search (TestJSParseInt, TestHitSnippet,
    TestSearchThreads), channels, ptcstats, testworkspaceroute,
    TestDriverHasFTS5.

## B12 design: cron scheduler and heartbeat timer move to Go

Goal: Go is the single owner of the cron job state (jobs.json, runs.json,
the timers, the run state machine) and of the heartbeat config and its
timer. Node keeps everything that is a turn or needs Node-only runtime
state (bots, task manager, conversation snapshots, the personal agent).

### Gating

- Route groups `cron` (8 routes) and `heartbeat` (3 routes). With a group
  enabled, Go passes `ALMA_GO_CRON=1` / `ALMA_GO_HEARTBEAT=1` (plus
  `ALMA_GO_URL`) when it spawns Node, the way `mcpChildEnv` passes
  `ALMA_GO_MCP_URL`. Node then does not start CronService /
  HeartbeatService's timer. With the group disabled by `ALMA_GO_ROUTES`,
  no flag is passed and Node runs exactly as before; Go's handlers defer.
- One owner at a time: Go only loads jobs.json and arms timers when the
  group is enabled.

### Cron in Go (`internal/cron`)

- **Store:** jobs.json and runs.json under the same CRON_DIR rule
  (`ALMA_USER_DATA_DIR/cron` for unpackaged dev, else `~/.config/alma/cron`).
  Jobs are kept as ordered jsonx objects so unknown fields and key order
  survive; writes are `JSON.stringify(x, null, 2)`-identical, written
  directly as Node does (no temp rename, to keep the same semantics for
  external readers such as references/providers.ts). `reloadJobsFromFile`
  runs before each mutation and on list, exactly as Node.
- **Schedules:** `at` (ISO and relative `30m`-style, relative to createdAt),
  `every` (`^(\d+)(s|m|h|d)$`, native-timer limit), `cron` (croner 10.0.1
  port in `internal/cron/croner`, legacy-mode semantics, seconds/year
  fields, L/W/#, nicknames, timezone via Go's tz database; the port is
  checked against golden next-run tables generated by the real croner on
  mac1). Date strings outside what Go parses faithfully go to Node
  (`/__alma_go/cron/date-parse`, V8 `new Date`).
- **Run state machine:** startRun/recordRun/annotateRun, one-shot
  consumption, `every` overlap skip, time limits (job → settings
  `cron.defaultTimeoutSeconds` → 600; 30..86400 or 0), the 15 s watchdog
  (timeout and orphaned verdicts, same error and notice texts), retries
  (3, (n+1)*5 s), failure notices, the 4000-char result cap, the 100-run
  history cap, startup closing of open runs, and missed one-shots on
  startup.
- **Turns:** Go is a WS client of its own public `/ws/threads`, the same
  path Node's CronService used: it sends `generate_response` with
  `source:'cron'` and `{cronRunId, cronAttemptId}` and `stop_generation`
  with `expectedCronGeneration`; it listens for the same events. Node's
  generation code is unchanged and keeps generation control.
- **Node helpers** (`/__alma_go/cron/*`, `X-Alma-Go-Secret`, stateless
  w.r.t. cron): `env` (local timezone), `date-parse`, `observe` (personal
  agent observer beforeRun/onRunStart/onRunEnd), `create-thread`,
  `prepare-main` (thread checks, context snapshot file, message text),
  `response` (assistant text / final text for a message id), `deliver`
  (telegram/discord send), `post` (postToThread), `routine-reply-to`
  (POST body rewrite), `phase` (interval-phase mirror for references).
- **Broadcast:** `cron_state_changed` via `Bridge.ThreadSync`, at the same
  points as `notifyStateChanged`.
- **Other Node callers:** the CLI already uses HTTP. The personal agent's
  CheckInCron becomes a proxy that calls Go's HTTP API; references only
  read the files.

### Heartbeat in Go (`internal/heartbeat`)

- Go owns `settings.heartbeat` (defaults merged as Node does), serves the
  3 routes, and runs the interval timer. A tick calls Node's
  `/__alma_go/heartbeat/tick`, which runs the existing tick body (bots,
  task manager, reflection, HEARTBEAT_OK handling) unchanged; it returns
  `lastHeartbeat`. `configure` tells Node the merged config (its tick
  reads it) and makes it ensure HEARTBEAT.md and its WS client.

### Fallback

If a piece cannot be made faithful it stays in Node behind the same kill
switch, and the B12 result says exactly what and why.

## B12 result

Go owns the cron scheduler and the heartbeat timer whenever their route
groups are on (the default). With a group off through `ALMA_GO_ROUTES`,
Go passes no flag, Node runs its own CronService / heartbeat timer exactly
as before, and Go's routes defer.

| piece | commit |
|---|---|
| croner 10.0.1 port (`internal/cron/croner`), checked against golden next-run tables from the real croner | 3642368b |
| `internal/cron` (8 routes, store, scheduler, run state machine, WS client), `internal/heartbeat` (3 routes, timer), Node bridge ops, Node gating, unit tests | cec85d06 |
| scheduled-fire contract tests, ROUTES.md | 20d11879 |

### What Go owns
- **jobs.json and runs.json:** the same path rule and the same
  `JSON.stringify(x, null, 2)` bytes. Unknown fields and key order are
  kept, and files are re-read before every mutation and on list. Existing
  files load unchanged; a unit test checks that they are byte-identical
  after load and after a toggle rewrite.
- **Scheduling:** next-run computation (at, relative at, every, cron with
  croner), the timers, and missed one-shots on startup (consumed and not
  refired, the same receipts as Node).
- **The run state machine:** start, record and annotate, retries (3, at
  (n+1)*5 s), time limits (job, then `cron.defaultTimeoutSeconds`, then
  600), the 15 s watchdog's timeout and orphaned verdicts, failure
  notices, the 4000-char result cap and the 100-run history.
- **`cron_state_changed`:** broadcast at Node's points, after the
  persisted write.
- **Heartbeat:** `settings.heartbeat` (read and merged as Node does), the
  3 routes and the interval timer.

### What stays in Node, and why
- **Turns.** Go is a WS client of its own public `/ws/threads`, as Node's
  CronService was. It sends `generate_response` with `source:'cron'`,
  `cronRunId` and `cronAttemptId`, and `stop_generation` with
  `expectedCronGeneration`. Node's generation code is unchanged and keeps
  generation control (P0 rules, postmortem/011 and postmortem/012).
- **The ops Go calls through `/__alma_go/cron`** need Node-only state, so
  they stay there:
  - `observe`: the personal agent's run observer;
  - `thread`: creating the hidden thread;
  - `main-prepare`: thread checks, the context snapshot and the message
    text;
  - `response`: the assistant text for a message;
  - `deliver`: Telegram and Discord through the live bots;
  - `post`: `postToThread` with its broadcast;
  - `date`: V8 `Date.parse` for strings outside the faithful Go subset;
  - `phase`: the interval-phase mirror that references reads;
  - `reply-to`.
- **A heartbeat tick.** The bots, the task manager, reflection and
  HEARTBEAT_OK handling all live in Node. Go's timer calls
  `/__alma_go/heartbeat {op:"tick"}`; `configure` and `status` follow
  the same path.
- **The personal agent's check-in routine.** It talks to Go through
  `/__alma_go/cron-node` (list, add, update, remove), serialized in one
  chain so that two syncs never act on one stale list. No Node caller
  keeps an in-memory copy of the jobs.

### Fixed during the wave
- **Startup race.** Node starts cron and heartbeat right after `listen()`,
  which can come before Go's `OnReady` opens the database. Go's heartbeat
  then read no settings and kept the defaults, so an enabled heartbeat
  never got its timer. Go now opens the (already migrated) database before
  it serves Node's `start`. This was seen in a go-mode contract log and
  is gone after the fix.

### Known divergences (all documented in code)
- **Run sort:** the tie order beyond 64 elements (V8's TimSort against a
  stable Go sort with the same comparator).
- **jobs.json / runs.json:** a file whose top-level value is not an array
  reads as empty (Node would keep the value and fail on its first `.find`);
  non-object entries are ignored where Node would throw on a property read.
- **Formats:** fs error text and lone surrogates in JSON.
- **Phase mirror:** Go sends interval phases to Node asynchronously, in
  order.
- **Check-in sync:** asynchronous in Go mode.
- **Active map:** iteration order when several jobs run at once.
- **Thread-exists reads:** a failed read counts as "present".
- **croner:** time zones come from Go's tzdata; time-zone acceptance and
  the subset of `Date.parse` that is handled locally are Go's (other date
  strings go to Node).
- **toggleJob:** logs a save error instead of returning a 500.
- **Heartbeat string spread:** a string is spread per rune, not per
  UTF-16 unit.
- **Request bodies:** gzip-encoded bodies are not decoded.
- **Unreachable branch:** Node's "[Failure Notice Not Sent] X bot not
  configured" cannot happen in production, because both send functions
  are always set. Go always attempts delivery, and a failure reads
  "[Failure Notice Failed] <err>", as in production.

Routes in Node: 468 → 457 of 733.

### Tests (mac1)
- `contract.sh node`: ok (54s), including the new
  TestCtCronScheduledFireIsolated and TestCtCronScheduledFireMain.
- `contract.sh go`: ok (60s). With CT_LOG, none of the 11 cron/heartbeat
  requests reach Node's request log; the scheduled fires run on Go's timer
  (`[CronService] Executing job …` in Go's log) and leave the same
  thread, messages, run record and broadcasts as in node mode.
- `contract.sh go-proxy`: ok (74s).
- `ALMA_GO_TURNS=1 contract.sh go`: ok, with 104 "streams in Go" (102
  before, plus the two scheduled-fire turns).
- `go vet ./...` is clean, and `go test ./internal/... ./ai/...` is ok
  (also with `-race` for cron and heartbeat). New unit tests:
  - `internal/cron`: 37 tests, ports of the cronService.test.ts cases;
  - `internal/heartbeat`: 6 tests;
  - `internal/cron/croner`: golden tables, stack calibration and the
    public API.
- `tsc -p tsconfig.node.json`: OK. vitest (cronService, heartbeatReflection,
  heartbeatReply, personalAgent): 154/154. That includes the new
  personalAgent test for the asynchronous check-in sync.
- `routes.sh --check`: OK. 733 routes, 726 covered.

## B13 design: the "port with bridge" groups, then data export

Order, one group per commit, each green in node / go / go-proxy before the
next. Every Node bridge endpoint is new under `/__alma_go/*` (secret-checked,
registered only when Go launched Node) and has a vitest.

1. **tool-cookies** (3 routes, group `tool-cookies`). Go owns
   `<userData>/tool-cookies.json`: the same `JSON.stringify(cookies)` bytes,
   written atomically (temp file in the same dir, the old file's mode or
   0600, rename). Go keeps the jar in memory exactly as toolCookieJar.ts
   does (loaded once, expired cookies dropped at load only), and reloads
   only when the file's stat changed since Go last loaded or wrote it (a
   request Go deferred, so Node wrote it). After each write, before the
   response, `POST /__alma_go/tool-cookies` drops Node's in-memory jar, so
   headless WebFetch's `headerFor` reads the new file. Defers before any
   write: a body that is not a JSON object, non-primitive
   name/value/domain, a truthy non-string path, non-ASCII domains (JS
   toLowerCase), a stored file Node would read differently (invalid UTF-8,
   lone surrogates, entries that are not objects, odd expirationDate /
   domain / name / path), repeated or odd query keys.
2. **email account writes** (POST, PUT /:id, DELETE /:id). Go writes the
   rows as drizzle does (insert with defaults; update of the known columns
   plus updatedAt, RETURNING; delete inbox items then the account), then
   `POST /__alma_go/email-sync` runs `emailChannelManager.syncRunners()`
   before the response, at the points Node calls it (PUT: not on 404;
   DELETE: also on 404). Values Node would bind differently or fail on
   (booleans/objects in text or integer columns, null in NOT NULL
   columns, numbers in text columns, non-safe-integer numbers) defer.
   accounts/test, :id/check and inbox/:id/send stay in Node (IMAP/SMTP).
3. **mobile** (push-devices GET/POST/DELETE). The revoked list
   (mobile_revoked_devices) has one writer, Node's revokePairedPhone, which
   writes the row and then drops its cache; the list only grows. Go reads
   the table (as the device middleware already does), so it is never
   staler than Node's cache. The push-device rows get a second writer
   (Node's dead-token cleanup and revoke), so Go's register runs in one
   IMMEDIATE transaction and Node's revokePairedPhone is made one
   IMMEDIATE transaction too, closing the list-then-delete window. Push
   readiness and `pushCapable` come from a bridge call. If any of this
   cannot be byte-faithful, the group stays in Node and B13 result says why.
4. **rearview** (6). Node's turns are the only writer of the ledger and
   keep queued lines and the count in memory. Reads can be faithful only
   after a bridge flush that returns the count; ack/freeze rewrite
   meta.json, which Node's 500 ms flush timer also rewrites. Port the reads
   only if the bridge makes them byte-faithful, leave ack/freeze in Node.
5. **data export** (GET /api/data/export, read-only). Port if every entry
   can be content-identical (`JSON.stringify(x, null, 2)` bytes per file,
   same entry order, same headers), verified by a contract test that
   exports (Go in go mode) and imports the result (Node). Import stays in
   Node.

## B13 result

All five groups were ported, one commit each. No group was left in Node
whole. Two routes of rearview (ack, freeze) stay in Node.

### What Go owns

| Group | Commit | Go routes | Bridge |
|---|---|---|---|
| tool-cookies | 3c71084f | GET/POST/DELETE /api/tool-cookies | `POST /__alma_go/tool-cookies` drops Node's jar after each write |
| email account writes | 47d1c11e | POST /api/email/accounts, PUT/DELETE /api/email/accounts/:id | `POST /__alma_go/email-sync` runs `emailChannelManager.syncRunners()` before the response |
| mobile | bad4ba14 | GET/POST /api/mobile/push-devices, DELETE /api/mobile/push-devices/:token | `POST /__alma_go/mobile-push` answers readiness and pushCapable |
| rearview | 8c9cfd7e | GET /api/rearview/status, /entries, /stats, /entry/:id | `POST /__alma_go/rearview` writes Node's queued lines out and answers count and lastMilestone |
| data export | 65e492df | GET /api/data/export | none |

- **tool-cookies.** Go owns `tool-cookies.json`. It writes the same
  `JSON.stringify(cookies)` bytes as Node, atomically (a temp file, then
  rename). It reloads the jar when the file's stat changed, which happens
  when Node wrote the file for a request Go deferred. The bridge drop
  means headless WebFetch sends the new cookies; TestCtToolCookiesWebFetch
  checks this.
- **email account writes.** Go writes the rows as Drizzle does. The
  bridge sync happens where Node calls it: PUT skips it on a 404, DELETE
  runs it on a 404 too. accounts/test, :id/check and inbox/:id/send stay
  in Node, because they need IMAP and SMTP.
- **mobile.** The revoked list (`mobile_revoked_devices`) has a single
  writer, Node's revokePairedPhone, and Go reads the table inside its
  register transaction. Go's register runs as one IMMEDIATE transaction.
  Node's register and revokePairedPhone now also run as one IMMEDIATE
  transaction each (`mobilePushTransaction`), so neither side can see the
  other's half-done write.
- **rearview.** Node's turns stay the ledger's only writer. Each Go read
  first flushes through the bridge, then reads `ledger.jsonl` and
  `meta.json` itself. ack and freeze stay in Node because they rewrite
  `meta.json`, which Node's 500 ms flush timer also rewrites from memory.
- **data export.** The archive is content-identical, not byte-identical:
  JSZip and Go's flate compress differently.
  - Every entry's uncompressed bytes are Node's
    `JSON.stringify(x, null, 2)`.
  - Entry order, manifest and headers match Node.
  - threads.json is streamed one thread at a time with Node's
    threadsJsonChunks layout.
  - stripLargeData is ported, including the catch for a null part.
  - Anything Go would read differently defers before the first byte:
    lone-surrogate escapes in the JSON columns of an included table, a
    message stored as a JSON string, malformed message JSON, settings
    that do not parse, MCP configs whose spread would split surrogates,
    unknown memory readiness, and odd queries.
  - A read error mid-stream aborts the connection, as Node's
    `res.destroy` does.
  - Import stays in Node. TestDataExportFaithful exports in go mode (Go)
    and imports the result in Node; the thread round-trips, including the
    stripped parts.

Routes in Node: 457 → 443 of 733 (tool-cookies −3, email −3, mobile −3,
rearview −4, export −1).

### Tests (mac1, final HEAD)
- **Contract suites** (full runs):
  - `contract.sh node`: ok (67s).
  - `contract.sh go`: ok (63s).
  - `contract.sh go-proxy`: ok (67s).
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, with 107 "streams in Go".
- **Proof that Go serves the routes.** A sabotage run per group (a
  changed byte in Go's answer) fails the group's contract test in go
  mode. In go mode the export logs `[Export] included:` in Go's log, not
  Node's.
- **Go vet and unit tests.**
  - `go vet ./...` is clean.
  - `go test ./internal/... ./ai/...` is ok.
  - New unit tests: toolcookies, email accounts_write, mobilepush,
    rearview, dataexport.
  - Pre-existing flake, from B12 and untouched here:
    `internal/cron` TestPerJobLimitOverGlobalOverDefault fails about 1 run
    in 4 with "TempDir RemoveAll cleanup: directory not empty". A cron
    write still lands in the temp dir after the test ends. It passes on
    rerun.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: OK. vitest: 37/37
  across 6 files: toolCookieJar, email-api.gobridge, mobile-push,
  mobile-push.gobridge, rearview.gobridge, dataExportStream.
- **Route table.** `routes.sh --check`: OK. 733 routes, 726 covered.

## B14 design: terminal sessions (node-pty) move to Go

Goal: Go is the single owner of every terminal session (the PTY, its
scrollback, its WebSocket clients, exec), on macOS, Linux and Windows.
Node keeps only what reads Node-only state: thread/workspace lookups,
shell resolution and env (`getInteractiveShell`, `terminalEnv(process.env)`,
the Windows shell preference), and remote-host ssh args.

### Gating

- Route group `terminal` (6 routes) plus the `/ws/terminal/*` socket. With
  the group enabled Go passes `ALMA_GO_TERMINAL_URL` when it spawns Node;
  Node then never creates a node-pty session. With the group disabled by
  `ALMA_GO_ROUTES`, nothing is passed, Go defers and does not upgrade the
  socket, and Node runs exactly as before.

### Go (`internal/terminal`)

- `pty_unix.go`: creack/pty, setsid + controlling tty, env with `PWD=cwd`
  and `TERM=xterm-256color` (node-pty's rules), kill = SIGHUP to the pid,
  exit code = WEXITSTATUS else 0. A spawn that fails after fork in node-pty
  (bad cwd, exec failure) is a session that exits with 1; Go matches that
  (the session exists, then exits 1).
- `pty_windows.go`: ConPTY (CreatePseudoConsole + PROC_THREAD_ATTRIBUTE_
  PSEUDOCONSOLE, CREATE_UNICODE_ENVIRONMENT, absolute cwd), node-pty's
  argsToCommandLine quoting, a Job Object so kill takes the whole tree,
  "Cannot create process, error code: N" on failure.
- Output is decoded as a streaming UTF-8 decoder (StringDecoder rules:
  an incomplete tail is carried, invalid bytes are U+FFFD). Exit is
  emitted only after the reader hits EOF (or 200 ms / 1 s on Windows), so
  every byte precedes `terminal_exit`.
- Manager: sessions in insertion order, ids `term_<ms>_<7 base36>`,
  80x24 default, tmux-style min-of-clients resize with the same
  broadcasts, scrollback capped at 100 000 UTF-16 units (`slice(-max)`,
  a cut surrogate pair keeps its lone low half), exec with the same
  nonce markers, parse, noise filter and timeout, `stripTerminalAnsi`
  regexes ported with JS `\s`/`\d` semantics.
- Routes: create, delete, sessions, exec, output, input — statuses, error
  texts, key order identical. Thread/workspace ids are compared with JS
  `===` on the raw JSON values.
- WS: `/ws/terminal/<raw rest>` (no decoding, as Node). Unknown session →
  `{type:'error'}` then a close with no status (1005). Then grid frame,
  scrollback replay; `input` / `resize` messages; revoked device → 4403;
  phone sockets close 4001 'phone removed' when Node removes a phone.

### Node helpers (`/__alma_go/terminal`, `X-Alma-Go-Secret`)

- `spec`: `{workspaceId, threadId, for}` → workspace lookup (thread's
  workspace for exec), `{file, args, cwd, env}` from the exact Node code
  (local shell or `buildRemoteTerminalArgs`), or the error message.
- `created` / `ended`: Node keeps a mirror (id → threadId, workspaceId) so
  `terminal_created` / `terminal_closed` broadcasts come from Node in the
  same order as before, and `deleteThreadCore` stays synchronous: it drops
  the thread's mirror entries, broadcasts `terminal_closed` for each (before
  `thread_deleted`, as before) and tells Go to kill them.
- Requests Go defers (non-JSON bodies, repeated query keys) reach Node's
  handlers, which forward the parsed `req.body`/`req.query` to Go's
  `/__alma_go/terminal-node` and reply with Go's status and body, so no
  session is ever created by Node in Go mode.

### Accepted divergences

- WebSocket output frame boundaries (chunking) differ; the byte stream is
  the same.
- Linux node-pty prints `chdir(2) failed.: …` into a session whose cwd is
  missing; Go's session exits 1 without that text. (Superseded: see "B14
  result". Go now writes the same text.)

## B14 result

Go owns every terminal session whenever the `terminal` group is on (the
default). With the group off through `ALMA_GO_ROUTES`, Go passes no
`ALMA_GO_TERMINAL_URL`, its routes defer, it does not upgrade
`/ws/terminal/*`, and Node's terminalManager runs exactly as before. The
go-proxy contract run covers that mode.

| piece | commit |
|---|---|
| design | 2cd5335b |
| `internal/terminal`: PTYs on creack/pty (Unix) and ConPTY (Windows), manager, the 6 routes, `/ws/terminal`; nodebridge ops; server wiring; unit tests | 430af60b |
| Node side: `electron/goTerminalBridge.ts` (spec, mirror, forward, phone shim), server.ts gating, `kill-thread`; contract tests; `SHELL=/bin/sh` in contract.sh | 174fdbd1 |
| a ConPTY keeps its exit code after the first Wait | 311f71c0 |

### What Go owns

- **The processes.**
  - On Unix: creack/pty, setsid with a controlling tty, chdir then exec
    (node-pty's order). A missing cwd or file is a session that exits
    with 1. On Linux it first prints node-pty's perror text
    (`chdir(2) failed.: …` / `execvp(3) failed.: …`); on macOS it prints
    nothing, as spawn-helper does.
  - On Windows: ConPTY with `STARTF_USESTDHANDLES`. Without it, the child
    wrote to the parent's console. A Job Object with KILL_ON_JOB_CLOSE
    makes kill take the whole tree (TerminateJobObject).
  - Kill sends SIGHUP to the shell pid, as node-pty does. A signal exit
    reports 0.
- **The sessions.** Ids, scrollback (100 000 UTF-16 units), the
  smallest-client grid with its `terminal_resize` broadcasts, exec (the
  agent session, markers, parse, timeout), and the exit order (every
  output byte before `terminal_exit`).
- **All 6 routes and `WS /ws/terminal/:rest`.** This includes the phones'
  terminal sockets: a revoked device gets 4403, and removing a phone
  closes them with 4001 through the `close-phones` op.

### What stays in Node, and why

- **`spec` (Go → `POST /__alma_go/terminal`).** This covers the
  workspace and thread lookups, `getInteractiveShell`,
  `terminalEnv(process.env)`, `buildRemoteTerminalArgs` for remote
  workspaces, and exec's 400/404 answers. It all reads Node-only state:
  remote-host config, the shell preference and the process env Electron
  composed. Node returns node-pty's final `{file, args, cwd, env}`; Go
  spawns exactly that.
- **The session mirror** (id → threadId, workspaceId), fed by `created`
  and `ended`. The thread broadcasts `terminal_created` and
  `terminal_closed` still come from Node, so they stay ordered with
  Node's other `/ws/threads` events.
- **`deleteThreadCore`.** `DELETE /api/threads/:id` is Node's route.
  `killSessionsByThread` drops the thread's mirror entries and broadcasts
  `terminal_closed` for each, synchronously and in creation order, before
  `thread_deleted`, as before. It then posts
  `{op:"kill-thread", threadId}`. Go kills by its own list, so a session
  the mirror never saw still dies, for example after Node restarted under
  Go. Workspace deletion refuses while threads exist, so it never killed
  terminals and needs no op.
- **Requests Go defers** (urlencoded or otherwise non-JSON bodies, bodies
  body-parser would reject or decode, repeated query keys) reach Node's
  handlers. Each handler forwards the parsed `req.body` and `req.query`
  to Go (`/__alma_go/terminal-node`) and answers with Go's status and
  body. Node never creates a session in Go mode. In the go-mode contract
  run, terminalManager logged no "Created terminal session".

Routes in Node: −6 HTTP and −1 WS. Measured at this HEAD by B11's method
(ROUTES.md vs `Registry.Routes()`), 441 of 733 rows are outside Go's
registry. Go's registry has 292 routes, and the 6 terminal routes are
among them. `WS /ws/terminal/:rest` is upgraded by Go outside the
registry, so Node serves 440. B13's 443 was derived by subtraction; the
same measurement at B14's base gives 447.

### Known divergences (documented in code)

- **Chunking.** WebSocket output frame boundaries differ from node-pty's.
  The byte stream is the same.
- **Forwarded execs.** A deferred exec, for example a malformed or
  gzip-encoded JSON body carrying a numeric timeout over 300 s, goes
  Node → Go through undici `fetch`. Its 300 s headersTimeout fails it
  with a 500 ("Terminal: …"), where Node's own handler would have waited.
  Every exec Go parses itself (all well-formed JSON) is unaffected, as is
  the default 120 s timeout.
- **Byte-array input on Windows.** The socket's `input` given as an
  array writes bytes on Unix (Buffer.from, as node-pty). On Windows it is
  dropped, because node-pty's ConPTY write throws there.

### Tests (final HEAD)

- **Contract suites on mac1** (full runs):
  - `contract.sh node`: ok (54s).
  - `contract.sh go`: ok (55s).
  - `contract.sh go-proxy`: ok (58s).
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, with 107 "streams in Go".
- **New contract tests** in ct_terminal_b14_test.go:
  - Thread deletion: kills, broadcast order, a session with no thread
    survives.
  - The shared grid: min of clients, floor, refused grids, the PTY grows
    back when a client leaves, `stty size`.
  - Socket frames: byte-array input, garbage, multibyte replay, an
    unknown session's error frame and 1005 close.
  - Form bodies and queries: form create, input and exec through the
    Node → Go forward, a numeric sessionId, a repeated threadId, the
    precedence of threadId, `raw=true`.
  The existing ct_terminal_test.go also passes in all three modes.
- **Go vet and unit tests on mac1.**
  - `go vet ./...` is clean.
  - `go test ./internal/... ./ai/...`: 69 packages ok.
  - `GOOS=windows go vet` of terminal, server and nodebridge is clean.
- **The terminal package on other platforms.**
  - Windows (`win-run`, windows-pc): `go test ./internal/terminal/...`
    is ok, also with `-count=3`. It includes ConPTY spawn and missing
    shell, output with exit code, resize seen by `mode con`, and kill
    taking a `start /b` child. TestConPTYExitCodeAndInputResize failed
    8 runs in 8 before 311f71c0 (a second Wait read a closed handle),
    and passes 10 runs in 10 after.
  - Linux (`wsl-run`, ubuntu-wsl): ok.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: OK. vitest
  electron/goTerminalBridge.test.ts: 10/10.
- **Route table.** `routes.sh --check`: OK. 733 routes, 726 covered;
  terminal 6/6 and `/ws/terminal/:rest` are covered.

## B14b: the /ws/terminal kill switch and golden

Ported from Node 26055c318. There was no terminal drift to origin/main
bf5d2bf3d (terminalManager.ts, goTerminalBridge.ts, shellDetector.ts,
terminalEnv.ts and server.ts's terminal parts are unchanged).

### Kill switch

`ALMA_NODE_WS_TERMINAL=1` keeps every terminal session in Node.
`terminal.On(r)` is the `terminal` group being on and the switch not set.
With the switch set, Go registers none of the 6 routes, does not upgrade
`/ws/terminal/*` and does not pass `ALMA_GO_TERMINAL_URL`, so Node's
terminalManager (node-pty) creates the sessions. The kill-switch run logged
13 node-pty "Created terminal session" lines.

### Windows

Windows stays Go-owned. B14 already tested ConPTY with win-run, and its
one divergence (byte-array input dropped, because node-pty's ConPTY write
throws there) is listed above.

### busy/process now compares names, as Node does

The golden found a divergence in `GET /api/terminal/sessions`. B14 listed
a session busy when the terminal's foreground process group was not the
shell's. Node's terminalManager.foreground compares names instead: it
takes the basename of node-pty's `pty.process` and compares it with the
basename of the shell file. `pty.process` is p_comm on macOS and argv[0]
from `/proc/<pgrp>/cmdline` on Linux, falling back to the spawned file.

So on macOS an idle `/bin/sh` session, which runs as `bash`, is listed
`busy: true, process: "bash"`. Go now does the same: `fg_unix.go` and
`fg_linux.go` read argv[0] from cmdline, and `session.shellName` is empty
for a remote session, as in Node, so a remote session lists neither key.

### Contract test

`TestCtWSTerminalGolden` (ct_ws_terminal_golden_test.go, golden
testdata/ws-terminal.golden.txt, recorded in node mode) drives:

- create, the thread frames, the opening grid and replay;
- the shell, TERM and cwd;
- multibyte input, then byte-array input and garbage;
- resize, then a second client's min grid, refused grids, the grow-back
  when a client leaves, and the listing with every client gone;
- the 100 000-unit scrollback after a 150 000-char flood;
- exec;
- exit 7, with terminal_exit and the socket staying open, late input
  ignored, and DELETE/input after the exit;
- a killed session;
- `terminal.shell`, with an agent exec;
- an unknown session.

What the test normalises:

- **Ids and paths.** Session, workspace and thread ids, cwd and the
  agent session id become placeholders.
- **The prompt and echo.** Only the shell's "@@ " lines are kept, with
  ANSI codes and CR stripped. Output that has no such line is not
  recorded: a prompt redrawn after a resize arrives or not depending on
  timing.
- **Chunking.** Output frames are joined.
- **Timestamps.** `createdAt` and the broadcast `timestamp` are replaced.
- **Timing.** Polling replaces fixed waits, and absence is checked over
  a time window.

Results on mac1:

- **Each mode.** node, go, go-proxy and `ALMA_NODE_WS_TERMINAL=1` go
  each passed (CT_RUN `TestCtTerminal|TestCtWSTerminal`).
- **Sabotage.** With `scrollbackMax = 90_000`, go mode failed on the
  golden: `e replay: 90000 UTF-16 units` where 100000 was expected.
- **Go checks.** `go vet` was run on the terminal and server packages,
  on terminal with GOOS=linux and GOOS=windows, and on the contract
  package with the tag. `go test` of the terminal and server packages
  passed on mac1, and the terminal package also passed on Linux
  (wsl-run).
- **tsc.** No TypeScript changed, so tsc was not run.

## B15 design: the email channel (IMAP runners, SMTP send) moves to Go

Goal: with the `email` group on, Go owns every IMAP runner (one per enabled
account), the manual check, the account test and the send. Node keeps only
what needs Node: parsing the messages Go's parser does not cover
(mailparser), the new-mail notification, and the `/ws/threads` broadcast.

### Gating

- With the `email` group enabled, Go passes `ALMA_GO_EMAIL_URL` when it spawns
  Node. Node's `emailChannelManager` then starts no runner and opens no
  IMAP/SMTP connection: `startRunners`/`syncRunners`, `checkNow`,
  `testAccount` and `send` forward to Go's `POST /__alma_go/email-node`
  (`{op: sync|check|test|send}`), so a request Go defers (a body or query
  Go does not parse) is still answered by Node's handler with Go's result.
- With the group disabled by `ALMA_GO_ROUTES`, nothing is passed, the
  routes defer, Go runs no runner, and Node runs exactly as before.
- Go's account writes (B13) call Go's own `Sync` instead of Node's
  `/__alma_go/email-sync` when Go owns email.

### Go (`internal/email`)

- **Runner** (imapflow semantics): `connectLoop` → connect, `INBOX`
  select, `setStatus('connected')`, ingest, then wait on the connection
  (IDLE when advertised, else NOOP every 2 min); an `EXISTS` change
  triggers `checkNow`. A failure sets `status='error'` with the message,
  then the reconnect delay (15 s doubling to 5 min). A 5-minute safety
  poll calls `checkNow`. `checkNow` with a live connection ingests on it
  (the connection goroutine breaks IDLE, ingests, resumes); otherwise a
  one-shot connect, ingest, `setStatus('connected')`, logout. A concurrent
  `checkNow` returns 0 (Node's `checking` flag).
- **Ingest**: UIDVALIDITY reset rule, first sync from `STATUS UIDNEXT`
  (cursor = next−1, nothing ingested), then `UID FETCH n+1:* BODY.PEEK[]`
  (imapflow's `source`), anchor echo skipped, dedupe by Message-ID per
  account, `ingested` counting duplicates, cursor update when it moved or
  UIDVALIDITY changed, then the notification (if `notify`), then
  `inbox_mail_batch`. Rows, ids (`mail_` + 10 base36), attachment files
  (`<data>/email-attachments/<acct>/<uid>/<name>`, `/` and `\` → `_`),
  snippet and 200 000-char caps are Node's.
- **Connect**: implicit TLS when `secure`, else plain with opportunistic
  STARTTLS on the same connection (the greeting and CAPABILITY are read
  before imapclient takes the connection). Auth selection is imapflow's:
  a user with `\` or `/` → LOGIN; `AUTH=PLAIN`/`AUTH=LOGIN` → AUTHENTICATE
  (PLAIN first); `LOGINDISABLED` → "Login is disabled"; empty password →
  "No password configured". Error texts: a NO/BAD → "Command failed",
  refused → `connect ECONNREFUSED <ip>:<port>`, DNS →
  `getaddrinfo ENOTFOUND <host>`.
- **Parser**: a strict subset of mailparser in Go (go-message): a single
  text/plain root, multipart/alternative (text/plain + text/html), and
  multipart/mixed whose first part is one of those followed by attachment
  parts with a plain `filename`; utf-8/us-ascii; 7bit/8bit/QP/base64;
  plain addresses and UTF-8 encoded words; a valid Date. mailparser's
  newline rules were calibrated against the B15 corpus (a root text part
  keeps its final newline; a part before a boundary loses it). Anything
  else — other charsets, format=flowed, html-only (mailparser's
  html-to-text), cid/related, RFC 2231 names, octet-stream type sniffing,
  text+html in mixed (linkified html), groups, bad dates — goes to Node's
  `simpleParser` through `POST /__alma_go/email {op:"parse"}`, which
  returns the row fields and base64 attachments. If that call fails, the
  cursor does not move past the message (Node would have skipped it).
- **SMTP**: go-smtp with nodemailer's flow (implicit TLS or opportunistic
  STARTTLS, EHLO name, auth = first of PLAIN/LOGIN the server lists, else
  PLAIN; `Missing credentials for "<m>"`; `Invalid login: <reply>`; a
  partly rejected recipient list still sends). The message is composed in
  Go by a port of nodemailer's MimeNode for the one shape the send route
  builds (text/plain, From/To/Cc/In-Reply-To/References/Subject): header
  order, RFC 2047 words (Q/B choice, 52-byte split), `foldLines(76)`,
  7bit / quoted-printable / base64 choice and wrapping, Date and
  Message-ID formats. Goldens come from nodemailer itself. An address
  outside the simple forms (`a@b`, `Name <a@b>`, `"Name" <a@b>`) is
  composed by Node (`{op:"compose"}`), so the bytes never diverge.
- **Routes**: `POST /api/email/accounts/test`, `POST
  /api/email/accounts/:id/check`, `POST /api/email/inbox/:id/send`,
  byte-faithful (status, body, key order, error texts).

### Node helpers (`POST /__alma_go/email`, `X-Alma-Go-Secret`)

- `parse` (raw base64) → mailparser's fields for the row.
- `notify` (`{accountId, mails}`) → `notifyNewMail` (the panel toast with
  its `openSettingsTab('channels#email')` click), unchanged copy.
- `compose` → nodemailer's message bytes and envelope for a draft Go
  cannot compose itself.
- Broadcasts go through the existing thread-sync bridge
  (`broadcastThreadSync`, which keeps `inbox_item_new`'s side effects).

### Tests

- An in-process IMAP (go-imap imapmemserver) + SMTP (go-smtp) mock in the
  contract suite; Node mode and Go mode must give the same rows, route
  answers, broadcasts and SMTP DATA (Message-ID and Date masked).
- Go unit tests: parser and composer goldens from mailparser and
  nodemailer, runners against the in-memory servers, the notification
  copy (ported from email-manager.notify.test.ts).

## B15 result

Go owns the email channel whenever the `email` group is on (the default).
With the group off through `ALMA_GO_ROUTES`, Go passes no
`ALMA_GO_EMAIL_URL`, runs no runner, the three mail routes defer, and
Node's emailChannelManager runs exactly as before. The go-proxy contract
run covers that mode with the same golden.

| piece | commit |
|---|---|
| design | ec5b4f08 |
| `internal/email` (imap.go, smtp.go, compose.go, parse.go, mailer.go, routes_mail.go); nodebridge parse/notify/sync; server wiring, `ALMA_GO_EMAIL_URL`; go-imap v2 beta.8, go-smtp 0.25.1, go-sasl | b937a0a4 |
| Node side: `ALMA_GO_EMAIL_URL` gate, `useGoServer`, `POST /__alma_go/email` (parse, notify), `parseMailForGo`; vitests | 63df6dff |
| contract test: mail flow against an in-process IMAP/SMTP mock, one golden for node, go and go-proxy | f3d72bcc |
| Go unit tests (runners, routes, compose, parse subset) | b7036261 |
| a refused connection on Windows (WSAECONNREFUSED) is worded as Node's | b2719a20 |

### What Go owns

- **The runners.** One per enabled account: connect (implicit TLS, or
  plain with opportunistic STARTTLS), imapflow's auth choice, INBOX
  select, `connected`, ingest, then IDLE (or NOOP every 2 min), the
  5-minute safety poll, and the 15 s → 5 min reconnect backoff with
  `status='error'`. Node's `startRunners`/`syncRunners` (boot and Node's
  own account writes) post `{op:"sync"}`; Go's account writes (B13) call
  `Manager.Sync` directly. Shutdown logs the runners out
  (`StopAll`, after the heartbeat).
- **Ingest.** UIDVALIDITY reset, first sync from UIDNEXT, `UID FETCH`
  of the source, dedupe by Message-ID, the row and attachment files, the
  `inbox_item_new` events, then the notification, then
  `inbox_mail_batch`. All are byte-identical to Node in the contract run
  (13-message corpus, attachments on disk, dedupe, IDLE delivery).
- **The routes.** `POST /api/email/accounts/test`,
  `POST /api/email/accounts/:id/check` and `POST /api/email/inbox/:id/send`
  (nodemailer's flow and message bytes for the draft shape the route
  builds). Error texts are Node's: `Command failed`,
  `No password configured`, `Missing credentials for "PLAIN"`,
  `Invalid login: <reply>`, `connect ECONNREFUSED ip:port`,
  `getaddrinfo ENOTFOUND host`.
- **Parsing in Go.** A hand-written strict subset of mailparser
  (parse.go documents each rule). Everything outside it goes to Node.

### What stays in Node, and why

- **Parsing outside the subset** (`{op:"parse", path}`). Other charsets
  (iconv), format=flowed, html-only (html-to-text), cid/related,
  RFC 2231 names, octet-stream sniffing, linkified text+html in mixed,
  and bad dates are mailparser behaviour that a port could not match byte
  for byte. Go writes the source to a temp file, and Node returns the row
  fields with base64 attachments. In the contract corpus, about 8 of 13
  messages take this path.
- **The notification** (`{op:"notify"}`). `notifyNewMail` shows Electron's
  panel toast and handles its `openSettingsTab` click, both Node-only.
  The copy and the email-manager.notify vitest stay in Node.
- **Broadcasts** go through the existing thread-sync bridge, so
  `inbox_item_new` keeps Node's side effects and its order with other
  `/ws/threads` events.
- **Requests Go defers:** a test whose failure Go cannot word as Node
  does (an unmapped dial/TLS error, such as OpenSSL texts for TLS against
  a plain port, or an IPv6/resolver difference), a body that is not
  plain JSON, a draft compose cannot reproduce byte for byte. Node's own
  `testAccount` and `send` answer these locally, through imapflow and
  nodemailer, as before. They write nothing Go reads concurrently, except
  the send's row update, which is the same SQL.

Routes in Node: −3 HTTP. Measured at this HEAD by B11's method
(ROUTES.md vs `Registry.Routes()`, Go server log "Go routes: 295"),
438 of 733 rows are outside Go's registry, and no email row is among
them. `WS /ws/terminal/:rest` is upgraded by Go outside the registry, so
Node serves 437 (B14: 440).

### Deviations from the design

- **No `test`, `send` or `compose` ops.** Go defers those requests instead,
  and Node runs them itself (see above). No `stop` op either: in Go mode
  Node has no runner, so its `stopAll` is a no-op.
- **The parser is hand-written, not go-message.** go-message is only an
  indirect dependency, through go-imap. Its decoding (charset readers,
  header unfolding) differs from mailparser in edge cases, and a subset
  checked rule by rule was easier to keep exact.
- **IDLE starts at once.** imapflow enters IDLE only after 15 s without a
  command (AUTO_IDLE_DELAY), so Go may ingest a new message up to 15 s
  sooner. Rows and events are the same.
- **An EXISTS during a check** is ingested right after it. imapflow drops
  it until the next event or poll.
- **Checks during a runner's initial ingest** are queued on the
  connection, not run concurrently. A concurrent second check still
  returns 0 (Node's `checking` flag).
- **Node parser unreachable.** The cursor stops before the message, which
  is retried on the next check. Node never has this case. A message Node
  answers `{error}` for is skipped, as Node skips a parse failure.
- **Unmapped IMAP errors** in a runner's or a check's `status_error`, and
  an unmapped send failure after MAIL went out (500), carry Go's message
  text. Mapped ones are Node's.
- **The notification copy** was not ported to Go; it stays in Node (see
  above).

### Tests (final HEAD)

- **Contract suites on mac1** (full runs):
  - `contract.sh node`: ok (79s).
  - `contract.sh go`: ok (66s).
  - `contract.sh go-proxy`: ok (107s).
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, with 107 "streams in Go".
- **The new contract test.** TestEmailB15MailFlow (ct_email_b15_test.go,
  golden email-b15.golden.txt, 78 lines recorded in node mode) passes
  in all three modes. It covers rows, files, events, route answers and
  SMTP envelope/DATA for the first check, the corpus, dedupe, 8 test
  cases, auth mechanisms, a failed check, 5 send cases, and an enabled
  runner with IDLE delivery and disable.
- **Go vet and unit tests on mac1.**
  - `go vet ./...` is clean.
  - `go test ./internal/... ./ai/...`: 69 packages ok. On the first pass
    terminal's TestScrollbackCapThroughPTY failed once under load (B14
    code, untouched); it passed on the second pass and 10 of 10 alone.
  - `go test -race -count=3 ./internal/email/`: ok.
  - `GOOS=windows go vet` and `GOOS=linux go vet` of email, server and
    nodebridge are clean.
- **The email package on other platforms.**
  - Windows (`win-run`, windows-pc): `go test ./internal/email/...` is
    ok, also with `-count=3`. Before b2719a20 it failed: a refused port
    reported WSAECONNREFUSED, which `errors.Is` does not equate with
    ECONNREFUSED, so the test route deferred.
  - Linux (`wsl-run`, ubuntu-wsl): ok with `-count=3`.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: OK. vitest
  electron/channels: 20 files, 105 tests passed, including
  email-api.gobridge and the new email-manager.gobridge.
- **Route table.** `routes.sh --check`: OK. ROUTES.md was regenerated;
  only server.ts line numbers moved.

## B16 design: Claude subscription and Copilot tokens move to Go

Goal: Go becomes the only writer of the OAuth token stores, and the only
place that refreshes a token or caches a model list, for the two
subscription providers. Node's turn code keeps running Claude-subscription
and Copilot turns (Go TURNS has neither provider type) and gets its tokens
from Go over the bridge.

### Scope

| sub-group | routes | decision |
|---|---|---|
| claude-subscription | 5: `GET status`, `POST/DELETE tokens`, `GET profile`, `GET quota` | **Go** |
| copilot | 3: `GET/POST accounts`, `DELETE accounts/:id` | **Go** |
| providers OAuth/test | `POST :id/test`, `POST :id/authenticate`, `POST :id/logout`, `GET :id/accounts`, `DELETE :id/accounts/:accountId`, `POST :id/refresh-quotas` | **stay in Node** (below) |
| mcp-servers OAuth | 5 under `/api/mcp-servers/:id/oauth*`, plus `GET /mcp/oauth/callback` | **stay in Node** (below) |

### Gating

- Two kill-switch groups, `claude-subscription` and `copilot`. When a
  group is on, Go passes `ALMA_GO_CLAUDE_SUB_URL` or `ALMA_GO_COPILOT_URL`
  to Node, using the same pattern as `cronChildEnv`.
- Node reads each URL once, like the other bridge URLs, and calls
  `claudeSubscriptionService.useGoServer(post)` or
  `copilotService.useGoServer(post)`. From then on, every method that
  reads or writes the store, refreshes, or touches a cache forwards an op
  to Go's `POST /__alma_go/claude-subscription-node` or
  `/__alma_go/copilot-node` (`X-Alma-Go-Secret`). Go answers
  `{value}` or `{error}`, and Node throws `new Error(error)`, so a turn
  shows Go's message, which is the same text.
- With a group off, Node gets no URL and runs exactly as before.
- Go handles the routes completely (no database). It defers only a body
  that `JSONBody` does not accept. Node's handler then answers it through
  its gated service, so even a deferred request writes through Go.

### Single writer

- **Go owns:**
  - `<userData>/.claude_subscription_token`;
  - `.copilot_accounts/<id>.{token,json}`;
  - the legacy `.copilot_token`, migrated once, as Node does;
  - the Claude token cache with its refresh timing (5 min early for an
    access token, 60 s for `tokenValid`);
  - the per-account Copilot API tokens (5 min early);
  - both 5-minute model caches.
- Go serializes refreshes per store, so two turns starting together do not
  refresh twice. Node's async code could do that.
- **Node keeps** what only the turn code needs:
  - the Claude CLI cloaking: the device id file (Node is its only writer),
    the session map, the billing header and CCH, and the claimed CLI
    version for its own requests;
  - Copilot's per-request header wrapper.
- **Stateless helpers that stay in Node.** The interactive OAuth flows
  that only Electron's IPC uses are not reachable in headless: Claude
  PKCE start and exchange, and the GitHub device flow. They stay in Node.
  The exchange result goes through the gated save, so Go still writes it.
- Files are written as the headless shim does: plaintext, because
  `safeStorage` is unavailable. A file the Electron app encrypted fails
  to parse and reads as signed out, in both servers.

### Network

- Claude calls (refresh, profile, usage, `/v1/models`) use Node's
  `networkFetch`: the stored proxy, retries on 408/425/429/5xx, the header
  timeout, and the settings User-Agent for non-loopback hosts.
  `providers.NetFetch` gains a method, a body, response headers and
  system-proxy resolution through the bridge, so the same code serves
  POST.
- Copilot calls use plain `net.fetch`, which in headless is `fetch` with
  no Alma settings. Go uses an `http.Client` with the environment proxy
  and no retry.
- Claude's User-Agent is `claude-cli/<v> (external, cli)`, where `<v>` is
  max(the installed `claude --version`, `2.1.280`). This ports
  `findClaudeBinary` and the 10-minute probe.
- Profile, quota and models read the CLI's own credentials first:
  - the macOS keychain via `security`;
  - then `~/.claude/.credentials.json` and
    `~/.config/claude/.credentials.json`.
- **Test base URL.** `ALMA_TEST_AUTH_BASE=http://127.0.0.1:<port>` makes
  both servers send `https://<host><path>` to `<base>/<host><path>`. The
  hosts are `platform.claude.com`, `api.anthropic.com`, `github.com`,
  `api.github.com` and `api.githubcopilot.com`. While it is set, both also
  skip the keychain, so a test never reads a real credential.
  `contract.sh` sets it for both servers and gives the tests the port.

### Byte-faithful edges

- The token file is `JSON.stringify(tokens)` in Node's key order, with
  undefined keys dropped.
- `expires_at` is `Number(x) || now + expires_in*1000`.
- GitHub `/user` values are kept as raw JSON values. A missing `login`
  becomes the path `undefined.token` and the meta `{}`, as in Node.
- Copilot's account list follows libuv's scandir order: a strcmp sort, the
  same as Go's `os.ReadDir`.
- Quota: `Math.round` of the utilization, windows that are undefined are
  dropped, `subscriptionType` is null without CLI credentials, and a 429
  with `retry-after` of 60 s or less is retried once after `(n+1)` s.

### What stays in Node, and why

- **The five plugin-provider routes** (`POST /api/providers/:id/test`
  moved to Go in B43, below).
  - `authenticate`, `logout`, `accounts`, `DELETE accounts/:accountId` and
    `refresh-quotas` are plugin-provider routes: they call into
    `providerRegistry`, the plugin host's auth hooks (plugin JS), which
    lives in Node.
- **MCP OAuth (5 + callback).**
  - The flow is the MCP SDK's `auth()` state machine: RFC 9728/8414
    discovery, dynamic client registration and PKCE. The pending flows sit
    in memory, and the tokens are in the `mcp_oauth_tokens` rows that
    `mcpOAuthManager` writes.
  - Go's MCP client (B7) already gets those tokens through
    `/__alma_go/mcp-oauth`, which keeps one writer: Node.
  - Porting the SDK's discovery and registration byte for byte is a wave
    of its own, and splitting it would make two writers.

### Tests

- **Contract test** with an in-process mock of the five hosts on
  `ALMA_CT_AUTH_PORT`. It drives:
  - refresh on status and on expiry;
  - refresh failure leading to logout;
  - profile and quota from both Alma tokens and sandbox CLI credentials;
  - the 429 retry;
  - Copilot save without a username (GitHub `/user`);
  - legacy migration;
  - the token and model ops through a provider's model fetch.

  The test records each request the mock receives (method, path, the
  relevant headers, body) and each route answer. One golden, recorded
  from Node, is shared by node, go and go-proxy.
- **Go unit tests** for both packages against `httptest` servers.
- **vitests** for the Node gates (the services forward to the bridge and
  never touch the files).

## B16 result

Go owns the Claude subscription token store and the Copilot account
store whenever the `claude-subscription` and `copilot` groups are on (the
default). With a group off through `ALMA_GO_ROUTES`, Go passes no
`ALMA_GO_CLAUDE_SUB_URL` / `ALMA_GO_COPILOT_URL`, its routes defer, and
Node's services run exactly as before. The go-proxy contract run covers
that mode with the same golden.

| piece | commit |
|---|---|
| design | 627ce702 |
| `internal/claudesub`, `internal/copilot`, `internal/authbase` (test base, JS value helpers); `providers.NetRequest` takes a method, a body and response headers | be2e0d0f |
| server wiring: two groups, `/__alma_go/claude-subscription-node` and `/__alma_go/copilot-node`, `authChildEnv` | acda14fa |
| Node side: `useGoServer` gates in both services, `electron/auth-endpoint.ts` (`ALMA_TEST_AUTH_BASE`), bridge wiring in server.ts | 3bac8454 |
| contract test TestAuthB16Flow against an in-process mock of the five hosts; `contract.sh` gives it the auth port | ad46b26d |
| Go unit tests (claudesub, copilot, authbase, authChildEnv) | e87ed66c |
| vitests for the Node gates; `authEndpoint` trims a trailing slash, as Go does | cf2c611b |

### What Go owns

- **The 8 routes.** `GET /api/claude-subscription/status`,
  `POST`/`DELETE …/tokens`, `GET …/profile`, `GET …/quota`;
  `GET`/`POST /api/copilot/accounts`, `DELETE /api/copilot/accounts/:id`.
  Go defers only a body `JSONBody` rejects; Node's handler then answers
  through its gated service, so the write still goes through Go.
- **The stores.** `.claude_subscription_token`,
  `.copilot_accounts/<id>.{token,json}` and the one-time migration of the
  legacy `.copilot_token`. Node never reads or writes these files while
  the bridge is set.
- **Refresh timing and caches.** The Claude token cache (refresh 5 min
  before expiry for an access token, 60 s for `isTokenValid`), a refused
  refresh logging out, refreshes serialized per store; the per-account
  Copilot API token cache (5 min early, a 401 removes the account); both
  5-minute model caches.
- **The network calls.** Claude refresh, profile, usage (the 429 retry
  after `retry-after`) and `/v1/models` (pagination, static fallback)
  through `providers.NetRequest`, so they get Node's `networkFetch`
  behaviour (proxy, retries, timeout, User-Agent); the CLI-credential
  read (keychain, then the two credential files); the claimed CLI version
  probe for the User-Agent. GitHub `/user`, the Copilot token exchange,
  `/models` and the model-policy enable through a plain client, as
  Node's `net.fetch`.
- **Bridge ops.** Node's turn code calls the services as before; every
  method that touches a store, a refresh or a cache posts
  `{op, …}` and gets `{value}` or `{error}`. Claude: `getAccessToken`,
  `refreshTokens`, `saveTokens`, `isAuthenticated`, `isTokenValid`,
  `logout`, `getAccountUuid`, `getUserProfile`, `getUsageQuota`,
  `fetchAvailableModels`. Copilot: `listAccounts`, `getAccountMeta`,
  `removeAccount`, `isAccountAuthenticated`, `isAuthenticated`,
  `saveCopilotToken`, `saveAccount`, `getTokenForAccount`, `getToken`
  (custom headers travel with their key order), `getModels`,
  `fetchModels`, `logout`, `clearModelsCache`.

### What stays in Node, and why

- **The six providers OAuth/test routes** and **MCP OAuth (5 + the
  callback)**, for the reasons in the design: `test` is an AI SDK turn,
  the other five providers routes call plugin auth hooks in
  `providerRegistry`, and MCP OAuth is the MCP SDK's discovery,
  registration and PKCE state machine whose token rows Node already writes
  alone (Go's MCP client reads them through `/__alma_go/mcp-oauth`).
- **The interactive flows** only Electron IPC reaches: Claude PKCE start
  and exchange, the GitHub device flow. Their results go through the
  gated save, so Go writes them.
- **The turn-side cloaking**: the device id file, session map, billing
  header and CCH, and Copilot's per-request header wrapper.

Routes in Node: −8 HTTP. The Go server log at this HEAD reads
"Go routes: 303" (B15: 295). ROUTES.md has 733 rows; 430 are outside
Go's registry, and `WS /ws/terminal/:rest` is upgraded by Go outside it,
so Node serves 429 (B15: 437).

### Deviations from the design

- **Errors keep their class names.** Node throws
  `ClaudeSubscriptionServiceError` / `CopilotServiceError` with Go's text,
  not a bare `Error`, so callers that check the name behave as before.
- **Legacy Copilot migration** runs once per process, so the contract
  test cannot reach it after the first scenario; it is covered by the Go
  unit tests only.
- **Copilot API token exchanges are not serialized**, matching Node:
  two concurrent first calls for one account may both exchange; the
  cache keeps the last.
- **Accept-Encoding.** Go's Copilot client does not offer `br`; the
  mock-recorded golden strips Accept-Encoding.
- **Error texts at the edges.** A request `ErrUnportedFetch` refuses
  reads as `fetch failed`; a JSON parse error reads
  `Unexpected token in JSON` rather than V8's full wording; mkdir errors
  carry Go's text.
- **The UA probe** re-runs on any read once stale, not only at the sites
  Node awaits it; the claimed version is the same.
- **JS object identity and ToPrimitive edge cases** (a map returned twice
  being the same object, odd `expires_at` types) are not reproduced.
- **`clearModelsCache`** through the bridge is fire-and-forget, so a
  model fetch racing it may still see the old cache once.

### Tests (final HEAD)

- **Contract suites on mac1** (full runs):
  - `contract.sh node`: ok (90s).
  - `contract.sh go`: ok (74s).
  - `contract.sh go-proxy`: ok (89s).
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, with 107 "streams in Go" and
    "Go routes: 303".
- **The new contract test.** TestAuthB16Flow (ct_auth_b16_test.go,
  golden auth-b16.golden.txt, 40 lines recorded in node mode) passes in
  all three modes, as do TestCtClaudeSubLifecycle and
  TestCtCopilotAccounts. Scenarios: refresh on status, profile (and a
  500), quota, the 429 retry, CLI credentials fresh and expired, the
  models fetch with pagination, a refused refresh logging out, Copilot
  save without a username and with a bad token, the token file, the
  Copilot model fetch (picker filter, policy enable, grouping, cached
  token), a 401 removing the account, a provider with no account.
- **Go vet and unit tests on mac1.** `go vet ./...` is clean;
  `go test ./internal/... ./ai/...`: 73 packages ok.
- **Other platforms.** Windows (`win-run`) and Linux (`wsl-run`):
  `go test` of claudesub, copilot, authbase and server is ok.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: OK. `vitest run
  electron`: 307 files passed, 2 skipped, 1 failed: the known
  rtkInvocationShell (the bundled RTK binary on mac1), not B16 code. The
  new auth-gobridge test (6 tests) passes.
- **Route table.** `routes.sh --check`: OK. ROUTES.md was regenerated;
  only server.ts line numbers moved. All 8 routes list TestAuthB16Flow or
  the earlier lifecycle tests.

## B17 design: the mobile-relay connection moves to Go

Stage 1 (B11) moved the Remote Access settings routes; Node still dialed
the relay. B17 moves the connection itself: the socket to the relay, the
E2E responder that serves the phone through it, the backoff and the
reconnect route. The ownership flips in one step per process (PLAN
"Remote groups": never both dialing): with the `mobile-relay` group on,
Node never builds a `MobileRelayClient` for the pairing; with it off
(`ALMA_GO_ROUTES=-mobile-relay`, or go-proxy mode) Node does exactly what
it did before.

### Gating

- `internal/server` passes `ALMA_GO_MOBILE_RELAY_URL=http://127.0.0.1:<port>`
  to Node only when `mobile-relay` is enabled (`relayChildEnv`, the
  authChildEnv pattern). Node reads it once next to the other
  `ALMA_GO_*_URL`s and deletes it from `process.env`.
- Gate off: no change at all.

### Go (`internal/relaye2e`, `internal/mobilerelay`)

- `relaye2e`: the port of `src/lib/relayE2E/{crypto,frames,session}.ts`:
  P-256 ECDH, HKDF-SHA256 (salt = the code), the transcript, AES-GCM with
  the 4-zero-bytes + u64 BE counter nonce, the routing token, the
  pairing-replaced proof, JSON and binary inner frames, and the session
  state machine in both roles (the initiator is used by the tests as the
  phone). Frames are `*jsonx.Object`, so key order and JSON.stringify
  escaping match Node byte for byte.
- `mobilerelay.Client`: the port of `electron/mobile-relay-client.ts`:
  dial `<serverUrl ws>/agent?th=<tokenHash>` through the configured
  network proxy, `register {t,tokenHash,name,key?,proto:2}`, protocol 1
  and 2 (binary `[kind][idLen][id][payload]`), the 15 s heartbeat, the
  20 s register timeout, the watchdog, 1 s→30 s backoff, close 4000 →
  `replaced`, `push`, `pushed`. Tunneled requests are dispatched to
  `127.0.0.1:<public port>`, i.e. Go's own front, which routes each one to
  whichever side owns it. Outgoing frames go through a queue with a byte
  count, so the 16 MB / 256 KB drain limits mean what `bufferedAmount`
  meant in Node.
- `mobilerelay.Responder`: the port of `electron/relay-e2e-responder.ts`
  (window, streamed bodies, 32 KB chunks). In-process answers that need
  Node state go over the bridge: `GET /__alma_lan__` (LanDirectServer's
  candidates) and the two handoff HTTP paths (`handleHandoffApproval/
  QuestionRequest`). The handoff WS paths are bridged to Node's headless
  `/ws/handoff/*` mirror like any other local socket.
- `mobilerelay.Runtime`: the main client plus the retired-code clients,
  rebuilt when the applied config's key changes (Node's key, same fields);
  `POST /api/mobile-relay/reconnect` moves to Go.

### Node ↔ Go

- Node → Go `POST /__alma_go/mobile-relay-node` (`X-Alma-Go-Secret`):
  `{op:'apply', config|null}` from `syncMobileRelayFromSettings` (Node
  still reads the settings, computes the device name and the retired codes,
  and runs LanDirectServer), `{op:'push', frame}`, `{op:'reconnect'}`,
  `{op:'status'}`. Each answers `{status}`.
- Go → Node `POST /__alma_go/mobile-relay-rt`: `{op:'status', status}`
  (a coalesced mirror for `pushCapable`, the phones row and the routes that
  stay in Node), `{op:'pushed', frame}` (→ `mobilePush.handleResult`),
  `{op:'lan'}`, `{op:'handoff', path, method, body}`.
- The stage-1 bridge `/__alma_go/mobile-relay` keeps its contract; Go now
  sends its own status along, so the status Go serves is exact.
- `relayLog` lines keep going to `mobile-relay.log` in Node's log dir:
  Node passes the file in `apply`, Go appends in the same format.

### What stays in Node, and why

- **The handoff routes and their state** (`/api/handoff/*`, the
  `/ws/handoff/*` mirror): pending tool approvals and AskUserQuestion
  requests are live turn state owned by the turn loop.
- **LAN direct** (its own listener, its own responder, the firewall
  prompt and `lan-firewall/allow`): a second network path, not the relay.
- **The team relay** (`syncTeamRelay`): a different socket to the team
  member listener.
- **connect-account / oauth-callback**: the in-memory OAuth state is
  shared with team sign-in. Their writes reach Go through `apply`.
- **DELETE phones/:id**: revocation closes Node's phone sockets.
- **The push service** (`MobilePushService`): device store and APNs
  bookkeeping; only the frame transport moves.

### Tests

- Contract: a mock relay in the suite (never relay.alma.now) that records
  the register frame, serves a plaintext pairing (hreq proto 1 and 2,
  streamed body, a bridged WS, an unknown tunnel), an E2E pairing through
  the Go initiator (handshake, an API request, `/__alma_lan__`, the
  handoff path, a refused plaintext request), close 4000 → `replaced`,
  `reconnect`, a retired code's signed refusal, and a push round trip.
  One golden for node/go/go-proxy.
- Go unit tests (-race): crypto vectors cross-checked with Node's
  WebCrypto output, frames, session, backoff/heartbeat/register timeout
  /watchdog with short timers, proto 1/2 dispatch.
- vitest for the Node gate (`GoMobileRelayLink`).

## B17 result

Go owns the mobile-relay connection whenever the `mobile-relay` group is
on (the default). With the group off (`ALMA_GO_ROUTES=-mobile-relay`, or
go-proxy mode), Go passes no `ALMA_GO_MOBILE_RELAY_URL` and Node builds its
`MobileRelayClient` exactly as before. Only one side ever dials. The
go-proxy contract run covers that mode with the same golden.

| piece | commit |
|---|---|
| design | 72e202c4 |
| `internal/relaye2e`: crypto, inner frames, session (both roles) | 79a84ebc |
| `internal/mobilerelay`: `Client`, `Responder`, `Runtime`, Go unit tests | 4de7ccfc |
| server wiring (`relayChildEnv`, `/__alma_go/mobile-relay-node`, `dialNodeWS`, the reconnect route); Node gate (`electron/go-mobile-relay.ts`, `/__alma_go/mobile-relay-rt`, the handoff WS mirror for the bridge); vitest | ecbd12e3 |
| contract TestCtMobileRelayLink + golden `mobile-relay-link.golden.txt` | 11482475, f0176951 |

### What Go owns

- **The relay socket.** Dial `<ws url>/agent?th=…` with the network-proxy
  client, `register`, protocol 1 and 2, the 15 s heartbeat, the 20 s
  register timeout, the 65 s stuck-dial watchdog, the 1 s→30 s backoff
  (reset on `registered`), close 4000 → `replaced` (no redial until
  reconnect), the `error` frame, and `push` / `pushed`.
- **The retired-code clients.** There is one per retired E2E code, and
  each answers with the signed "pair again" refusal.
- **The tunnels.** Plaintext `hreq` (whole body, streamed body with `hack`)
  and `wopen` go to `127.0.0.1:<public port>`, Go's own front, which sends
  each request to whichever side owns it. The 4404 "Unknown tunnel"
  answer and the E2E-only refusals are also Go's.
- **The E2E responder.** It handles the handshake, the 256 KB response
  window (`hrack`), streamed bodies and 32 KB chunks.
- **`POST /api/mobile-relay/reconnect`.** Without a running client it asks
  Node to sync, as Node did. It defers to Node when the runtime is off.
- **The relay's lines in `mobile-relay.log`.** Node passes the file in
  `apply`; Go appends to it in the same format.

### Node ↔ Go, as built

- Node → Go `POST /__alma_go/mobile-relay-node` takes
  `{op: apply|push|reconnect|status}`, and every answer carries `{status}`.
  `syncMobileRelayFromSettings` still builds the config and its dedupe
  key, then calls `GoMobileRelayLink.apply`. On a failed apply it clears
  the key so the next sync retries.
- Go → Node `POST /__alma_go/mobile-relay-rt` takes four ops:
  - `status`: coalesced over 250 ms. It feeds the mirror that
    `pushCapable` and the phones row read.
  - `pushed`: goes on to `mobilePush.handleResult`.
  - `lan`: LanDirectServer's candidates.
  - `handoff`: `handleHandoffApproval/QuestionRequest` with a base64
    body.
- The stage-1 bridge `/__alma_go/mobile-relay` keeps its contract. Go adds
  `relay` (its status) and, on reconnect, `team:false`, so the team
  tunnel is not restarted by a relay reconnect.
- The handoff WS paths inside an E2E tunnel: Go dials Node's
  `/ws/handoff/*` mirror with `X-Alma-Go-Secret`. The mirror now accepts
  a bridge request as well as the headless/dev gates.

### What stays in Node, and why

- **Handoff (4 routes + the WS mirror).** These did not move cleanly.
  Pending tool approvals and AskUserQuestion requests are live turn state
  held by Node's turn loop, so Go reaches them over the bridge.
- **LAN direct** (its listener, its responder, `lan-firewall/allow`). It
  is a second network path with its own firewall prompt; Go only asks
  Node for its candidates.
- **The team relay** (`syncTeamRelay`). It is a different socket, owned by
  the team member listener.
- **The config decision.** The device name (`macDisplayName`), the
  retired-code list and the dedupe key come from Node helpers shared with
  other routes. Go receives the result in `apply` and does not read the
  row itself for this. This deviates from the design, which had Go read
  them itself.
- **connect-account / oauth-callback, DELETE phones/:id, the push
  service.** The reasons are the same as in the design.

### Deviations

- **`push`** through the link is fire-and-forget. Node answers `true`
  when its mirror says `connected`, as `MobileRelayClient.push` did; a
  frame lost in the race is not reported back.
- **Handoff WS** in an E2E tunnel sends `wopened` after Go's dial to Node
  succeeds, not before as Node's in-process mirror did. `wclose` follows
  Node closing it.
- **Error texts.** A local fetch failure reads `fetch failed`, and a body
  cut off reads `terminated`, as undici words them. Deeper `cause` texts
  are not reproduced.
- **Drain.** The 16 MB and 256 KB limits count the bytes queued in Go's
  writer, not the kernel buffer behind `bufferedAmount`.
- **Body chunks.** The 32 KB chunk boundaries of a response can fall
  differently from Node's, but the bytes are the same.
- **Ids.** A numeric `hreq` id breaks Node's binary chunk encoder
  (`Buffer.from(number)` → `herr`), while Go echoes the id. The relay
  worker always sends string ids, so the contract uses strings.

### Tests (final HEAD)

- **Contract suites on mac1** (full runs):
  - `contract.sh node`: ok (103s).
  - `contract.sh go`: ok on the second run (89s). The first run had one
    TestEmailB15MailFlow failure, which passes alone and in the rerun; it
    is unrelated to the relay.
  - `contract.sh go-proxy`: ok (103s).
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, with 107 "streams in Go" and
    "Go routes: 304".
- **The new contract test.** TestCtMobileRelayLink uses an in-process mock
  relay on 127.0.0.1 (never relay.alma.now) and a 26-line golden recorded
  in node mode. It passes in all three modes, and 3 more go-mode runs
  passed. It covers:
  - the register frame;
  - plaintext proto 2 hreq: a whole body, a streamed body with `hack`, and
    a 404;
  - a tunnelled WS and an unknown tunnel (4404);
  - the reconnect route closing with 1000 and registering again;
  - 4000 → `replaced`, then reconnect;
  - a relay close (1011) followed by a self-redial, and the `error` frame;
  - E2E: the routing-token `th`, and the refusal of plaintext hreq and
    wopen;
  - a phone through the E2E tunnel (Go's initiator) sending a whole body,
    a streamed body, `/__alma_lan__`, the handoff HTTP path and the
    handoff WS;
  - disable closing the socket with 1000.
- **Go vet and unit tests on mac1.** `go vet ./...` is clean.
  `go test ./internal/... ./ai/...`: 73 packages ok, 2 failed:
  - TestScrollbackCapThroughPTY: a known flake, ok on rerun;
  - herdr TestUploadParts ("stale part kept"): fails the same way at the
    B16 base f7a1af08, so it is pre-existing.

  mobilerelay, relaye2e and nodebridge pass with `-race` (-count=2, and
  mobilerelay -count=5 earlier).
- **Other platforms.** Windows (`win-run`) and Linux (`wsl-run`):
  `go test` of mobilerelay, relaye2e, nodebridge and server is ok.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: OK. `vitest run
  electron`: 308 files passed, 2 skipped, 1 failed: the known
  rtkInvocationShell (the bundled RTK binary on mac1), not B17 code. The
  new go-mobile-relay test (6 tests) passes.
- **Route table.** `routes.sh --check`: OK. ROUTES.md was regenerated: only server.ts line numbers
  moved, and reconnect now lists TestCtMobileRelayLink.

Routes in Node: −1 HTTP (`POST /api/mobile-relay/reconnect`). The Go
server log at this HEAD reads "Go routes: 304" (B16: 303). ROUTES.md has
733 rows; 429 are outside Go's registry, and `WS /ws/terminal/:rest` is
upgraded by Go outside it, so Node serves 428 (B16: 429).

## B18 design — the team runtime

B11 and stage 1 left the team runtime in Node: the 17 team write routes,
the member listener on `settings.team.host.port` (the `team-host` group,
its own HTTP server and the members' `/ws/team`), and the team relay
tunnel (`syncTeamRelay`, a second `MobileRelayClient`). B18 moves the
sockets to Go. The team tables keep one writer, Node.

### Gate

`ALMA_GO_TEAM_HOST_URL=http://127.0.0.1:<public port>` goes into Node's
environment only while the `team-host` group is on (`teamChildEnv`, like
`relayChildEnv`). Node reads it once and deletes it from `process.env`.
With the group off, nothing changes in Node: it binds the listener and
dials the tunnel itself, as before.

### What Go owns

- **The listener socket.** TeamCore still decides when to host
  (`startHost(port)` / `stopHost()` from `syncTeamHostFromSettings`). With
  the gate, TeamCore makes a `GoTeamHost` (electron/go-team.ts) in place of
  `TeamHostListener`. Its `start()` asks Go (`/__alma_go/team-host-node`,
  `{op:'start', port, backend}`) to bind `0.0.0.0:<port>`. A bind error comes
  back as an error, so `startHost` rejects as it did. `stop()` is
  `{op:'stop'}`: every member socket is closed with 1001 `host stopping`,
  then the listener closes.
- **The members' `/ws/team`.** The upgrade rules are Node's:
  - Any other path has its socket destroyed.
  - A bad token gets `HTTP/1.1 401 Unauthorized\r\n\r\n` and is destroyed.
  - The token is checked by a bridge call (`/__alma_go/team-host-rt`
    `{op:'auth'}`: `authenticateToken` + `touchMember` in Node).

  On accept, Go reports the connected member ids, in socket order and
  deduped (`{op:'presence'}`). Node keeps them as the mirror
  `connectedMemberIds()` reads and runs `core.membersChanged()`. It answers
  only after that broadcast has reached Go, so the new socket sees
  `team_members_changed` before `team_hello`, as with Node. Go then sends
  `team_hello` (jsonx, the member object as Node returned it). A close
  reports presence again.

  `broadcast(raw)` and `disconnectMember(id)` are ops on the same bridge,
  posted in order through one queue. Node's per-socket check "member still
  active" becomes a `revoke` list Node computes from its mirror. Go closes
  those sockets with 4001 `revoked` and sends `raw` to the others. Each
  socket has its own ordered writer, so one slow member does not hold the
  rest back.
- **HTTP on the listener.** Go answers what it can reproduce byte for byte:
  - no `X-Powered-By`, with the three CORS headers;
  - res.json's Content-Type, weak ETag and 304 check.

  It answers these requests on the exact path, with no body and no HEAD:
  - `OPTIONS` → 204;
  - `GET /` and `/invite`: the invite page, with the team name from the
    bridge;
  - `GET /api/team/ping`;
  - the member GETs (`me`, `members`, `search`, `channels`, `policy`,
    `channels/:id/messages`, `files/:name`). Each is one bridge call
    (`{op:'view', token, what, …}`) that authenticates, touches and reads
    the view in Node. Files are sent by Go, as the loopback route does.

  Everything else is reverse-proxied unchanged to Node's own listener app:
  - the writes (`join`, `POST me`, `submit`);
  - the 404 catch-all;
  - case or trailing-slash variants;
  - bodies on GET (the body parser can 400);
  - conditional or ranged file requests;
  - any bridge error.

  That app is the same Express app. Under the gate it listens on
  `127.0.0.1:0`, answers only requests that carry `X-Alma-Go-Secret`, and
  has no upgrade handler.
- **The team relay tunnel.** `syncTeamRelay` still decides and dedupes (same
  key), then sends the config (`{op:'relay', config|null}`) instead of
  building a `MobileRelayClient`. Go runs a `mobilerelay.Client` in
  plaintext mode with `LocalAddr = 127.0.0.1:<team port>`: the tunnel
  reaches the listener, now Go's, and never the loopback API. The device
  name is `team:<name>`, and the dial uses the network settings' proxy
  client, as B17 does. Status changes go to Node (`{op:'relay-status'}`,
  coalesced 250 ms). Node keeps them in a mirror that `teamRelayStatus()`
  reads, then runs `broadcastTeamStatus()` (Node's `onStateChange`).

### What stays in Node, and why

- **The team tables and every write:** invites, redemption, members,
  revocation, channels, policy and audit. `team_invites` is written by both
  `createInvite` (loopback) and `redeemInvite` (listener), and `team_members`
  by both `touchMember` and the revoke and profile routes. Moving some
  writers to Go would make two writers per table. That is why `auth` and
  `view` run in Node too, and why the member write routes are proxied.
- **The 17 team loopback routes** (writes, drafts, the member relays).
  - Drafts live in TeamCore's memory.
  - `submit`, `steer` and `generate` start turns (live turn state).
  - Every write fans out through TeamCore (`/ws/threads`, local
    `/ws/team`, members).
  - A member's routes go through TeamClient's socket and its mention-clue
    hooks.

  None of them can be byte-faithful without moving TeamCore. They stay, as
  do TeamClient (the member side: its socket to someone else's host, the
  mention-clue indexing) and the local `/ws/team` channel (the per-client
  hello is TeamClient's status).

### Tests

- A contract test, TestCtTeamHostRelay, runs against a mock relay on
  127.0.0.1. The relay URL goes into the mobileRelay settings, and the
  token is a fake one (no real account).
  - The test records the team tunnel's register frame and these exchanges
    through it:
    - ping, the invite page, OPTIONS, 401, join, `GET me`, the 404;
    - `wopen /ws/team` with the hello;
    - the relay URL in `/api/team/status`;
    - disable closing the tunnel.
  - It also records a header-level transcript of the listener answered
    directly.
  - One golden, recorded from Node, holds for node, go and go-proxy.
- Go unit tests (`-race`) cover the listener (upgrade rules, ordering,
  revoke, stop) against a fake bridge.
- A vitest covers the Node link (op queue order, presence, mirror).

## B18 result

Go owns the team member listener and the team relay tunnel whenever the
`team-host` group is on (the default). With the group off
(`ALMA_GO_ROUTES=-team-host`, or go-proxy mode), Go passes no
`ALMA_GO_TEAM_HOST_URL` and Node binds the listener and dials the team
tunnel as before. Only one side ever binds or dials. The go-proxy contract
run covers that mode with the same golden.

| piece | commit |
|---|---|
| design | 2dc79332 |
| `internal/teamhost`: listener, member sockets, native reads, proxy, tunnel; unit tests | 6ef4af8d |
| Node gate (`electron/go-team.ts`, `createHost` in TeamCore, the listener app in backend mode, `/__alma_go/team-host-rt`); vitest | 6b2661be |
| mobilerelay: a failed local WS dial is `wclose 1006` (found by the new contract) | efff3e6f |
| contract TestCtTeamHostRelay + golden `team-host-relay.golden.txt` | 444e0a3e |
| ROUTES.md; teamhost test on Windows | 9f6b7096, 65f2067c |

### What Go owns

- **The listener socket** on `settings.team.host.port` (0.0.0.0, tcp4).
  TeamCore's `startHost`/`stopHost` reach it through `GoTeamHost`; a bind
  error still rejects `startHost`. Each listener has a generation, so a
  late presence report from a stopped one changes no mirror.
- **The members' `/ws/team`.** Node's upgrade rules (pathname as
  `new URL()` resolves it, a destroyed socket for any other path, the raw
  `401 Unauthorized` for a bad token), presence to Node, `team_hello` after
  Node's `team_members_changed`, ordered broadcasts with a per-socket
  writer, 4001 `revoked`, 1001 `host stopping`.
- **Reads on the listener**, answered byte for byte: OPTIONS 204, `/` and
  `/invite` (the invite page, team name from Node), `/api/team/ping`, and
  the member GETs (`me`, `members`, `search`, `channels`, `policy`,
  `channels/:id/messages`, `files/:name`), each one bridge call to Node
  for auth, touch and the view. Files are sent by Go (Node's on Windows,
  as on the loopback app).
- **The team relay tunnel**: a `mobilerelay.Client` in plaintext mode
  toward the listener, with the network-proxy dial client, its lines in
  `mobile-relay.log`, and status reports to Node coalesced over 250 ms.

### What stays in Node, and why

- **The team tables and every write** (one writer): invites, redemption,
  members, revocation, channels, policy, audit. So `auth` and `view` run in
  Node, and the listener's writes (`join`, `POST me`, `submit`) and the
  404 catch-all are proxied to Node's own listener app (127.0.0.1:0,
  `X-Alma-Go-Secret`, no upgrade handler).
- **The 17 team loopback routes**: drafts are TeamCore memory; `submit`,
  `steer` and `generate` start turns; every write fans out through
  TeamCore; the member-side routes go through TeamClient's socket.
- **The local `/ws/team` channel** on the main server (its hello is
  TeamClient's status) and **TeamClient** (the member side).
- **The decisions**: when to host, the relay config and its dedupe key.

### Deviations

- **Relay WS dial failures (B17 code, fixed here).** Go sent
  `werr "Unexpected server response: 401"` where Node's ws emits its
  `error` in CLOSING and the phone hears only `wclose 1006 ""`. Go now
  sends the wclose; `werr` stays for a URL `new WebSocket()` throws on (a
  fragment) and for the handoff paths. This also changes the phone tunnel,
  toward Node.
- **Malformed upgrades** (bad `Sec-WebSocket-Key`, version, a non-GET
  upgrade) are refused in coder/websocket's words, not ws's.
- **Relay status** reaches Node's `/api/team/status` mirror up to 250 ms
  later than Node's own `onStateChange`.
- **Proxied requests** lose `Connection`/`Keep-Alive` hop headers and gain
  `X-Forwarded-*`; HEAD, non-exact paths and bodies on GET go to Node.
- **touchMember** runs once more when a read defers to Node (once in the
  view call, once in Node's route), and at auth time for a socket, as
  Node did.
- **A bind error** reads in Go's words (`listen tcp4 0.0.0.0:N: bind:
  address already in use`); it is only logged.

### Tests (final HEAD)

- **Contract suites on mac1** (full runs):
  - `contract.sh node`: one failure, TestCtMCPServersCRUD ("client drops
    the deleted server"); it fails the same way alone and at the B18 base
    7b6c2fd0, so it is pre-existing and not team code.
  - `contract.sh go`: ok (86s).
  - `contract.sh go-proxy`: ok (89s).
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, 107 "streams in Go",
    "Go routes: 304".
- **The new contract test.** TestCtTeamHostRelay uses the in-process mock
  relay on 127.0.0.1 and a fake token, with a 20-line golden recorded in
  node mode; it passes in all three modes. It covers the register frame,
  ping, the invite page, OPTIONS, 401, join without a code, the catch-all,
  join, `me`, `policy`, a member `/ws/team` (members list, then hello), a
  bad-token wopen, revocation (4001), `me` after revocation, and disable
  closing the tunnel.
- **Go.** `go vet ./...` clean; `go test ./internal/... ./ai/...` (87
  packages) ok; teamhost, mobilerelay, nodebridge, team and server pass
  with `-race` (teamhost -count=3).
- **Other platforms.** Windows (`win-run`) and Linux (`wsl-run`): teamhost,
  mobilerelay, team, nodebridge and server ok.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: OK. `vitest run
  electron`: 309 files passed, 2 skipped, 1 failed: the known
  rtkInvocationShell. The new go-team test (6 tests) passes.
- **Route table.** `routes.sh --check`: OK after regeneration (line numbers,
  and `POST /api/team/host/enable` lists TestCtTeamHostRelay).

Routes: the listener is a server of its own, outside Go's registry, so
"Go routes" stays 304. Of ROUTES.md's 733 rows, the team-host rows
`GET /`, `GET /invite`, `GET /api/team/ping` and `GET /api/team/me` are
now answered by Go (`me` reads its view from Node over the bridge);
`POST /api/team/me` is proxied to Node. Node serves 424 (B17: 428).

## B19 design: the Telegram bot's network side moves to Go

B19 moves the Telegram wire to Go: the long poll, every Bot API request
and file download, and the two settings routes that are pure network
or file reads. The bot's brain stays in Node: `TelegramBot.handleUpdate`
(group detection, reactions, people, logs, the LLM side checks) and
`MessageBridge` (turns over `/ws/threads`, the commands,
`channel_mappings`). The flip happens in one step per process. With the
`telegram` group on, Node never runs its own `getUpdates` loop and sends
no Bot API request itself. With the group off (`ALMA_GO_ROUTES=-telegram`,
or go-proxy mode), Node does exactly what it did before.

### Gating

- `internal/server` passes `ALMA_GO_TELEGRAM_URL=http://127.0.0.1:<port>`
  to Node only when `telegram` is enabled (`telegramChildEnv`). Node reads
  it once next to the other `ALMA_GO_*_URL`s, gated on the bridge secret,
  and deletes it from `process.env`. `electron/channels/telegram-wire.ts`
  then holds the Go base URL and the secret.
- With the gate off, nothing changes. The one difference applies in tests
  only: with `ALMA_TEST_AUTH_BASE` set, the Telegram URLs are rewritten to
  the contract mock, through the B16 `authEndpoint`.

### The wire (Go owns it, Node composes)

Node still builds each request, because its contents depend on Node
state: the topic id, the parse_mode retry, captions and the FormData
parts. Every Telegram URL then goes through `telegramFetch`
(telegram-bot.ts, the heartbeat and cron delivery, `send-voice`, and
`test-telegram` when Node answers it). When the gate is on, that is one
loopback request to Go:

- **Request.** `<method> /__alma_go/telegram-wire` carries
  `X-Alma-Go-Secret`, the target URL (`X-Alma-Go-Target`, URI-encoded),
  the caller's own headers (`X-Alma-Go-Headers`, a JSON list) and the mode
  (`net` for networkFetch, `bare` for a bare fetch). The body is undici's
  own serialization of the caller's body. A FormData body therefore
  reaches Go as the exact multipart bytes Node would have sent; only the
  random boundary differs.
- **Go's request.** Go rebuilds the request: caller headers, plus the
  incoming Content-Type when the caller set none. It sends it to
  `authbase.URL(target)` with networkFetch's semantics, using the stored
  network settings: proxy, User-Agent override, header timeout, retries on
  408/425/429/5xx and network errors, and the 250 ms·2ⁿ backoff (mode
  `net`). In mode `bare`, Go uses `providers.GlobalClient`: one attempt,
  no timeout. Node's abort (the caller's signal) cancels Go's request.
- **Answer.** Go answers `X-Alma-Go-Wire: ok` with the upstream status,
  statusText and headers and the decoded body. A rejection comes back as
  `error` with the message and its kind; Node throws
  `TypeError('fetch failed')` or `Error(<timeout message>)`, as
  networkFetch did. Some inputs this port does not reproduce: network
  proxy type `system`, a URL or header undici would treat differently,
  and a `br` body. For those Go answers `defer`, and Node sends the
  request itself with networkFetch.
- Only `https://api.telegram.org/` targets are accepted. Everything else
  in the bot (link previews, OpenAI transcription) stays on Node's
  networkFetch.

### The long poll (Go)

- **start.** `TelegramBot.start()` still runs `getMe` (over the wire) and
  `initGroupMetaFromLogs`. Then, instead of `pollLoop()`, it sends
  `POST /__alma_go/telegram-node {op:'start', id, token, offset}`. `id` is
  per bot instance; `offset` is Node's `this.offset`, so a stop/start
  keeps Node's position.
- **Go's loop.** Go runs the loop body byte for byte. The request is
  `POST getUpdates`, with the body
  `{"offset":N,"timeout":15,"allowed_updates":["message","callback_query","message_reaction"]}`
  and `Content-Type: application/json`, sent with networkFetch's
  semantics. A failed or `!ok` answer backs off by
  `min(5000·2^(n-1), 60000)` ms, the same as Node.
- **Delivery.** Each non-empty batch goes to Node in one call:
  `POST /__alma_go/telegram-rt {op:'updates', id, updates}`. For each
  update, in order, Node sets `this.offset = update_id + 1`, checks
  `seenUpdates` and calls `handleUpdate` without awaiting it, all in the
  same tick, exactly as `pollLoop` did. So Node's message order, the dedupe
  and the single writer of every bot state are unchanged.
- **Failed delivery.** Go advances its offset only after Node acknowledges
  the batch. If delivery fails, Go retries the poll in 2 s from the same
  offset; Telegram redelivers, and `seenUpdates` drops what Node already
  took. If Node answers 410 for an unknown id (Node restarted), that loop
  ends.
- **stop.** `stop()` sends `{op:'stop', id}`, which cancels the loop and
  aborts the in-flight `getUpdates`, as `abortController.abort()` did.
- **Defer.** If Go reaches an input it must defer (for example, the proxy
  is switched to `system`), it sends `{op:'defer', id}` and ends its loop.
  Node then runs its own `pollLoop` for that bot.

### Routes Go answers (group `telegram`)

- **`POST /api/settings/test-telegram`.** This is `getMe`, the optional
  `getUpdates?limit=10&timeout=0` discovery and `sendMessage`, each with
  networkFetch and a 10 s `AbortSignal.timeout`. Go keeps the property
  reads and messages of Node's JS: `description || …`, `@${username}`,
  TypeErrors on null and undefined, and the discovery errors that are
  swallowed. A body that is not an object, or a token that is not a
  string, is deferred to Node. A non-JSON `getMe` reply is too, since it
  is only a read. A non-JSON `sendMessage` reply comes after the write, so
  Go answers it itself (a deviation: the V8 SyntaxError text is
  approximated).
- **`POST /api/settings/detect-telegram-users`.** This route only reads
  files: the people profiles, `groups/telegram-state.json` and
  `chats/*.log`. Go keeps:
  - JS `\s` in the regexes;
  - the Map's SameValueZero keys, so a numeric `userId` is not the string
    id;
  - `Object.values` order;
  - iteration that stops on a TypeError.

  Any I/O error that Node would report through the catch is deferred, and
  so is Windows, where readdir's order is the filesystem's.

### What stays in Node, and why

- **The bot's brain.** `handleUpdate`, the media-group buffer, reactions,
  emotion and people analysis, the state files, and request composition.
  These are LLM-coupled and in-memory, and they are the one writer of
  `groups/state.json`.
- **MessageBridge.** Turns over `/ws/threads` (start, steer, stop),
  commands, callback queries and the `channel_mappings` writes. A turn
  writes the thread, so one writer means Node. Replies go out over the
  wire as soon as Node composes them, so their order is Node's.
- **`POST /api/channels/telegram/clear-inactive`.** It reads
  `activeGenerations` and deletes threads (`deleteThreadCore`).
- **WeChat (`/api/weixin/*`).** The three routes are views of the
  in-memory `WeixinBridge` login state machine. The QR image is a PNG data
  URL from the npm `qrcode` encoder; reproducing its PNG bytes is a port
  of the encoder. The client uses bare `fetch` with a random `X-WECHAT-UIN`
  per request, the CDN media is AES-128-ECB, and the cursor and
  credentials files are written by the bot. None of these routes is
  network-only. Moving the transport alone, as done for Telegram, is
  possible later with the same wire. It is left for a later wave so B19
  stays on one bot.
- **Discord and Feishu.** These are the next candidates. Discord needs a
  gateway WebSocket (discord.js) rather than a long poll, and Feishu needs
  the Lark SDK's WS client. Both can take the same split: Go owns the
  socket and the REST wire, Node keeps the brain.

### Tests

- **Contract.** `TestCtTelegramB19` runs against the B16 mock on
  `ALMA_CT_AUTH_PORT`, with fake tokens only. It covers:
  - `test-telegram`: no token, a bad token, discovery, sent, send error
    and no chat;
  - enabling the bot through settings: `getMe`, two `getUpdates`
    (offset 0, then the next offset), `/start` and `sendMessage`, a
    stranger's DM (the refusal), and disabling the bot (no more polls).

  The transcript is compared with `testdata/telegram-b19.golden.txt`,
  which is recorded in node mode and shared by node, go and go-proxy.
  `TestSettingsTestTelegram` is reworked onto the mock.
- **Go.** Unit tests for the wire (byte-identical multipart passthrough,
  headers, defer, errors, cancellation), the poll loop (offset, backoff,
  delivery failure, stop, defer; `-race`) and both routes.
- **Node.** A vitest for `telegram-wire.ts` (gate, rewrite, error mapping,
  defer fallback) and for the Go poll handoff in TelegramBot.

## B19 result

Go owns the Telegram bot's network side whenever the `telegram` group is on
(the default). With the group off (`ALMA_GO_ROUTES=-telegram`, or go-proxy
mode), Go passes no `ALMA_GO_TELEGRAM_URL`: Node polls and sends exactly as
before, and the two routes fall through to Node. The go-proxy contract run
covers that mode with the same golden.

| piece | commit |
|---|---|
| design | a7ed0556 |
| `providers.NetForward` / `BareFetch` (caller-cancelable networkFetch, bare fetch) | b05e320a |
| `internal/telegram`: the wire, the poll, test-telegram, detect-telegram-users; unit tests | 7d94ec52 |
| server wiring: `telegramChildEnv`, bridge paths, shutdown | 72aeb47d |
| Node gate (`electron/channels/telegram-wire.ts`, TelegramBot's Go poll, `/__alma_go/telegram-rt`); vitest | c3583895 |
| contract TestCtTelegramB19 + golden `telegram-b19.golden.txt`; TestSettingsTestTelegram on the mock | 0a5813d5 |
| ROUTES.md | 8271df11 |

### What Go owns

- **Every Bot API request and file download** Node composes (the bot,
  MessageBridge replies, voice download for transcription, the heartbeat
  and cron delivery, `send-voice`, `test-telegram` when Node answers it):
  one `/__alma_go/telegram-wire` call each, sent by Go with networkFetch's
  semantics (mode `net`: proxy, UA override, header timeout, retries) or a
  bare fetch (mode `bare`), caller abort cancelling Go's request.
- **The getUpdates long poll**, per bot instance: Node's body and backoff,
  each batch handed to Node in order; the offset advances only after Node
  acknowledges; a 410 ends the loop; stop aborts the in-flight poll.
- **`POST /api/settings/test-telegram`** and
  **`POST /api/settings/detect-telegram-users`** (Go routes 304 → 306).

### What stays in Node, and why

- **The brain**: `handleUpdate`, media groups, reactions, people/emotion
  analysis, state files, and request composition (topic ids, parse_mode
  retry, FormData parts): LLM-coupled, in-memory, one writer.
- **MessageBridge**: turn start/steer/stop over `/ws/threads`, commands,
  `channel_mappings`. A turn writes the thread, so one writer means Node;
  replies keep Node's order because each goes out as Node composes it.
- **`POST /api/channels/telegram/clear-inactive`**: reads
  `activeGenerations`, deletes threads.
- **WeChat** (`/api/weixin/*`): views of the in-memory WeixinBridge login
  machine, the `qrcode` PNG encoder, AES-ECB CDN media; the transport could
  take the same wire in a later wave.
- **Next candidates: Discord** (gateway WebSocket via discord.js) and
  **Feishu** (Lark SDK WS client): Go owns the socket and REST wire, Node
  keeps the brain, as here.

### Deviations

- **SyntaxError text.** A non-JSON `sendMessage` reply in test-telegram
  reads in an approximation of V8's `JSON.parse` message.
- **Error `cause` is lost over the wire.** Node rethrows `TypeError('fetch
  failed')` / `Error(<timeout>)` with the message only; nothing in the bot
  reads `cause`.
- **TestSettingsTestTelegram** no longer checks that the request goes
  through the fake proxy (the URL now goes to the closed mock port); it
  asserts the unreachable answer. The proxy path is covered by the
  providers unit tests.
- **detect-telegram-users defers on Windows** (readdir order is the
  filesystem's) and on any I/O error Node would report through its catch.
- **Deferred inputs**: proxy type `system`, URLs/headers undici would treat
  differently, `br` bodies: Go answers `defer` and Node sends it itself.
- **A FormData body** reaches the API with Node's multipart bytes; only
  undici's random boundary differs, as it does between any two Node sends.

### Tests (final HEAD)

- **Contract suites on mac1** (full runs): `contract.sh node` ok (152s),
  `go` ok (92s), `go-proxy` ok (96s); `ALMA_GO_TURNS=1 contract.sh go` ok,
  107 "streams in Go", "Go routes: 306".
- **The new contract test.** TestCtTelegramB19 runs against the B16 auth
  mock with fake tokens: test-telegram (bad token, no chat, discovery, send
  error), the bot's getMe, two getUpdates bodies (offset 0, then 502), the
  welcome to the owner and the refusal to a stranger, the owner's chat log,
  and the poll stopping when the bot is disabled. 19-line golden recorded in
  node mode; passes in all three modes (go mode verified to poll through
  `/__alma_go/telegram-rt`).
- **Go.** `go vet ./...` clean; `go test ./internal/... ./ai/...` ok;
  telegram, providers, nodebridge and server pass with `-race -count=2`.
- **Other platforms.** Windows (`win-run`) and Linux (`wsl-run`): telegram,
  providers, nodebridge and server ok.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: OK. `vitest run
  electron`: 310 files passed, 2 skipped, 1 failed: the known
  rtkInvocationShell.
- **Route table.** `routes.sh --check`: OK after regeneration.

Routes: Go routes 306 (B18: 304). Of ROUTES.md's 733 rows, Node serves 422
(B18: 424).

## B20 design — Discord gateway + REST wire in Go; Feishu stays

B19 moved Telegram's transport (the Bot API wire and the long poll) into Go
and left the bot's brain in Node. B20 does the same for Discord. Feishu
stays in Node, for the reasons below.

### Discord: what moves

discord.js 14.25.1 has two seams that are part of its public options, so
the bot code (`discord-bot.ts`, `discord-bridge.ts`) stays unchanged:

- **`ws.buildStrategy`** (the @discordjs/ws 1.2.3 sharding strategy). In go
  mode the Client gets a `GoShardingStrategy`. Its `connect`, `destroy`,
  `send` and `fetchStatus` become ops on `POST /__alma_go/discord-node`
  (`start`, `send`, `destroy`, `status`). The strategy passes Go the options
  that `managerToFetchingStrategyOptions` gives a shard: token, intents,
  large_threshold, the initial presence, identify properties, the
  `/gateway/bot` URL, the shard count and the stored session.
- **`rest.makeRequest`** (@discordjs/rest 2.6.0). Every REST call goes to
  `POST /__alma_go/discord-wire`, using B19's wire headers
  (`X-Alma-Go-Target`, `-Headers`, `-Mode`; the reply is `ok`, `error` or
  `defer`).

**Go `internal/discord/gateway.go`** ports WebSocketShard as written:

- `?v=10&encoding=json`, with no compression, because zlib-sync is not
  installed. The socket opens on `resumeURL` when there is one.
- HELLO, then a heartbeat. The first beat comes after `interval*rand`, then
  one every `interval`. `d` is the last sequence. A beat sent while the
  previous one is still unacked is a zombie: close 4200 and resume.
- IDENTIFY or RESUME. The client resumes only when the stored session's
  shard count matches. IDENTIFY first waits for the throttle: one identify
  per 5 s per `shardId % max_concurrency`, plus `rand*1500` ms of jitter.
- Opcodes:
  - op 7: close 4200, then resume.
  - op 9: resume if `d` is true and there is a session, else reconnect.
  - op 1 from the server: beat at once.
  - op 11: ACK; Go reports the latency.
- READY stores `{sequence, sessionId, shardId, shardCount, resumeURL}`.
  RESUMED marks the shard ready. A dispatch raises the sequence when
  `s` is larger.
- discord.js's close-code table:
  - resume on 4000, 4001, 4002, 4009, and on other codes after the socket
    had connected;
  - reconnect on 1000, 4003, 4005, 4007, 4008, and on a network error
    while connecting;
  - fatal on 4004 and 4010–4014: Go emits `error` and stops.
  - Reconnects wait 500 ms first.
- Sends other than heartbeat, identify and resume wait until the shard is
  ready. They are limited to 115 per 60 s.

Events go to Node in order as batches on `/__alma_go/discord-rt`. The batch
is the manager's own event surface:

- `dispatch {data}`
- `ready {data}`
- `resumed`
- `hello`
- `heartbeat {ackAt, heartbeatAt, latency}`
- `closed {code}`
- `error {message}`
- `debug {message}`
- `session {info|null}`

The strategy re-emits each one on the WebSocketManager, and calls
`updateSessionInfo` for `session`.

**Go `internal/discord/wire.go`** is the REST transport, and owns the
rate-limit buckets as @discordjs/rest does:

- It accepts only `https://discord.com/api/` targets and sends them through
  `authbase.URL`, so tests reach the mock. Any other target defers.
- It sends the caller's method, headers and body unchanged, exactly as
  `undici.request` would. It makes one network attempt per wire call.
- The route key follows `generateRouteData`:
  - the major parameter is the `channels|guilds|webhooks` id;
  - other ids become `:id`;
  - reactions collapse to `/reactions/:reaction`;
  - interaction callbacks collapse to `/interactions/:id/:token/callback`.

  The key maps to the `X-RateLimit-Bucket` hash.
- Waits:
  - When remaining is 0, Go waits until reset plus a 50 ms offset.
  - On a 429 it waits `retry_after` and sends again. A global 429 holds
    every bucket.
  - 5xx retries and per-attempt timeouts stay in discord.js. Go applies
    `X-Alma-Go-Timeout` (15000 ms). A timeout comes back as an AbortError
    error kind, so discord.js retries it as it would its own abort.
- `X-RateLimit-*` headers are removed before Node sees the reply, so
  discord.js does not rate-limit a second time on stale numbers.

In node mode (the gate is off) `makeRequest` is undici's default, called on
`authEndpoint(url)`, so the contract golden comes from the same mock in all
three modes.

**Proxy.** The gateway dial and the REST requests both use
`providers.GlobalTransport`, so the settings proxy applies as it does in
Node: `ws-proxy-patch` for the socket, the rest agent for REST. The
"system" proxy is resolved by Chromium. In that case `start` and the wire
answer `defer`, and the strategy falls back to `SimpleShardingStrategy`,
with REST going through Node.

### Discord: what stays in Node

- **The brain** (`DiscordBridge`, `DiscordBot`) and the discord.js `Client`
  object model, unchanged. discord.js still builds its caches, `Message`,
  `Guild` and partials from the raw dispatch packets, because Go hands
  those packets over as-is. The only reconstructed part is the
  WebSocketManager's shard-event surface and its session storage, which
  `GoShardingStrategy` re-emits exactly as `SimpleShardingStrategy` would.
  This is listed in the result.
- **The 10 `/api/discord/*` routes.** Each reads `discordBridge` and the
  discord.js caches, which only exist in Node. Their network traffic now
  goes through Go. The Go route count does not change.
- **CDN attachment downloads** (`networkFetch(attachment.url)`). These are
  the generic fetch path, not the Discord API.

### Feishu: stays in Node

Node has no Lark client for Go to take over. The transport is the
third-party `lark-cli` binary (github.com/larksuite/cli), which Node already
spawns as a child process:

- events come from `lark-cli event consume im.message.receive_v1` (NDJSON
  on stdout);
- API calls go through `lark-cli api ...` and `im +...`.

Credentials, tenant-token refresh and the event long connection all live in
lark-cli's own profile store and daemon. The connect flow is
`lark-cli config init --new`, driven by `LarkCliManager`, its single
writer. Porting this would mean either:

- reimplementing lark-cli's private protocol and profile format, or
- moving the child-process supervision, which gains nothing over Node's
  copy.

Neither one is a faithful port of a transport that Node owns. The 9
`/api/feishu/*` routes stay as they are.

### Gate and tests

- **Gate.** The server sets `ALMA_GO_DISCORD_URL` for the child only when
  the `discord` group is on. Node reads it only with `GO_BRIDGE_SECRET`
  set, and deletes it after reading. With `ALMA_GO_ROUTES=off`, Node runs
  discord.js exactly as before.
- **Contract test.** `TestCtDiscordB20` drives the B16 mock, which serves
  the REST API under `/discord.com/api/v10` and a gateway WebSocket. One
  golden, recorded in node mode, covers:
  - identify, ready, guild create and the presence update;
  - a DM `/help` and the bot's reply;
  - op 7, then resume, then a dispatch after the resume;
  - the routes' REST calls;
  - a 429 retry;
  - the disable close.
- **Go unit tests** (with `-race`): heartbeat and the zombie close,
  resume, the close-code table, invalid session, the identify throttle,
  the send limit, the rate-limit buckets and 429s, defer, and stop.
- **vitest.** The gate, `makeRequest` mapping, and the strategy's event
  re-emission and connect/destroy.

## B20 result

Go owns the Discord bot's gateway socket and its REST requests whenever the
`discord` group is on (the default). With the group off
(`ALMA_GO_ROUTES=-discord`, or go-proxy mode), Go passes no
`ALMA_GO_DISCORD_URL`: discord.js connects and sends exactly as before,
and the go-proxy contract run covers that mode with the same golden.

| piece | commit |
|---|---|
| design | 2f87009f1 |
| `internal/discord`: the gateway shard, the REST runtime, the wire; unit tests | 70a5fee76 |
| server wiring: `discordChildEnv`, bridge paths, `nodebridge.DiscordRT`, shutdown | b248801a4 |
| Node gate (`electron/channels/discord-wire.ts`: `GoShardingStrategy`, `goMakeRequest`, `/__alma_go/discord-rt`); vitest | 9910bbb93 |
| fixes found by the contract run: REST through `authbase.URL`, numeric `ws.version` | fe0c81ecb |
| contract TestCtDiscordB20 + golden `discord-b20.golden.txt` | 69a935755 |
| ROUTES.md | a2560b934 |
| Windows' WSA error codes | 3e5f13021 |

### What Go owns

- **The gateway WebSocket** (`internal/discord/gateway.go`), a port of
  @discordjs/ws 1.2.3's WebSocketShard behind discord.js's public
  `ws.buildStrategy` seam: HELLO and the jittered heartbeat, zombie
  detection, IDENTIFY through the per-bucket identify throttle or RESUME on
  `resume_gateway_url`, op 7/9/11, the close-code table (resume,
  reconnect, fatal), the ready/hello timeouts, and the 115-per-60s send
  limit for everything but heartbeat/identify/resume. Every event goes to
  Node in order (`session`, `hello`, `ready`, `resumed`, `dispatch` with the
  raw packet, `heartbeat`, `closed`, `error`) through an outbox that
  retries until Node acknowledges; Node answering 410 stops the shards.
- **Every REST request** (`internal/discord/rest.go`, the design's
  `wire.go`), a port of @discordjs/rest 2.6.0's runtime behind the
  public `rest.makeRequest` seam: `generateRouteData` route keys, the
  bucket hash map, SequentialHandler (bucket waits, sublimits, the async
  queue), BurstHandler for interaction callbacks, the shared global limit
  (50/s) and global 429 delay, and the retry rules: 429 always, 5xx and
  abort/ECONNRESET up to 3 times, the per-attempt timeout covering the
  headers only. The final answer reaches Node with `X-RateLimit-*` and
  `Retry-After` stripped. Node runs its REST with `retries: 0`, an
  infinite timeout and no global limit, so nothing is rate-limited or
  retried twice; it still throws `DiscordAPIError`/`HTTPError` itself from
  the answer.
- **No new Go routes.** The 10 `/api/discord/*` routes stay in Node (they
  read discord.js's caches); their network traffic is Go's.

### discord.js object model: what is reconstructed

discord.js's `Client` and every structure (`Message`, `Guild`, channels,
members, partials, the caches) are unchanged and built in Node from the raw
dispatch packets Go forwards byte-for-byte. Reconstructed in Node is only
the @discordjs/ws `WebSocketManager` surface a strategy feeds:
`GoShardingStrategy` re-emits each Go event as `WebSocketShardEvents`
(`Dispatch`, `Ready`, `Resumed`, `Hello`, `HeartbeatComplete`, `Closed`,
`Error`) with the same payloads `SimpleShardingStrategy` would, answers
`fetchStatus` from Go's shard status, and stores sessions through
`updateSessionInfo`/`retrieveSessionInfo`, so a Node restart resumes as
before.

### What stays in Node, and why

- **The brain**: DiscordBot and DiscordBridge (commands, turns over
  `/ws/threads`, group history, state files, dedup, attachment downloads
  through the generic `networkFetch`), unchanged. A turn writes the thread,
  so one writer means Node.
- **The 10 routes**: they read `discordBridge` and the discord.js caches.
- **Feishu (9 routes)**: the transport is the third-party `lark-cli`
  binary. Its profile store owns the credentials and tenant-token refresh;
  its `event consume` daemon owns the WS event bus; the connect flow is
  `lark-cli config init --new`, driven by LarkCliManager as its single
  writer. Porting means reimplementing lark-cli's private protocol or
  moving the child-process supervision, which gains nothing.

### Deviations

- **Retries moved to Go.** The design kept 5xx and timeout retries in
  discord.js; Go now does all of them (above), so the REST runtime is one
  piece.
- **Wire headers.** The design named `X-Alma-Go-Mode`; the wire uses
  `X-Alma-Go-Rest` (the REST manager id, one per Client) and
  `X-Alma-Go-Timeout` (the Client's `rest.timeout`).
- **Debug events** are not forwarded (nothing in the bot listens).
- **Destroy always stops the shard**; Go never keeps a shard object
  alive for a later `connect`, discord.js makes a fresh `start` anyway.
- **The identify throttle** is a mutex per bucket, not @discordjs/util's
  strictly FIFO AsyncQueue; with one shard per bot there is no queue.
- **Session events** go to Node on every sequence change (discord.js
  updates the stored session on each dispatch too, but in-process).
- **REST managers are never forgotten**: one small map entry per Client
  instance (per bot restart). The hashes/handlers sweepers are not ported.
- **Abort message**: a timed-out attempt reads "This operation was
  aborted", as undici's AbortError.
- **Defer.** With the "system" proxy (resolved by Chromium) Go answers
  `defer`: the strategy falls back to `SimpleShardingStrategy` and REST is
  sent by Node through `DefaultRestOptions.makeRequest`, which then has no
  retries or global limit of its own (Node's options are the Go ones).
- **A `ws://` gateway URL through an HTTP proxy** is dialled through
  `GlobalTransport`; Discord's gateway is always `wss://`.
- **Contract scenario.** The golden uses a guild-channel `/help` (with
  the snowflake ids discord.js requires) rather than a DM, so the channel
  comes from GUILD_CREATE and no partial-channel fetch is needed.
- **Found by the contract run** (fixed): Go's REST skipped
  `authbase.URL`, so one go-mode run sent `GET /gateway/bot` with the fake
  token to the real discord.com (401) before the fix; discord.js passes
  `ws.version` as the number 10.

### Tests (final HEAD)

- **Contract suites on mac1** (full runs at 3e5f13021): `contract.sh node`
  ok (106s), `go` ok (96s), `go-proxy` ok (127s); `ALMA_GO_TURNS=1
  contract.sh go` ok, 107 "streams in Go", "Go routes: 306".
- **The new contract test.** TestCtDiscordB20: REST under the B16 auth
  mock, a scripted gateway WebSocket on its own loopback port, fake token.
  It covers GET /gateway/bot, identify, READY + GUILD_CREATE, the presence
  op 3, a guild `/help` whose reply meets a 429 and is retried, four
  routes while connected (servers, send, messages, a reaction with a
  percent-encoded emoji path), op 7 then close 4200 and RESUME on the
  resume URL with a replayed message deduplicated, a `/stop` after the
  resume, and close 1000 on disable. The 19-line golden was recorded in
  node mode and passes in all three modes. Go mode was verified to run
  the shard through `/__alma_go/discord-rt`.
- **Go.** `go vet ./...` clean; `go test ./internal/... ./ai/...` ok;
  discord, nodebridge, server and providers pass `-race -count=2`.
- **Other platforms.** Windows (`win-run`) and Linux (`wsl-run`, `-race`):
  discord, nodebridge, server and providers ok. The first Windows run
  found the WSA error-code gap, fixed in 3e5f13021.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: exit 0. `vitest run
  electron`: 311 files passed, 2 skipped, 1 failed (the known
  rtkInvocationShell); discord-wire's 10 tests pass.
- **Route table.** `routes.sh --check`: OK.

Routes: Go routes 306 (unchanged). Of ROUTES.md's 733 rows, Node serves
422 (unchanged: no route moved; the Discord routes' traffic did).

## B21 design — crystal runtime in Go, the scratch tray's clock in Go; memories stay

B21 takes the three groups whose remaining routes all sit on a runtime
(memories, refs, crystal) and decides, part by part, what Go can own
byte-for-byte. Parts that cannot be faithful stay in Node; the reason is
recorded here.

### Crystal (14 routes + the turn-end extractor) → Go

The 14 Node-served routes (`overview`, `PUT config`, `POST bundles`,
`POST seeds`, `GET :id`, `slot`, `dormant`, `type`, `PUT checklist`,
`material`, `prefill`, `validate`, `confirm`, `cancel`) are a thin layer
over `electron/crystal/service.ts`, and that service is also run by the
turn-end extractor (`scheduleCrystalExtraction`). Two writers of the
`crystal_*` rows would race: every write is a read-modify-write of a whole
`crystals` row (`crystalPut`). So the routes and the extractor move as one
unit, and Go becomes the only writer of `crystals`, `crystal_terms`,
`crystal_materials`, `crystal_bundles` and `crystal_processed_anchors`.

**Go `internal/crystal`** ports `service.ts`, `checklists.ts`, `api.ts` and
`extractor.ts`:

- The thresholds, `normalizeConfig`, the djb2 `termId` (`(h*33)^c` on
  UTF-16 code units, int32 overflow as JS `^` does), and `normalizeTerm`
  (the quote-trim regex on UTF-16, the ASCII lowercase, the GENERIC_TERMS
  set).
- The lifecycle: latent → contour → nucleus, nucleation with retro-filled
  materials, seeds and the 3 hard slots, `relatedCrystals`, `setType`,
  `editChecklistField`, `validateChecklist`, `maybeNotifyReady`,
  `confirmFormal`, `cancelCrystallization`, `sweepIdleNuclei`.
- The SQL is `database-sqlite.ts`'s, statement for statement. Rows come
  back as better-sqlite3 returns them (`SELECT *`, integers as numbers).
- Broadcasts (`crystal_*`) go out on /ws/threads through
  `Bridge.ThreadSync`, Node's `broadcastThreadSync`.
- `PUT config` saves through `settings.Service.Mutate` (Node: getSettings
  + saveSettings, no settings broadcast and no after-write effects, since
  every Node reader calls `getCrystalConfig()` fresh).
- Inputs this port does not reproduce exactly defer to Node (a stored
  checklist that is not a JSON object, a body `type` that is not a
  string, odd `slot` values, JS coercions of non-string ids, lone
  surrogates). Node's handler then runs, as before.

**The extractor.** Node's turn-end fan-out (`thread_generating` false,
`reason !== 'reset'`) calls `scheduleCrystalExtraction`. With the gate on,
that call becomes `POST /__alma_go/crystal-node {op:'turn-end', threadId}`.
Go owns the rest:

- the per-thread pending set and the 400 ms debounce timer;
- the unprocessed-anchor filter, MAX_TURNS_PER_RUN = 3, and the backlog
  fencing;
- the lexical seed scan, term counting, nucleation and the idle sweep.

Go asks Node only for what lives there, on `POST /__alma_go/crystal`:

- `turns {threadId}`: `getThreadWithMessages(threadId)`'s user rows as
  `{id, text: uiMessageText(message), timestamp}`. The thread tree, its
  activePath migration and the message format stay Node's.
- `small-text {system, prompt}`: `crystalSmallText`, the tool model through
  Node's provider stack, which returns the trimmed text or null. Go-turns
  has no standalone tool-model resolution for a one-shot generateText, so
  the LLM call stays in Node. Go owns the prompt, the parse and every
  write.
- `embed-local {texts}`: `{ready:false}` unless
  `localEmbeddingService.isReady()`, else the vectors. Go keeps the
  seed-vector cache and computes the cosine. It is a plain JS-double dot
  product: `dot += float64(a[i]*b[i])`, so arm64 does not fuse it into an
  FMA.

The Go timers run under `-race` unit tests.

**Gate.** The Go server sets `ALMA_GO_CRYSTAL_URL` for the child only when
the `crystal` group is enabled. Without it Node schedules and runs the
extractor exactly as before.

### Refs: the scratch tray → Go; the rest stays

The scratch tray (`scratch.ts`) is a self-contained runtime:

- a 60 s clock that expires rows, empties their payloads, drops the stored
  copies under `userData/scratch-references`, and sends the one
  last-minutes reminder;
- create, list, delete and promote.

Go takes all of it:

- `GET /api/refs/scratch`;
- `POST /api/refs/scratch` for every kind. image/media `storeCopy` handles
  `data:`, `file:` and absolute paths. An http(s) copy goes through
  `authbase.URL`-style test overriding, with the same 20 s / 25 MB rules;
- `DELETE /api/refs/scratch/:id`;
- `POST /api/refs/scratch/:id/promote` for file and image/media.

text and web promotion create a snippet, and `createReferenceSnippet`
indexes the body's references through Node's parser, so that promote
defers to Node.

The Go clock runs only when the group is on. `ALMA_GO_REFS_URL` stops
Node's `setInterval` sweep. Resolve-cache drops and broadcasts go through
`Bridge.RefsEffect`.

These stay in Node, each because it reads a Node-only registry or source:

| Route | Why it stays in Node |
| --- | --- |
| `GET /api/refs/search` | the provider registry (plugin providers, fuzzy ranking) |
| `POST /api/refs/reindex` without a threadId | prompt/memory/skill bodies on disk, Node's caches |
| `GET /api/refs/date-calendar` on macOS | the CalTool helper app |

The time clues (list, days, seen) moved to Go in B42; kinds, the per-thread
reindex and the calendar read's checks in B44.

### Memories: all 9 stay in Node

- **`status`, `rebuild-progress`, `rebuild`, `cancel-rebuild`.** These are
  memoryService's in-process state: `isReady`, `initialized`, `error`,
  `rebuilding`, and the progress counter that /ws/memory streams. Node's
  own turns gate their memory writes on `isReady()`. Moving the rebuild
  would split that state across two processes and put the readiness Node
  turns rely on behind a bridge. The rebuild also re-embeds through Node's
  embedding providers, the local transformers.js model among them. There
  is no runtime to own that is not the embedding service itself.
- **`search`.** The score is `1 - vec_distance_cosine(...)` from native
  sqlite-vec, which accumulates in f32. B9 measured that Go's sqlite-vec
  agrees only to about 1e-9, so the JSON scores would not be
  byte-identical. The optional LLM query rewrite is a Node small-model call
  too.
- **`sleep/status`, `sleep/run`, `sleep/preview`, `sleep/cancel`.**
  memorySleepService is one unit: run state, the scheduler, LLM merge
  passes, and writes that interleave embedding calls. Its LLM steps need
  Node's provider stack, as crystal's do. Unlike crystal's, they are the
  bulk of the work, so a Go owner would hold almost nothing but a mutex.

## B21 result

Go owns the crystal runtime (all 16 routes and the turn-end extractor) and
the refs scratch tray (its 4 routes and its expiry clock) whenever the
`crystal` / `refs` groups are on (the default). With a group off (or in
go-proxy mode) Go passes no `ALMA_GO_CRYSTAL_URL` / `ALMA_GO_REFS_URL`:
Node schedules its extractor and runs its 60 s scratch sweep exactly as
before, and the go-proxy contract runs cover that mode with the same
goldens. Memories stay in Node, all 9 routes (see the design).

| piece | commit |
|---|---|
| design | e05b6a4dd |
| `internal/crystal`: 16 routes, lifecycle, store, the extractor; unit tests | 65d06d329 |
| crystal wiring: nodebridge `turns` / `small-text` / `embed-local`, `ALMA_GO_CRYSTAL_URL`, `/__alma_go/crystal-node` | 373fa936a |
| Node gate `electron/crystal/goBridge.ts` (`go-bridge(crystal)`); vitest | 337d11ce5 |
| contract TestCtCrystalPassivePipeline + golden `crystal-b21.golden.txt` | 460e92a75 |
| `internal/refs/scratch.go`: the scratch tray and its clock; `ALMA_GO_REFS_URL`; unit tests | a2d11957b |
| Node gate `electron/references/scratchClock.ts`; vitest | 125bcbddd |
| contract TestCtScratchB21 + golden `scratch-b21.golden.txt` | 4d65e3715 |
| ROUTES.md, this section | (this commit) |

### What Go owns

- **Crystal, single writer** of `crystals`, `crystal_terms`,
  `crystal_materials`, `crystal_bundles` and `crystal_processed_anchors`:
  every `/api/crystal/*` route, the config through `settings.Service`,
  the `crystal_*` broadcasts through `Bridge.ThreadSync`, and the
  extractor (pending set, 400 ms debounce, anchor fencing,
  MAX_TURNS_PER_RUN, the 称呼抽取器 prompt and its parse, seed scan, term
  counting, nucleation, the idle sweep, the seed-vector cache and cosine).
  Node's turn end posts `{op:'turn-end', threadId}` to
  `/__alma_go/crystal-node`; Go asks back on `/__alma_go/crystal` for the
  turns, the tool model's small text and local embeddings.
- **The scratch tray, single writer** of `scratch_references` and
  `userData/scratch-references`: `GET /api/refs/scratch`;
  `POST /api/refs/scratch` for every kind, with the stored copies of
  `data:` URLs, absolute paths, `file://` URLs and http(s) (Node's bare
  `fetch()` = `providers.GlobalClient`, 20 s, 2xx, 25 MB, the media type
  from content-type); `DELETE /api/refs/scratch/:id`; promote for file and
  image/media; the clock (expire and drop the copy unless cited, the
  one-time `scratch_ref_expiring` reminder). Resolve-cache drops and
  broadcasts go through `Bridge.RefsEffect` (`/__alma_go/refs-effect`).

### What stays in Node, and why

- **Memories, all 9 routes**: the embedding service's in-process state and
  readiness gate, sqlite-vec f32 scores, and memorySleepService's LLM
  passes (design).
- **Refs**: search (the provider registry), the full reindex, the macOS
  calendar read — design table; kinds and the per-thread reindex are Go's
  since B44. The time clues are
  Go's since B42. Promote of a text/web scratch row defers to Node:
  `createReferenceSnippet` indexes the body through Node's reference
  parser.
- **Crystal's LLM call and the thread reader**: the tool model's one-shot
  generateText, `getThreadWithMessages` and `uiMessageText`, and the local
  transformers.js embeddings — asked over the bridge, never written by
  Node.

### Deviations

- Crystal: a surrogate pair cut by the label slice is dropped whole;
  prefill with a non-array `sources` defers; a bridge failure on
  `small-text` counts as "no tool model"; a stored config Go cannot read
  skips the extractor run; `sweepIdleNuclei` uses the config read at the
  start of the run; local-embedding readiness is asked per call; an array
  `type` defers before the not-found check. Go registers 16 crystal
  routes (the design's 14 Node-served plus the 2 Go already had).
- Scratch: odd inputs defer to Node rather than being reproduced —
  non-string fields, `\uD8xx` escapes in the body, URLs outside the WHATWG
  subset Go parses (dot segments, non-special hosts it cannot check),
  base64 Node would decode leniently, non-ASCII extensions, and a
  surrogate pair split at the 50 000-unit text cut.
- Scratch: the sweep skips an `expires_at` that is not RFC 3339 (Node's
  `Date.parse` is more lenient; only Node and Go write the column, both
  as `toISOString`).
- Scratch: the http(s) copy is the user's own URL, so there is nothing for
  `authbase.URL` to rewrite; tests override the client (`Service.HTTP`)
  or serve from a loopback httptest server. The Content-Length check reads
  Go's header, which differs from undici only for a gzip body Go
  decompresses.
- Scratch: the Go clock's first sweep waits for Node to be ready (the
  broadcasts go through it).
- The contract list check sorts rows tied on the same millisecond of
  `created_at` (same `ORDER BY created_at DESC` SQL in both servers).

### Tests (final HEAD)

- **Contract suites on mac1** (full runs at 4d65e3715): `contract.sh node`
  ok (109s; TestEmailB15MailFlow, a listed flake, failed once and passes
  alone), `go` ok (102s), `go-proxy` ok (115s); `ALMA_GO_TURNS=1
  contract.sh go` ok, 109 "streams in Go", "Go routes: 323".
- **The new contract tests.** TestCtCrystalPassivePipeline: two real turns
  under the mock LLM as tool model, the clerk prompt, a seed matched
  lexically, a term crossing the contour and nucleus gates, and the
  nucleus GET (golden recorded in node mode). TestCtScratchB21: every
  create error message, text (with url/title and a long label), web, file,
  image from `data:`, an absolute path, `file://` and a loopback http
  server in the test process, a media URL that 404s (no copy), the list,
  promote of file / image / text (Node's snippet) and of a row without a
  copy, delete (the copy removed), with every broadcast; 42-line golden
  recorded in node mode. Both pass in node, go and go-proxy; go mode was
  verified to serve them (`/__alma_go/refs-effect`, `/__alma_go/crystal`).
- **Go.** `go vet ./...` (and `-tags contract`) clean; `go test
  ./internal/... ./ai/...` ok (TestScrollbackCapThroughPTY, a listed
  flake, failed once and passed alone and on the rerun); refs, crystal
  and server pass `-race`, including the extractor's debounce and the
  scratch clock.
- **Other platforms.** Windows (`win-run`) and Linux (`wsl-run`): refs,
  crystal and server ok.
- **tsc and vitest.** `tsc -p tsconfig.node.json`: exit 0. `vitest run`:
  454 files passed, 2 skipped, 1 failed (the known rtkInvocationShell);
  goBridge's and scratchClock's tests pass.
- **Route table.** `routes.sh --check`: OK (regenerated: line numbers in
  references/api.ts and server.ts, TestCtScratchB21 coverage).

Routes: Go routes 323 (B20: 306; +14 crystal, +3 refs scratch — `POST
/api/refs/scratch` was already registered but always deferred). Of
ROUTES.md's 733 rows, Node serves 404 (B20: 422; 14 crystal and 4 scratch
routes moved; text/web promote still runs in Node through a defer).

## B22 design — the remaining thread routes (not generation control)

Scope: the thread/message routes still in Node that do not start, stop or
steer a turn. Send/stop/retry/edit/steer and `/api/chat/completions` are
out of scope. Every Go write below obeys the P0 rules in CLAUDE.md
("Thread Message State"). Rule 9 means a path replacement is one SQLite
transaction. Rule 7 means a broadcast keeps its one meaning. Each write is
one BEGIN IMMEDIATE `writeTx`. Its `/ws/threads` broadcasts go through
Node's `broadcastThreadSync` (`Bridge.ThreadSync`, `/__alma_go/refs-effect`)
after the commit and before the response, with Node's types, payloads and
order. Anything Go cannot answer byte-identically defers before the first
write.

New kill-switch group: `threads-b22`, holding the four thread routes
below. `PUT /api/thread-briefs/config` joins the existing `thread-briefs`
group. The bridge endpoints are passive. Node only answers them, and its
own handlers run unchanged when the group is off, so no env gate is
needed: group off ⇒ Node exactly as before.

### Go serves

| route | how | defers to Node when |
|---|---|---|
| `GET /api/threads/:id` | One `readTx`, `getThreadWithMessages`' read path (see below). Also serves the 404. | The read would write anything in Node (see below). |
| `POST /api/threads/:id/branch` | The source is read with the GET reader. The new thread, the copied messages and the final metadata are written in **one** tx. Node then indexes the copies (FTS + reference links, gallery, time clues) over `/__alma_go/threads-node {op:'index-messages'}`. Then `thread_created` (the hydrated branch) is broadcast and 201 returned. | The source read would defer. A copied message would need `persistUIMessageImages` (an inline `data:` file part, or a tool `image_base64`). Odd bodies. |
| `POST /api/threads/:id/activate` | Go answers the 404 from the DB. `/__alma_go/threads-node {op:'activate'}` runs `pluginManager.setActiveThreadId`, the usage sums and the `thread.activated` hook in Node (all Node memory). | The bridge fails, or Node no longer finds the thread. |
| `POST /api/messages/:messageId/rollback` | Go validates from the DB: the mode, message, snapshotId, thread and workspace path, with Node's 400/404 texts. Then `/__alma_go/threads-node {op:'rollback-files'}` asks Node, in one synchronous step: is a generation active on the thread? If so, nothing happens. Otherwise Node runs `getSnapshotService(path).rollbackToSnapshot(id, true)`, since the snapshot store's index and in-flight state live in Node and turns write it. For `files-and-messages`, Go deletes every later message (same rows, same order as Node, each with Node's `deleteMessage` side tables) in **one** tx. Then `message_rollback`, then the response. | **A generation is active on the thread** (the bridge says busy, before any write). The bridge fails. Non-ASCII timestamps (JS vs SQLite string order). |
| `PUT /api/thread-briefs/config` | `normalizeConfig`, then `settings.Service.Mutate` (`threadBrief`). When enabled, `/__alma_go/threads-node {op:'brief-enabled'}` runs Node's `ensureEnabledAt`, since `thread_brief_meta` stays Node's (the brief pipeline writes it). Then `thread_brief_config_changed`. | Odd bodies. |

**The GET reader.** Node's `getThreadWithMessages` self-heals as it reads:
- the lazy activePath migration;
- the one-time / settled-prefix tree audit;
- the slot dedupe;
- orphan re-parenting;
- dropping dangling path entries;
- the chronology update and its `thread_updated` broadcast.

`getThread` adds more:
- the stale artifact workspace repair;
- `extractAndPersistImages` (gallery cache files plus a row rewrite).

Go reproduces only the pure read and defers whenever any of these would
write. It defers on any of:
- `metadata.activePath` is not an array of strings;
- `_activePathRebuilt` is not truthy;
- the thread `isGenerating` (the audit is skipped then, and live turns are Node's);
- the settled audit would extend the path;
- a slot appears twice in the path;
- a main-chain parent is missing;
- a path id has no row;
- the computed chronology differs from the stored one (a missing one included);
- `enableArtifacts` is set with an `artifactWorkspaceId` whose workspace is gone;
- any path message holds an image file part not already on `/api/gallery/cache/`, or a tool image output (`slimMessageImagesForRenderer` and the gallery lookup are Node's);
- a timestamp is not strict ISO;
- a lone surrogate.

What Go does serve:
- the Drizzle row;
- the path messages in path order, enriched (slotId/depth/versionIndex/versionCount, with siblings ordered by `createdAt`);
- `metadata` = the stored metadata with `chronology` replaced in place.

In steady state that is every settled thread without images.

**Branch's final metadata.** Node builds it from several writes:
- `addMessage` per copy: chronology for a user participation (coverage `observed-since-update`), `updatedAt`, then the activePath append;
- the hydrated read's one-time migration `{...meta, activePath, _activePathRebuilt:true}`;
- the chronology recomputed over the path (`active-path`).

Go writes the end state directly, with the same key order. The copies carry
the **enriched** source metadata (slotId/depth/versionIndex/versionCount of
the source), as Node's do. Reasoning parts that are still `streaming`
become `done`. A copy with no parts is skipped. Each copy gets
`generateId()` (base36 time + random). Its id is `${threadId}--${id}`,
its parent is the previous copy, and its depth is the index. In Node a
reader could see a half-built branch between those writes. In Go nobody
can, because the branch exists only once its tx commits.

### Stays in Node, and why

| route | why |
|---|---|
| `DELETE /api/threads/:id`, `POST /api/threads/batch-delete`, `POST /api/channels/telegram/clear-inactive` | `deleteThreadCore` aborts the thread's `activeGenerations` entry in the same synchronous step that deletes the row. Then it cleans up: the diff-stats cache, `trashOrphanedChatWorkspace` (Electron shell), the ACP session and the terminal. Split across two processes, a turn could write into a deleted thread (an FK failure in Node's turn) or keep streaming into nothing. |
| `POST /api/threads/:id/switch` | `channel_mappings` is written by `channelMappingService` and the Telegram/Discord runtimes in Node, whose in-memory state follows the switch. |
| `POST /api/threads/:id/compact` | An LLM call through Node's compaction service: settings, model capabilities, `getAIModel`, the summary prompt. Go's turn infra does not make the identical provider request. |
| `POST /api/messages/:messageId/reactions` | A read-modify-write of `chat_messages.metadata`. Node's `updateMessageMetadata` is not transactional across processes, and Node's turns write the same column (snapshotId, usage, the ack reactions of the bots), so a Go writer would open a lost-update race. The emoji check is ICU's `\p{Extended_Pictographic}`. |
| `POST /api/threads/archive` | It only kicks `ThreadArchiver.archiveAllThreads()`. The archiver's timers, debounce, exclusivity chain and state file are Node's runtime. |
| `POST /api/thread-briefs/backfill` | It queues the brief pipeline, which needs the small model. |

### Tests

- **Contract**, with one golden shared by node/go/go-proxy (`threads-b22.golden.txt`, recorded in node mode). For each ported route: the response and the `/ws/threads` broadcast sequence, with ids and times normalised.
- **P0 scenarios**, as contract tests:
  - delete, rollback and switch-version while a second WS client holds the thread;
  - branch, then switch-version back on the source;
  - rollback during an active generation defers, and the turn's messages survive;
  - archive of an active thread;
  - concurrent rollback + switch-version, where no reader sees a partial delete.
- **Go unit tests** with `-race`:
  - the reader's defer table;
  - branch metadata and key order;
  - rollback's delete set and order;
  - a test hook inside the rollback and branch txs that reads from a second connection mid-transaction and sees the pre-tx state (WAL snapshot);
  - the busy bridge defers with nothing written.

## B22 result

Go serves `GET /api/threads/:id`, `POST /api/threads/:id/branch`,
`POST /api/threads/:id/activate`, `POST /api/messages/:messageId/rollback`
(group `threads-b22`) and `PUT /api/thread-briefs/config` (group
`thread-briefs`). Every other route in the design's "stays" table stays in
Node, for the reasons given there. With a group off, or in go-proxy mode,
Node's handlers run exactly as before, and the go-proxy contract run covers
that mode with the same golden.

| piece | commit |
|---|---|
| design | 77ed89527 |
| Node bridge `/__alma_go/threads-rt` (activate effects, rollback-files behind the generation check, index-messages, brief-enabled); `Client.ThreadsRT` | 858437df2 |
| `internal/threadshttp/b22.go`: the GET reader, branch, activate, rollback; unit tests | 4bd9940ed |
| `PUT /api/thread-briefs/config`; wiring | 6c68eb9d0 |
| contract TestCtThreadsB22 + golden `threads-b22.golden.txt`; the P0 contract tests | 631db2be6 |
| ROUTES.md, this section | (this commit) |

### P0 safeguards and what proves them

- **Rule 9, one transaction per path change.** Branch writes the new
  thread, every copy and the final metadata in one BEGIN IMMEDIATE tx.
  Rollback deletes every later message, with each one's side tables, in
  one tx.
  - Proven by TestB22Branch and TestB22Rollback (`-race`): a hook inside
    the tx reads from a second connection and sees the pre-tx state.
  - Proven by the contract TestCtThreadsB22BranchIsAtomic: a poller sees
    the branch whole or not at all.
- **A live generation is Node's.** Rollback asks Node first. If
  `activeGenerations` holds the thread, Go defers with nothing written.
  The GET reader defers on `isGenerating`.
  - Proven by TestB22RollbackDefersWhileGenerating.
  - Proven by the contract TestCtThreadsB22RollbackWhileGenerating: a
    held mock-LLM turn, a files-only rollback and an archive pass mid-turn;
    the turn's rows survive and the turn stops normally.
- **The GET never writes.** Every self-heal in Node's reader (migration,
  audit, dedupe, orphan re-parent, dangling ids, chronology, artifact
  repair, image extraction) is a defer.
  - Proven by TestB22GetThread (11 defer cases) and
    TestB22AuditPicksLatestSibling.
  - In go mode the contract's first GET reaches Node (it migrates), and
    every later B22 call is Go's plus `/__alma_go/threads-rt` (checked in
    the go log).
- **Broadcasts.** Go sends the same `/ws/threads` broadcasts, in the same
  order, with the same payloads, through `Bridge.ThreadSync` after the
  commit: `thread_created` (the hydrated branch), `message_rollback`,
  `thread_brief_config_changed`. Their sequence is in the golden for
  node, go and go-proxy. No broadcast gained a meaning (rule 7).
- **Another client holding the thread.**
  - TestCtThreadsB22HeldByAnotherClient: branch, then the source path is
    unchanged; delete, and the holder hears `message_deleted` while the
    next read no longer serves the id; switch-version, and the holder
    hears `thread_updated`.
  - TestCtThreadsB22ConcurrentRollbackSwitch: a files-and-messages
    rollback races switch-versions while a reader polls. Every read is a
    prefix of the seeded path (no hole), and the end state is the
    rollback's.

### Deviations

- The bridge is `/__alma_go/threads-rt`, not the design's `threads-node`.
- The GET reader and branch defer on **any** file part, and on any tool
  output with `image_base64` / `image_cache_file`. This is stricter than
  the design, which deferred only on images not already in the gallery.
- Branch copies are stamped base+k ms, so their order is strict. Node's
  copies get whatever `new Date()` each `addMessage` reads.
- Rollback defers when any row of the thread has invalid JSON, because
  Node's parse would throw midway. When the delete tx fails after the
  files were restored, Go answers 500 "Failed to rollback to message: the
  message delete failed". Node would have deleted row by row and could
  stop partway.
- The contract golden's event list skips `message_updated` and
  `context_usage_update`. They are a finished turn's late effects (memory
  extraction, the usage meter) that land at timing-dependent points, and
  no B22 route sends them.

### Tests (final HEAD)

- **Contract suites on mac1**, full runs at 631db2be6 (the code is final;
  only this file and ROUTES.md changed after it):
  - `contract.sh node`: ok (105 s).
  - `go`: ok (91 s), "Go routes: 328".
  - `go-proxy`: ok after one listed flake. TestEmailB15MailFlow failed
    once and passed alone.
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, 117 "streams in Go".
- **The new contract tests.** TestCtThreadsB22 and its 24-line golden
  were recorded in node mode. The four P0 tests (HeldByAnotherClient,
  RollbackWhileGenerating, ConcurrentRollbackSwitch, BranchIsAtomic) pass
  in node, go and go-proxy. They use only the in-process mock LLM and
  temp dirs.
- **Go.**
  - `go vet ./...` and `go vet -tags contract ./contract/` are clean.
  - `go test ./internal/... ./ai/...`: ok.
  - `-race` passes for threadshttp, threadbriefs, nodebridge and server.
- **Other platforms.** Windows (`win-run`) and Linux (`wsl-run`):
  threadshttp, threadbriefs and nodebridge are ok.
- **tsc and vitest.**
  - `tsc -p tsconfig.node.json`: exit 0.
  - `src/lib/threadStateLedger.test.ts`: 39/39.
  - Full `vitest run`: 454 files passed, 2 skipped, 1 failed (the known
    rtkInvocationShell).
- **Route table.** `routes.sh --check`: OK, regenerated. The only
  change is TestCtThreadsB22* added to the coverage of the five routes.

Routes: Go routes 328 (B21: 323; +5). Of ROUTES.md's 733 rows, Node serves
399 (B21: 404). A first GET that would migrate or self-heal, and a
rollback during a generation, still run in Node through a defer.

## B23 design — generation control, part 1

Scope: the turn controls (send, retry, edit, steer, stop) and
`/api/chat/completions`. The P0 rules in CLAUDE.md ("Thread Message
State", 1–9) and postmortems 011 and 012 bound every choice below. The
first question for each control is not "can Go run it?" but "who is the
one writer?".

### Where things stand (B3–B22)

- **The client messages.** `generate_response`, `steer_generation` and
  `stop_generation` are `/ws/threads` messages, not HTTP routes. Go owns
  the socket (`internal/threads`) and forwards each one to Node in an
  `__alma_go` `message` envelope. Node's `handleThreadSyncClientMessage`
  runs it.
- **A Go-streamed turn** (`ALMA_GO_TURNS=1`, kind `go`) is still
  registered in Node:
  - `prepareTurn` puts its AbortController in Node's `activeGenerations`.
  - `beginStream` registers the in-flight assistant row, the subagent
    and bash streaming contexts and the trace.
  - Node writes every row through `/turn/row` (first, stream, stopped,
    read, reindex), calling `markLiveWrite` and broadcasting in Node's
    order.
  - Tools run in Node through `/turn/tool`, steering is pulled through
    `/turn/steering`, and finalize runs through `/turn/finish`.
  - Go only drives `streamText` and the stream-time logic.
- **Stop.** Node's `stopGeneration(threadId, {superseded})` runs, in
  order:
  1. abort the controller and delete it from `activeGenerations`;
  2. clear the timer-reset refs, the ACP sets and
     `pendingSteeringMessages`;
  3. `killAllForegroundProcesses()` and `toolHooksContext.clearContext()`;
  4. unless superseded: `isGenerating:false` in the DB, then
     `thread_generating {isGenerating:false}`, then `generation_stopped`;
  5. `markPartsStopped` on the in-flight row and on the later rows of its
     subagent accumulators: `{stopped:true}`, then `message_updated`.

  For a Go turn, the abort reaches Go as `turn_aborted` over the bridge
  socket. Go's runner then cancels its stream and settles through
  `/turn/row stopped` and `/turn/finish`, so Node is still the writer.
  With no controller, stop broadcasts
  `thread_generating {isGenerating:false, reason:'reset'}` (rule 7).
- **Steer.** It queues into Node's `pendingSteeringMessages`. A Node turn
  folds the queue at its next step. A Go turn asks for it through
  `/turn/steering`, and Node settles the bubble and moves the in-flight
  registration.

### End state (where B23 → B2x lead)

- **One registry, in Go.** Go owns `activeGenerations`: thread → `{turn
  id, owner, cancel, superseded}`. It is the only map that answers "is
  this thread generating?" for `generating_snapshot`, supersede, delete,
  rollback, archive and the list routes.
- **One writer per turn: Go.** Go owns `prepareTurn`, the row writes
  (`markLiveWrite` and tombstones go through the ledger), the broadcasts
  and finalize. Node becomes a tool host only.
- **How tools plug in.** For each Go turn, Node keeps a per-turn
  tool-execution context: tool hooks, bash and foreground processes,
  subagent accumulators and plugin hooks. Go creates it with
  `/turn/tool-context/open`, calls it per tool through `/turn/tool`, and
  closes it with `/turn/tool-context/close {reason}`. Stop becomes
  Go-side, in this order:
  1. cancel the stream;
  2. `close {reason:'stop'}` (Node kills its processes and clears its
     hooks);
  3. Go marks the parts stopped and writes them;
  4. the stop broadcasts, in Node's order today.

  Node never writes a row and never broadcasts a thread event for a Go
  turn.
- **ACP, CLI agents and plugin providers.** They run wholly in Node, but
  register in Go's registry as owner `node`. Go routes a stop or steer
  for such a thread to Node, and Node reports the end over the bridge.
  There is always exactly one registry entry and exactly one writer.
- **How each control becomes a Go route without two writers.** Every
  control on a thread goes to the registry's owner of that thread:
  - Stop and steer: Go first, then Node only if the owner is `node`.
  - Send, retry and edit: Go decides the owner before any write, then
    either runs the turn or hands the whole turn to Node.
  - Retry and edit replace the path inside **one** transaction, wherever
    that transaction runs (rule 9).

### This slice (B23)

**Stop and steer stay in Node, unchanged.** A faithful Go stop needs the
end state's registry and per-turn tool context, and today those are
Node memory:
- `inflightAssistantMessages`, `subagentAccumulators`, the bash
  processes, `toolHooksContext`, `pendingSteeringMessages`;
- `activeGenerations`, which `generating_snapshot`, supersede,
  `deleteThreadCore`, B22's rollback check and the stuck-generating
  sweeps all read.

Any partial move breaks a P0 rule:
- **If Go cancelled first,** its `/turn/row stopped` write and
  broadcasts would come before Node's `generation_stopped` and
  `markPartsStopped`. That reorders the `/ws/threads` sequence and
  breaks the "stopped" meaning the renderer gates on (rule 7).
- **A second registry in Go** would split "is this thread generating"
  between two processes. That is postmortem 011's failure mode (rule 2).

So B23 **locks the current stop and steer behavior in a golden**. The B2x
move must then reproduce it byte for byte. The golden is
`TestCtGenB23Control`, in `testdata/gen-b23.golden.txt`. It records the
`/ws/threads` event sequence (types, payloads and order, ids normalized)
for:
- stop mid-stream (text);
- stop mid-tool-call (stopped while the model streams a tool call's
  input);
- stop during a Node-executed tool (a long Bash);
- steer mid-stream;
- stop of an already finished turn;
- double stop;
- stop racing turn completion.

It is shared by node, go, go-proxy and `ALMA_GO_TURNS=1` go. The last one
proves that a Go-streamed turn's stop is already identical to Node's.

**`/api/chat/completions` moves to Go** (new group `chat-completions`,
off by default only through `ALMA_GO_ROUTES`). It writes no thread or
message and never touches `activeGenerations`, so a second writer is
impossible. It has no P0 surface; byte fidelity is the only risk.
- **Node keeps everything it cannot do side-effect-free in Go.** A new
  passive bridge endpoint, `POST /__alma_go/completions/prepare` (`go-bridge(completions)`),
  takes the client's request body and runs `chatCompletions`' validation
  and classification. It answers `{kind:'node', reason}` when the request
  is invalid (Node then answers the 400 or 404 itself). It also answers
  `kind:'node'` when the request:
  - names tools (`resolveToolSelection`, MCP and plugin hooks);
  - uses a plugin provider;
  - uses a provider type outside `custom` (all three `apiFormat`s),
    `openai` or `anthropic`;
  - names a `gemini` model (AttemptCompletion injection);
  - has any message part other than text (the rehydrate, file-to-text
    and vision steps have side effects or I/O);
  - fails anywhere in the pipeline.

  Otherwise Node runs **the same message pipeline** `chatCompletions`
  runs: normalize, rehydrate, `convertToModelMessages`, sanitize, file
  parts, vision, `applyCaching` and the Gemini thought signature. The
  pipeline is factored into one helper that both use. Node answers
  `{kind:'go', stream, providerId, modelId, provider (public fields),
  modelMessages}`.
- **Go defers on anything it does not serve.** That covers a non-JSON or
  oversized body, `kind:'node'` and a bridge error. Node then runs its
  handler unchanged.
- **Go builds the model.** It uses server.ts `getAIModel`'s construction
  for these types (`turns.Runner`'s `dbModel`, wrapped the same way) over
  `providers.LLMFetch` (llmRequestHints: network.llmTimeout, no transport
  retry, the request log).
- **Streaming.** Go writes Node's `writeHead`: status 200, then Express's
  `X-Powered-By` and CORS headers, `text/plain; charset=utf-8`,
  `no-cache` and `Access-Control-Allow-Headers: Cache-Control`. Then come
  the same `data:` chunks: the role chunk, one chunk per text delta, the
  `stop` chunk and `[DONE]`. They are `JSON.stringify`-identical, with key
  order and a per-chunk `created`.
- **Non-streaming.** Go writes `res.json`'s body (with its ETag) and
  Node's two 500 shapes.
- **A client abort mid-stream behaves as in Node.** Node passes no
  `abortSignal`, so the upstream request runs to the end and the writes
  go nowhere. Go uses `context.WithoutCancel`. This is a NODE-BUG
  candidate (tokens are spent for nobody). It is recorded, not fixed.

B23 does not move send, retry, edit, steer or stop.

### B24 plan (send / retry / edit; then stop / steer)

1. **The registry move.** `activeGenerations` becomes a Go map with an
   owner per entry. Node's map turns into a mirror that Go updates over
   the bridge. Both must agree on every read (`generating_snapshot`,
   supersede, delete, rollback). B22's rollback "busy" check is the
   first reader to switch.
   Gate: the B23 golden, plus a new "snapshot during turn" golden.
2. **The per-turn tool context in Node** (`/turn/tool-context/open|close`)
   is extracted from `beginStream` and `releaseStoppedTurn`, with no
   behavior change. The B23 golden is the judge.
3. **Stop and steer in Go** for owner `go`, ordered as in "End state".
   They must reproduce `gen-b23.golden.txt` with no diff. That includes
   `reason:'reset'` for the idle stop and the superseded path (no
   `thread_generating:false` on a supersede).
4. **Send in Go** (`generate_response` for a Go-admissible turn). Go
   writes the user row (`markLiveWrite`) and runs `prepareTurn`'s
   context assembly, which is still a Node call that returns data and
   writes nothing. Go then streams and finalizes.
5. **Retry and edit in Go.** The truncation, the replacement insert and
   the `activePath` append happen in one Go transaction (rule 9).
   Tombstones go out for the replaced rows. Supersede is a registry
   operation in Go.
6. **Before each step lands:**
   - the B23 golden, B22's P0 tests and `threadStateLedger.test.ts` are
     green;
   - the TURNS count (`streams in Go`) does not drop.

## B23 result

Go serves `POST /api/chat/completions` (group `chat-completions`) for the
requests Node's prepare hands over: text-only parts, no tools, provider
type `custom` (all three `apiFormat`s), `openai` or `anthropic`, model not
`gemini*`. Every other request, and every request with the group off or in
go-proxy mode, runs Node's handler unchanged through `httpx.ErrDefer`.
Stop, steer, send, retry and edit stay in Node as the design says; their
current behavior is locked in a golden shared by every mode.

| piece | commit |
|---|---|
| design | 4b8107191 |
| contract TestCtGenB23Control + golden `gen-b23.golden.txt` (stop/steer) | 218499f9a |
| Node bridge `go-bridge(completions)`: `/__alma_go/completions/prepare` and `/persist-image`; `convertChatCompletionMessages` shared by both chatCompletions branches; vitest | d49a18474 |
| `internal/completions`, `Client.CompletionsPrepare/PersistImage`, `turns.Runner.CompletionModel`, wiring; unit tests | 31d61b6ab |
| contract TestCtCompletionsB23 + golden `completions-b23.golden.txt` | 86f0dc211 |
| ROUTES.md, this section | (this commit) |

### Answers to the design questions (as of B23)

- **activeGenerations**: Node's, alone. Go keeps no generation registry;
  `/api/chat/completions` never registers (it writes no thread or row).
- **Turn messages**: Node writes every row, for Node and Go-streamed turns
  (`/turn/row`), with `markLiveWrite`/tombstones and its broadcast order.
- **Tools**: run in Node (`/turn/tool`); a completion with tools stays in
  Node entirely.
- **Controls**: stop/steer/send/retry/edit are `/ws/threads` messages Go
  forwards to Node unchanged, so there is one writer. B24 moves them in
  the order of "B24 plan" above, each gated on `gen-b23.golden.txt`.

### P0 safeguards and what proves them

- **No second writer, no second registry.** The completions handler
  touches no thread, message or `activeGenerations`. TestDefers (7 cases)
  proves a deferred request writes nothing and never reaches the provider,
  so Node's handler always gets a clean response.
- **Stop/steer sequences unchanged.** `gen-b23.golden.txt` (58 lines) is
  identical in node, go, go-proxy and `ALMA_GO_TURNS=1` go:
  `thread_generating:false` then `generation_stopped` then the
  `message_updated stopped`; a stop of a finished turn and a double stop's
  second stop are `thread_generating:false reason:"reset"`; steering adds
  the steering row and the continuation under one `generation_completed`;
  stop racing completion yields exactly one terminal event and one bare
  `thread_generating:false` (3 rounds). The stopped rows hold all the text
  the client was sent (the test stops after the last word's `text_append`).
- **Which requests Go served.** In go mode the contract counts Go's
  `[completions] … served in Go` log lines per request: 1 for each request
  prepare hands over, 0 for every Node-kept one.
- **Concurrency.** TestConcurrent (8 parallel streams) and the package
  tests pass under `-race`.

### Deviations

- Prepare also keeps in Node a provider whose custom headers are not a
  string map, a custom provider with no baseURL, and a proxy port that is
  not an integer (Go's fetch would differ from Node's there).
- A new bridge route, `/__alma_go/completions/persist-image`, serves the
  hosted-image-tool middleware's `persistImage` for a Go completion (a
  turn uses the turn bridge; a completion has no turn).
- A `gemini*` model is covered only in `go-completions-bridge.test.ts`:
  its `supportsImageOutput` lookup is kept out of a black-box run.
- The completions golden does not record `Connection`: the go-proxy's
  reverse proxy drops it on every route (hop-by-hop, as in ct_auth_b16).
  In go mode Go still sends `Connection: keep-alive` on the stream.
- NODE-BUG candidates, reproduced and not fixed: (1) a client abort does
  not cancel the upstream call (`context.WithoutCancel` in Go); (2) an
  upstream error in a stream answers 200 with the role chunk, the `stop`
  chunk and `[DONE]`, so the client cannot tell it failed (both locked in
  the golden).

### Tests (final HEAD)

- **Contract suites on mac1**, full runs at 86f0dc211 (only this file and
  ROUTES.md changed after it):
  - `contract.sh node`: ok after one listed flake (TestEmailB15MailFlow
    failed once and passed alone).
  - `go`: ok, "Go routes: 329".
  - `go-proxy`: ok.
  - `ALMA_GO_TURNS=1 contract.sh go`: ok, 126 "streams in Go" (≥117).
- **Go.** `go vet ./...` and `go vet -tags contract ./contract/` clean;
  `go test ./internal/... ./ai/...` ok; `-race` ok for completions, turns,
  nodebridge, server. Windows (`win-run`) and Linux (`wsl-run`):
  completions, nodebridge, turns ok.
- **tsc and vitest.** `pnpm install --frozen-lockfile` exited 255 on mac1
  (node-gyp could not rebuild better-sqlite3 in `@electron/rebuild`, as in
  B22); the existing deps were used. `tsc -p tsconfig.node.json`: exit 0.
  `go-completions-bridge.test.ts` + `threadStateLedger.test.ts`: 58/58.
  Full `vitest run`: 455 files passed, 2 skipped, 1 failed (the known
  rtkInvocationShell).
- **No real external service.** Every provider in the new tests points at
  the in-process mock LLM; the unit tests use a fake bridge and mockllm.
- **Route table.** `routes.sh --check`: OK after regeneration (line
  numbers moved; TestCtCompletionsB23 and TestCtGenB23Control added to the
  coverage of `POST /api/chat/completions` and `WS /ws/threads`).

Routes: Go routes 329 (B22: 328; +1). Of ROUTES.md's 733 rows, Node serves
398 (B22: 399). Completions with tools, non-text parts, plugin or other
provider types, and invalid requests still run in Node through a defer.

## B24 design — generation control, part 2 (registry, tool context, stop / steer)

Refines B23's "B24 plan" with what the code shows. Steps 1–3 land in this
wave. Send (4) and retry/edit (5) land only if each is fully proven.
Everything below runs only with `ALMA_GO_TURNS=1` and the `threads` group
on in go mode. With the group off, in go-proxy mode or with TURNS off, no
new frame is sent, no new route is called, and Node runs exactly as
before.

### What the code says

- **Node's `activeGenerations` has ~50 readers** (snapshot, supersede,
  `deleteThreadCore`, the B22 rollback check, the stale-entry sweeps,
  steering, channels, shutdown). It also holds the AbortControllers
  that Node's tools, bash and subagents listen on. Until Node stops
  running turns (step 4), Node must keep a map with those controllers.
- **Every turn-control frame reaches Node over one ordered bridge
  socket.** Go sees every client frame first (`threads.onMessage`), and
  Node's `turn_run` / `turn_aborted` come back over the same socket. A
  fence orders Go's broadcasts before its next HTTP bridge call.
- **`stopGeneration` is synchronous.** The abort, the deletes, the DB
  write, both broadcasts and `markPartsStopped` all run in one tick. A
  bridged turn's `onTurnAborted` puts `releaseStoppedTurn` +
  `settleTurnEnd` on `setImmediate`, *after* that tick. The settle's
  safety net must see the settled state.
- **The golden's ordering is part of the contract.** A stop gives
  `thread_generating:false`, then `generation_stopped`, then
  `message_updated stopped`. A double stop's second stop gives the reset
  *before* the runner's late stopped-row write.

### 1. The registry (`internal/genreg`, Go; mirror in Node)

- **Go keeps the registry of record:** thread → `{owner node|go, turnId}`.
- **Node's map becomes a `GenerationRegistry` (a Map subclass).**
  `set` / `delete` / `clear` report every change. With TURNS on and a Go
  bridge connected, Node sends `{op:'gen', action:'set'|'delete'|'clear',
  threadId}` over each bridge socket, plus `{op:'gen', action:'sync',
  ids}` when the bridge connects. These travel on the same ordered socket
  as the broadcasts. So a `gen set` precedes the `thread_generating:true`
  that follows it, and `turn_run` follows its `gen set`.
- **`turn_run` marks the entry `owner go`, with its turn id.**
- **Writers, one per entry:**
  - Node writes node-owned entries.
  - Go writes go-owned entries. Go deletes the entry first, before it
    tells Node, on a Go-served stop and at the runner's end.
  - Any Node-side delete (thread delete, supersede, a Node stop path,
    shutdown) also removes the Go entry. A Node delete is the end of that
    turn wherever it streams.
- **Readers.**
  - `generating_snapshot` is still built from Node's map. The mirror and
    the registry hold the same keys at every frame boundary; the
    contract checks that.
  - B22's rollback check asks Go first: a go-owned entry means busy, and
    Go defers without calling Node. A node-owned entry is still answered
    by Node's check, by its writer.
- **Bridge drop.** Go's `OnUpstreamDown` aborts every live Go runner and
  clears the registry. The clients are closed and reconnect for a fresh
  snapshot, as today.
  - Node, on the bridge's `close`, stops every bridged Go turn the way
    the idle watchdog does (`stopGeneration`): `isGenerating:false`, the
    stop broadcasts and the stopped rows. So no thread stays generating.
  - On reconnect, `gen sync` reseeds the node-owned entries.
- **Node restart.** Go's side is the same as a bridge drop. Node's
  `resetStuckGenerations` clears `isGenerating` at startup.

### 2. The per-turn tool context (Node, no behavior change)

- **Factored out, with no behavior change:**
  - `openToolContext(turn, attempt)`, from `beginStream`: the in-flight
    row, the subagent and bash streaming contexts.
  - `closeToolContext(threadId)`, from `stopGeneration`: abort the
    controller, delete the entry, clear the timer refs, the ACP sets and
    the pending steering, kill the foreground processes, clear the
    hooks.
  - `settleStoppedRows(threadId)`, from `stopGeneration`: the
    `markPartsStopped` loop and its `message_updated`.
  - `stopGeneration` calls the same pieces, in the same order.
- **New bridge routes** (`go-bridge(turns)`, behind the secret):
  - `POST /__alma_go/turn/tool-context/open {turnId}` reopens the
    context (idempotent).
  - `POST /__alma_go/turn/tool-context/close {turnId, reason:'stop'}`
    answers `{stopped:false}` when the turn is unknown, already aborted,
    finished, or no longer owns its thread. Otherwise it closes the
    context and answers `{stopped:true}`. It holds the turn's
    `releaseStoppedTurn`/`settleTurnEnd` until
    `close {turnId, reason:'stop', settle:true}`, which runs
    `settleStoppedRows` (rows stay Node-written until step 4) and then
    releases.

### 3. Stop and steer in Go for owner `go`

**Stop** (`stop_generation` with no `expectedCronGeneration`, on a
go-owned thread):
1. Take the registry entry. `Runner.Stop(turnId)` cancels the stream and
   arms a gate. The runner writes neither its stopped row nor
   `/turn/finish` until the gate opens.
2. `close {reason:'stop'}`. If it answers `stopped:false` (the turn just
   finished: the race), forward the original frame to Node. Node answers
   with the reset, exactly as before.
3. Go writes `is_generating=0` and `updated_at` (`updateThread`'s write).
   It broadcasts `thread_generating {id, isGenerating:false}`, then
   `generation_stopped {threadId}`, through Node's fan-out, then fences.
4. `close {reason:'stop', settle:true}`: the stopped rows'
   `message_updated`.
5. Log `[genctl] thread T: stop of go turn U served in Go`.

**Steer** (`steer_generation`, or a `generate_response` that would fold:
user message, no retry/replace, no `source`, on a go-owned thread):
- Go calls `/turn/steering {turnId, add:{type, userMessage,
  userMessageMetadata}}`. While the turn is live, Node runs
  `steerActiveGeneration` (the row write and the broadcast stay Node's).
- Node refuses when the thread is the personal main conversation
  (`forkBusyMainTurn`), or when a `generate_response` lands on a
  background-resume turn. Go then forwards the frame unchanged. The
  runner takes the queue as before. Log `[genctl] … steer … served in Go`.

**Ordering and races.**
- While a Go-served control is in flight for a client, that client's
  later frames queue behind it, so the client's order is kept.
- Once the queue drains, Go fences and opens the runners' gates. So a
  double stop's second stop is handled (reset) before the runner's late
  stopped-row write, as in the golden.
- A stop or steer that races completion is decided by Node's single
  thread (the close/steering answer). The loser takes Node's own path.

### 4–5. Send, retry / edit

They land only if fully proven (see B24 result). Otherwise they go to B25.
Retry/edit needs the truncate + replacement insert + activePath append in
one transaction, plus tombstones.

### Tests

- **`gen-b23.golden.txt` byte-identical in node, go, go-proxy and TURNS
  go.** In TURNS go, the server log must show each Go-owned stop/steer as
  `served in Go` and no `Generation stopped` line from Node's
  `stopGeneration`.
- **New contract `TestCtGenB24*`:**
  - registry agreement (the snapshot during a Go turn and a Node turn;
    the log lines);
  - stop/steer racing completion (invariants plus who served);
  - a node-owned and a go-owned turn on two threads at once;
  - Node killed while a Go turn is live (the thread ends not generating,
    no snapshot entry);
  - thread delete during a Go turn.
- **Go unit tests** (`-race`): genreg; the threads intercept with a fake
  runner/bridge; the runner gate.
- **vitest:** GenerationRegistry, tool-context open/close, steering add.

## B24 result

Steps 1–3 landed. With `ALMA_GO_TURNS=1` in go mode, Go keeps the registry
of running generations (`internal/genreg`, owner `node` or `go` per entry),
and Go serves a stop or a steer for a thread whose generation a Go turn
owns. Each control's served-by is in the log (`[genctl] thread T: stop|steer
of go turn U served in Go`). Everything else, and every frame with TURNS
off, the group off or in go-proxy mode, reaches Node's handler unchanged:
Node sends no `gen` frame and no new bridge route is called. Send (4) and
retry/edit (5) are not in this wave. They move to B25 (below).

| piece | commit |
|---|---|
| design | 13a0fafae |
| Node: `GenerationRegistry` (activeGenerations reports set/delete/clear; `gen` frames + `sync` on bridge connect, TURNS only); `stopGeneration` split into `closeGenerationContext` + `settleStoppedRows` (same order, no behavior change); `openToolContext` extracted; bridge routes `/__alma_go/turn/tool-context/open` and `/close` (+ `settle`), `/turn/steering {add}`; `dispose()` on bridge close; vitest | 8bbce3788 |
| Go: `internal/genreg`; `threads/genctl.go` (per-client ordered queue, Go-served stop/steer, `gen` frames, `turn_run` → owner go, bridge-down reset); runner `HoldStop` gate + `OnEnd`; `nodebridge` tool-context/steering-add; B22 rollback asks `Busy` first; unit tests | 28503c139 |
| contract `TestCtGenB24*` (5 scenarios), B23 comment | dce5054ca |
| ROUTES.md, this section | (this commit) |

### P0 safeguards and what proves them

- **One writer per entry.** Node writes node-owned entries and its mirror
  (every change reaches Go in order with the broadcasts, on the same bridge
  socket); `turn_run` is the only way an entry becomes Go's; a Node delete
  (stop path, supersede, thread delete, shutdown) ends a Go entry too; a
  runner's end hands the entry back only when its own turn still holds it
  (`EndGo` checks the turn id). TestRegistryOwners / SyncAndReset /
  Concurrent (`-race`); TestRegistryMirrorAndBridgeDown; contract
  TestCtGenB24ServedBy and NodeAndGoTurns check the connect-time
  `generating_snapshot` (built from Node's map) agrees during and after a
  turn of each owner.
- **Thread messages stay Node's (threadStateLedger rules).** Go writes no
  message row: the stopped rows are settled by Node (`settleStoppedRows`
  through `tool-context/close {settle}`), the steering row by Node's
  `steerActiveGeneration`. Go writes only `is_generating=0` (stopGeneration's
  `updateThread`) and the two broadcasts, through Node's ordered fan-out,
  then fences. `gen-b23.golden.txt` is byte-identical in all four modes,
  with the stops/steers of Go turns served in Go (8 in TestCtGenB23Control).
- **No overloaded broadcast (postmortem/012).** A Go-served stop sends
  exactly Node's `thread_generating {id,isGenerating:false}` then
  `generation_stopped {threadId}`; a stop that loses the race to
  completion is forwarded and Node answers with its `reason:'reset'`.
  Golden case 7 and TestCtGenB24ControlsRaceCompletion (4 stop rounds:
  exactly one terminal event and one bare `isGenerating:false`).
- **Order.** While a control is being served, that client's later frames
  queue behind it; the runner's late stopped-row write waits on a stop gate
  that opens only after the client's queue drained and a fence returned
  (bounded: 20 s in Go, 15 s hold in Node). The golden's double stop (reset
  before the late `message_updated stopped`) proves it; TestGoServedStopOrder
  and TestRunHoldStop check it in-process.
- **No thread stuck generating.**
  - Bridge drop / Node death: Go aborts its turns and resets the registry
    (`[genctl] bridge down: go turn U stopped`); Node, if alive, disposes its
    bridged turns; a restarted Node's `resetStuckGenerations` clears the
    flag; `gen sync` reseeds on reconnect. TestCtGenB24NodeDiesDuringGoTurn
    SIGKILLs the Node child mid-turn and checks the runner returned, the
    thread and the snapshot are idle, and the next turn is Go-owned again.
  - Thread delete during a Go turn: Node's `deleteThreadCore` aborts and
    deletes the entry, which ends the Go entry; the runner returns; Node
    does not restart; later frames of the client are not held.
    TestCtGenB24DeleteDuringGoTurn.
- **A Node turn and a Go turn at once.** TestCtGenB24NodeAndGoTurns: the
  custom-headers turn stays in Node (log), its stop is Node's (no `[genctl]`
  line), the Go turn keeps streaming, then its stop is served in Go.

### Deviations

- **Node stays the row writer and keeps the steering queue** (the design
  said the same for rows until step 4): Go's stop calls Node for the
  context close and the stopped rows, Go's steer calls Node to queue it.
  Moving them is part of B25's send.
- **`tool-context/open` is a status check** (`{open, aborted}`), not a
  reopen: in B24 the context opened by `beginStream` is never closed
  before the stop, so nothing reopens it. B25's send opens it from Go.
- **The stop gate is a hold, not `Runner.Stop`.** `HoldStop` (refcounted,
  so a double stop takes two holds) plus `Abort`; the stream stops on
  abort, and only the late stopped-row write and `/turn/finish` wait.
- **Thread delete during a Go turn** logs Node's caught `[GoTurn] failed to
  persist the stopped turn snapshot: FOREIGN KEY` warning, exactly as a
  Node turn logs `[Stream] failed to persist aborted turn snapshot`. Kept
  for parity; the contract only rejects uncaught errors.
- **Node's `[Stop]` log line** is not printed for a Go-served stop (Go logs
  `[genctl] … served in Go` instead).

### B25 plan (send, retry / edit)

1. **Send** (`generate_response` that starts a turn): Go decides the owner
   before Node's prepare runs. Needs, in Go: the `forkBusyMainTurn` /
   supersede decisions now in `handleThreadSyncClientMessage`; the user row
   insert with `markLiveWrite` semantics and `message_added` order; the
   registry entry created by Go (owner go) before `thread_generating:true`,
   mirrored to Node with the AbortController Node's tools listen on
   (`tool-context/open` becomes a real open); the steering queue moved to
   Go (Node's `steerActiveGeneration` reads it through the bridge).
   Gate: `gen-b23.golden.txt` + the TURNS count, and a new send golden
   (first turn, follow-up, send during a turn = fold, personal main
   thread = fork).
2. **Retry / edit**: the path truncation, the replacement row insert and
   the activePath append in ONE SQLite transaction in Go (CLAUDE.md rule 9,
   no `beginReplaceAtSlot()` midpoint), `addTombstone` for every removed
   id broadcast before the replacement's `message_added`, and B22's
   rollback/switch locks (`Busy`) held across it. Prove with a golden of
   retry/edit/rollback sequences in all four modes, a thread switch racing
   the retry (no partial array observable), and threadStateLedger.test.ts
   extended with the retry-replace scenario.
3. Then `activeGenerations`' remaining readers (≈50) read Go's registry
   through the bridge, and Node's map stops being a mirror.

### Tests (final HEAD)

All on mac1 (`mac-run`) unless noted; providers point at the in-process
mockllm, unit tests use fakes — no test reaches an external service.

- Contract, full suite:
  - `ALMA_GO_TURNS=1` go: ok — 141 turns "streams in Go" (≥126), 44
    controls "served in Go"; TestCtGenB24NodeDiesDuringGoTurn kills Node
    mid-suite and every later test passes.
  - go: ok. go-proxy: ok.
  - node: ok except TestCtMCPServersCRUD (known flake; passes alone).
  - `TestCtGen*` (B23 golden + the 5 B24 scenarios) in node, go, go-proxy,
    TURNS: ok; `gen-b23.golden.txt` byte-identical in all four.
- Go: `go vet ./...` and `go vet -tags contract ./contract/` clean;
  `go test ./internal/... ./ai/...` ok; `-race -count=1` genreg, threads,
  turns, threadshttp, nodebridge, server: ok on mac1, on Windows (`win-run`)
  and on Linux (`wsl-run -race`).
- Node: `tsc -p tsconfig.node.json --noEmit` 0; vitest
  go-turn-bridge + generation-registry + `src/lib/threadStateLedger.test.ts`
  81/81; full vitest 3570 passed, 1 failed (rtkInvocationShell — known mac1
  failure, unrelated).
- `routes.sh --check`: ok (ROUTES.md regenerated).

Routes: Go routes 329 (B23: 329; B24 adds no public route — the controls
are `/ws/threads` frames, the new routes are Node's internal
`/__alma_go/turn/*`). Of ROUTES.md's 733 rows, Node serves 398 (unchanged).

## B25 design — generation control, part 3 (send, retry / edit: the row transaction)

Scope chosen for this wave: the part of the B25 plan that is a P0 data
invariant, proven end to end, rather than a broad move of decisions.

### What the code says

- CLAUDE.md rule 9 is already true in Node: `databaseService.addMessage`
  with `replaceAtMessageId` runs `beginReplaceAtSlot` (activePath truncated
  before the target, its tail saved under `savedTails[target]`), the row
  insert, the user-participation chronology, `updated_at` and the
  activePath append in ONE `sqlite.transaction`. An edit's replacement user
  row goes through it in `prepareTurn`; a retry's replacement assistant row
  goes through it on the turn's FIRST row write (`/turn/row first` for a Go
  turn), with the `insertOptions` `prepareTurnRequest` computed. Nothing
  truncates at generation start any more, so between "retry pressed" and
  the first chunk every reader sees the old path.
- The server never deletes a replaced row: the old version stays as a
  branch (`savedTails`), so a retry/edit emits no `message_deleted`; the
  client protects the in-flight swap with `markPendingReplacement` and
  `mergeMessageIntoThread`'s slot replacement. The only server-side
  removal in this family is the LLM_EMPTY_STREAM rollback
  (`rollbackFailedReplacement`, one transaction) which broadcasts
  `message_deleted` (the client's `addTombstone`) before `thread_updated`.
- Every other step of send (ownership/classify, fork, supersede, the
  registry entry, the steering queue) is Node logic interleaved with
  prepareTurn's awaits; moving those is a behavior move, not a write move.

### 1. Go writes every NEW row of a Go-bridged turn (`internal/msgtree`)

With `ALMA_GO_TURNS=1`, for a turn that arrived over the Go bridge socket,
each new chat_messages row the turn creates is inserted by Go:

- the user row of a send (`prepareTurn`), including an edit's replacement
  (`replaceAtMessageId`);
- the assistant row's first write (`/turn/row first`), including a retry's
  replacement, and a `stream`/`stopped` write whose row does not exist yet.

`msgtree.Insert` is addMessage's new-row path, one `BEGIN IMMEDIATE`
transaction: beginReplaceAtSlot (savedTails, truncation, updateThread's
`{...existing, ...updates}` key order, its activePath filter of ids with no
row, `updated_at`), the INSERT (Node's columns and defaults), the
chronology merge (skipUpdatedAt), `updated_at`, the activePath append.
Anything it cannot reproduce byte-for-byte (missing thread, unparsable or
surrogate-bearing metadata, a non-object `savedTails`, the row already
existing) rolls back and answers `defer`.

Node keeps everything around the write, unchanged and in the same order:
image persistence/truncation, origin metadata and `isUserParticipation`
before; gallery sync, FTS, time clues, the reasoning-duration metadata and
the `message_added` broadcast after (`databaseService.afterExternalInsert`).
The request travels on the bridge socket:

    Node → Go  {op:"row_insert", reqId, threadId, row:{id, message, metadata,
                parentId, slotId, depth, parentToolCallId}, replaceAt,
                appendToActivePath, userParticipation}
    Go → Node  {op:"row_inserted", reqId, ok:true} | {…, ok:false, defer:true, reason}

`defer`, a closed socket or a 10 s timeout make Node run its own
`addMessage` — idempotent by the primary key: if Go's commit landed, Node's
call takes the update path (no second append); if Node's lands first, Go's
INSERT fails and its whole transaction rolls back. Go logs
`[msgtree] thread T: <role> row R inserted in Go (replace at X)`; in the
other modes that line never appears.

### 2. What stays in Node (B26 plan, written into the result)

The ownership decision before prepare, the fork (personal main thread) and
supersede decisions, creating the registry entry, a real
`tool-context/open`, the steering queue and its steering rows, the busy
fork's `appendToMainPath`, and the ~50 `activeGenerations` readers.

### Tests

- Go: `msgtree` unit tests (-race) — append, chronology first/again,
  replace mid-path (savedTails, tail filter), target not on the path,
  every defer; a concurrent reader polling a replace never sees the
  truncated prefix without the replacement; a PK conflict rolls back.
- Contract `gen-b25.golden.txt`, generated in node, byte-identical in node,
  go, go-proxy, TURNS: send first turn / follow-up / during a live turn
  (fold) / personal main thread; retry; edit; retry during a live turn
  (supersede); the empty-stream retry rollback (`message_deleted` before
  `thread_updated`). Each records the HTTP results, the `/ws/threads`
  sequence and the rows with the thread's activePath/savedTails.
- Atomicity: a second connection polls `GET /api/threads/:id` (alternating
  with another thread = thread switch) through retry and edit: every
  observed path is the old one or one ending in the replacement, never the
  truncated prefix.
- TURNS: the log proves Go inserted each user/assistant/replacement row;
  other modes: no `[msgtree]` line. TURNS count stays ≥141.
- `threadStateLedger.test.ts`: the retry-replace scenario (a fetch that saw
  the old path, the replacement's live write, a midpoint snapshot) — test
  only, `threadStateLedger.ts` unchanged.

## B25 result

The row transaction landed (plan step 2, plus the row writes of step 1).
With `ALMA_GO_TURNS=1` in go mode, every NEW chat_messages row of a
Go-bridged turn is inserted by Go's `msgtree.Insert`, in ONE SQLite
transaction. That covers a send's user row, an edit's replacement user row,
the assistant row's first write, and a retry's replacement assistant row.
The transaction runs beginReplaceAtSlot, then the INSERT, the chronology,
`updated_at` and the activePath append, so no reader can see the
`beginReplaceAtSlot()` midpoint.

Each insert leaves `[msgtree] thread T: <role> row R inserted in Go[ (replace at X)]`
in the log. With TURNS off, the group off, or in node / go / go-proxy mode,
Node sends no `row_insert` frame and the log has no `[msgtree]` line.

The decisions around the write (owner, fork, supersede, registry entry,
steering) stay in Node; they are the B26 plan below.

| piece | commit |
|---|---|
| design | b9b956c1b |
| Go: `internal/msgtree` (addMessage's new-row path, byte-for-byte or `ErrDefer`; `TxHook` for tests); `threads/rowinsert.go` (`row_insert` → `row_inserted` on the bridge socket); unit tests | 1427813e1 |
| Node: `addMessageForTurn` (TURNS + bridge socket + new row → Go; `defer`, closed socket or a 10 s timeout fall back to `addMessage`, idempotent by the primary key; `indexInsertedMessage` after Go's commit); `goRowWrites` on Go-bridged turns; the async bridge `row`; vitest | 87caf6482 |
| ledger test: a thread switch racing a retry (test only, `threadStateLedger.ts` unchanged) | 92db2533b |
| Node fix: `getThreadWithMessages` reads one snapshot | 73c788d29 |
| contract `TestCtGenB25SendRetryEdit`, `TestCtGenB25RetryRacesSwitch`, `gen-b25.golden.txt` | 3d960dd59 |
| ROUTES.md, this section | (this commit) |

### P0 safeguards and what proves them

- **Rule 9: path replacement is atomic.**
  - The truncation, the saved tail, the replacement INSERT and the append
    run in one transaction, in Go (TURNS) or in Node's `addMessage` (every
    other mode, unchanged).
  - Unit tests: `TestInsertReplaceMidPath`, `TestInsertReplaceTargetOffPath`,
    `TestInsertFiltersPathWithoutRows` and `TestInsertRollsBackWhole` (a
    primary-key conflict rolls back the truncation too).
  - `TestInsertReplaceAtomicForReaders` (`-race`): a concurrent reader polls
    through `TxHook` and never sees the truncated prefix without the
    replacement.
- **Readers can't see the midpoint.**
  - Contract `TestCtGenB25SendRetryEdit` (retry and edit) and
    `TestCtGenB25RetryRacesSwitch` (6 back-to-back retries): three
    goroutines poll `GET /api/threads/:id`, alternating with another thread
    (a thread switch).
  - Every observed thread must be either the old path or a path that ends
    in the replacement, with `activePath == messages`.
  - These pass in all four modes.
- **A torn read in Node (new finding, fixed).**
  - Node's `getThreadWithMessages` read the thread, the messages and the
    path in separate statements. Go is a second SQLite connection, so a Go
    commit could land between those statements, and the poller saw it: the
    new activePath, but a message list without the new row.
  - It is now one read transaction (`BEGIN`; `.immediate()` only on
    SQLITE_BUSY). After the fix, every TURNS poll was whole.
  - This was a Node-side latent race that only a second writer exposes.
    Electron mode had no second writer.
- **The client ledger (rules 1–4).**
  - `threadStateLedger.test.ts` "atomic retry replacement": a pre-commit
    snapshot keeps the turn and the replacement then merges; a
    post-commit snapshot equals the live state.
  - A midpoint snapshot `[user1]` would drop the live `assistant1-v2`. This
    pins why the server must never expose that midpoint.
- **The tombstone comes before `message_added`.**
  - Retry and edit delete nothing on the server: the old version is a
    branch in `savedTails`, so no `message_deleted` is sent.
  - The only removal is the LLM_EMPTY_STREAM `rollbackFailedReplacement`,
    which stays Node's one transaction and broadcasts `message_deleted`
    before `thread_updated`. When it fires, the contract checks that order
    (see deviations).
- **B22's lock, partly.**
  - The insert holds SQLite's write lock for the whole transaction (the Go
    store opens with `_txlock=immediate`). Go's B22 writes (rollback,
    switch) are transactions on the same database, so they serialize with
    the insert and never interleave with it.
  - B22's `Busy` guard covers a retry's replacement: the assistant row's
    first write happens after the registry entry exists.
  - It does NOT cover an edit's replacement user row: `prepareTurn` writes
    that before `activeGenerations.set`, the same order as in Node before
    B25. The write itself is atomic, but a B22 rollback/switch request
    arriving in that window is not refused as busy. Moving the entry
    before prepare is B26 step 2.
  - The B22 contract tests are green in all four modes.
- **Fallback is idempotent.**
  - A `defer`, a dropped socket or a timeout makes Node call `addMessage`.
  - If Go's commit landed, Node takes the update path: no second row and no
    second append. If Node's write landed first, Go's INSERT fails and its
    whole transaction rolls back.
  - In the final TURNS run there were 0 `[GoRow]` fallback lines and 313
    inserts in Go.
- **Order of broadcasts.** Node still broadcasts `message_added` and the
  rest after the write, in the same order as before. `gen-b23.golden.txt`
  and `gen-b25.golden.txt` are byte-identical in all four modes.

### Deviations

- **Send ownership, fork, supersede, the registry entry and the steering
  queue/rows did not move** (plan step 1 beyond the row write, and step 3).
  They are Node logic interleaved with `prepareTurn`'s awaits. Moving them
  is a behavior move with no proof yet, so they are the B26 plan. A send
  during a live turn (fold into a steering row) and the personal main
  thread (fork) are in the B25 golden as they behave today.
- **The design's `afterExternalInsert` is the existing
  `indexInsertedMessage`** (gallery sync, FTS, time clues), which Node runs
  after Go's commit.
- **The empty-stream rollback is checked, not recorded in the golden.**
  - In node mode an empty first attempt writes no row, so no
    `message_deleted` is sent.
  - The test asserts the `message_deleted` → `thread_updated` order (and no
    re-add) only when the rollback fires.
  - The golden records the final rows and meta.
- **Golden dedupe of a superseded turn.** In "retry during a live turn" the
  superseded turn's late `message_updated … stopped` can be written once or
  twice depending on timing. `b25Once` keeps the first, and the golden
  holds the deduped sequence.
- **The Node read-snapshot fix** (above) was not in the design.
- **B22's `Busy` is not held across an edit's user-row write** (see the
  P0 safeguards above). This order is unchanged from Node, and B26
  step 2 fixes it.

### B26 plan (send decisions, then the readers)

1. **Ownership before prepare.**
   - Go decides `owner` for a `generate_response` before Node's
     `prepareTurn`: the custom-headers / non-bridgeable checks, then
     `forkBusyMainTurn` (personal main thread) and supersede (a regenerate
     during a live turn).
   - Gate: `gen-b25.golden.txt` (fold, fork, supersede) byte-identical in
     all four modes.
2. **The registry entry created by Go** (owner go) before
   `thread_generating:true`, mirrored to Node with the AbortController its
   tools listen on: `tool-context/open` becomes a real open.
3. **The steering queue in Go.**
   - The queue and the steering row move; that row's insert reuses
     `msgtree`.
   - Node's `steerActiveGeneration` reads the queue through the bridge.
   - The busy fork's `appendToMainPath` moves into a msgtree transaction.
4. **The ~50 `activeGenerations` readers** read Go's registry through the
   bridge, and Node's map stops being a mirror.
5. Then `GET /api/threads/:id` while generating: Go's `getThread` defers to
   Node today. With Go writing the rows, it can serve that read itself from
   one read transaction.

### Tests (final HEAD)

All of these ran on mac1 (`mac-run`) unless noted. Providers point at the
in-process mockllm and unit tests use fakes, so no test reaches an external
service.

- Contract, full suite:
  - `ALMA_GO_TURNS=1` go: ok. 161 turns "streams in Go" (B24: 141), 313
    rows "inserted in Go", 45 controls "served in Go", 0 `[GoRow]`
    fallbacks.
  - node: ok. go: ok. go-proxy: ok. Each had 0 `[msgtree]` lines.
  - B22–B25 and `TestThreadFlow` were also run on their own in all four
    modes: ok. `gen-b23.golden.txt` and `gen-b25.golden.txt` are
    byte-identical in all four.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract/` are clean.
  - `go test ./internal/... ./ai/...`: ok.
  - `-race -count=1` msgtree, threads, threadshttp, genreg, turns,
    nodebridge, server: ok.
  - Windows (`win-run`, msgtree/threads/threadshttp/genreg/turns): ok.
  - Linux (`wsl-run -race`, same packages): ok.
- Node:
  - `tsc -p tsconfig.node.json --noEmit`: 0.
  - vitest go-turn-bridge + generation-registry +
    `src/lib/threadStateLedger.test.ts`: 84/84.
  - Full vitest: 3573 passed, 1 failed (rtkInvocationShell, a known mac1 failure unrelated to this wave), 13 skipped.
- `routes.sh --check`: ok (ROUTES.md regenerated; only line numbers moved).

Routes: there are 329 Go routes (the server log prints "Go routes: 329";
B24 also had 329). B25 adds no public route: `row_insert` is a frame on the
bridge socket. Of ROUTES.md's 733 rows, Node serves 398 (unchanged).

## B26 design (ownership before prepare; the edit window closed)

Only `ALMA_GO_TURNS=1` changes. In node, go and go-proxy modes Go never
claims, never answers `claim_end`, and every log and golden stays the same.

### 1. Go claims the thread before it forwards a send

- `genreg.Registry` gains **claims**: thread → set of claim ids, each with
  Go's decision. `Busy(thread)` = `Running(thread) || Claimed(thread)`.
  `Reset` (bridge down) drops every claim.
- In `threads.Service`, a `generate_response` / `steer_generation` frame
  that Go does not serve itself (stop, steer of a Go turn) is forwarded
  through one helper, `forward`. In TURNS mode that helper first:
  - takes a claim (`claimId`, a counter), synchronously, on the socket's
    read goroutine, **before** the frame leaves Go;
  - decides: a plain send (userMessage, no retry/replace/regenerate) is
    `fold` when a generation runs, else `turn`; a retry/replace/regenerate
    is `supersede` when a generation runs, else `turn`;
  - logs `[genreg] thread T: claimed by Go before prepare (claim C,
    decision D)` and puts `claimId` and `decision` on the envelope.
- Node (`handleGoThreadsBridge` → `handleThreadSyncClientMessage`) reads
  the claim, computes its own outcome (`fork`, `fold`, `supersede`,
  `turn`, `node`, `error`), logs `[GoTurn] thread T: Go decided D before
  prepare (claim C): outcome O`, `console.warn`s on a disagreement, and in
  `finally` answers `{op:"claim_end", claimId, outcome}`. Go releases the
  claim (`[genreg] thread T: claim C released (outcome O)`).
- The claim therefore covers prepareTurn's user-row write (Node or Go
  msgtree), `activeGenerations.set`, `gen set` and `turn_run`. B22's
  rollback / switch-version in Go see `Busy` the whole time and defer to
  Node, which then answers exactly as for a busy thread. Go logs
  `[threads-http] thread T: rollback deferred to Node (generation
  running)` so a test can prove it.
- **Deviation from the B25 plan wording:** Node still *executes* the
  fork, fold and supersede (they call into personal-agent and the steering
  queue, which are B27 work). Go's decision is the busy authority and is
  checked against Node's outcome on every send.

### 2. `tool-context/open` becomes a real open

- Node's `host.beginStream` no longer opens the subagent / bash streaming
  contexts. `GoTurnBridge.toolContextOpen` opens them, once
  (`[GoTurn] turn U: tool contexts opened by Go`); an aborted turn opens
  nothing. `tool()` opens them if they are still closed (`opened at first
  tool`), so a Go runner that never calls open cannot lose a tool.
- The Go runner calls `TurnToolContextOpen` at the start of `run()`
  through an optional interface on its `Bridge` (fakes need not have it).

### 3–5

- Step 5 (`GET /api/threads/:id` while generating): Go's `getThread`
  serves the read itself when the registry says Go owns the running turn,
  skipping the settled-prefix audit exactly as Node does while
  `isGenerating`; logs `GET while generating served in Go`. Under
  `ALMA_CT_SHADOW_READS=1` (contract only) Go also asks Node for the same
  read and logs `identical to Node` / `differs`.
- Steps 3 (steering queue and rows, fork's `appendToMainPath` into msgtree)
  and 4 (the ~50 `activeGenerations` readers) land only as far as they are
  proven; the rest becomes the B27 plan.

### Tests

- Edit-window contract test (TURNS): Go holds its `row_inserted` answer
  for a user row carrying a test marker (`ALMA_CT_ROW_HOLD_MS`, set by
  contract.sh only), so the window between the user-row write and the
  turn start is wide; a rollback and a switch-version sent inside it are
  deferred and answered as on a busy thread; rows stay intact; the claim
  line precedes the msgtree line. The same scenario runs in all modes.
- `gen-b26.golden.txt`: first turn, follow-up, send during a live turn
  (fold: steering row order), regenerate during a live turn (supersede),
  personal main thread fork (the deterministic fork row only).
- GET during generation: projection in the golden in every mode; in TURNS
  the log proves Go served it and the shadow compare says identical.
- Go unit tests (-race): genreg claims, threads forward/claim_end,
  threadshttp getThread while generating, runner open. Vitest: the open is
  idempotent, skipped when aborted, and done at the first tool otherwise.

## B26 result

Steps 1, 2 and 5 landed; steps 3 and 4 are the B27 plan below. Only
`ALMA_GO_TURNS=1` changes behavior. In node, go and go-proxy modes Go takes
no claim, Node sends no `claim_end`, and the log has no `[genreg] … claimed`
line (asserted by the B26 contract tests in every mode).

| piece | commit |
|---|---|
| design | 621c18137 |
| Go: genreg claims (`Claim`/`Release`, `Busy` = running or claimed, `Reset` drops claims); `threads.Service` claims a forwarded send on the read goroutine before the frame leaves Go, decides turn / fold / supersede, releases on `claim_end`; unit tests (-race) | c3096aae6 |
| Node: `claim_end{claimId, outcome}` from `handleThreadSyncClientMessage`'s `finally`; `goClaimAgrees` checks Go's decision against the outcome and logs a disagreement | fe17141b7 |
| `tool-context/open` is a real open: the Go runner opens a turn's tool contexts as it starts (`TurnToolContextOpen`), Node opens them at the first tool otherwise, never for an aborted/replaced turn; Go + vitest tests | 50d4219f7 |
| `GET /api/threads/:id` while a Go turn generates served in Go (audit skipped as Node does while generating); switch-version defers while `Busy`; unit tests | 7a00fb912 |
| contract-only hooks: `ALMA_CT_ROW_HOLD_MS` + marker `ct-hold-user-row` (Go holds `row_inserted` after its commit, TURNS only), `ALMA_CT_SHADOW_READS` (Go compares its GET with Node's) | e0cfc16a7 |
| contract `TestCtGenB26Send`, `TestCtGenB26EditWindow`, `TestCtGenB26GetWhileGenerating`; `gen-b26*.golden.txt` | 686db8ad6 |
| shadow compare: "differs" only when Go's read is unchanged around Node's, else retried / "inconclusive"; at most 4 compares at once | 3398ad522, 67a5d822a |
| contract fix: B6 google turns no longer reach Google's API (memory embeddings) | 298e64e68 |
| ROUTES.md, this section | (this commit) |

### P0 safeguards and what proves them

- **The edit window is closed (B25's open item).**
  - Go's claim exists from before the frame leaves Go until Node's handler
    returns, so it covers prepareTurn's user-row write, `activeGenerations.set`,
    `gen set` and `turn_run`. Go's B22 rollback and switch-version see
    `Busy` and defer to Node, exactly as on a running thread.
  - `TestCtGenB26EditWindow` (TURNS): an edit whose user row is held 1.5 s
    after its commit; a files-only rollback and a switch-version sent
    inside the window. The log order is proved: `test hold` <
    `rollback deferred to Node (generation running)` and
    `switch-version deferred to Node (generation running)` < `claim C
    released`. Rows and activePath end on the edit's path; the golden is
    byte-identical in all four modes.
  - Unit: `TestB26SwitchVersionDefersWhileBusy`, genreg claim tests,
    threads forward/claim_end tests (-race).
- **Go's decision is checked on every send.** `b26Claims` asserts each
  send's `decision>outcome` in TURNS (turn>turn, fold>served in Go,
  supersede>supersede, fold>fork) and that no `Go decided … but Node did`
  line exists. In the full TURNS run there were 0 disagreements.
- **Steering row order** (`TestCtGenB26Send`, "send twice during a live
  turn"): two sends back to back during a slow stream become two steering
  rows in send order, on the path, before the reply; byte-identical in all
  four modes.
- **GET during generation never shows a different thread.** Go serves it
  only when the registry says Go owns the running turn; otherwise, or when
  the chronology is stale, it defers. `TestCtGenB26GetWhileGenerating`
  (TURNS) proves `served in Go` and the shadow compare `identical to Node`
  (no `differs`). In the full TURNS run Go served 604 such reads; 318 were
  compared byte-for-byte with Node's (identical), 0 differed, 3 were
  inconclusive (the thread changed around Node's read or was deleted), the
  rest were not compared (at most 4 compares at once, so the B25 pollers
  cannot flood Node). A first version compared without that guard and
  counted streaming progress, deleted threads and Node's refused
  connections as "differs"; none was a real difference. Unit `TestB26GetWhileGenerating`, `TestB26ShadowGet`.
- **Rules 1–9 unchanged on the client.** No `src/` app code changed;
  `threadStateLedger.test.ts` green.
- **Tool contexts.** A turn's subagent/bash contexts open once; a replaced
  or aborted turn opens none (vitest), and a runner whose open fails still
  finishes (`TestRunToolContextOpenFails`).

### Deviations

- **Node still executes fork, fold and supersede.** Go decides first and is
  the busy authority; Node's handler does the work (personal-agent side
  reply, steering queue) and reports the outcome. Go executing them needs
  the steering queue in Go (B27 step 1).
- **Steps 3 and 4 did not land** (steering queue/rows in Go, the fork's
  `appendToMainPath` in a msgtree tx; the ~54 `activeGenerations` uses in
  server.ts on Go's registry). No proof was built for them in this wave.
- **Edit-window golden:** a switch-version in the window (Node has no busy
  check there) saves a1's tail as it is at that moment — the edit's user
  row alone in TURNS (held window), the edit's whole turn otherwise. The
  golden records only that the tail starts with the edit's row. This is
  Node's existing behavior on a busy thread, not new; making
  switch-version/rollback refuse while busy is a behavior change for B27+.
- **A test reached an external service (found, fixed: 298e64e68).** With
  no embedding model set, Node's memory embeds with the first enabled google
  provider and ignores its `baseURL` (`getEmbeddingProvider`), so each B6
  google turn's memory lookup called `generativelanguage.googleapis.com`
  (400, fake key) — in every mode, since the contract foundation. `b6Provider`
  now points `memory.embeddingModel` at a closed loopback port while a google
  provider exists. The full matrix now logs 0 external hosts. The Node bug
  (google fallback drops `baseURL`) is app behavior and left as is.
- A steer on the personal main thread is handed to Node (Node forks); a
  Go-served steer releases its claim with outcome `served in Go`.

### B27 plan

1. **Steering queue in Go.** Move the per-turn queue to genreg; the
   steering row's insert goes through `msgtree.Insert` (one tx, rule 9);
   Node's `steerActiveGeneration` and the runner read the queue through the
   bridge. Gate: `gen-b26.golden.txt` "send twice during a live turn" and
   gen-b23/b25 steering lines byte-identical in four modes.
2. **The fork in Go.** `forkBusyMainTurn`'s `appendToMainPath` becomes a
   msgtree transaction (insert + append to the main path); the side reply
   stays Node's (personal-agent) behind a bridge call. Gate: the fork lines
   of `gen-b26.golden.txt`.
3. **Supersede executed by Go** (abort the live turn, then replace) once 1
   is in, so Go's decision is also the action.
4. **`activeGenerations` readers on Go's registry** (54 uses in
   electron/server.ts): group them (busy checks, stop/abort, listing,
   status broadcasts), switch each group to a bridge read with the B24
   registry mirror as the fallback, one group per commit, each with a
   contract test proving the reader sees Go's state.
5. **Busy refusals for rollback / switch-version** (optional, a behavior
   change in all modes): only with a product decision.

### Tests (final HEAD)

All on mac1 (`mac-run`) unless noted. Providers point at mockllm or a closed
loopback port; the server logs of all four full runs contain no
googleapis/openai/anthropic/openrouter/deepseek/huggingface host.

- Contract, full suite:
  - `ALMA_GO_TURNS=1` go: ok. 172 turns "streams in Go" (B25: 161), 336
    rows inserted in Go, 187 claims taken and 187 released (172 turn, 3
    supersede, 1 fork, 1 error, the rest served in Go), 0 Go/Node
    disagreements, 3 deferrals inside the edit window, 172 tool-context
    opens by Go, 0 `[GoRow]` fallbacks.
  - node, go, go-proxy: ok, each with 0 claim and 0 `[msgtree]` lines.
  - gen-b23, gen-b25, threads-b22 and the new gen-b26 goldens are
    byte-identical in all four modes. Known flake TestEmailB15MailFlow
    failed once in an earlier run and passed alone and in the final runs.
- Go: `go vet ./...` and `go vet -tags contract ./contract/` clean;
  `go test ./internal/... ./ai/...` ok (TestScrollbackCapThroughPTY, a known
  flake, failed once and passed alone and on rerun); `-race -count=1` genreg,
  threads, threadshttp, turns, nodebridge, server, msgtree ok.
  Windows (`win-run`) and Linux (`wsl-run -race`): genreg, threads,
  threadshttp, turns, msgtree, nodebridge ok.
- Node: `tsc -p tsconfig.node.json --noEmit` ok; vitest go-turn-bridge +
  generation-registry + `src/lib/threadStateLedger.test.ts`: 88/88.
- `routes.sh --check`: ok (ROUTES.md regenerated: the B26 tests cover
  rollback, switch-version and GET /api/threads/:id; line numbers moved).

Routes: 329 Go routes (server log "Go routes: 329", unchanged; B26 adds no
public route, `claim_end` is a bridge frame). Of ROUTES.md's 733 rows, Node
serves 398 (unchanged); GET /api/threads/:id while a Go turn generates is
now answered by Go, but the route was already Go's (it deferred).

## B27 design

Generation control, step 5. As in B24–B26, only `ALMA_GO_TURNS=1` changes
behavior, and only for a thread whose live generation is a Go-bridged turn
("a Go turn"). In node, go and go-proxy modes, and for Node's own turns in
TURNS mode, every path below is Node's code unchanged.

### 1. Steering rows through msgtree (the queue stays in Node this wave)

Today a steer Go serves (`serveSteer` → `/turn/steering {add}` →
`goTurnSteerAdd` → `steerActiveGeneration`) is written by Node's
`databaseService.addMessage` with a parent and depth Node read from the
activePath a moment before. In TURNS mode Go writes the Go turn's own rows
in its own transactions (B25), so Node's read-then-write can race a Go
commit. That is the rule-9 hazard in another form: the path is read in one
place and appended in another.

- **msgtree `parentFromPath`.** A row_insert may say `parentFromPath:true`.
  Then, inside the one `BEGIN IMMEDIATE` transaction, Go takes the parent
  and depth from the thread's current activePath:
  - the parent is the path's last id, or null for an empty path;
  - the depth is the path's length.

  It then inserts the row and appends it to the path. This is
  `appendToActivePath` only, with no `replaceAt`. A last element that is not
  a string returns ErrDefer.
- **Node.** For a Go turn with an open bridge socket,
  `steerActiveGeneration`'s Go path builds the row exactly as before:
  - the same `user-steer-<ms>` id;
  - `persistUIMessageImages`;
  - `messageOriginMetadata` with `steering:true`.

  It sends the row as a row_insert with `parentFromPath`, then broadcasts
  `message_added` and pushes the model copy onto `pendingSteeringMessages`.
  Two things keep the row order and the queue order equal:
  - a per-thread promise chain, `goPathChain`, so each Go-path write waits
    for the one before it on that thread;
  - Go's per-client control queue (`serveSteer` waits for Node's answer).

  If Go defers or does not answer, Node's own `addMessage` runs, as in B25.
- **The queue stays in Node.** Five Node writers push to it:
  - the fold;
  - the Go-routed steer;
  - the channels;
  - `answerBusyMainTurn`'s fallback;
  - and the stop clears it.

  It has two Node readers: the runner's take and `settleTurnEnd`'s late
  follow-up. Moving it means turning every one of those into a frame. That
  move is B28 (see the result section).
- **Proof.**
  - Log lines: `[msgtree] … user row user-steer-… inserted in Go (parent
    from path)` and Node's `[Steering] … row written by Go`.
  - The contract test checks that two steers sent back to back in TURNS
    become two rows in send order, each the child of the one before. Their
    rows must match Node mode byte for byte (the gen-b26 golden plus a new
    gen-b27 golden).

### 2. The personal main conversation's fork in one transaction

`appendToMainPath` (used by `forkBusyMainTurn` and the side reply's `say`)
does the same read-then-write. For a Go turn it becomes the same row_insert
with `parentFromPath`, chained on `goPathChain`, so the fork row and a Go
turn's assistant row can never both claim the same parent. The function
becomes async. Its two callers are already async; `say` is now awaited.
Proof: `[msgtree] … (parent from path)` for the `personalBusy` row, plus the
fork golden lines.

### 3. Supersede executed by Go

For a send Go claims with decision `supersede` (a retry, edit or regenerate
arriving while a Go turn runs, with no `source`), Go now does the stop phase
itself, before it forwards the frame. This is `serveSupersede` in Go's
per-client control queue:

1. `HoldStop(turn)`, the runner's late-row gate, as for a stop.
2. `/turn/tool-context/close {reason:'supersede'}`. Node holds the turn (as
   for a stop) and runs `closeGenerationContext` (abort, registry, processes,
   hooks). It then runs `settleStoppedRows` at once: Node's
   `stopGeneration(threadId,{superseded:true})` does the same, with no DB
   write and no broadcast. Node answers with the in-flight assistant row
   (`inflight`) that `regenerateRetryTarget` needs.
3. `Runner.Abort(turn)`.
4. Go forwards the frame with its claim and
   `superseded:{turnId, inflight}`.
5. prepareTurn sees `opts.goSuperseded`:
   - It feeds `regenerateRetryTarget` the target's `generating:true` and
     the `inflight` id.
   - If the registry slot is empty (Go closed it), it skips its own
     `stopGeneration` and logs
     `[Generation] … superseded turn already stopped by Go`.
   - If any other generation holds the slot, Node's own superseded stop
     runs as before.
   - The claim outcome is `supersede`.

The P0 point is the release (rule 7, postmortem 012). The held turn's
`releaseStoppedTurn` and `settleTurnEnd` run only after one of these:

- the new turn registers on the thread (`activeGenerations` `set` for that
  thread);
- the claim ends (`claim_end`, the prepare did not start a turn);
- `STOP_HOLD_MS` passes.

So `settleTurnEnd`'s safety net sees the thread taken over and never
broadcasts a bare `thread_generating:false` between the two turns. Go
releases its own gate after the queue drains and a fence, as for a stop.
Anything that fails (`stopped:false`, a bridge error) releases the gate and
forwards the frame unchanged, so Node supersedes as before.

Proof:
- Go logs `[genctl] thread T: supersede of go turn U executed by Go`.
- Node logs `superseded turn already stopped by Go`.
- `b26Claims` shows `supersede>supersede`.
- The gen-b25 "retry during a live turn" golden stays byte-identical
  (`message_updated stopped`, then the new row, no bare false), and so does
  a new TURNS edit-during-live-turn case.

### 4. `activeGenerations` readers on Go's registry

The 54 uses in electron/server.ts, grouped:

| group | uses | this wave |
|---|---|---|
| snapshot | `generatingSnapshotMessage` (client connect), the bridge `sync` | **moves** |
| fold/supersede decision | handleThreadSyncClientMessage's bg-resume fold check and claim outcome, prepareTurn's supersede and bg-resume stop | Go decides (B26) and executes supersede (step 3); Node's reads stay as the check |
| stop/close | `closeGenerationContext`, `stopGeneration`, cron stop, `isGenerationActuallyLive`, the safety net, `threadTakenOverByAnotherGeneration` | B28 (they are synchronous writers as well as readers) |
| busy refusals | delete thread, archive sweeps, rollback busy check, loop and goal checks, channel `isGenerating` hooks | B28 |
| turn lifecycle | prepareTurn's `set`, the retry shell, shutdown `clear` | stay in Node until turns are only Go's |

**The snapshot read moves.** Go keeps the registry's insertion order: a
`set` of a key that is already there keeps its place, and a delete followed
by a set moves the key to the end, as with a JS Map. When Node's
`generating_snapshot` for a client arrives over the bridge, Go builds the
`ids` from its registry and sends its own frame. Node's frame stays as the
mirror check:
- byte-identical: `[genreg] generating_snapshot served from Go's registry
  (n ids, agrees with Node's mirror)`;
- not identical (for example a Go turn's `EndGo` landed before Node's
  `delete`): Node's frame is sent and Go logs `disagrees with Node's mirror`.

The contract test opens clients while a Go turn runs and while idle, and
checks the "served from Go's registry" lines with 0 disagreements.

### Tests

- Go unit tests, with -race:
  - msgtree `parentFromPath`: the path's end, an empty path, a non-string
    end deferred, and a concurrent insert serialized;
  - genreg ordered keys;
  - genctl supersede: served, falls back, claim not released as "served";
  - the snapshot served or disagreeing.
- vitest: go-turn-bridge `tool-context/close` with
  `reason:'supersede'` (hold, release on new-turn set, release on claim
  end, timeout).
- Contract `TestCtGenB27*`, in all four modes, with a gen-b27 golden:
  - two steers in order;
  - the fork row on a busy main thread;
  - an edit and a regenerate while a Go turn runs;
  - the snapshot on connect.

  The log assertions run only in TURNS mode. The other three modes assert
  that none of these log lines appear.

## B27 result

Steps 1, 2 and 3 landed; for step 4 the snapshot group moved, the other
groups are the B28 plan below. Only `ALMA_GO_TURNS=1` changes behavior, and
only for a Go turn. In node, go and go-proxy modes the B27 contract test
asserts that none of its log lines (`parent from path`, `executed by Go`,
`already stopped by Go`, `appended to the main path by Go`, `row written by
Go`, `served from Go's registry`) appear; the full runs logged 0 of each.

| piece | commit |
|---|---|
| design | 0d447b8ec |
| msgtree `parentFromPath`: parent = the activePath's last id, depth = its length, read inside the `BEGIN IMMEDIATE` insert; a non-string end defers; unit tests (end, empty path, defer, concurrent inserts serialized) | 8c775ae91 |
| genctl `serveSupersede`: HoldStop, `tool-context/close {reason:'supersede'}`, `Runner.Abort`, gate release after a fence, the send forwarded with `superseded:{turnId, inflight}`; any failure forwards the frame unchanged; unit tests | 0cffbfb0a |
| Node: Go turns' steering rows and the personal main thread's `appendToMainPath` go through `appendAtPathEndViaGo` (row_insert `parentFromPath`, per-thread `goPathChain`, Node's `addMessage` if Go defers); `supersedeClose` holds the superseded turn's release until the new turn's `activeGenerations` set, the claim's end or `STOP_HOLD_MS`; prepareTurn's `goSuperseded`; vitest | a27997dcb |
| genreg insertion order (`Ordered()`, Map semantics; NodeSync takes Node's order); `generating_snapshot` built from Go's registry, compared byte for byte with Node's frame, Node's sent on any difference; unit tests | 9e8452e4a |
| contract `TestCtGenB27`, `gen-b27.golden.txt` (recorded in node mode) | 8c66107c8 |
| contract fix: Node's plugin update checker no longer reaches GitHub (`ALMA_TEST_PLUGIN_REGISTRY_URL` → closed loopback port) | 2927c3d42 |
| ROUTES.md, this section | (this commit) |

### P0 safeguards and what proves them

- **Rule 9 (path writes are one transaction).** A steering row or a fork
  row on a Go turn's thread is no longer placed from a parent Node read
  earlier: Go reads the path's end inside the insert transaction, and
  Node's Go-path writes on one thread run one at a time (`goPathChain`).
  - Unit: `TestInsertParentFromPath`, `TestInsertParentFromEmptyPath`,
    `TestInsertParentFromPathDefers`, `TestInsertParentFromPathConcurrent`
    (8 concurrent inserts end as one chain, depth = index), -race.
  - Contract (`b27Chain`, all four modes): after three steers during a slow
    stream, a retry, a regenerate and a fork on the busy main thread, every
    row on the activePath is the child of the row before it with depth = its
    index; the steering rows are in send order; rows and WS projection are
    byte-identical to node mode (gen-b27). TURNS: ≥3 `user row … (parent
    from path)` and `row written by Go` per steer section, `appended to the
    main path by Go` for the fork.
- **Rule 7 / postmortem 012 (no bare `thread_generating:false` between a
  superseded turn and its replacement).** The superseded Go turn's release
  waits for the new turn to register (or the claim to end, or 15 s).
  - Contract `b27NoBareFalse` (all four modes): from the retry/regenerate
    send to the new turn's `generation_completed`, the thread never reads
    `isGenerating:false` without a reason. TURNS: `supersede of go turn U …
    executed by Go`, `already stopped by Go`, `superseded turn … released
    (`, `supersede>supersede`, and the superseded turn ended
    (`b24TurnEnded`).
  - vitest `GoTurnBridge B27 (supersede executed by Go)`: the hold releases
    exactly once on `releaseSuperseded`; a turn not live any more is handed
    back (`stopped:false`) and an unreleased hold releases itself on the
    timeout; dispose releases without settling twice.
  - Unit `TestGoExecutedSupersede`, `TestGoExecutedSupersedeHandedBack`
    (the frame goes on unchanged and Node supersedes as before),
    `TestControlOfSupersede`.
- **The snapshot never shows a different set of generating threads.** Go
  sends its own frame only when it is byte-identical to Node's; otherwise
  Node's. Unit `TestSnapshotFrameFromRegistry`,
  `TestRegistryOrderedIsMapOrder`; contract: served from Go's registry while
  the main thread generates (listed) and idle (not listed), 0 disagreements
  over the whole TURNS run (171 served from Go).
- **Rules 1–9 on the client unchanged.** No `src/` app code changed;
  `threadStateLedger.test.ts` green. 0 vanish-guard lines in all runs.

### Deviations

- **The steering queue stays in Node** (as the design said). Its five
  writers (the fold, the Go-routed steer, channels, `answerBusyMainTurn`'s
  fallback, the stop's clear) and two readers (the runner's take,
  `settleTurnEnd`'s late follow-up) are B28 step 1.
- **Step 4: only the snapshot group moved.** The stop/close group and the
  busy refusals read and write `activeGenerations` synchronously; no proof
  was built for them this wave (B28 steps 2 and 3).
- **A steer that lands as its Go turn ends.** If the turn finished while
  Go wrote the steering row, `settleTurnEnd` has already run; `steerGoTurn`
  then starts the `steering-followup` turn itself (as `settleTurnEnd` would
  have) instead of leaving the row unanswered. Node's own steer path cannot
  hit this window (its write is synchronous).
- **gen-b27 projection of retry/regenerate drops `message_updated`
  lines.** The superseded turn's repeated `stopped` write lands before or
  after the new turn's second `thread_generating true` by timing, in every
  mode (seen in node mode too). The rows (with `stopped=`) are still in the
  golden.
- **A test reached an external service (found, fixed: 2927c3d42).** 20 s
  after boot Node's plugin update checker fetched the marketplace registry
  from raw.githubusercontent.com — in every mode, since the contract
  foundation. `MARKETPLACE_REGISTRY_URL` now honors
  `ALMA_TEST_PLUGIN_REGISTRY_URL` (unset in the app: unchanged), and
  contract.sh points it at a closed loopback port. The four full runs now
  log no external host (`https://auth.invalid` is a printed, never-fetched
  URL with a reserved TLD).
- Known flakes on the final HEAD: TestCtGenB23Control "double stop" failed
  once in node mode (the second stop's `message_updated stopped` arrived
  after the projection was taken; Node-only code, unchanged by B27) and
  passed alone three times; TestWsWorkspaceFileWatch failed once in
  go-proxy and passed alone.

### B28 plan

1. **Steering queue in genreg.** Per-turn queue in Go; each writer becomes a
   bridge frame (`steer_queue {push|clear}`) and the runner's take and
   `settleTurnEnd`'s late follow-up read it through the bridge, with Node's
   array as the mirror (compared, like the snapshot). Gate: gen-b23/b25/b26/
   b27 steering lines byte-identical in four modes; a TURNS test where a
   steer races the turn's end yields exactly one follow-up turn.
2. **Stop/close group** (`closeGenerationContext`, `stopGeneration`, cron
   stop, `isGenerationActuallyLive`, the safety net,
   `threadTakenOverByAnotherGeneration`): for a Go turn, the decision reads
   Go's registry through a synchronous mirror updated by Go's frames (no
   await inside the stop path); one function per commit, each with a TURNS
   contract test showing the reader saw Go's state (log line) and the
   gen-b23 golden byte-identical.
3. **Busy refusals** (delete thread, archive sweeps, rollback busy check,
   loop/goal checks, channel `isGenerating`): Go answers them for Go-owned
   routes (`Busy` = running or claimed); Node's own uses read the mirror.
   Gate: a TURNS test per refusal during a claimed-but-not-yet-running send
   (the window B26 closed for rollback).
4. **Edit (`replaceMessageId`) supersede**: already executed by Go via the
   same path; add an explicit gen-b27-style edit-during-live-turn case to
   the golden.
5. **Turn lifecycle** (prepareTurn's `set`, the retry shell, shutdown
   `clear`) stays in Node until turns are only Go's.

### Tests (final HEAD)

All on mac1 (`mac-run`) unless noted. The four full contract runs were on
2927c3d42; the only later code commit (5ffe3df63) changes one Go unit test.
Providers, auth, embeddings and the plugin registry point at mockllm or a
closed loopback port; the server logs of all four full runs contain no
external host (only the printed, never-fetched `https://auth.invalid`, 3×).

- Contract, full suite:
  - `ALMA_GO_TURNS=1` go: ok. 178 turns "streams in Go" (B26: 172), 365
    `[msgtree]` rows inserted in Go, 197 claims taken and 197 released
    (decisions: 177 turn, 15 fold, 5 supersede), 0 Go/Node disagreements,
    0 `[GoRow]` fallbacks; 17 rows `parent from path`, 13 steering rows
    written by Go, 4 rows appended to the main path by Go, 5 supersedes
    executed by Go (5 `already stopped by Go`); 171 snapshots served from
    Go's registry, 0 disagreements; GET while generating: 324 identical,
    0 differs; 0 vanish-guard lines.
  - node, go, go-proxy: ok, each with 0 claim, 0 `[msgtree]` and 0 B27
    lines. TestCtGenB23Control (node, "double stop": the second stop's
    `message_updated stopped` arrived after the projection) and
    TestWsWorkspaceFileWatch (go-proxy) failed once in the matrix run; node
    passed in three reruns and go-proxy in one rerun (full suites).
  - gen-b23, gen-b25, gen-b26 (+ get, window), threads-b22 and the new
    gen-b27 goldens are byte-identical in all four modes.
- Go: `go vet ./...` and `go vet -tags contract ./contract/` clean;
  `go test ./internal/... ./ai/...` ok; `-race -count=1` genreg, threads,
  threadshttp, turns, nodebridge, server, msgtree ok. The first
  `go test ./internal/...` panicked in threads: the new snapshot test reset
  the log writer to nil and a leftover harness goroutine logged (fixed in
  5ffe3df63, threads then ok ×3 and -race ×2). Windows (`win-run`) and
  Linux (`wsl-run -race`): genreg, threads, threadshttp, turns, msgtree,
  nodebridge ok.
- Node: `tsc -p tsconfig.node.json --noEmit` ok; vitest go-turn-bridge +
  generation-registry + `src/lib/threadStateLedger.test.ts`: 92/92.
- `routes.sh --check`: ok (ROUTES.md regenerated: TestCtGenB27 covers
  WS /ws/threads; line numbers moved).

Routes: 329 Go routes (server log "Go routes: 329", unchanged; B27 adds no
public route — `parentFromPath`, the supersede close and the snapshot
rebuild ride existing bridge frames). Of ROUTES.md's 733 rows, Node serves
398 (unchanged); WS /ws/threads' connect-time snapshot for a Go turn is now
Go's, but the socket was already Go's (it proxies to Node).

## B28 design

Generation control, step 6. As before, only `ALMA_GO_TURNS=1` changes
anything, and only for a thread whose generation a Go turn holds. In node,
go and go-proxy modes, and whenever TURNS is off, Node runs its code
unchanged and none of the B28 log lines (`[GenMirror]`, `[SteerMirror]`,
`[genreg] steer`) appear.

### 0. Go's registry state reaches Node: the mirror

The registry (genreg) learns everything Node does through ordered frames on
the bridge socket, but Node could not read what Go knows (claims, the owner,
and from step 1 the steering queue). B28 adds the reverse direction:

- **Sequence numbers.** In TURNS mode every registry-moving frame Node
  sends (`gen`, `steer`, `claim_end`, `turn_run`) carries `seq`, Node's own
  counter. Go applies the frame on the bridge's read goroutine and records
  `ack = seq`.
- **State frames.** After every change (an acked Node frame, a claim taken
  or released, a Go turn's end) Go sends `{op:"genreg", ver, ack, threads}`:
  the whole registry (running, owner, turn id, Node's generation id `gid`,
  claim count, steering ids per thread). It is built and written under one
  mutex, so frames arrive in `ver` order and each one is the complete state
  as of its `ack`. A claim's frame is written before the forwarded send, so
  Node sees the claim first.
- **Node's mirror** (`GoRegistryMirror`, generation-registry.ts) keeps the
  last frame. It is **caught up** when its `ack` equals Node's last sent
  `seq`: then every Node change has been applied in Go, and the mirror's
  `running`/`gid` must equal `activeGenerations` exactly. Each compare logs
  `[GenMirror] <site> thread T: agrees | DISAGREES (…) | lagging`. A
  decision uses Go's value when caught up and agreeing, and Node's own
  otherwise (counted; a DISAGREES is a test failure).
- **Generation ids.** `activeGenerations.set` gives each controller a gid
  (a WeakMap), carried on the `gen set`/`sync` frames, so the mirror compares
  the generation, not just the key (a stop of an old controller must not
  match a newer turn: `threadTakenOverByAnotherGeneration`).
- The mirror starts empty at each bridge (re)connect, after Node's sync
  frames; it is dropped when the socket closes.

### 1. The steering queue in genreg

- genreg holds `steers: thread → [message id]`. `pendingSteeringMessages`
  becomes `SteeringQueues` (a Map subclass, like `GenerationRegistry`): every
  `set`/`delete`/`clear` of any writer (the Node fold, the Go-routed steer,
  `steerActiveGeneration` for Node turns and channels, `answerBusyMainTurn`'s
  fallback, the stale sweep, the stop's clear, the Go fold's take,
  `settleTurnEnd`) emits `{op:"steer", action, threadId, ids, seq}`; a
  connect sends `steer sync` with every queue. Node keeps the message bodies
  (the model copy with its parts); Go keeps the ids and their order.
- **Reader 1, the runner's step check** (`steeringPending`): in TURNS the
  runner fences (every Node frame sent before the echo is applied) and reads
  Go's queue — no HTTP peek. The take (`/turn/steering {take}`) carries Go's
  queue; Node checks Go's list is a prefix of its own (`[SteerMirror] take
  … agrees | DISAGREES`) and takes its own queue (a steer that landed after
  the fence is newer, not wrong).
- **Reader 2, the late follow-up** (`settleTurnEnd`): the Go turn's finish
  carries Go's queue read after a fence; for a Go turn Node starts the
  follow-up when either queue is non-empty and logs the compare. A steer
  racing the turn's end yields exactly one follow-up: every start site
  deletes the queue first, on Node's one thread.

### 2. Stop/close group

For a Go turn's thread, each function reads the mirror (synchronously, no
await) and logs the compare; one commit per function, each with a TURNS
contract test proving the read:
`closeGenerationContext`, `stopGeneration`, the cron stop's owner check,
`isGenerationActuallyLive`, the `settleTurnEnd` safety net,
`threadTakenOverByAnotherGeneration`.

### 3. Busy refusals

`threadBusy(threadId, site)` = Node's `activeGenerations.has` **or** Go's
claim (mirror), in TURNS mode only; elsewhere exactly `activeGenerations.has`.
The claim is the window B26 closed for rollback: a send Go forwarded whose
prepare has not registered the turn yet. Sites: the notice 409, batch
delete's skip, Telegram's clear-inactive, rollback-files' busy answer, the
loop tick, goal start and evaluation, channels'/team's `isGenerating` and the
channel notice, cron's post-to-thread. Thread delete aborts rather than
refuses and stays as is (logged compare only). These are Node routes; Go's
own rollback already answers from `Busy` (B26).

### 4. Edit during a live turn

A golden case (gen-b28, recorded in node mode): an edit (`replaceMessageId`)
sent while a turn streams supersedes it; byte-identical in four modes, and in
TURNS the supersede is executed by Go.

### 5. Turn lifecycle stays in Node

prepareTurn's `set`, the retry shell and shutdown's `clear` are unchanged.

### Gates

Goldens gen-b23/b25/b26/b27 and threads-b22 byte-identical in four modes;
the new gen-b28 likewise. TURNS: ≥178 streams in Go, claims == releases,
0 `[GoRow]` fallbacks, 0 Go/Node disagreements, 0 shadow GET differences,
0 snapshot mismatches, 0 `DISAGREES` for every mirrored state. Unit tests
with -race; no external host in any log.

## B28 result

Generation control, step 6. All five steps landed; only `ALMA_GO_TURNS=1`
changes anything, and only for a thread Go is in (a bridged controller, Go
the owner, or a Go claim). In node, go and go-proxy the full suites log 0
`[GenMirror]`, `[SteerMirror]` and `[genreg] steer` lines.

| step | commit |
|---|---|
| design | e31d14a65 |
| 0. genreg keeps the steering queue, Node's generation ids and the acked seq; `{op:genreg}` state frames to Node (GoRegistryMirror) | 52c6e3b4b |
| 1. steering queue mirrored: Node's writers become `steer` frames, the runner reads Go's queue after a fence (no peek), take and turn end compare (`[SteerMirror]`) | 51ce6593c |
| 2a. `closeGenerationContext` (`genMirrorRead`, per-thread catch-up) | 2ddda7ebf |
| 2b. `stopGeneration` | 3dbf52b92 |
| 2c. cron stop owner check | 2d50031cd |
| 2d. `isGenerationActuallyLive` | 075f40b3d |
| 2e. `threadTakenOverByAnotherGeneration` + `genMirrorDefer` (a Go turn's end waits for Go's ack of its delete) | a05bdeda8 |
| 2f. `settleTurnEnd` safety net | b8a71650b |
| 3. busy refusals: `threadBusy` | 4e6fd9bd9 |
| 1 (gate). late steer in a held finish | 3e7be2509 |
| 4. gen-b28 golden: edit during a live turn | c2671adeb |
| ROUTES.md | 9addcd90c |

### P0 safeguards and what proves them

- **No decision is taken on a stale mirror.** A read is "agrees" only when
  Go acked every frame Node sent for the thread (`ack >= max(allSeq,
  threadSeq[T])`); otherwise it is `lagging` and Node's own state decides
  (as before B28). A disagreement always falls back to Node and is logged
  `DISAGREES`. Vitest `GoRegistryMirror` (caught-up, per-thread), contract
  `b28Clean` in every B28 test, and the full TURNS run: 1556 agrees,
  8 lagging, 0 DISAGREES.
- **A stop inside a send's claim window resets instead of missing the turn**
  (TestCtGenB28Stop: `go idle, 1 claim(s), node idle`, then
  `[Stop] No active generation`, the send's turn completes).
- **A superseded turn never touches its successor (rules 7, 011).** The
  taken-over check reads another generation id from Go's registry
  (TestCtGenB28TakenOver, TestCtGenB28Edit: no turn end reads its own id,
  0 follow-ups, `b27NoBareFalse`, the path is one chain).
- **A Go turn's end reads a caught-up registry.** `genMirrorDefer` runs the
  turn end after Go acks the finalize's delete (2 s cap, `did not ack`
  warning: 0 in the full run). TestCtGenB28SafetyNet: `safety net … agrees
  (go idle)`, no `[Safety]` reset.
- **Exactly one follow-up for a late steer.** TestCtGenB28LateSteer: a steer
  served by Go during `ct-hold-finish`; the turn end compares
  `go [id], node [id]` (agrees), one `[Steering] 1 steering message(s) left
  at turn end`, the steer on the path once and answered.
- **Busy callers see Go's claim window.** TestCtGenB28Busy: inside
  `ct-hold-user-row` the notice is 409 and batch delete skips the thread,
  both reads `go idle, 1 claim(s), node idle`.
- **Client rules 1–9 unchanged.** No `src/` change; `threadStateLedger.test.ts`
  green; 0 vanish-guard lines in all four runs.

### Deviations

- **Late follow-up decision.** The design said "follow-up when either queue
  is non-empty"; the code starts it on Node's queue and logs the compare.
  Under the prefix rule (Go's queue is a prefix of Node's) the two are the
  same, and 0 `DISAGREES` confirms it.
- **`threadBusy` in a lagging read** answers Node's `activeGenerations` or
  the mirror's claim (a claim can only make the answer more cautious).
- **8 lagging reads** in the full TURNS run: a turn end / safety net /
  `finalize error` read taken right after Node sent a new frame for the same
  thread (the next send's claim or a follow-up's `gen`), and one
  `busy delete` during a claim. Each fell back to Node's state; none is a
  disagreement. B29 can defer these too.
- **Thread delete** aborts Node's controller as before; its read is a logged
  compare only (`busy delete`).
- **Turn lifecycle** (prepareTurn's `set`, the retry shell, shutdown
  `clear`) stays in Node, as planned.

### B29 plan

1. **Lagging to zero.** Run the remaining sync readers (`finalize error`,
   the turn end after a follow-up's frame, `busy delete`) through
   `genMirrorDefer` or read Go's state for the frames up to the read's own
   seq; gate: 0 lagging in the full TURNS run.
2. **Go decides, Node mirrors.** With 0 disagreements over two waves, flip
   the stop/close group and `threadBusy` to Go's answer whenever caught up
   and drop Node's fallback compare to a debug log; the steering queue
   bodies move to Go (Node keeps a read-through cache).
3. **Turn lifecycle into Go.** prepareTurn's `set` becomes a Go registry
   write acked before the turn streams; the retry shell and shutdown
   `clear` follow; `activeGenerations` becomes a pure mirror.
4. **Busy routes in Go.** Serve `POST /api/threads/:threadId/notify`,
   `POST /api/threads/batch-delete` and `PUT /api/threads/:id/goal` from Go
   with `Busy` (running or claimed); goldens recorded in node mode.

### Tests (final HEAD)

All on mac1 (`mac-run`) on 9addcd90c (this PLAN.md commit only adds text).

- Contract, full suite, four modes: node, go, go-proxy, `ALMA_GO_TURNS=1`
  go — all ok, no flake this time. Goldens gen-b23, gen-b25, gen-b26
  (+ get, window), gen-b27, threads-b22 and the new gen-b28 byte-identical in
  all four.
- TURNS metrics: 190 turns "streams in Go"; 211 claims, 211 releases;
  0 `[GoRow]` fallbacks; 0 Go/Node disagreements; GET while generating
  393 identical, 0 differs; 180 snapshots from Go's registry, 0 disagree;
  `[GenMirror]` 1556 agrees / 8 lagging / 0 DISAGREES; `[SteerMirror]`
  170 agrees / 0 DISAGREES; 5 busy reads; 0 `did not ack`.
- Go: `go vet ./...`, `go vet -tags contract ./contract/` clean;
  `go test ./internal/... ./ai/...` ok; `-race -count=1` genreg, threads,
  threadshttp, turns, nodebridge, server, msgtree ok. Windows (`win-run`)
  and Linux (`wsl-run -race`): genreg, threads, threadshttp, turns, msgtree,
  nodebridge ok.
- Node: `tsc -p tsconfig.node.json --noEmit` ok; vitest generation-registry
  + go-turn-bridge + `src/lib/threadStateLedger.test.ts`: 97/97.
- `routes.sh --check` ok. External hosts in the four logs: 0 (only the
  printed, never-fetched `https://auth.invalid`, 12×).

Routes: 329 Go routes (server log "Go routes: 329", unchanged). Of
ROUTES.md's 733 rows Node serves 398 (unchanged; B28 adds no public route).

## B29 design

Generation control, step 7 (B28's B29 plan). As before only
`ALMA_GO_TURNS=1` changes anything; node, go (TURNS off) and go-proxy keep
Node's behaviour byte for byte (goldens), and in those modes the new log
lines do not exist.

1. **Lagging to zero: a read waits only for the frames that move what it
   reads.**
   - Node keeps two per-thread counters: `genSeq[T]` is the last frame that
     moves T's *generation* (`gen`, `turn_run`); steer frames and
     `claim_end` no longer count for a generation read. A sync still sets
     `allSeq`. `genMirrorRead` and `genMirrorDefer` compare against
     `max(allSeq, genSeq[T])`; `threadSeq` stays as the any-frame counter
     for the turn-end steer compare.
   - Claims are projected, not waited for: Go's state frames carry each
     thread's claim ids (`claimIds`), and Node keeps the ids of the
     `claim_end` frames it sent and Go has not acked. The read's claim count
     is Go's ids minus those, which is exactly Go's state once those frames
     land: a claim_end only removes its own claim.
   - Takeover reads (`finalize`, `finalize error`, `token limit`,
     `turn end`, `safety net`) of a turn Node streams itself are not
     mirror reads: Node is the single writer of that generation, and a
     claim on the thread says nothing about which generation holds it. They
     read Go only when the controller is bridged or Go owns the entry.
   - Gate: 0 `lagging` in the full TURNS run.
2. **Go decides; Node's compare is a debug log.**
   - When the read is caught up, Go's value is the answer, whatever Node
     holds; a disagreement is still logged as a `DISAGREES` warning. A
     lagging read (gate: none) keeps Node's state.
   - The `agrees` lines (per read and per frame ack) are written only with
     `ALMA_GEN_MIRROR_DEBUG=1`, which contract.sh sets so the suite can
     prove each read.
   - Steering-queue bodies stay in Node this wave (B30, see the result):
     moving them needs the runner's take to read bodies from Go, which is a
     new bridge protocol.
3. **Turn lifecycle, first step.** `turn_run` carries the generation id of
   Node's `set`. Go, which has applied the set before it (one socket, in
   order), checks its entry holds that id before handing the entry to the
   runner and logs `[genreg] thread T: turn X streams on gid G (set acked)`.
   A missing or different entry is a warning, and the owner stays Node's.
   Making prepareTurn's `set` a Go write, the retry shell and shutdown
   `clear` are B30.
4. **Busy routes in Go** (group `gen-b29`, registered in go mode, active
   only with TURNS; otherwise and on any doubt `ErrDefer` → Node):
   - `POST /api/threads/:threadId/notify`. Go validates the text exactly
     like `parseThreadNotice` (400), looks the thread up (404), and decides
     `Busy` (running or claimed) → 409 from Go. When the thread is idle,
     Node's `notify` op writes the row and broadcasts in one synchronous
     step. It re-checks first: a claim taken after Go's decision makes it
     409.
   - `POST /api/threads/batch-delete`. Go passes every thread that `Busy`
     holds (`busyIds`) to Node's `batch-delete` op, which runs the
     unchanged loop with `skip = goBusy ∪ (Node's own re-check)`.
   - `PUT /api/threads/:id/goal`. Go passes `Busy(id)` to Node's `goal-set`
     op, which runs `setGoalApi`'s logic with Go's answer at the
     "goal start" point (plus the same re-check).
   - Each route logs `[gen-b29] <route> thread T: busy|idle in Go`. Node's op
     logs `[GoBusy] <site> thread T: Go said idle, busy now` when its
     re-check overrides Go.
   - New golden `gen-b29`, recorded in node mode: notice while idle, 400,
     404, and 409 while a turn is held; batch delete skipping a held thread
     and deleting an idle one; PUT goal while held (started false) and while
     paused or edited.

Tests: a new contract test per item (TestCtGenB29*), Go unit tests (genreg
claim ids, the three handlers, turn_run gid) with -race, vitest for the
projection and the gen/steer seq split, and the full four-mode run on the
final HEAD.

## B29 result

Generation control, step 7. Steps 1, 2 and 4 landed whole, and step 3 landed
in part (the turn_run gid check). Only `ALMA_GO_TURNS=1` changes anything.
node, go and go-proxy keep Node's behaviour: every golden is byte-identical,
and their logs have 0 `[GenMirror]`, `[SteerMirror]`, `[gen-b29]` and
`[GoBusy]` lines (`b27Lines` / `b28Clean` check this in every B28/B29 test).

| step | commit |
|---|---|
| design | 52616cff3 |
| 1. reads wait only for gen frames (`GoFrameLedger`: `genSeq`, `allSeq`); claim ids projected from Go's `claimIds` minus unacked `claim_end`; takeover reads are generation-only for a turn Node streams | 2c8fb28b3 |
| 2. Go decides once caught up (agrees and DISAGREES both take Go's value; only lagging keeps Node's); `agrees` lines behind `ALMA_GEN_MIRROR_DEBUG=1` (contract.sh sets it) | 2c8fb28b3 |
| 3 (part). `turn_run` carries the set's gid; `genreg.GoOwnGen` owns only that generation | 2c8fb28b3, feedb27f1 |
| 4. Go serves notify, batch-delete and PUT goal with `Busy`/`BusyIDs` (group `gen-b29`); Node's threads-rt ops `notify`, `batch-delete` and `goal-set` write in one synchronous step with a re-check (`[GoBusy]`) | feedb27f1 |
| contract TestCtGenB29* + golden gen-b29 (node mode); TestCtGenB28Busy now expects Go's decision | 8e246b9cb |
| ROUTES.md | a17625bdf |

### P0 safeguards and what proves them

- **No decision on a stale mirror, and none left lagging.** A read is
  answered from Go only when Go has acked every gen/turn_run frame for the
  thread (`ack >= max(allSeq, genSeq[T])`). Claims are exact by projection,
  so a `claim_end` cannot make a read lag. Proof:
  - vitest `B29 GoFrameLedger`: the seq split, and the projection after
    prune;
  - genreg `TestStateClaimIDs`;
  - TestCtGenB29NoLag: back-to-back turns, 0 lagging reads for the thread;
  - full TURNS run: 1588 agrees, **0 lagging**, 0 DISAGREES (B28: 8
    lagging).
- **Go owns a turn only for the generation Node registered.** In
  `GoOwnGen`, a different gid or a missing entry is a `[genreg] WARN` and the
  owner stays Node's. Proof:
  - unit `TestGoOwnGen`;
  - TestCtGenB29NoLag: two lines `streams on gid … (set acked before
    turn_run)`, 0 WARN;
  - full run: 194/194 turns, 0 WARN.
- **A busy route cannot race a turn.** Go's Busy counts running and claimed
  threads, and it refuses or skips a busy one. When Go said idle, Node
  re-checks inside the same synchronous step as its write, so a claim taken
  after Go answered still makes the thread busy (`busy now (claimed
  since)`). Proof:
  - TestCtGenB29Busy: a 409 notice, batch delete that skips the held thread
    and deletes the idle one, a goal that starts no turn, then pause and
    edit keep the goal; once idle, the notice row lands at the end of the
    path; golden gen-b29 holds in all four modes;
  - TestCtGenB29ClaimNotify: inside `ct-hold-user-row` the notice is Go's
    409;
  - TestCtGenB28Busy: notice and batch delete inside the claim window;
  - TestCtGenB29GoalStart: on an idle thread the goal starts its opening
    turn, `idle in Go` from both sides;
  - unit `TestB29Notify`, `TestB29BatchDelete`, `TestB29Goal`: deferral
    without TURNS, the 400 and 404 cases deferred to Node, and the 500 when
    the bridge fails (the write is never re-sent).
- **Client rules 1–9 unchanged.** `src/` is untouched,
  `threadStateLedger.test.ts` is green, and the four logs have 0 vanish-guard
  lines.

### Deviations

- **Steering bodies stay in Node.** The runner's take would need a new
  bridge op to read bodies from Go (B30 below). The queue ids are still
  mirrored and compared: 173 agrees, 0 DISAGREES.
- **Step 3 is only the gid check.** prepareTurn's `set`, the retry shell
  and shutdown `clear` are still Node writes mirrored to Go.
- **Step 4: Go decides and Node writes.** The notice row, the deletes and
  the goal metadata are written by Node's ops, not by Go: deletes abort
  Node's controllers and the goal's opening turn is Node's
  `generateChatResponse`.
- **Log wording.** The design wrote `… streams on gid G (set acked)`. The
  code keeps B24's `owner go (turn X)` line, which tests parse, and adds
  `turn X streams on gid G (set acked before turn_run)`. The design's
  `[GoBusy] … Go said idle, busy now` is logged as `idle in Go, busy now
  (claimed since)`; it never fired in the suite.
- **The 400 and 404 of notify, and every body Go cannot judge for sure, are
  Node's (ErrDefer).** Go only claims a valid text it can prove valid.

### B30 plan

1. **Steering bodies into Go.** genreg keeps the queued messages, not only
   the ids. The runner's take (`steering-take`) reads them from Go through
   the turn socket. Node's `steeringQueues` becomes a read-through cache fed
   by state frames. Gate: TestCtGenB28LateSteer/LiveCheck, with `[SteerMirror]`
   reporting 0 DISAGREES and Node's take reading bodies from Go.
2. **prepareTurn's `set` becomes a Go write.** Node asks Go (`gen-set`,
   acked) before the turn streams and registers `activeGenerations` from the
   ack; the retry shell (`beginRetry`) and shutdown `clear` follow;
   `activeGenerations` becomes a pure mirror. Gate: 0 lagging, 0
   `[genreg] WARN`, and the turn_run gid always equals the acked set.
3. **Busy writes in Go.** Go inserts the notice row itself (msgtree, the
   path appended in one transaction, rule 9) and broadcasts through the
   existing row_inserted path. Batch delete runs Go's delete for threads with
   no Node controller. The goal metadata write moves to Go, and the opening
   turn still goes through Node's send path until B31.
4. **Drop the debug compare.** After two waves with 0 DISAGREES, remove
   Node's per-read compare and keep only lagging and disagreement counters.

### Tests (final HEAD)

All on mac1 (`mac-run`) on a17625bdf. This PLAN.md commit only adds text.

- Contract, full suite, four modes: node, go, go-proxy and `ALMA_GO_TURNS=1`
  go, all ok. Goldens gen-b23, gen-b25, gen-b26 (+ get, window), gen-b27,
  gen-b28, threads-b22 and the new gen-b29 are byte-identical in all four.
- TURNS metrics:
  - 194 turns "streams in Go";
  - 215 claims, 215 releases;
  - 0 `[GoRow]` fallbacks;
  - 0 Go/Node decision disagreements;
  - GET while generating: 423 identical, 0 differ;
  - 184 snapshots from Go's registry, 0 disagree;
  - `[GenMirror]` 1588 agrees, **0 lagging**, 0 DISAGREES;
  - `[SteerMirror]` 173 agrees, 0 DISAGREES;
  - 194 `streams on gid … set acked`, 0 `[genreg] WARN`;
  - 42 `[gen-b29]` and 28 `[GoBusy]` lines, 0 re-check overrides;
  - 0 `did not ack`.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract/` are clean;
  - `go test ./internal/... ./ai/...` is ok. TestPTYResizeAndInput hit a
    TempDir cleanup flake once; the rerun and `-count=3` alone pass;
  - `-race -count=1` is ok for genreg, threads, threadshttp, turns,
    nodebridge, server and msgtree;
  - Windows (`win-run`) and Linux (`wsl-run -race`) are ok for genreg,
    threads, threadshttp, turns, msgtree and nodebridge.
- Node: `tsc -p tsconfig.node.json --noEmit` is ok. vitest for
  generation-registry, go-turn-bridge and `src/lib/threadStateLedger.test.ts`
  passes 99/99.
- `routes.sh --check` is ok. External hosts in the four logs: 0. The only
  URL is the printed, never-fetched `https://auth.invalid`, 3× per log.

Routes: 332 Go routes (server log "Go routes: 332"; B28 had 329, +3). Of
ROUTES.md's 733 rows, Node serves 395 (B28: 398). The three B29 routes are
Go's only with TURNS; otherwise Go defers them to Node.

## B30 design

Generation control, step 8. Everything below changes behaviour only for
Go-bridged turns with `ALMA_GO_TURNS=1`. With TURNS off, in go-proxy mode and
in node mode, every frame, route and write is B29's.

### 1. Steering bodies in Go

- Node's `{op:"steer"}` frames also carry `msgs`, the queued messages as
  Node holds them, aligned with `ids`. This covers set and the connect's
  sync, which gets `bodies` per thread. A frame whose bodies serialize
  above 1 MiB sends the ids only.
- genreg keeps the bodies (`json.RawMessage`, verbatim) next to the ids.
  When a set arrives without bodies, or with a count that differs from the
  ids, Go drops that thread's bodies, so Go never holds a stale body. The
  state frame to Node still carries the ids only.
- The runner's take (`steering-take`) reads ids and bodies from ONE
  registry snapshot, taken after the fence it already does. It sends them
  as `queue` + `bodies`.
- Node's take (`goTurnTakeSteering`) folds Go's bodies:
  - For each position where Go's id equals Node's and the JSON text of
    Go's body equals `JSON.stringify` of Node's message, it uses Go's body.
  - Newer steers that Go has not seen yet stay Node's, because the take is
    a prefix read.
  - Any other mismatch is logged as `[SteerMirror] take … DISAGREES` and
    Node's bodies are used.
  - Each take logs
    `[SteerMirror] take thread T: N bodies from Go, M from Node`.
- Node's map stays the fallback cache. Making it a pure read-through (no
  Node copy) is B31.

### 2. prepareTurn's set (deferred to B31, with the reason)

The set is synchronous inside prepareTurn, followed by
`isGenerating:true` in the same tick. Turning it into an acked Go write
means an `await` inside prepareTurn, and every reader between the set and
the ack would see a thread that is neither Node's nor Go's. B28/B29
already order turn_run after the set's ack (194/194 `set acked`, 0 WARN).
B30 adds the check that keeps that true. Planned for B31:

- the set becomes `gen-set` acked;
- the retry shell follows;
- the shutdown clear follows.

### 3a. The notice row written by Go (POST /api/threads/:threadId/notify)

1. Go decides busy as in B29. When the thread is idle, it takes
   `genreg.BeginWrite(thread)`:
   - Under the registry lock, a thread that is Busy (running or claimed)
     fails the write, which answers 409 as before.
   - Otherwise the thread's write count goes up.
   - While the count is above 0, `forward()` of a claimed send for that
     thread waits, bounded to 10 s, logged. The claim itself is still
     taken on the read goroutine.
   - So a send that arrives during the write reaches Node after the row,
     the path and Node's broadcast. It sees the notice as the path's end,
     exactly as if the notice had come first.
2. msgtree.Insert writes the row in ONE transaction:
   - ParentFromPath with a new `KeepDepth` option, because Node's
     threadNoticeCore leaves depth 0;
   - the activePath append;
   - updated_at;
   - a new `RequireIdle`: `chat_threads.is_generating` must be 0 inside
     the transaction, otherwise ErrDefer. Node writes isGenerating in the
     same tick as its activeGenerations.set, so a turn Node starts by
     itself is seen even before its gen frame reaches Go.
3. The bytes are Node's:
   - id `${threadId}--${generateId()}` (dbrow.NewID's shape);
   - message `{"id":…,"role":"assistant","parts":[{"type":"text","text":…}]}`,
     with the text JS-trimmed (jsonx.TrimJS) and written with jsonx;
   - metadata `{}`, slot = id, parent = the path's end, depth 0,
     parentToolCallId null.
   - A body with a lone-surrogate escape is ErrDefer.
4. After the commit, Go calls a new threads-rt op
   `notice-added {threadId, messageId}`. Node runs indexInsertedMessage,
   then broadcasts `message_added` with `enrichMessageForBroadcast(row)`.
   The broadcast bytes and the indexing are therefore Node's code. Go then
   answers `{ok:true, messageId}`. The write gate is released only after
   that answer, so the broadcast precedes any held send.
5. Any ErrDefer falls back to B29's Node `notify` op, which runs Node's
   re-check and Node's write. A failed `notice-added` call still answers
   200, because the row is committed; the indexing is then lost until the
   next reindex, logged.
6. Proof:
   - golden `gen-b30`, recorded in node mode. It holds the row's columns
     with the random id and the times normalized, the message JSON
     verbatim, the path append, and the `message_added` frame;
   - logs `[gen-b30] notify thread T: Go wrote row R` and
     `[GoNotice] thread T: row R indexed and broadcast`;
   - a contract test with a claimed send held across the write (the ct
     row hold) proves the gate.

### 3b, 3c (B31)

Batch delete stays in Node: deleteThreadCore has in-memory side effects
(the ACP session, terminals, the diff cache, trashing the workspace).
The goal metadata write stays in Node: setGoalCore's createGoal/pause/edit
merge and its opening turn go through Node's send. Both are in the B31 plan
with their gates.

### 4. Node's per-read compare becomes sampled

B28 and B29 both ran with 0 DISAGREES.

- When Go is caught up, `genMirrorRead` takes Go's answer and compares it
  with Node's on 1 read in 32 per site. The onGoRegistryFrame full-state
  compare is sampled the same way.
- `ALMA_GEN_MIRROR_DEBUG=1`, which contract.sh sets, compares every read
  as before.
- Lagging is always detected and logged, because it is not a compare.
- Counters `{reads, compared, disagrees}` are logged every 1000 reads and
  at shutdown.
- A vitest test proves the sampler: debug compares every read, and without
  debug 1 in N is compared.

### Gates

The B29 gates hold: goldens byte-identical, the P0 contracts in four modes,
and the TURNS metrics. Two of the B29 notify log lines change: Go now
writes the row, so TestCtGenB29Busy asserts `[gen-b30] … Go wrote` and
`[GoNotice] …` instead of `Node writes` / `[GoBusy] notify … idle`. The
gen-b29 golden is unchanged.

## B30 result

Generation control, step 8. Steps 1, 3a and 4 landed. Step 2 (prepareTurn's
set, the retry shell and shutdown clear), 3b (batch delete) and 3c (goal
metadata) stay in Node, as the design said, with the B31 plan below. Only
`ALMA_GO_TURNS=1` changes anything. In node, go and go-proxy, every golden is
byte-identical, and their logs have 0 `[GenMirror]`, `[SteerMirror]`,
`[gen-b29]`, `[gen-b30]`, `[GoNotice]` and `[GoBusy]` lines.

| step | commit |
|---|---|
| design | bc34fa7a9 |
| 1. steer bodies ride Node's steer frames into genreg (1 MiB cap per queue; a set without bodies, or with a count that differs from the ids, drops Go's copy); the runner's take reads ids and bodies from one snapshot; Node folds Go's bodies against its own queue (`[SteerMirror] take … N bodies from Go, M from Node`) | 60e18f658 |
| 3a. Go writes the idle notice row: `genreg.BeginWrite` gate, one msgtree transaction (`KeepDepth`, `RequireIdle` re-checks `is_generating`, the path append), Node's bytes; threads-rt `notice-added` indexes and broadcasts with Node's code; a claimed send waits for the open write; contract TestCtGenB30* + golden gen-b30 (node mode); TestCtGenB29Busy expects Go's write | 2642da398 |
| 4. Node's mirror compare is sampled (1 in 32 per site, the first included; `ALMA_GEN_MIRROR_DEBUG=1` compares every read); lagging is checked on every read; counters every 1000 reads and at `stop()` | a2f4bcd0c |
| ROUTES.md | 177b179da, e92e35b24 |

### P0 safeguards and what proves them

- **Go never hands Node a stale or foreign steer body.** Go keeps bodies
  only while their count equals the ids; a set without bodies (over the
  cap, an older client) drops them. Node uses a Go body only where the id
  and the JSON text both equal its own; anything else stays Node's and a
  mismatch is a DISAGREES. Proof:
  - genreg `TestSteerBodies`, turns `TestRunSteeringBodiesFromRegistry`,
    threads `TestMirrorSteerBodies`;
  - vitest `B30 steering bodies` (set, sync, the cap, the fold, a
    mismatch) and the go-turn-bridge `steering()` test;
  - TestCtGenB30SteerBodies: `1 bodies from Go, 0 from Node`, and the
    steered text reaches the model;
  - TestCtGenB30SteerOverCap: a 1 MiB steer sends ids only, logs
    `0 bodies from Go, 1 from Node`, and the turn still gets the text;
  - full TURNS run: 13 takes with bodies from Go, `[SteerMirror]` 179
    agrees, 0 DISAGREES.
- **The notice row cannot race a turn, and a turn cannot race the
  notice.** BeginWrite fails under the registry lock when the thread is
  running or claimed (409, as B29). Inside the transaction `RequireIdle`
  re-reads `chat_threads.is_generating`, which Node writes in the same tick
  as its own set, so a turn Node starts by itself defers the write to
  Node's B29 op. While the write is open, a claimed send's forward waits
  (bounded 10 s, logged), so it reaches Node after the row, the path and the
  broadcast. Proof:
  - unit `TestBeginWrite`, `TestBeginWriteRace` (genreg),
    `TestInsertKeepDepth`, `TestInsertRequireIdle` (msgtree), `TestB30Notify` (threadshttp: busy 409, is_generating
    fallback to Node's op, the gate held across the fallback);
  - TestCtGenB30WriteGate: a send during a held notice write (the
    `ct-hold-notice` row hold) lands with path notice, user, assistant; the
    user row's parent is the notice; `[genctl] send … waited 1.4s for a Go
    write`;
  - TestCtGenB29Busy and TestCtGenB29ClaimNotify: 409 inside a turn and
    inside a claim, unchanged.
- **Go's bytes are Node's.** The row id shape, the message JSON (JS trim,
  jsonx with raw U+2028), metadata `{}`, slot = id, depth 0, the path
  append and the `message_added` frame. Proof: golden gen-b30, recorded in
  node mode, byte-identical in all four modes (an empty thread and a notice
  after a turn with a tricky unicode text, the raw DB row, the active path,
  the frame); `TestB30Notify` checks the exact row JSON.
- **Sampling does not hide a lag or a disagreement.** Lagging is decided
  before the sampler and always answers with Node's state; every compared
  DISAGREES is counted and logged. Contract runs compare every read.
  Proof: vitest `B30 MirrorSampler` (debug compares all, 1 in N per site
  with generation ids folded, nothing reported before a read); full TURNS run 1630 agrees, 0 lagging,
  0 DISAGREES.
- **Client rules 1–9 unchanged.** `src/` is untouched,
  `threadStateLedger.test.ts` is green, and the four logs have 0
  vanish-guard lines.

### Deviations

- **Step 2 deferred** (the design's reason): an acked `gen-set` puts an
  `await` inside prepareTurn between the set and `isGenerating:true`.
  B30 keeps the B29 check that turn_run follows the acked set: 198/198
  `set acked before turn_run`, 0 WARN.
- **3b and 3c stay in Node** as designed: deleteThreadCore's in-memory
  side effects and setGoalCore's opening turn.
- **The sampler line is absent from the contract logs.** The suite
  restarts Node once (the StartupRecovery tests), so each Node process
  compared 820 and 810 reads, below the 1000-read report, and the harness
  kills Node without `stop()`. The counters are proved by vitest; with
  debug on, every read prints its own agrees line anyway.
- **Node still keeps its steer copy.** Bodies from Go are used where they
  agree; Node's map is the fallback. A pure read-through is B31.
- **A failed `notice-added` still answers 200** (the row is committed);
  never seen in the suite.

### B31 plan

1. **prepareTurn's set as an acked Go write.** Split prepareTurn: the
   synchronous half claims the thread (`isGenerating:true` and a pending
   entry in activeGenerations that every reader treats as running), the
   async half sends `gen-set`, waits for the ack and fills the entry from
   it. Gate: 0 lagging, 0 `[genreg] WARN`, turn_run's gid equals the acked
   set on every turn, and a new contract test reads busy between the set
   and the ack.
2. **The retry shell and shutdown clear follow** through the same op;
   activeGenerations becomes a pure mirror of Go's state frames.
3. **Batch delete in Go** for threads with no Node controller: Go deletes
   the rows (one transaction) and calls a threads-rt `deleted` op for
   Node's in-memory side effects (ACP session, terminals, diff cache,
   workspace trash). Gate: a golden of the rows and frames, recorded in
   node mode, and TestCtGenB29Busy's skip of the held thread.
4. **Goal metadata in Go.** Go writes createGoal/pause/edit's merge with
   the same write gate; the opening turn still goes through Node's send.
   Gate: golden of the metadata JSON and the goal frames.
5. **Steer read-through.** Node's take reads Go's bodies only; Node's map
   holds just what Go has not acked yet. Gate: 0 `M from Node` outside the
   over-cap case.
6. **Drop the debug compare** in contract runs after B31 is also 0
   DISAGREES: keep only the sample, lagging and counters.

### Tests

All on mac1 (`mac-run`) on e92e35b24; this commit only adds text, and the
four modes were run again on it.

- Contract, full suite, four modes: node, go, go-proxy and
  `ALMA_GO_TURNS=1` go, all ok. go-proxy failed once under load with the
  failing test's name cut off by an output filter; the rerun passed.
  Goldens gen-b23, gen-b25, gen-b26 (+ get, window), gen-b27, gen-b28,
  gen-b29, threads-b22 and the new gen-b30 are byte-identical in all four.
- TURNS metrics:
  - 198 turns "streams in Go" (B29: 194; B30's tests add 4);
  - 221 claims, 221 releases;
  - 0 `[GoRow]` fallbacks;
  - 0 Go/Node decision disagreements;
  - GET while generating: 376 identical, 0 differ;
  - 188 snapshots from Go's registry, 0 disagree;
  - `[GenMirror]` 1630 agrees, 0 lagging, 0 DISAGREES;
  - `[SteerMirror]` 179 agrees, 0 DISAGREES, 13 takes with bodies from Go;
  - 198 `set acked before turn_run`, 0 `[genreg] WARN`, 0 `did not ack`;
  - 20 `Go wrote row`, 20 `[GoNotice]`, 0 deferred to Node, 1 send that
    waited for a Go write;
  - 25 `[gen-b29]` and 11 `[GoBusy]` lines.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract/` are clean;
  - `go test ./internal/... ./ai/...` is ok;
  - `-race -count=1` is ok for genreg, threads, threadshttp, turns,
    nodebridge, server and msgtree;
  - Windows (`win-run`) and Linux (`wsl-run -race`) are ok for genreg,
    threads, threadshttp, turns, msgtree and nodebridge.
- Node: `tsc -p tsconfig.node.json --noEmit` is ok. vitest for
  generation-registry, go-turn-bridge and `src/lib/threadStateLedger.test.ts`
  passes 107/107.
- `routes.sh --check` is ok. External hosts in the four logs: 0. The only
  URL is the printed, never-fetched `https://auth.invalid`, 3× per log.

Routes: 332 Go routes (server log "Go routes: 332", unchanged). ROUTES.md's
733 rows are the same as B29's, so Node still serves 395 of them. B30 moves
writes, not routes.

## B32 design — media routes (image, presentations, generative-ui, gallery cache; the proxies)

Scope: the media groups that PLAN.md listed as "stays — generation". Each
route below keeps one writer. Go answers only the cases it can prove
byte for byte, and returns ErrDefer before any write or side effect
otherwise. The heavy pieces (provider image SDKs, plugin runtimes, the
PowerPoint renderer, the presentation state store) stay in Node behind
narrow `/__alma_go/*` bridges. The bridge code is in one new file,
`electron/go-media-bridge.ts`. `setupGoBridgeRoutes` gets one
registration call, so the B31 send/turn code in server.ts is not touched.

### 1. POST /api/generative-ui/document (group generative-ui): all Go

- `assembleDocument(html, isDark === true)` has a boolean theme, so it
  is a fixed prefix + html + a fixed suffix, one pair per theme. The
  override CSS is ''.
- `scripts/gen-genui-template.sh` imports the frozen
  `src/components/generative-ui/assemble-document.ts` with Node's type
  stripping (like gen-agent-defaults.sh). It splits the two documents on
  a marker and writes `internal/genui/template.json`, which Go embeds.
  `--check` fails when the file is stale.
- Validation: `typeof html !== 'string'` gives 400 `html is required`.
  A body that is not a JSON object defers to Node (httpx.JSONBody).
- A node-mode golden records the exact bytes of both documents.

### 2. GET /api/gallery/cache/{*path} (group gallery): Go for the plain case

`express.static(galleryCacheDir, {maxAge:'1d'})` mounted at
/api/gallery/cache. Go serves a regular file under
`<dataDir>/gallery_cache` the way team.SendFile does, with
`Cache-Control: public, max-age=86400`: Accept-Ranges, Last-Modified, a
weak ETag `W/"size-mtimeMs"` (both hex), Content-Type and Content-Length.
It defers to Node for every case where serve-static behaves differently,
or where Go would have to reproduce its fallthrough:
- conditional or Range headers;
- a raw path with `%`, `\`, `:`, `//`, a trailing slash, or a segment
  that is empty, `.`, `..` or starts with a dot (dotfiles: 'ignore'
  falls through to the 404 route);
- a missing or non-regular file;
- an extension outside png/jpg/jpeg/gif/webp, or one that is not lower
  case.

Node's `[Gallery] START/END` log lines are not reproduced.

### 3. GET /api/image/models (group image): Go plus two bridges

This is getImageModels in order:
1. The Gemini listing: Go's plain-fetch variant of netFetcher.
   - A global fetch goes through GlobalProxyRoutingDispatcher, so it has
     the same proxy/IPv4/CA as networkFetch, but no retries, no timeout
     and no settings User-Agent.
   - A URL undici would parse differently (parseFetchURL) defers before
     the request is sent.
   - The JS filter is emulated on the parsed body, including what
     throws: any throw skips Gemini, as Node's catch does.
   - A br or zstd body is the only case that defers after the request
     (Node then fetches again); this is documented.
2. DB providers: the capability lookups go through the existing
   `/__alma_go/model-capabilities` (withOverridesSync with Node's
   options). isImageModelForPicker is ported:
   - ASCII-only case folding, which is what `/i` without `u` does;
   - JS `\s` and `.`;
   - the imagen lookarounds by hand.
   - Shapes on which Node would throw (non-array availableModels, a null
     entry, a non-string enabled id) defer.
3. Plugin providers: a new bridge, `/__alma_go/image/plugin-models`. It
   runs the step-3 loop, with its own try/catch, in a function shared
   with getImageModels, so the two cannot drift.

pickAutoImageModel is ported. Lowering ASCII only is exact here: the only
non-ASCII characters that JS lowers into ASCII are U+0130 (to `i̇`) and
U+212A (to `k`), and neither can complete a priority needle.

### 4. POST /api/image/generate (group image): Go validation, Node generation

- Go does:
  - `model is required`, `prompt is required`;
  - parseModelString;
  - the plugin-only 400.
- `/__alma_go/image/generate` does the rest:
  - it answers `{found:false}` for the 404, or the result (`{dataUrl}`),
    or `{error}` for the 500;
  - it filters refs and aspectRatio exactly as Node does.
- Node does not abort on a client hang-up, so the bridge call runs on
  `context.WithoutCancel` with no client timeout.

### 5. POST /api/presentations/model and /preview (group presentations)

- Go does the validation chain in Node's order, with the same messages:
  - getWorkspaceById, remoteHostId;
  - `path.resolve` and `path.relative` (POSIX, lexical; a relative
    workspace path defers, because Node's cwd is not Go's);
  - the Access denied check, `.pptx`, existsSync.
- Node keeps the presentation state store, the element model builder
  and the renderer:
  - `/__alma_go/presentations/model` returns `{presentation}`, or
    `{error}` for the 500;
  - `/__alma_go/presentations/preview` returns `{result}`, or
    `{error:{name,message}}`.
- Go maps errors to statuses with Node's rules: AbortError gives 409,
  then 413, 503 and 504 by message, otherwise 500 "Failed to render…".
- A client hang-up cancels the preview bridge request. Node aborts its
  controller when the bridge response closes before it ends, which is
  what Node does today on `res.close`.
- Non-string workspaceId values, and Windows (path.win32 semantics),
  defer.

### 6. The proxies (proxy, anthropic-proxy): stay in Node, with the reasons

`/proxy/:id/responses`, `/proxy/:id/v1/responses` and
`/anthropic-proxy/:id/v1/messages` are protocol converters, not HTTP
surface:
- responses-api.ts (1019 lines): zod validation, whose `details` issues
  are part of the 400;
- anthropic-api.ts (1354 lines);
- google-anthropic-proxy.ts (683 lines);
- the openai SDK's request shaping;
- Copilot token exchange;
- ACP session mapping (acpSessionManager);
- plugin providers.

A Go surface whose only job is to call a Node converter would be a second
writer of the same stream, for no gain. The two known bugs therefore stay
as they are and are not fixed this wave:
- a client hang-up does not abort the upstream request;
- an upstream error in a stream ends as 200 + `[DONE]`.

The reason: a fix is only allowed behind a Go path, and there is none.
Both are recorded as the first step of a future proxy port.

### Tests

- New contract tests with node-mode goldens (`CT_UPDATE_GOLDEN=1` in node
  mode, compared byte for byte in go, go-proxy and TURNS), using loopback
  fakes only:
  - genui (light, dark, validation);
  - gallery cache (200 headers + bytes, HEAD, a 304 / Range defer, a
    missing file);
  - image models (Gemini success, Gemini non-OK, Gemini bad JSON,
    unreachable Gemini, legacy-name and capability matches, best);
  - image generate (validation, unknown plugin);
  - presentations (the validation ladder, a remote workspace, a missing
    file, a non-pptx file, an existing pptx with no renderer, no state).
- Go unit tests run with `-race` for the new code: the regex and best
  pick, the gallery path rules, the genui template, the Gemini filter
  emulation.

## B32 result

Six routes moved to Go. Go now has 338 routes (the server log says "Go
routes: 338"; B31's base had 332, so +6). ROUTES.md still has 733 rows, and
Node now serves 389 of them (B30: 395).

| route | Go does | stays in Node | commit |
|---|---|---|---|
| POST /api/generative-ui/document | everything: two fixed templates, generated from the frozen `assemble-document.ts` (`gen-genui-template.sh`, `--check` passes) | non-object bodies (deferred) | fb3fc94b2 |
| GET /api/gallery/cache (USE mount) | a plain read of a lower-case png/jpg/jpeg/gif/webp file: GET, HEAD and query strings, with serve-static's headers (weak ETag `W/"size-mtimeMs"`, Last-Modified, `public, max-age=86400`) | conditional and Range headers; dotfiles, directories (the 301 to `e.png/`), missing files, `%`, `\`, `:`, upper-case or other extensions; Node's `[Gallery]` log lines | 7381721b0 (+ team.SendStatic) |
| GET /api/image/models | the Gemini listing (plain fetch), isImageModelForPicker, pickAutoImageModel, `{models,best,hasGoogle}` in Node's key order | capability lookups (existing `/__alma_go/model-capabilities`); plugin providers (`/__alma_go/image/plugin-models`, a function shared with getImageModels) | 7a4f0868c |
| POST /api/image/generate | validation, parseModelString, the plugin-only 400, the 404/500 mapping | the plugin lookup and generation (`/__alma_go/image/generate`, on WithoutCancel, as Node ignores a hang-up) | 7a4f0868c |
| POST /api/presentations/model | the validation ladder, the workspace lookup, remote → `{presentation:null}`, the path checks | the state store and the element model builder (`/__alma_go/presentations/model`) | f4c4f2d0d |
| POST /api/presentations/preview | the ladder, remote → 422, the path, `.pptx` and existence checks, error → status mapping; a hang-up cancels the bridge call | the renderer (`/__alma_go/presentations/preview`, which aborts on bridge close) | f4c4f2d0d |

Bridge and wiring: 598f19a2b (`electron/go-media-bridge.ts`, a single
registration in setupGoBridgeRoutes, getImageModels' plugin step factored
out; the B31 send/turn code is not touched). Tests: b071acef8, 515daad82.

**The proxies stay in Node** (`/proxy/:id/responses`, `/proxy/:id/v1/responses`,
`/anthropic-proxy/:id/v1/messages`), as design §6 says. Neither known bug is
fixed, because there is no Go path to put a fix behind:
- a client hang-up does not abort the upstream request;
- an upstream error in a stream ends as 200 + `[DONE]`.

Deviations:
- `contract.sh` now exports `ALMA_PRESENTATION_RENDERER_PATH=$sandbox/no-renderer`.
  Without it, a preview of an existing .pptx makes Node's renderer resolver
  download LibreOffice from an external host. With it, both servers answer
  the same deterministic 500 ("… points at <sandbox>/no-renderer, which is
  not an executable file"). Because of this, the preview bridge's success
  path is proved only by unit tests with a fake bridge, not end to end.
- A br/zstd-encoded Gemini listing defers after Go has already fetched it,
  so Node fetches again. A real Gemini endpoint does not answer that way to
  `accept-encoding: gzip, deflate`.
- ed8cf7453 fixes a test-only data race in `internal/updatehost`, which
  dates from before B32. The fake host's fields were written without its
  lock while a timed-out request was still in ServeHTTP, so
  `go test -race ./internal/...` failed.

Tests (final HEAD ed8cf7453):
- TestCtMediaB32 + golden `media-b32.golden.txt` (349 lines, recorded in
  node mode) covers:
  - genui: validation, plus the light and dark documents (sha256 and
    headers);
  - the gallery cache: GET, HEAD, query, webp, upper-case JPG, txt,
    dotfile, directory, missing, `%2e`, If-None-Match → 304,
    Range → 206, If-Modified-Since → 304, with all headers;
  - image models against a loopback fake Gemini, including the exact
    request line and headers Node sends (`user-agent: node`,
    `accept-language: *`, `sec-fetch-mode: cors`). Cases: ok, a `/v1beta//`
    base, disabled, an empty key, BOM, 500, bad JSON, `models:null`, two
    throwing shapes, a null root, 404, unreachable `127.0.0.1:9`; plus the
    legacy-name, capability and override matches and `best`;
  - image generate: validation, the plugin-only 400, the unknown-plugin 404;
  - presentations: both ladders, a remote workspace, `..` paths, external
    paths, a non-pptx file, `.pptx` alone, a missing `.PPTX`, a 200-unit
    surrogate-pair session id, and an existing deck with no renderer.

  It is byte-identical in node, go, go-proxy and TURNS. The go-mode server
  log shows that Go served every case it claims; Node saw only the
  deferrals listed above.
- contract node: ok. contract go: ok. contract go-proxy: one failure,
  TestCtMCPServersCRUD (a known flake under load), which passes when rerun
  alone. TURNS (`ALMA_GO_TURNS=1`, go): ok, with "streams in Go" = 198.
- `go vet ./...` (and `-tags contract ./contract/`): ok.
- `go test -race -count=1 ./internal/... ./ai/...`: ok.
- win-run `go test` and wsl-run `go test -race` for genui, gallery,
  presentations, providers, nodebridge and team: ok.
- `tsc -p tsconfig.node.json --noEmit`: ok.
- vitest: 456 files passed, 1 failed (rtkInvocationShell, the known mac1
  failure), 2 skipped. Tests: 3596 passed, 1 failed, 13 skipped.
- `routes.sh --check`: ok. `gen-genui-template.sh --check`: ok.
- External hosts in the four server logs: 0. The only URL is the printed,
  never-fetched `https://auth.invalid`, 3 times per log. The test output
  also contains `example.invalid` (the email test's addresses).

## B31 design

Generation control, step 9, intended as the last one. As before, behaviour
changes only with `ALMA_GO_TURNS=1`. With TURNS off, in go-proxy mode and in
node mode every frame, route and write is B30's. Postmortems 011/012 apply:
nothing here touches the renderer's ledger, and every new broadcast is one
Node already sends today (`thread_deleted`, `goal_updated`) with the same
payload, so no event changes meaning.

### 1. prepareTurn's set, acked by Go

What is split, and why not literally inside prepareTurn:

- The **synchronous half stays prepareTurn's set**. `activeGenerations.set`
  and `isGenerating:true` stay in one tick, so every reader between the set
  and Go's ack sees the turn. A mirror read in that window is lagging and
  Node's state answers, which is busy. This is the placeholder.
- The **async half is `await genSetAcked(turn)`**, a new host hook that
  GoTurnBridge.begin calls. It is started right after prepareTurn returns
  and awaited after prepareTurnRequest, before beginStream. It resolves
  when Go has acked every generation frame for the thread
  (`ledger.genUpTo(thread)`), bounded by GEN_MIRROR_WAIT_MS. It then
  checks Go's gid against the controller's:
  - `[GenSet] thread T: gid G acked by Go (frame S, N ms)`;
  - `[GenSet] thread T: gid G superseded before Go's ack (…)` when a stop,
    or a newer set, replaced the entry first. This is not a fault: begin
    already turns a stop during prepare into onTurnAborted;
  - `[GenSet] WARN thread T: …` when there is a timeout, or when Go holds
    another gid while Node still holds this controller.
- Putting the await inside prepareTurn (B30's worry) is avoided. Nothing
  between the set and `isGenerating:true` awaits, and the existing
  abort-during-prepare handling in begin covers the new await too.
- turn_run then logs `[GenSet] thread T: turn_run on acked gid G`, or a
  WARN when its gid is not the acked one.
- Lagging reads caused by an unacked set are the designed placeholder
  window. They log `[GenMirror] site thread T: set pending ack (…), Node's
  placeholder answers`, and do not count as `lagging`. Any other lag still
  logs `lagging`.
- Contract hold: `ct-hold-gen-set` in a send's text makes Node mark that
  thread's next set frame `ctHold`. When `ALMA_CT_ROW_HOLD_MS` is set, Go
  sleeps that long before applying it (`[ct] gen set thread T held`). The
  hold runs on the upstream read goroutine, so it delays everything after
  the set, which keeps the ack order intact.

### 2. The retry shell and the shutdown clear

- **The retry shell** (executeWithRetry's retryable branch) deletes the
  entry and sets a new controller. With a Go link, the new set's ack is
  awaited in parallel with the backoff, so it adds no latency. It logs
  `[GenSet] retry thread T: …`. The backoff check
  (`activeGenerations.get(threadId) !== turn.abortController`) is
  unchanged.
- **Shutdown** (`stop()`) aborts every controller and clears the map, as
  before. It then waits, at most 1 s, for Go to ack the clear frame:
  `[GenSet] shutdown: clear acked by Go`, or not acked.
- **"Pure mirror" is not literal.** The AbortControllers, which tools, bash
  and subagents listen on, can only live in Node. What B31 makes true:
  - every write Node makes to activeGenerations is a numbered frame;
  - the writes a Go turn depends on (its set, its retry set and the
    shutdown clear) are awaited until Go acks them;
  - every read for a thread Go is in is answered by Go's frames once they
    are caught up.

### 3. Batch delete in Go (POST /api/threads/batch-delete)

Go serves it when every input is one it can reproduce. Otherwise it defers
to B29's Node op `batch-delete` unchanged. That covers:

- a body that is not an object;
- `skipGenerating` present and falsy (Node then aborts busy turns);
- non-string ids, which are dropped as Node drops them.

When Go serves it:

1. **The ids.** `threadIds` (strings, in order) and then the rows of
   `SELECT id FROM chat_threads WHERE title LIKE ? ESCAPE '\'` for a
   non-blank `titlePattern` (JS trim, the same escaping), deduplicated in
   insertion order. When there are none, Node answers 400 (defer).
2. **Each thread in order:**
   - `genreg.BeginWrite(thread)`. If it is busy in Go, the thread is
     skipped: `[gen-b31] batch delete thread T: busy in Go (skipped)`.
   - Otherwise ONE transaction runs on a foreign_keys=ON connection (Node's
     connection has them on, so the cascades match). It reads
     `is_generating` and `workspace_id`; a missing thread is skipped (Node:
     deleteThreadCore false). Then it deletes from `chat_messages`,
     `messages_fts` (errors ignored, as Node does),
     `reference_links`/`reference_snippets` and `turn_contexts`
     (statement errors ignored), `chat_threads` and
     `thread_diff_stats_cache`. That is deleteThread plus
     deleteThreadDiffStatsCache, in Node's order.
   - If `is_generating` is 1, the registry frame of a turn Node has just
     started may not have reached Go yet, or the flag may be stale. Go
     writes nothing and asks Node (`threads-rt delete-one`), which runs
     B29's `goDecidedBusy` and deleteThreadCore for that one thread.
   - After the commit, `threads-rt deleted {threadId, workspaceId}` runs
     Node's in-memory half: abort a controller registered since (logged
     WARN; deleteThreadCore did the same before its delete),
     trashOrphanedChatWorkspace, ACP cleanup, the terminal kill and
     `thread_deleted`. It runs per thread, in order, before the next thread,
     so the broadcasts keep Node's order.
   - The write gate is held until Node answers, so a claimed send to the
     thread waits for the delete and its broadcast.
3. Go answers `{deletedCount, deleted, skipped}`.

Gate: golden gen-b31 (recorded in node mode) of the answers, of the rows
left in every table, and of the `thread_deleted` frames. In TURNS the log
shows `[gen-b31] batch delete thread T: Go deleted` and `[GoDeleted] thread
T: …` for each deleted thread. TestCtGenB29Busy keeps skipping the held
thread; its log assertions move to the B31 lines.

### 4. Goal metadata in Go (PUT /api/threads/:id/goal)

Go writes only when the thread is idle: Busy false, then `BeginWrite`, then
`is_generating` = 0 inside the transaction. While a turn runs, the turn's
own metadata writes are Node's read-merge-write, which is not atomic
against another process, so the busy case stays B29's Node op. Go writes
only what it can reproduce byte for byte. It defers to Node when:

- the body is not an object, or `condition` is not a string, or it is
  blank after JS trim (Node's 400);
- the condition contains U+FFFD (it might have been a lone surrogate);
- the 4000-unit UTF-16 cut would split a surrogate pair;
- the thread is missing (Node's 404);
- the metadata is not an object or contains a lone-surrogate escape;
- `goal` is neither absent nor null nor an object.

The write mirrors setGoalCore:

- `existing` is `metadata.goal`, if it has a string `condition`. It is
  active when `achievedAt` is falsy.
- `paused` present on an active goal: `{...existing, pausedAt}`. The value
  is `Date.now()` when `paused` is truthy, and the key is deleted when it
  is not (JSON.stringify drops undefined; a key that exists keeps its
  place).
- `edit` truthy on an active goal: `{...existing, condition}`, cut to
  4000.
- Otherwise createGoal: `{condition, setAt, turnsEvaluated: 0}`.
- msgtree's updateThread merge (an existing key keeps its place) and
  `updated_at`, in one transaction. A new `msgtree.UpdateMetadata` does
  this, with the same `is_generating` check.

Then `threads-rt goal-written {threadId, goal, body, created}` runs Node's
half:

- it broadcasts `goal_updated {threadId, goal}`;
- for a created goal it runs the opening-turn decision (`body.model ||
  thread.model`, `goDecidedBusy('goal start', …, false)`) and Node's
  `generateChatResponse`, exactly as now.

It answers `started`, and Go answers `{goal, started}`.

Gate: golden of the metadata JSON (with setAt and pausedAt normalized), the
answers and the goal_updated frames. The log line is `[gen-b31] goal thread
T: Go wrote goal (create|pause|edit)`.

### 5. Steering read through Go

The take uses Go's bodies wherever Go's ids are a prefix of Node's queue.
The JSON body compare runs only on a sampled take (site `steer take`, every
take with the debug flag). Otherwise the take logs `unchecked`. Node's map
stays the source for bodies Go does not hold: the ones above the 1 MiB cap,
and steers newer than Go's snapshot. Gate: `M from Node` is 0 outside the
over-cap test.

### 6. Dropping the debug full compare

This step is last, and only after a TURNS run with 0 DISAGREES on steps
1–5.

- contract.sh stops exporting `ALMA_GEN_MIRROR_DEBUG=1`. It exports
  `ALMA_GEN_MIRROR_TRACE=1` instead. That only logs each unsampled read as
  `: unchecked (…)`, so the tests can still prove that Go answered. The
  sampler compares 1 read in 32 per site, as in production.
- The tests that required `: agrees` accept `: agrees` or `: unchecked`.
  This covers b28Read, the safety-net regexp, the SteerMirror take and
  finish lines, and the snapshot lines.
- DISAGREES and lagging stay errors everywhere.

### Not moved, and the B33 fallbacks

- If any step above cannot be shown to be safe, that step stays in Node and
  goes into the B33 plan with the reason.

## B31 result

Generation control, step 9. All six steps landed. Only `ALMA_GO_TURNS=1`
changes anything. In node, go and go-proxy every golden is byte-identical,
and their logs have 0 `[GenSet]`, `[GenMirror]`, `[SteerMirror]`,
`[gen-b29]`, `[gen-b31]`, `[GoDeleted]` and `[GoGoal]` lines.

| step | commit |
|---|---|
| design | 6f8a7cc5f |
| 1. prepareTurn's set stays Node's synchronous placeholder; `PendingGenSets` marks its frame unacked; GoTurnBridge.begin awaits `host.genSetAcked` (in parallel with request prep, bounded by GEN_MIRROR_WAIT_MS) before the stream; a mirror read in the window logs `set pending ack` and Node answers (not `lagging`); turn_run logs the acked gid; Go holds a `ctHold` set frame for the contract test | 275f5c71c |
| 2. the retry shell's new set is acked during its backoff (`[GenSet] retry …`); `stop()` waits ≤ 1 s for Go to apply the clear (`[GenSet] shutdown: …`) | 93a4cb738 |
| 3. Go runs POST /api/threads/batch-delete for threads it can prove idle: BeginWrite, one foreign_keys=ON transaction in Node's table order, then threads-rt `deleted` (Node's in-memory half: a late controller aborted with WARN, workspace trash, ACP, terminals, `thread_deleted`); a row with `is_generating=1` goes to threads-rt `delete-one` (B29's goDecidedBusy + deleteThreadCore); golden gen-b31 | 36ee3c99f |
| 4. Go writes the goal metadata (create/pause/edit) on an idle thread: `msgtree.UpdateMetadata` (requireIdle in the transaction, updateThread's merge and `updated_at`), the gate held until threads-rt `goal-written` (Node broadcasts `goal_updated` and, for a created goal, runs `startGoalTurn`, setGoalCore's extracted opening turn); golden gen-b31-goal | 987b3bd8b |
| 5. the steering take uses Go's bodies where the ids match; the JSON compare runs on a sampled take only (`foldSteerBodies(…, compareBodies)`), the ids always | 987b3bd8b |
| 6. contract runs sample the mirror as production does: contract.sh exports `ALMA_GEN_MIRROR_TRACE=1` (logs each compared read's `agrees` and each unsampled read's `unchecked`), `CT_GEN_MIRROR_DEBUG=1` restores the full compare; b28Read and the safety-net check accept `agrees` or `unchecked`; TestCtGenB28Busy expects Go's skip | 8d89b0529 |
| ROUTES.md | d58650d01 |

### P0 safeguards and what proves them

- **No reader sees the thread idle between prepareTurn's set and Go's ack.**
  The set and `isGenerating:true` stay in one synchronous tick; until Go
  acks the frame, a mirror read is answered by Node's placeholder (busy),
  logged `set pending ack`, never decided by Go's stale state. The stream
  starts only after the ack, and turn_run carries the acked gid; a stop in
  the window supersedes the set and the turn reaches Go already aborted, on
  no generation. Proof:
  - vitest `PendingGenSets (B31)` and `waitForAck (B31)`;
  - TestCtGenB31GenSet: a held set (`[ct] gen set thread T held`) streams
    once acked (`acked by Go`, `turn_run on acked gid`, `streams in Go`);
    a stop while the set is held logs `[GenMirror] stop thread T: set
    pending ack`, `superseded before Go's ack` and `turn_run with no
    generation (stopped during prepare)`, the path keeps the user row; a
    retryable 503 logs `[GenSet] retry thread T: gid G acked by Go`; 0
    `[GenSet] WARN`, 0 lagging for each thread;
  - full TURNS run: 203 prepare sets acked by Go, 202 `turn_run on acked
    gid` (the 203rd is the stop-during-prepare turn, on no generation), 2
    `superseded before Go's ack`, 2 `set pending ack`, 1 retry ack, 0
    `[GenSet] WARN`, 0 `[genreg] WARN`.
- **A Go delete can never remove a thread a turn is in, and never skips
  Node's cleanup.** BeginWrite refuses a running or claimed thread under
  the registry lock; inside the transaction `is_generating=1` sends the
  thread to Node's own path (Node may have started a turn whose frame Go
  has not seen). The gate is held until Node's `deleted` op answers, so a
  claimed send waits for the delete and its broadcast; a controller that
  registered anyway is aborted and logged WARN. Proof:
  - unit TestB31BatchDeleteIDs (the defer rules, id order, dedup, LIKE
    escaping);
  - TestCtGenB31BatchDelete, golden gen-b31 (node mode, byte-identical in
    all four): the answer, every per-thread table's rows and the
    `thread_deleted` frames; TURNS log `busy in Go (skipped)` for the held
    thread, `Go deleted` + `[GoDeleted] … Node's cleanup ran` for the idle
    and title-matched ones, `generating, Node deletes` for the stale flag,
    `not found (skipped)`; 0 `[GoDeleted] WARN`;
  - TestCtGenB29Busy and TestCtGenB28Busy: the claimed thread is skipped.
- **Go's goal write cannot race a turn, and its bytes are Node's.** Go
  writes only when Busy is false, BeginWrite succeeds and `is_generating`
  is 0 inside the transaction; everything else (busy, a body Go cannot
  reproduce: non-string, blank, U+FFFD, a cut that splits a surrogate pair,
  a non-object goal, a missing thread) is B29's Node op unchanged. The
  merge is updateThread's (`{...cur, ...upd}`, an existing key keeps its
  place). Proof:
  - unit TestB31GoalWrite (each branch, `cutUnits`), TestUpdateMetadata
    (busy → defer, missing → defer, merge order, `updated_at`);
  - TestCtGenB31Goal, golden gen-b31-goal (node mode, byte-identical in all
    four): answers, stored metadata, `goal_updated` frames; TURNS counts
    exactly 7 Go writes (create ×3, pause ×2, edit ×2) and 3 deferrals on
    the main thread, 0 Go writes on the split-pair thread, and the opening
    turn of a created goal started by Node (`[GoGoal] … opening turn
    started`);
  - TestCtGenB29GoalStart expects `Go wrote goal (create)`.
- **Sampling the steer bodies and the mirror hides nothing.** Ids are
  always compared; a body is used only where its id matches Node's queue;
  a compared mismatch is a DISAGREES and Node's body wins. Lagging is still
  decided on every read. Proof: vitest `foldSteerBodies sampled (B31)`;
  B30's steer tests unchanged; full TURNS run 0 DISAGREES, 0 lagging with
  the sampler on.
- **Client rules 1–9 unchanged.** `src/` is untouched; no new broadcast
  type (`thread_deleted`, `goal_updated` keep Node's payload and are sent
  by Node's code); `threadStateLedger.test.ts` is green; 0 vanish-guard
  lines in the four logs.

### Deviations

- **Steps 4 and 5 share one commit** (987b3bd8b).
- **"Pure mirror" is not literal**, as the design said: AbortControllers
  live in Node. Every activeGenerations write is a numbered frame, and the
  writes a Go turn depends on (its set, the retry set, the shutdown clear)
  are awaited until acked.
- **No contract test for the shutdown wait.** The harness kills Node
  without `stop()`; the wait is `waitForAck`, covered by vitest.
- **A stop during prepare** still sends the turn to Go already aborted,
  on no generation (B26 behaviour); B31 only logs it.
- **messages_fts mid-stream.** A Go-owned turn indexes its assistant row at
  the end, so a delete in the middle of a held Go turn would see one FTS row
  where Node has two. TestCtGenB31BatchDelete leaves the held thread's FTS
  out of the golden (the thread is skipped either way). Pre-existing since
  B25.
- **Cross-process metadata merge.** Node's own idle metadata writes
  (updateThread: read, merge, write, not one transaction) can interleave
  with Go's committed goal write. The window existed for B25's and B30's Go
  writes too; never seen in the suite.
- **Steering still keeps Node's copy** as the source for bodies Go does not
  hold (over the 1 MiB cap, steers newer than Go's snapshot). The take
  reads Go's bodies everywhere else.
- **TestCtGenB28Busy missed step 3's log change** and failed in the first
  full TURNS run (`[GoBusy] batch delete … busy in Go`); fixed in 8d89b0529.

### What is left in generation control (B33 plan)

Generation *decisions* are Go's. What still runs in Node:

1. **The AbortControllers** and every listener on them (tools, bash,
   subagents). They move only with the tool runtime.
2. **Node-owned turns** (`ALMA_GO_TURNS` off, adopted turns, prepare
   errors): Node writes their registry entries; Go mirrors them.
3. **The busy fallbacks**: B29's goal-set and batch-delete ops for busy
   threads and bodies Go cannot reproduce; delete-one for a stale
   `is_generating`.
4. **Node's idle metadata writes** (title, model, workspace…): move them
   behind the same write gate (Go's `UpdateMetadata`) so the
   cross-process read-merge-write goes away. Gate: a contract test that
   holds a Go goal write while Node writes a title, and both survive.
5. **FTS for Go-owned turns**: index the assistant row on each row write
   (as Node does), gated by a golden of `messages_fts` taken mid-turn.
6. **Steer read-through**: Go keeps bodies past 1 MiB (spill to disk) so
   Node's map can go; gate `0 from Node` in every test.
7. **Turn the sampler off for Go's own state** once a release with
   TURNS on has run with 0 DISAGREES in PostHog for a week.

### Tests

All on mac1 (`mac-run`) on d58650d01, the final code HEAD; this commit
only adds text.

- Contract, full suite, four modes: node, go, go-proxy and
  `ALMA_GO_TURNS=1` go. go, go-proxy and TURNS are ok. node failed once on
  TestEmailB15MailFlow: Node's random inbox id came out 9 characters
  (`mail_or8qjzz2r`) and the golden's normalizer only masks
  `mail_[a-z0-9]{10}`. It failed the same way once alone (another short id)
  and passed on the next run alone. Unrelated to B31; the normalizer
  should take `{8,10}` (for the email owner).
- Goldens gen-b23, gen-b25, gen-b26 (+ get, window), gen-b27, gen-b28,
  gen-b29, gen-b30, threads-b22 and the new gen-b31 and gen-b31-goal are
  byte-identical in all four modes.
- node, go and go-proxy logs: 0 `[GenSet]`, `[GenMirror]`,
  `[SteerMirror]`, `[gen-b29]`, `[gen-b31]`, `[GoDeleted]`, `[GoGoal]`,
  `[GoBusy]`, `[GoNotice]` and `[GoRow]` lines.
- TURNS metrics (sampled mirror, step 6):
  - 203 turns "streams in Go" (B30: 198; B31's tests add 5);
  - 226 claims, 226 releases;
  - 0 `[GoRow]` lines;
  - 0 Go/Node decision disagreements;
  - GET while generating: 457 identical, 0 differ;
  - 191 snapshots from Go's registry, 0 disagree;
  - `[GenMirror]` 64 compared `agrees`, 743 `unchecked`, 2 `set pending
    ack`, 0 lagging, 0 DISAGREES;
  - `[SteerMirror]` 181 agrees, 0 DISAGREES, 13 takes with bodies from Go;
  - 202 `set acked before turn_run`, 0 `[genreg] WARN`, 0 `[GenSet] WARN`;
  - 7 `Go deleted` with 7 `[GoDeleted] … Node's cleanup ran`, 0
    `[GoDeleted] WARN`, 3 `busy in Go (skipped)`, 1 `Node deletes`;
  - 14 `Go wrote goal`, 14 `[GoGoal]`, 0 `Node's half did not answer`;
  - 20 `Go wrote row`, 20 `[GoNotice]`;
  - 22 `[gen-b29]`, 27 `[gen-b31]`, 5 `[GoBusy]` lines;
  - 0 vanish-guard lines.
- Before step 6, a full TURNS run with the full debug compare (987b3bd8b
  + the step-6 code) had 0 DISAGREES, 0 lagging and 0 WARN; its only
  failure was the B28Busy expectation fixed in 8d89b0529.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract/` are clean;
  - `go test ./internal/... ./ai/...` is ok;
  - `-race -count=1` is ok for genreg, threads, threadshttp, turns,
    nodebridge, server and msgtree;
  - Windows (`win-run`) and Linux (`wsl-run -race`) are ok for genreg,
    threads, threadshttp, turns, msgtree and nodebridge.
- Node: `tsc -p tsconfig.node.json --noEmit` is ok. vitest for
  generation-registry, go-turn-bridge and `src/lib/threadStateLedger.test.ts`
  passes 112/112.
- `routes.sh --check` is ok. External hosts in the four logs: 0. The only
  URLs are the never-fetched `https://auth.invalid` (3× per log) and, in
  node mode, the email corpus's `https://example.invalid` (5×), plus
  127.0.0.1/localhost.

Routes: 332 Go routes (server log "Go routes: 332", unchanged). ROUTES.md
lists the same 733 routes as B30, so Node still serves 395 of them. B31
moves writes behind routes Go already served (batch-delete, goal), not
routes.

## B33 design — workspaces GitHub and preview, hooks, bun sandbox, herdr RPC

Scope: the routes of these groups that Node still serves. One writer per
resource. Go answers only what it can reproduce byte for byte, and returns
ErrDefer before any write or side effect otherwise. The bridge code lives
in one new file, `electron/go-b33-bridge.ts`, which `setupGoBridgeRoutes`
registers with one call; the B31 send/turn code in server.ts is not
touched.

### 1. workspaces: github/* (6 routes), all Go

GET/POST `github/pr`, POST `github/pr/merge` and `pr/close`, GET
`github/pr/refresh` and `github/ci-logs` (electron/githubService.ts).
- Go runs `gh` and `git` with Node's exact arguments, cwd and environment
  (process.env; `GIT_TERMINAL_PROMPT=0` for the push), in Node's order:
  - runGh: stdout capped at GH_MAX_OUTPUT_BYTES (8 MB; PM-135), past it
    SIGKILL and the "output exceeded 8MB" message; an exit code ≠ 0 rejects
    with stderr, else `gh command failed with code N`; ENOENT is
    `GH_NOT_INSTALLED`; runGhWithStderr keeps its own rules.
  - hasUnpushedCommits (`rev-list --count origin/B..B`), pushBranch (whose
    rejection escapes its try, so a failed push is a 500 with git's
    stderr — kept as Node does it), createPR's URL regex, parsePRJson's
    checksStatus roll-up, getFailedCILogs' three-step log fallback.
  - The DB updates (prNumber/prUrl/prState/prBaseBranch) go through the
    workspaces row writer; `workspace_updated` goes through the existing
    broadcast bridge (RefsEffect) only where Node broadcasts it.
  - ci-logs writes `.alma-attachments/ci-logs/ci-failure-pr-N.md` and the
    `.gitignore` backfill (gitignoreBackfill, already ported).
- Defers: Windows (libuv's own executable search, as ghstatus); a gh that
  Go's lookup rejects; a body that is not a JSON object; non-string truthy
  title/body/baseBranch/method values (Node's spawn would throw its own
  TypeError); a workspace path that is not clean and absolute; gh output
  that is not valid UTF-8; and, on read-only paths only (`pr view`,
  `run list`), JSON whose shape would make parsePRJson throw a V8
  TypeError or SyntaxError (Node then runs the read again). After a
  side-effecting gh call (create, merge, close) Go cannot defer; there a
  shape real gh never prints is answered with Go's own message
  (documented deviation).
- Tests: a fake `gh` that contract.sh puts first on PATH as an empty
  sandbox directory (`$sandbox/ghbin`); the test writes the script, which
  logs its argv and prints canned output, and removes it afterwards. A
  local bare repository is the origin for the push. No real gh runs.

### 2. workspaces: preview detect and html-files, Go for local workspaces

- `preview/detect`: detectProjectType for a local workspace — package.json
  (JSON.parse rules, devDependencies over dependencies, JS truthiness of
  `vite` and `scripts.dev`), then findHtmlFiles (depth 3, no dot or
  node_modules directories, `.html`/`.htm` regular files, readdir order)
  and `index.html` existence. The answer is `{type, command, defaultPort}`.
- `preview/html-files`: `{htmlFiles}` from the same findHtmlFiles.
- Defers: remote workspaces (the remote daemon), Windows, a path that is
  not clean and absolute, and a file name that is not valid UTF-8.
- start, stop and status stay in Node: previewServerManager owns the
  processes, their ports and `/ws/preview` (PM-016, PM-214); a Go front
  would only forward.

### 3. hooks: GET, PUT and reload through Node's hooksManager

hooksManager keeps the parsed config and the registered handlers in Node's
memory (pluginHooks runs them in Node), so Node stays their single owner.
- `GET /api/hooks`: `/__alma_go/hooks` op `get` returns the config as Node
  serializes it; Go adds configPath.
- `PUT /api/hooks`: Go validates (`config (object) is required`), then
  writes hooks.json itself (mkdir -p, `JSON.stringify(config, null, 2)`:
  a new jsonx.MarshalIndent), then op `apply` runs unregisterAll / set /
  registerHooks (saveConfig split into write + apply). An apply that
  throws is Node's 500 message.
- `POST /api/hooks/reload`: op `reload`.
- Defers: bodies with lone-surrogate escapes, and a write that fails (Node
  then makes its own attempt and its own error message).
- app-will-quit stays in Node (plugin hooks).

### 4. bun: Go owns the executions it starts

- `POST /api/bun/execute`: Go validates (`Code is required`, language,
  timeout), asks `/__alma_go/bun/path` for resolveBunPath() (one source
  of truth), writes `script.ts|js` under `os.tmpdir()/bun-sandbox/exec-…`
  and spawns `bun run <script>` with buildEnv's minimal environment.
  Session ids, statuses, the result object and its key order, the timeout
  (SIGTERM, then SIGKILL 5 s later), cancel, the signal-name error and
  the one-hour retention are bunSandbox's.
- `GET`/`DELETE /api/bun/executions/:id` and `/ws/bun/<id>`: Go answers
  for ids it owns and defers the rest. Node keeps the executions the PTC
  tool starts (bunSandbox.executeAndWait), so each execution has one owner.
- `GET /api/bun/status`: `{installed, path}` from the same bridge.
- Process trees: Go kills the whole tree — a process group on Unix, a Job
  Object with KILL_ON_JOB_CLOSE on Windows (Node signals only the child;
  stricter on purpose). A kill Go sends is reported as Node reports it
  (`SIGTERM`/`SIGKILL`). Output is decoded with a streaming UTF-8 decoder
  (Node decodes each chunk alone, so a character split across reads
  differs; documented). After the child exits, Go drains its pipes for a
  bounded time, since a grandchild can hold them open.
- Tests: contract.sh exports `ALMA_TEST_BUN_PATH=$sandbox/bun/bun`, which
  resolveBunPath checks first, if set. The file does not exist, so every
  other test sees "no bun" as before. The B33 test writes a fake bun
  there (a sh script that runs the "code" as shell) and removes it
  afterwards.

### 5. herdr: POST /api/herdr/rpc, Go validation and a Node call

- Go does the method check (400) and phoneMayCall (403).
- `/__alma_go/herdr/rpc` runs svc.call (10 min), kick and nudge. It
  answers `{result}` or `{error:{code,message}}`, and Go maps
  herdr_unavailable to 502, as Node does. A client hang-up does not
  cancel the call, because Node does not cancel it either.
- The other herdr routes stay in Node: info, mutes, live-activity,
  workspaces, task, follow, answer, restart-agent, chat, subagent,
  commands and files/*. Each one reads or writes the hub snapshot, the
  mutes, watches or activity stores, or transcript state that Node holds
  in memory.

### Still in Node, with the reasons

These workspaces routes call an LLM through Node's provider stack:
- git/generate-commit-message
- conflicts resolve-ai and resolve-all-ai
- project-card propose and resolve-proposal
- consult
- draft

The project-card GET/PUT and project-config PUT share projectCard.ts's
cache with these.

The preview start, stop and status routes stay too (§2), as does hooks
app-will-quit (§3).

### Tests

- New contract tests with node-mode goldens, compared byte for byte in
  go, go-proxy and TURNS mode:
  - TestCtWorkspacesGitHubB33
  - TestCtPreviewB33
  - TestCtHooksB33
  - TestCtBunB33
  - TestCtHerdrRPCB33
- They use loopback and sandbox fakes only.
- Go unit tests with `-race`:
  - the gh runner;
  - parsePRJson;
  - findHtmlFiles and detect;
  - MarshalIndent;
  - the bun sandbox: timeout, cancel, process-tree kill and draining.
- The bun sandbox and the gh runner also run on Windows (win-run) and
  Linux (`wsl-run -race`).

## B33 result

Sixteen HTTP routes moved to Go, and Go also serves `/ws/bun/<id>` for the
executions it starts. Go now has 354 routes (the server log says "Go
routes: 354"; B32 had 338, so +16). ROUTES.md still has 733 rows. Node now
serves 373 of them (B32: 389). `/ws/bun/:rest` is counted as Node's,
because Node still owns the sockets of the PTC tool's executions.

| route | Go does | stays in Node | commit |
|---|---|---|---|
| GET/PUT /api/hooks, POST /api/hooks/reload | validation, the hooks.json write (`jsonx.MarshalIndent`, the format of `JSON.stringify(c, null, 2)`), configPath | the parsed config and the registered handlers (`/__alma_go/hooks` get / apply / reload): hooksManager is their single owner, and pluginHooks runs them in Node | b3db2e07a |
| POST /api/herdr/rpc | the method check (400), phoneMayCall (403), 502 for herdr_unavailable | svc.call, kick and nudge (`/__alma_go/herdr/rpc`): Node holds the hub connection | f5a535ae2 |
| GET preview/detect, preview/html-files | detectProjectType and findHtmlFiles for local workspaces | remote workspaces, Windows, paths that are not clean, names that are not UTF-8; preview start/stop/status (previewServerManager owns the processes, ports and `/ws/preview`) | 742dd4505 |
| github/pr (GET, POST), pr/merge, pr/close, pr/refresh, ci-logs | gh and git with githubService's arguments, caps and messages; the row updates; the ci-logs file and the .gitignore backfill | Windows, a gh the lookup rejects, read-path output that would make parsePRJson throw | 1473aa246 |
| GET /api/bun/status, POST execute, GET/DELETE executions/:id, WS /ws/bun/<id> | the executions Go starts: spawn, timeout (SIGTERM, SIGKILL 5 s later), cancel, results, socket frames | resolveBunPath (`/__alma_go/bun/path`, which reads Electron's paths); the PTC tool's executions (bunSandbox.executeAndWait) and every id Go did not start | 670af591c |

Bridges: 014a790c5 (`electron/go-b33-bridge.ts`, registered with one call;
hooksManager's saveConfig is split into write and apply; herdr gets a
`call` helper; bunPath honors `ALMA_TEST_BUN_PATH`). The B31 send/turn code
is not touched. Tests: 3e86fa88a, 82ea0a269, 0f2b42f5b. ROUTES.md:
8044b8bc6.

**Still in Node, with the reasons.**
- The workspaces routes that call an LLM through Node's provider stack:
  generate-commit-message, the AI conflict resolvers, project-card
  propose/resolve, consult and draft. The project-card GET/PUT and
  project-config PUT share projectCard.ts's cache with them.
- Preview start, stop and status.
- hooks app-will-quit.
- The other herdr routes, which read or write state that Node holds in
  memory (the hub snapshot, mutes, watches, activity and transcripts).

Deviations:
- **Bun process trees.** Go kills the whole tree: a process group on Unix,
  a Job Object with KILL_ON_JOB_CLOSE on Windows. Node signals only the
  child. The reported signal is still `SIGTERM` or `SIGKILL`, as in Node.
- **Bun pipes after exit.** After bun exits, Go waits up to 250 ms
  (`cmd.WaitDelay`) for pipes that a grandchild still holds open.
- **Bun output decoding.** Output is decoded as a stream, so a UTF-8
  character split across two reads stays one character. Node decodes each
  chunk alone and produces U+FFFD there.
- **Bun session retention.** The one-hour retention is lazy: an expired
  session is dropped when it is next looked up. Node sweeps every 30
  minutes.
- **Bun shutdown.** `Sandbox.Close` cancels running executions when the
  server shuts down.
- **createPR after gh succeeds.** After a successful `gh pr create`, Go
  cannot defer any more. If gh then prints a shape that real gh never
  prints, Go answers with the route's own 500 "Failed to create PR". Node
  would throw a V8 message there instead.
- **contract.sh.** It exports `ALMA_TEST_BUN_PATH=$sandbox/bun/bun`, which
  does not exist until TestCtBunB33 writes a fake bun, so no machine bun
  ever runs. It also puts an empty `$sandbox/ghbin` first on PATH, where
  TestCtWorkspacesGitHubB33 writes a fake gh, so no test reaches GitHub.
- **Test fixes.**
  - TestWS now pauses between its stdout and stderr lines. These are two
    pipes, so under `-race` on WSL the stderr frame once came first.
  - TestCtHooksB33 now starts from a known hooks.json. In the full run, an
    earlier hooks test leaves the file behind.

Tests (final code HEAD 0f2b42f5b):
- The contract tests and their node-mode goldens are byte-identical in
  node, go, go-proxy and TURNS. Each one covers success, validation, and
  child or upstream errors:
  - TestCtPreviewB33: vite, dev, static, bad and null JSON, empty, gone, an
    unknown id.
  - TestCtWorkspacesGitHubB33: a fake gh and a bare origin. Every step
    records the gh argv and the row's PR columns. Covers pr, refresh,
    ci-logs (the md file and .gitignore), merge, close, the quiet, fail and
    garbage modes, a failed push, and the create variants.
  - TestCtHooksB33.
  - TestCtHerdrRPCB33: eleven bodies, including the 502 with no hub.
  - TestCtBunB33: live frames on the socket; the ok, timeout and cancel
    paths; unknown ids.
- contract go: ok. contract TURNS (`ALMA_GO_TURNS=1`): ok, with "streams
  in Go" = 198.
- contract node: one failure, TestCtMCPServersCRUD (a known flake), which
  passes when rerun alone.
- contract go-proxy: one failure, TestChatTurnToolCallRoundTrip ("Bash not
  offered"), which passes when rerun alone. go-proxy serves no route in Go
  ("Go routes: 0"), so this is Node's behavior under load, not B33.
- `go vet ./...` and `-tags contract ./contract/`: ok.
- `go test -race -count=1 ./internal/... ./ai/...`: ok.
- bun, workspaces, hooks, herdr, ghstatus, jsonx and nodebridge: win-run
  `go test` ok and `wsl-run go test -race` ok. TestCancelKillsTree fails,
  as expected, when the kill is changed by hand to signal only the pid.
- `tsc -p tsconfig.node.json --noEmit`: ok.
- vitest: 456 files passed, 1 failed (rtkInvocationShell, the known mac1
  failure), 2 skipped. Tests: 3596 passed, 1 failed, 13 skipped.
- `routes.sh --check`: ok. `gen-genui-template.sh --check`: ok.
- External hosts in the four server logs and the test output: 0. The only
  URL is the printed, never-fetched `https://auth.invalid`, 3 times per
  log.
## B34 design — the remaining small groups (activity-recorder, alma, browser-relay, support; what stays)

Scope: the Node-served routes outside generation/threads, workspaces/
hooks/bun/herdr (B33), plugins, TTS/whisper/embeddings, computer-use/iab/
pip/window-capture and the proxies. custom-themes and cloud-sync were
already Go before B34. Each moved route keeps one writer, and Go answers
only what it proves byte for byte, returning ErrDefer before any write
otherwise. The Node side is one new file, `electron/go-misc-bridge.ts`,
with one registration call in `setupGoBridgeRoutes`.

### 1. activity-recorder (group activity-recorder): Go reads, Node writes

The recorder, analyzer and embedder are the activity tables' writers and
live in Node memory (screen capture, the input monitor, OCR, the
embedding model). They stay in Node. What Go needs from that memory comes
through one bridge:

`POST /__alma_go/activity/state {ensure: bool}`
- with `ensure`, it runs `ensureActivityServices()` first, which is the
  lazy init the semantic route does (a throw is answered as
  `ensureError`, and Go defers so Node throws it again);
- it answers `{store, recorder, running, currentSessionId, screenLocked,
  frontmost, config}`, where the last five are null when no recorder
  exists. `config` is `getConfig()`.

Go then reads the shared SQLite file itself, with the same SQL as
`ActivityStore`, and maps rows the way `rowToSession`, `rowToSnapshot`,
`rowToEvent`, `rowToOcrFrame` and `rowToSummary` do (`?? default`,
`!!`, and `safeJsonParse` with its fallback).

| route | Go |
| --- | --- |
| GET status | no recorder: `{running:false, config:null}`; otherwise getStatus() from the bridge, with `totalBytes` and `sessionCount` from SQL |
| GET sessions | no store: `{sessions:[]}`; listSessions with Express's query and parseInt |
| GET sessions/:id | 404 `not initialized` / `not found` (exact id, then an unambiguous LIKE prefix for ≥6 chars); events, snapshots and OCR (500 each) |
| GET search/keyword | no store or an empty trimmed q: `{results:[]}`; searchOcrText's LIKE |
| GET search/semantic | ensure, then an empty trimmed q: `{results:[]}`; a non-empty q defers (the embedder model is Node's) |
| GET summary/daily/:k, summary/weekly/:k | 503 `not initialized`; the cached row or `null` |
| GET digest | 503 `not initialized`; renderRichDigest (listOpenSessions, listSessions, perAppDurationsForSession, listOcrForSession), served as text/markdown |
| GET snapshot-file | 400 `path required`; 503 `recorder not configured`; realPathWithin, else 403 `forbidden path`; 404 `not found`; a regular png/jpg/jpeg/gif/webp is sent as res.sendFile does (`public, max-age=0`) |

These defer:
- a repeated or bracketed query key (Express makes an array or object
  of it);
- a parseInt result of NaN, or one beyond 2^53;
- a JSON column that holds something other than a string, and a REAL
  or BLOB where Node would map an integer;
- for sessions/:id, an OCR embedding Go does not need to decode
  (`hasEmbedding` is only `embedding !== null`; that stays Go);
- for snapshot-file: conditional or Range headers, a dot segment
  (sendFile's `dotfiles: 'ignore'` 404 is Express's HTML page), a
  directory or non-regular file, and other extensions.

These stay in Node (writers, the model, or Electron):
- config GET and PUT, start and stop (in-memory services);
- DELETE sessions/:id, POST sessions/:id/analyze, summary POST daily and
  weekly, report/:dateKey (the analyzer and summary generator write
  `activity_summaries` and call the tool model);
- suggestions (Node's cache plus the tool model);
- permissions and permissions/open (Electron systemPreferences and
  shell).

### 2. GET /api/alma/vitals (group alma): Go

getVitals reads `$HOME/.config/alma/fatigue.json` and
`~/.config/alma/emotions/base.md` and computes fatigue from the local
hour. Go reproduces it for:
- a missing or unreadable file, or one that is not JSON (the defaults);
- an object whose `fatigue` and `lastMessageTime` are numbers, with
  manualSleep and manualWake read as JS truthiness;
- a base.md whose front matter `updated` is empty or a strict ISO date
  or date-time Go parses the way V8 does.

These defer:
- autoWakeCheck would write the file (manualSleep, the hour in 8..22,
  and more than 2 h since lastRestTime);
- any other state shape;
- a fatigue.json that is not UTF-8 or has a `\u` escape;
- a date string outside the ISO subset.

### 3. GET /api/browser-relay/config (group browser-relay): Go for the 403

An Origin header that is present and does not start with
`chrome-extension://` gets 403 `{error:'forbidden'}`. Otherwise Go
defers: the token is chromeRelayManager's in-memory secret, and the
port is Node's socket.

### 4. GET /api/support/exports/:kind (group support): Go for three kinds

- An unknown kind gets 400 `unknown export kind`.
- `rearview` and `errors` are read from the rearview ledger through the
  existing `/__alma_go/rearview` flush bridge, the same way B30's
  rearview routes read it.
- `version` (app.getVersion and the Node process versions) and `tasks`
  (taskManager memory) defer.

The support sessions (POST and DELETE session, POST message) stay in
Node. They are in-memory, and they drive rearview begin/end, the model
stream and offline triage.

### 5. Staying in Node, with the reason

- chrome-relay (20) and the browser-relay WS: chromeRelayManager owns
  the extension socket, the CDP ref state and the token, and Node tools
  call it in-process. A Go surface would only forward to it.
- agents (3): taskManager memory, plus `which` probes.
- data import: it writes every owner's resources, and each of them has
  its own writer (Node and Go).
- channels telegram clear-inactive: it deletes threads, which is the
  generation domain.
- The remaining small groups that B34 does not move (personal, team,
  discord/feishu/weixin, providers, memories, refs, mcp oauth, ...) keep
  the reasons earlier waves gave.

### Tests

- One contract test, `TestCtMiscB34`, plus the node-mode golden
  `testdata/misc-b34.golden.txt`. It covers:
  - activity rows seeded through `ctDB`;
  - every validation error;
  - the not-initialized answers where the run order allows them;
  - vitals from seeded HOME files;
  - the browser-relay origin checks;
  - support exports.
- Hour-dependent and run-dependent values are normalized in the golden.
- Go unit tests run with -race for internal/activity, internal/vitals
  and the bridge client.

## B34 result

Twelve routes moved to Go. The server log says "Go routes: 350" (base 338,
+12). ROUTES.md still has 733 rows; Node now serves 377 of them (B32: 389).

| route | Go does | stays in Node | commit |
| --- | --- | --- | --- |
| GET /api/activity-recorder/status | `{running:false,config:null}` without a recorder; otherwise the bridged getStatus() plus `totalBytes` and `sessionCount` from SQL | — | 32e17fb7a |
| GET /api/activity-recorder/sessions | listSessions (since/until/analysisStatus, limit 1..1000) | a repeated or bracketed key, non-UTF-8, a NaN limit (Node answers 500 datatype mismatch) | 32e17fb7a |
| GET /api/activity-recorder/sessions/:id | exact id, then an unambiguous ≥6-char prefix; events, snapshots, OCR (500 each) | a BLOB whose length is not a multiple of 4, odd column types | 32e17fb7a |
| GET /api/activity-recorder/search/keyword | searchOcrText's LIKE (`%` escaped), empty q | a NaN limit | 32e17fb7a |
| GET /api/activity-recorder/search/semantic | an empty trimmed q after ensureActivityServices | a non-empty q (the embedder) | 32e17fb7a |
| GET /api/activity-recorder/summary/daily/:dateKey, summary/weekly/:weekKey | the cached row or `null`; 503 without a store | — | 32e17fb7a |
| GET /api/activity-recorder/digest | renderRichDigest as text/markdown | NaN numbers, malformed session rows, dates outside 0..9999 | 32e17fb7a |
| GET /api/activity-recorder/snapshot-file | 400/503/403/404 and a plain file with `public, max-age=0` (team.SendFileCC) | Windows, relative paths, conditional requests, dotfiles, directories, darwin case-fold disagreements | 32e17fb7a, 54c8553cf |
| GET /api/alma/vitals | fatigue and the base emotion, read-only | an auto-wake that would write fatigue.json, non-numeric fields, `\u` escapes, dates outside the ISO subset, Windows | be69e5618 |
| GET /api/browser-relay/config | the 403 for one non-extension Origin | the token answer, several Origin headers | 87630ce81 |
| GET /api/support/exports/:kind | errors, rearview (ledger via `/__alma_go/rearview`), 400 for unknown kinds | version, tasks | 0059d770d |

The bridge is `POST /__alma_go/activity/state` in `electron/go-misc-bridge.ts`
(0343ae36c), wired in c87997b61. Tests and ROUTES.md are in ea984a3c3 and
04d3eaa80.

### Deviations

- The bridge answers `{ensureError, store, recorder}`, where `recorder` is
  getStatus() without totalBytes and sessionCount. The design listed the
  recorder fields one by one. Passing getStatus() whole keeps Node's key
  order with no copy to maintain.
- The wiring commit (c87997b61) comes before the bridge-client commit
  (0343ae36c), so c87997b61 does not build on its own. Every commit from
  0343ae36c on builds.
- Windows has no cgo on windows-pc, so `win-run` ran without `-race`. Linux
  (`wsl-run`) ran with `-race`.
- The digest golden assumes a local time past about 01:00, because a
  session 50 minutes old must count as today.

### Tests (final HEAD 04d3eaa80; this section is docs only)

- Contract:
  - node ok;
  - go ok, except the known TestCtGenB23Control double-stop flake, which
    passed when rerun alone in go mode;
  - go-proxy ok;
  - TURNS ok, with 203 "streams in Go" and 0 DISAGREES.
  - The go-mode server log shows Go serving every TestCtMiscB34 case it
    claims. Node saw only the deferred ones (the NaN and bracketed
    sessions limits).
- `TestCtMiscB34` and `testdata/misc-b34.golden.txt`:
  - recorded in node mode;
  - byte-identical in go, go-proxy and TURNS, and in the full node run;
  - sandbox paths, HH:MM, isNight, hour-dependent fatigue, Express's stack
    trace and etags of sandbox-path bodies are normalized.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract/` are clean;
  - `go test -race ./internal/... ./ai/...` is ok, except the known
    TestScrollbackCapThroughPTY flake, which passed when rerun alone;
  - win-run (no `-race`) and wsl-run `-race` are ok for activity, vitals,
    support, browserrelay, team, rearview and nodebridge.
- Node:
  - `tsc -p tsconfig.node.json --noEmit` is ok;
  - vitest electron: 2558 passed, and the 1 failure is the known mac1-env
    rtkInvocationShell test;
  - `electron/go-misc-bridge.test.ts` covers the secret, ensure,
    ensureError and the dropped counts.
- `routes.sh --check` and `gen-genui-template.sh --check` are ok.
- External hosts in the four logs: 0. The only non-loopback URL is the
  never-fetched `https://auth.invalid` (3 times per log).

## B35 result

Five routes moved to Go. The other groups in the brief were already Go's
before this wave: custom-themes (5 routes, an earlier wave), cloud-sync (4,
a8183d86b), `GET /api/data/export` (B13) and `GET /api/channels/:platform`
(6f15f97fd). The go-mode server log says "Go routes: 371".

| route | Go does | stays in Node | commit |
| --- | --- | --- | --- |
| GET /api/agents | the `which` and `--version` probes, the subagent task list from go-bridge(b35), filtering, sorting and mapping | Windows (`where`), probe output that is not UTF-8 or overflows execFile's maxBuffer, a NaN comparator, a record a mapping would throw on | 2b342a588 |
| GET /api/agents/tasks/:taskId | the record from the bridge, its subagent messages from the database, else the JSONL log on disk, else the in-memory messages; 404 | a lone surrogate, a non-ISO date, a substring cut that splits a surrogate pair (e.g. a 1000-unit prompt ending in an emoji) | 2b342a588 |
| POST /api/agents/tasks/:taskId/resume | the 404 and 409 answers | everything else: a resume runs a subagent (an LLM call) | 2b342a588 |
| POST /api/data/import | every section in Node's order, with Drizzle's inserts (given value, else the schema default, else NULL) in ONE foreign-keyed transaction; per-record failures count as skipped | a body or record Go does not read the same way (lone surrogate, non-object record, coercible field types), a null record (Node's 500 halfway through), a prompt with an inline reference, non-empty memories (the embedding provider), settings that are not an object or carry `__proto__` | 25b4ead50 |
| POST /api/channels/telegram/clear-inactive | with ALMA_GO_TURNS=1: Node's candidate SQL, Go's Busy, the dry run, and each delete through B31's deleteOne (Node's deleteThreadCore while generating), then channel_mappings | without TURNS; a repeated key or `;` in the query, a body that is not a JSON object; a thread row Drizzle cannot map (Node's 500 before any delete); a non-text thread_id; a database error before the first write | a56cb14dc |

The bridge is `POST /__alma_go/agents/tasks` in `electron/go-b35-bridge.ts`
(op `list`: every record without its messages; op `get`: one record with
them, or `found:false`). Records come back as JSON.stringify text, so Go
sees a lone surrogate as an escape and defers on it. Go's client is
`internal/nodebridge/agents.go`. `contract.sh` seeds
`~/.config/alma/tasks/tasks.json` and JSONL logs before boot, because
taskManager loads them once at module init.

B33/B34 leftovers:

- Go's bun sandbox sweeps expired sessions every 30 minutes, as Node's
  cleanupOldSessions does (2e6a37064, `TestSweepFreesExpired`). Before,
  expiry was lazy.
- The B34 digest golden holds at any local time (f6ea53cd8). Seeds never
  start before local midnight, the open session's age is checked against
  the seed, and a run in the 7 minutes after midnight waits them out.

### Deviations

- Custom-themes, cloud-sync, export and `GET /api/channels/:platform` had
  no work left: they were already Go's, so B35 ports 5 routes, not 16.
- Clear-inactive is Go's only with ALMA_GO_TURNS=1. Without TURNS, Node's
  threadBusy is the only record of a generating thread, so Go defers.
- `TestCtDataImportB35` first let Node embed the imported memory with the
  seeded openai provider (key `k`, no baseURL): one real request to
  api.openai.com, answered 401, in every mode. The full-suite logs showed
  it. The test now points memory at a closed loopback port first (as
  ct_b6 does); the golden is unchanged (`memories: skipped 1`).
- Node quirk kept, not fixed: a `null` record in an import section is a
  500 after the records before it were written (the catch reads the null's
  id). Go defers that input to Node.

### Tests (final HEAD 880608fec; this section is docs only)

- Contract, full suites on e5db12d54:
  - node ok;
  - go ok;
  - go-proxy ok;
  - TURNS: 203 "streams in Go", 0 DISAGREE, 0 lagging. The only failure
    was TestEmailB15MailFlow: two inbox rows whose dates normalize to the
    same TS came out swapped (a sort tie). It passed 3 of 3 when rerun
    alone in TURNS. B35 does not touch email.
  - The go-mode server log lists all five B35 routes among "Go routes:
    371". Node saw only the deferred cases: the emoji-cut task detail,
    resume past its 404/409, and clear-inactive without TURNS.
- The memory fix (880608fec): `TestCtDataImportB35` is byte-identical to
  its golden in node, go, go-proxy and TURNS. The embedding now fails with
  `fetch failed` on loopback.
- External hosts: 0 after the fix. Before it, each of the four full logs
  had one 401 from api.openai.com (see Deviations), plus the never-fetched
  `https://auth.invalid`.
- Goldens `agents-b35`, `channels-clear-inactive-b35` and `data-import-b35`
  were recorded in node mode and are byte-identical in the other three
  modes.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract` are clean;
  - `go test -race ./internal/... ./ai/...` is ok, including
    `TestSweepFreesExpired`;
  - win-run (no `-race`) and wsl-run `-race` are ok for agents and
    dataimport.
- Node:
  - `tsc -p tsconfig.node.json --noEmit` is ok;
  - vitest `electron/go-b35-bridge.test.ts`: 4 passed. The full electron
    vitest suite was not rerun.
- `routes.sh --check` and `gen-genui-template.sh --check` are ok.

## B36 design and result — the Responses / Anthropic proxy routes

Three routes moved to Go (group `llm-proxy`, `internal/llmproxy`):

| route | Go does | stays in Node |
| --- | --- | --- |
| POST /proxy/:providerId/v1/responses, /proxy/:providerId/responses | the Chat Completions request (the OpenAI SDK's retries, per-attempt timeout, error messages and SSE reading), the conversion to Responses API events (`data:` lines) or, without `stream`, the final response object | the provider lookup, the zod schema, the payload and response-object builders (prepare); plugin providers, Google, `useResponsesAPI` (passthrough) |
| POST /anthropic-proxy/:providerId/v1/messages | the same over Chat Completions, then the fallback to the provider's /responses (networkFetch) for a "not a chat model" error, and a model cached as `responses` straight to /responses; streaming (`event:`/`data:`) and not | the same, plus the model API-type cache: Go reports what it learned through `/__alma_go/proxy/api-type` |

Commits: d4550d140 (Node fixes and the golden), a3ce4feac (the prepare
bridge), 73f1dc3dc (Go).

### How a request runs

1. `httpx.JSONBody`; anything else (another content type, an array body)
   defers.
2. `POST /__alma_go/proxy/prepare` (`electron/go-proxy-bridge.ts`, Go's
   client `internal/nodebridge/proxy.go`) with the route, provider id, the
   first Authorization header and the body. It answers:
   - `reply`: the route's own error (unknown provider, missing key, schema
     failure) as status + JSON text; Go sends it;
   - `node`: Go defers (the reason is logged by Node);
   - `go`: the first upstream request(s) as `{url, headers, body,
     timeoutMs?, maxRetries?}`. For Anthropic, `chat` is absent exactly
     when the model is cached as `responses`; `responses` is always there.
3. Preflight: `providers.Streamer.Preflight` for the chat request (plain
   fetch) and the responses request (networkFetch settings). Any refusal
   (a URL or header undici treats differently, a fractional retry count)
   defers, before a byte is written.
4. Go serves. The client's hang-up is `r.Context()`: it aborts the
   upstream attempt, the retry wait and the body read, as B36's Node fix
   does.

`internal/providers/stream.go` is the transport: `Bare` (one
`globalThis.fetch`, what the SDK uses: no timeout, no retries, no
User-Agent), `Net` (networkFetch: the stored timeout to headers, retries
on 408/425/429/5xx and fetch failures, the User-Agent), gzip/deflate
bodies, `ErrTerminated` for a body cut mid-read.

`internal/llmproxy`:
- `sdk.go`: `client.chat.completions.create`: the retry loop
  (retry-after-ms, retry-after seconds or date, else 0.5s·2^n capped at
  8s with 25% jitter, `x-should-retry`), `x-stainless-retry-count` per
  attempt, the per-attempt timeout, APIError's message, the non-stream
  parse, and the stream with the 90s stall timeout per chunk.
- `sse.go`: the SDK's LineDecoder / SSEDecoder / chunk splitter ported
  literally (a trailing event with no blank line is dropped, as there), a
  streaming TextDecoder.
- `js.go`: the JavaScript semantics the converters lean on: property reads
  that throw `Cannot read properties of undefined (reading 'x')`, `+` on
  mixed values, truthiness, `for…of` on a non-iterable. A malformed chunk
  fails with Node's message.
- `responses.go`, `anthropic.go`: runCreateResponseStream /
  handleOneTurnStream, runAnthropicStream / NonStream and the two
  ViaResponses converters, statement for statement.

### Deviations

- No networkFetch request log line and no undici 10s connect timeout on
  the Go side.
- Accept-Encoding is gzip/deflate only; a br/zstd answer (which Go never
  asks for) reads as `terminated`.
- Edge-case TypeErrors (non-iterables, `in` on a primitive, `.slice` on a
  non-string) are worded like V8's for the common shapes, not every one.
  Lone surrogates in upstream strings become U+FFFD.
- A Retry-After date is parsed with `http.ParseTime` (RFC 1123 and its two
  old forms), not `Date.parse`.
- A connect that times out reports "Connection error." unless the SDK's
  own per-attempt timer fired ("Request timed out.").
- The SDK's wait between retries ends early when the client goes away
  (Node's sleeps on).
- Node logs "Go serves the request" in prepare even when Go then defers on
  preflight, and a responses preflight refusal defers the Anthropic route
  even when the fallback would not have been needed.
- JSON.parse error messages (tool arguments, a non-stream /responses
  body) come from V8 through `/__alma_go/proxy/json-error`.

### Tests

All on mac1 unless noted, after merging server-go (c4ed17a2e) at 97dd84fee.

- Contract, full suites: node, go, go-proxy and TURNS all ok (about 200s
  each). TURNS: 203 "streams in Go", 0 DISAGREE. The go-mode log says
  "Go routes: 374" (B35's 371 plus these three).
- `TestCtProxyB36` (golden `proxy-b36`, recorded in node mode in
  d4550d140) is byte-identical in go, go-proxy and TURNS, and
  `TestCtProxyB36Disconnect` passes in all four. That covers the
  not-chat-model fallback and the cached `responses` route in Go.
- Node-side logs: in go and TURNS, Node logged "Go serves the request" 49
  times, and Node's own converters ran 0 times (no "Request body:" or
  "Request started at" lines; node mode has 56). External hosts: none but
  the never-fetched `https://auth.invalid`, in every mode.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract` are clean;
  - `go test -race ./internal/... ./ai/...` is ok. That includes the new
    `internal/llmproxy` tests (prepare defers and replies, Responses
    events and sequence numbers, the SDK's retries with retry counts and
    waits, APIError messages, the not-chat fallback, JSON-parse and
    TypeError messages, the stall timeout, the SSE decoder at every chunk
    size, the TextDecoder across split runes) and
    `internal/providers/stream_test.go` (header and body pass-through,
    gzip, `terminated`, abort, networkFetch retries, fetch failures,
    Preflight refusals);
  - win-run (no `-race`) and wsl-run `-race` are ok for llmproxy and
    providers.
- Node:
  - `tsc -p tsconfig.node.json --noEmit` is ok;
  - vitest `electron/go-proxy-bridge.test.ts`: 7 passed.
- `routes.sh --check` and `gen-genui-template.sh --check` are ok.
  `TestCtProxyB36` now declares its three routes.
## B37 result

The chrome-relay group moved to Go, with `WS /ws/browser-relay` and the
token half of `GET /api/browser-relay/config`. Go now owns the extension's
socket, the pending requests (30 s timeout, `req_<n>_<ms>` ids), the token
in settings, and `~/alma/chrome-extension`. 16 of the 20 routes are Go's;
click, type, read and read-dom stay in Node. Those four run Node's
element-tool scripts (selector resolution, receipts, Turndown) and reach
the socket through Go. The go-mode server log says "Go routes: 387".

| route | Go does | stays in Node | commit |
| --- | --- | --- | --- |
| WS /ws/browser-relay | the token check (4001 `Invalid token`, 4403 `device_revoked` for a revoked paired phone), one extension at a time (a new one closes the old), `status`/`ping`/responses, every pending request rejected on disconnect, the state pushed to Node | nothing | 1a720d0cf |
| GET /api/chrome-relay/status, GET token, POST token/regenerate, POST launch-chrome, GET extension-path | the answers, the token in settings, the stable folder copied from the bundled extension (Node names its path) with config.json, the Chromium/Chrome for Testing launch | a body Go does not read the same way (a form, invalid JSON); Node then answers through Go's op `route` | ab8337d22, ab7ce91b9 |
| GET /api/browser-relay/config | the Origin check and, with chrome-relay on, the port and token | with chrome-relay off: the port and token (Node's manager) | 1a720d0cf |
| POST tabs, tabs/create, navigate, screenshot, eval, scroll, back, forward, upload, detach, detach-all | Node's handlers line by line: the extension's answer shapes, `res.json(undefined)`, the 5 s new-tab metadata wait, the screenshot file in tmpdir with Buffer.from's base64/array rules, CDP evaluate with awaitPromise/callFunctionOn, upload's DOM steps, the JS error texts | a form or non-object body, a truthy non-string upload selector (Node's own TypeError) | ab8337d22, 7c51726f5 |
| POST click, type, read, read-dom | nothing | everything; their requests go through Go's socket | ab7ce91b9 |

The bridge runs both ways. Go → Node: `POST /__alma_go/chrome-relay` in
`electron/go-b37-bridge.ts` (op `state`: the connection mirror with a
sequence number, so a late push never overwrites a newer one; op
`extension-source`: the bundled extension's path, which depends on
Electron's app paths). Node → Go: `POST /__alma_go/chrome-relay-node`
(`internal/chromerelay/node.go`), named by `ALMA_GO_CHROME_RELAY_URL` in
Node's environment. It has op `request` (sendRequest for the element tools),
`state`, `token` (`getTokenAsync`), `close-phones` (a removed paired phone)
and `route` (a control route Go deferred). In go mode chromeRelayManager
refuses to touch the socket, the token or the folder itself
(`notInGoMode`), so each resource has one writer.

### Deviations

- click, type, read and read-dom stay in Node (see above). Their behavior
  is unchanged: only the transport goes through Go.
- A lone surrogate in an extension frame or a body becomes U+FFFD in Go.
- `Buffer.from` on a non-array object: the valueOf, `length` and
  Buffer-JSON cases are not reproduced; Go answers Node's TypeError text
  for a plain object.
- fs error texts are best effort. MkdirAll's ENOTDIR is mapped to Node's
  EEXIST; other errnos use Node's names.
- A bridge transport error (Go unreachable) can show up as the error text
  of a Node element tool.
- `cdp_event` frames are not forwarded: Node's onCDPEvent has no listeners.
- An array-shaped settings row for the token is not rewritten.
- `/ws/browser-relay` is matched on the path alone, as Go's WS router does.
- Non-object params from Node's bridge become `{}`.
- The contract test normalizes the minified variable in `<VAR> is not
  iterable` (detach-all on a non-array tab list): its name depends on the
  bundler, so Go says `tabs`.

Node quirks kept, not fixed:

- `detach` answers a failure with 200 `{error}`, not 500.
- config.json always says port 23001, whatever port the server has.
- An extension error whose `message` has its own `toString` leaves the
  request pending forever in Node. Go keeps the HTTP request open until
  the client goes away, as Node does.

### Tests (final HEAD 0d5d9db87; this section is docs only)

- Contract, full suite in all four modes:
  - node ok;
  - go-proxy ok;
  - TURNS: 203 "streams in Go", 0 DISAGREE, 0 lagging;
  - go: everything passed except TestCtMobileRelayLink (the relay's
    `error` frame and its 1011 close raced: `Relay connection closed
    (1011: ct)` instead of `ct rejected`) and TestCtTeamHostLifecycle
    (the socket's first `team_status` was the stopped one). B37 touches
    neither mobile relay nor team. Both passed 3 of 3
    when rerun alone in go mode.
  - The go-mode server log says "Go routes: 387", the 16 chrome-relay
    routes among them. Node saw only three relay requests, all deferred
    cases: the status form body, the urlencoded navigate, and the tabs
    form/invalid JSON.
- External hosts: 0. The four full logs name only the never-fetched
  `https://auth.invalid` besides loopback.
- Golden `chrome-relay-b37` was recorded in node mode and is
  byte-identical in go, go-proxy and TURNS.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract` are clean;
  - `go test -race ./internal/... ./ai/...` is ok;
  - win-run (no `-race`) and wsl-run `-race` are ok for chromerelay,
    browserrelay and server.
- Node:
  - `tsc -p tsconfig.node.json --noEmit` is ok;
  - vitest `electron/go-b37-bridge.test.ts`, the chromeRelay tests and
    `electron/go-b35-bridge.test.ts`: 3 files, 10 passed. The full
    electron vitest suite was not rerun.
- `routes.sh --check` and `gen-genui-template.sh --check` are ok.

## B38 result

The team group's write routes moved to Go: all 17 loopback write routes
(electron/team/api.ts), and POST /api/team/join and POST /api/team/me on
the team-host listener. With B18's reads, Go now fronts every team route
except the member listener's channel/message/submit/file routes that carry
a body (submissions with inline images), which still pass through Go's
listener proxy to Node's listener backend. Go reads the body, runs every
check the route makes before it touches state, and builds the answer.
Node stays the only writer: each write is one op on a bridge call. The
team state is TeamCore (hosting, channels, drafts, policy, Team Alma's
turns), the TeamClient (the connection to someone else's host),
the team tables, `settings.team.host` and the chat threads a channel lives
in. All of it stays in Node, and so do the relay OAuth state and Team
Alma's LLM generation.

| route | Go does | stays in Node (op) | commit |
| --- | --- | --- | --- |
| PUT /api/team/me | name (`trim().slice(0,64)` in UTF-16 units, blank ignored), email (`trim().slice(0,254)`), the answer | `me`: settings.team.host or the host's profile (TeamClient.updateProfile), membersChanged | edd0a026b |
| POST /api/team/channels/:id/submit | the body | `submit`: everything (core.submit, which may start a Team Alma turn; or the member relay with gallery images inlined) | edd0a026b |
| POST /api/team/drafts, DELETE /api/team/drafts | `threadId required`, `{draft}` | `draft`: the channel check (assertChannel, or the member's relayed channel list), proposeDraft; `draft-clear` | edd0a026b |
| PUT /api/team/policy | mode/topics/rate checks in the route's order, topics filtered to strings | `policy`: the 409 for a non-organizer first, then Go's 400, then setPolicy | edd0a026b |
| POST /api/team/join, POST /api/team/leave | teamInvite.ts's parseInviteLink (JS `\s`, full-width punctuation), `Invite link not recognized` / `hostUrl and code required`, code trimmed | `join`: the 409 while hosting, then Go's 400, then TeamClient.join (it reaches the host); `leave` | edd0a026b |
| POST /api/team/host/enable, disable, PUT relay | the patch (port in (0,65536) floored, name, email, relay bool), `enabled must be a boolean`, `{...hostSettings, ...hostStatus, lanAddresses, relay}` | `enable` (409 for a member), `disable`, `relay`: writeHostSettings, which starts and stops the listener and the relay | edd0a026b |
| POST /api/team/host/invites | name trimmed and cut, hostUrls, buildInviteLink, viaRelay, reason, relayError | `invite`: the 409 when not hosting, createInvite, the port, relayStatus, lanAddresses | edd0a026b |
| POST /api/team/host/relay/sign-in | the answer | `sign-in`: beginRelaySignIn (OAuth state in Node's memory; its callback is a Node route) | edd0a026b |
| POST members/:id/revoke, POST channels, POST channels/share, PUT channels/:id/archived, DELETE channels/:id | `name required`, `threadId required` (trimmed id), `archived required`, the answers | `revoke` (404), `channel`, `share`, `archive` (409 when not hosting, then Go's 400), `unshare` | edd0a026b |
| team-host POST /api/team/join | `code required`, the body (256kb, express.json's rules) | listener op `join`: redeemInvite | a5d2b4f05 |
| team-host POST /api/team/me | the body (before auth, as Express parses it first), name trimmed and cut, 401 | listener op `me`: authenticate, touch, updateMemberProfile, audit, membersChanged | a5d2b4f05 |

The bridge: `POST /__alma_go/team-write` (electron/server.ts, inside the
go-bridge(team) block) runs `writeTeamForGo` (electron/team/api.ts).
`nodebridge.Client.TeamWrite` calls it with no deadline, because submit can
wait on a member relay and join on a remote host. An op answers `{value}`,
or a thrown error as `{error:{status,message}}`, which is what `fail()`
sends. A 4xx that Go found travels as `invalid`. The op throws it after
its own scope check, so a 409 still beats a 400 wherever the route checks
the scope first (policy, join, archived). A composite answer comes back
as its parts, and Go composes it. The listener's two ops are new cases
of B18's `readTeamListenerForGo` (electron/team/host.ts), behind the
existing team-host-rt bridge.

### Deviations

- A body Go does not read the way express.json does goes to Node's route,
  which answers the whole request. That covers a form or text body,
  invalid JSON, an array, Content-Encoding, a cut name or email that would
  split a surrogate pair, and join's non-string non-null `name` (Node
  throws a TypeError there). Node is the writer, so nothing is done twice.
- A bridge transport error also defers to Node's route. If Node died
  after an op wrote and before it answered, the route would run the write
  a second time. Node is down in that case anyway.
- A thrown status that `res.status()` would refuse (not an integer in
  100–999) becomes Go's generic 500 instead of Express's error page. The
  write had already run.
- leave, DELETE drafts and sign-in have no try/catch in Node, so a throw
  is Express's HTML 500. In Go, leave and DELETE drafts answer
  `{error}` with 500, and sign-in defers. beginRelaySignIn changes nothing
  before it throws.
- The listener's POST /api/team/me and join answer a refused status with
  a JSON 500, not a second try in Node.

Node quirks kept, not fixed:

- POST /api/team/host/channels and /channels/share do not require
  hosting. A non-host can create a team channel thread.
- DELETE /api/team/host/channels/:id answers `{ok:true}` for an unknown id.
- POST /api/team/host/members/:id/revoke does not check hosting either: it
  revokes the stored member row of a team that is not running. An unknown
  id is 404 `No such member`.
- Express's case-insensitive and trailing-slash routing still goes to Node
  for the listener's two POSTs, since Go matches the exact path.

### Tests (final HEAD bdad3e2cd; this section is docs only)

- Contract, full suite in all four modes:
  - node: everything passed except TestCtMCPServersCRUD (a known
    flake), which passed when rerun alone;
  - go-proxy ok;
  - go ok;
  - TURNS ok: 203 "streams in Go", 0 DISAGREE, 0 lagging.
  - The go-mode server log says "Go routes: 407". All 27 /api/team
    routes are among them: B18's 10 reads and these 17 writes.
- Golden `team-b38` was recorded in node mode and is byte-identical in
  go, go-proxy and TURNS. It covers the 17 routes' edges and answer shapes
  outside a team and while hosting on a loopback port with the relay off,
  and the listener's POST join and me.
- Two order fixes in the contract tests:
  - TestCtTeamB38 lives in ct_team_writes_test.go so that it runs after
    TestCtTeamHostRelay, whose golden records a policy that was never set.
  - Its leave line hides `lastError`, which earlier member tests leave
    behind.
  - TestCtTeamHostLifecycle now waits for `running: true` before it reads
    the socket's status. That was the B37 flake.
- External hosts: 0. Besides loopback, the logs name only the
  never-fetched `https://auth.invalid`.
- Go:
  - `go vet ./...` and `go vet -tags contract ./contract` are clean;
  - `go test -race ./internal/... ./ai/...` is ok except
    TestScrollbackCapThroughPTY, a known flake in a package B38 does not
    touch;
  - win-run (no `-race`) and wsl-run `-race` are ok for team, teamhost,
    nodebridge and server.
- Node:
  - `tsc -p tsconfig.node.json --noEmit` is ok;
  - vitest `electron/go-b38-team.test.ts` and `electron/go-team.test.ts`:
    2 files, 14 passed. The full electron vitest suite was not rerun.
- `routes.sh --check` and `gen-genui-template.sh --check` are ok. ROUTES.md
  reports team 27/27 and team-host 5/5 covered.

## B39/B40: the route-op shortcut is not merged (2026-11-11)

Both waves added a bridge that makes Go "own" a route while Node still runs
the Express handler against a captured response (B39 `noderoutes` +
`electron/go-b39-bridge.ts`, B40 `routeop` + `electron/go-route-ops.ts`).
That moves no logic into Go: it is the proxy fallback with an extra hop and a
second copy of the bridging code, while the route counter goes up. Neither
branch is merged; they stay as `port-b39-ws` and `port-b40-mem` for reference.

Rule from here on: a route counts as ported only when its logic runs in Go.
A handler that must stay in Node (an LLM call Go cannot yet make, Electron OS
APIs, Node-only in-memory state) stays proxied until that dependency itself
moves; a narrow `/__alma_go/*` bridge for one dependency (B35 agents, B38
team writes) is fine, a generic "run the Express handler" bridge is not.

Kept from B40: c9f0351b1 (cherry-pick of 0b93514ee) — the memory embedding
fallback keeps a Google provider's baseURL (server.ts, tools/recall.ts), and
RearviewLedger.flush keeps ackedMilestone in meta.json.

## B41: memory search in Go (2026-11-11)

POST /api/memories/search runs in Go (`internal/memories/search.go`, group
`memories`). Go routes: 410.

- Scores. `alma_vec_distance_cosine` (`internal/sqlitevec/cosine.go`) is a
  native Go function registered on every connection. It reproduces the npm
  sqlite-vec build Node loads:
  - darwin-arm64: clang contracts the odd last element into an FMA, read
    from vec0.dylib with `otool -tV`;
  - linux-x64 and windows-x64: plain f32.
  The Wasm `vec_distance_cosine` drifts in the last bit for odd dims.
  TestCosineMatchesNode checks dims 1, 2, 3, 5, 768 and 1536 bit for bit
  against Node on mac1, WSL and Windows.
- Flow, in Node's order:
  1. readiness;
  2. the query (400);
  3. the provider probe (400 noProviderMsg);
  4. `rewriteQuery ?? memory.queryRewriting`;
  5. the rewrite through toolgen on the memory tool model. A failure or
     empty text falls back to the original;
  6. the embedding (Go, or Node's local model via the bridge);
  7. one BEGIN IMMEDIATE transaction: ensureVectorTableDimensions, the
     vector query, the Drizzle row select, filters, a stable sort by score,
     and the accessCount/lastAccessedAt writes.
  Results carry the rows as they were before the writes.
- Stored vectors of another length answer Node's 500 with sqlite-vec's
  exact "Vector dimension mistmatch…" text, checked before the query.
- Defers, all decided before the rewrite sends anything:
  - a non-number limit, threshold or threadId, or a fractional limit;
  - tags that are not an array of strings;
  - a plugin tool model, or a toolgen.ErrNode;
  - stored metadata Node would mangle: a string accessCount, a string tags,
    or non-object metadata. These roll back the transaction.
  After a rewrite, only a bridge error or an unusual vector defers.
- Tests:
  - search_test.go covers inputs, ordering against Cosine, filters,
    accessCount, the mismatch 500, the rewrite and the settings;
  - contract TestMemoriesSearchB41 covers filters, access counts, the
    rewrite (exactly one LLM request) and the fallback. It passes in node,
    go and go-proxy modes, and Node's log shows no search request in go
    mode.

## B42: time clues in Go (2026-11-11)

GET /api/refs/time-clues, GET /api/refs/time-clues/days and POST
/api/refs/time-clues/seen run in Go (`internal/refs/timeclues.go`, group
`refs`). Go routes: 413.

- Ranges. `parseRangeID` is dateRange.ts's parseDateRangeId: the
  `YYYY-MM-DD..YYYY-MM-DD~Zone` form, round-tripping dates, start before
  end, and `midnight`'s four-step walk to the instant whose local wall
  clock reads 00:00. Go answers only for `UTC` and IANA Area/City names in
  1970–2037; other zones and years defer, since Intl and Go's tzdata may
  disagree there. `today` stands in for naturalDateRange('today').
- Cron one-shots. jobs.json is read from the cron service's directory
  (`cron.Service.Dir`, the CRON_DIR Node posts at start). The routes defer
  until it is known. `oneShots` is scheduledDateSources over the 'at' jobs:
  enabled or previously run, the range check before the cap, a stable sort
  by toISOString. Clues carry the linked thread's title unless it is
  incognito.
- Clues. Node's exact SQL (LIMIT 51, the activePath filter, the seen
  join, the unread count) plus team clues on the first page. Go defers
  until repairChipClues' 'chips' receipt exists, so Node does the one-time
  grammar repair.
- Seen. One transaction inserts the receipts for the message and team
  clues of today's local day and drops older days' rows, then
  `time_clues_seen` goes out through `Bridge.RefsEffect`. A body with a
  lone surrogate escape defers.
- Tests:
  - timeclues_test.go covers range parsing across DST, today in a zone,
    one-shot filtering, cap and defers, and the three routes on a temp
    database with a jobs.json;
  - contract TestCtTimeCluesB42 (golden `timeclues_b42.golden`) indexes a
    message naming two dates, links an 'at' job to its thread, then reads
    the list (Asia/Shanghai, UTC, offset), the days, a seen receipt and
    the list again. It passes in node, go and go-proxy modes, and Node's
    log shows no time-clues request in go mode.

## B43: provider connection test in Go (2026-11-11)

`POST /api/providers/:id/test` (server.ts testProvider) runs in Go for a
database provider of type custom, openai or anthropic — the types B23 builds
a completions model for (`turns.Runner.CompletionModel`, server.ts
getAIModel). Go reads the row, answers the 404 (no provider) and 400 (no
API key), picks `modelId || models[0] || getDefaultTestModel(type)`, and
calls `generateText` with one "Hi" and `maxOutputTokens: 16` through the AI
SDK port; the answer is `{success, latencyMs, modelId}` or
`{success: false, error, latencyMs, modelId}` with the AI SDK's own error
text (APICallError, RetryError after a retried 5xx).

Unlike a turn or `/api/chat/completions`, testProvider sends no
llmRequestHints, so its fetch is the plain networkFetch: the settings'
User-Agent, the 30s header timeout and `retryAttempts` transport retries
under the SDK's own three attempts (a 503 upstream is asked 12 times, as in
Node). Go uses `providers.Streamer.FetchFunc` through
`turns.Runner.CompletionModelWith` for this; a request that fetch would not
send (non-POST, an unported URL, header or proxy setting) goes to Node
before anything leaves. The request log Node's fetch writes is not
reproduced.

Still Node's: plugin providers (`plugin:*`, providerRegistry), ACP (a
session), the other provider types (google, copilot, claude-subscription's
instructions, …), a non-object body or non-string modelId, and the provider
shapes Go would call differently (custom headers goTurnCustomHeadersPortable
rejects or a name given twice, a custom provider with no baseURL, a
fractional proxy port). Tests: `internal/providers/test_test.go`, contract
`TestCtProviderTestB43` (golden `providertest_b43.golden`, node / go /
go-proxy; go mode checks the "[providers] test … served in Go" log lines).

## B44: reference kinds, per-thread reindex, calendar checks (2026-11-11)

- `GET /api/refs/kinds` (listReferenceKinds): `refs.kindMetas` is
  REFERENCE_KIND_META's label/order/prefixes/scope, sorted by order; every
  kind is `available` (the built-in providers and scratch are registered
  when the API is set up).
- `POST /api/refs/reindex` with a threadId (`str()`: a string or an array's
  first string) is reindexThreadReferences: every row of the thread, by
  timestamp, has its message-sourced links rewritten from its text parts
  (`refs.extractInline`, a port of extractInlineReferences:
  INLINE_TOKEN_RE's 200-unit label, JS `\s`, the 4400-unit window, a
  case-sensitive `](alma://`), self-references skipped, first label kept;
  a row with none also loses its links by message id. The answer counts the
  distinct references. A row whose JSON does not parse, carries a lone
  surrogate, has a non-string text part, or has links but no string role
  goes to Node. Without a threadId it is Node's full reindex.
- `GET /api/refs/date-calendar`: the 400 (no valid absolute range), the 422
  (more than a year), and off macOS the `unsupported` answer; on macOS Node
  launches CalTool.

Tests: `internal/refs/kinds_test.go`, contract `TestCtRefsB44` (golden
`refs_b44.golden`, node / go / go-proxy).

## B45: clear a goal, set and stop a loop (2026-11-11)

- `DELETE /api/threads/:id/goal` (clearGoalApi): Go drops `metadata.goal`
  in one transaction (updateThread's merge with `goal: undefined`, so the
  key goes and updated_at moves, goal or not) and broadcasts
  `goal_updated {threadId, goal: null}` through ThreadSync. A missing thread
  writes nothing but still broadcasts and answers `{cleared: null}`, as
  Node does.
- `PUT /api/threads/:id/loop` (setLoopApi): `String(prompt ?? '').trim()`
  (400 when empty), 404 for a missing thread, then loop.ts parseInterval
  (`threadshttp.parseInterval`: the leading `5m` token and the trailing
  `every N unit` clause, JS `\s`, ASCII-only case folding as JS /i without
  u), normalizeInterval (Math.round to minutes, clamped to [1m, 1d]),
  createLoop (4000-unit prompt) and describeInterval. A truthy string
  `model` is written in the same transaction; any other truthy model, a
  U+FFFD in the prompt or a cut through a surrogate pair goes to Node.
- `DELETE /api/threads/:id/loop` (clearLoopApi): an active loop (a string
  prompt, no stoppedAt) gets `stoppedAt` and `stoppedReason: "stopped by
  user"`; otherwise nothing is written. The answer is `{stopped: prompt}`.
- The scheduler stays in Node. After each loop route Go calls threads-rt
  `loop-written {threadId, loop, written, start}`: Node updates
  loopingThreadIds and broadcasts `loop_updated` (written), then runs
  ensureLoopTimer (PUT) or stopLoopTimerIfIdle (DELETE), exactly the calls
  setLoopApi/clearLoopApi make. Node's tick reads and writes a loop in one
  synchronous step; a Go stop that commits inside that step is overwritten
  by the tick's write. With both writers in Node that could not happen, so
  the window is new, but it is microseconds wide (no await inside).
- Metadata Go does not read as Node does (not an object, a lone surrogate)
  defers before anything is written.

Tests: `internal/threadshttp/b45_test.go` (parseInterval, normalizeInterval,
the three routes against a fake Node), contract `TestCtThreadsB45` (golden
`threads_b45.golden`, node / go / go-proxy), plus TestThreads2Loop,
TestThreads2Goal and TestCtGenB29* unchanged.

## B46: delete one thread, switch a chat's thread (2026-11-11)

- `DELETE /api/threads/:id` (deleteThread → deleteThreadCore), with
  ALMA_GO_TURNS=1 only (BeginWrite set). getThreadById first: a missing
  thread is the 404 `Thread not found`, a row Drizzle cannot map (a JSON
  column JSON.parse throws on) is Node's 500. Under the write gate an idle
  thread goes through B31's deleteThreadRows (databaseService.deleteThread
  plus deleteThreadDiffStatsCache in one transaction), then threads-rt
  `deleted` runs Node's half (chat workspace to the Trash, ACP, terminals,
  `thread_deleted`) before the 204. Node keeps the request when the thread
  is busy in Go (deleteThreadCore aborts the generation first, which only
  Node's controller can do), when is_generating is 1, and when the
  transaction failed (nothing was written).
- `POST /api/threads/:id/switch` (switchThread): Node's checks in its order
  (404 target, 400 falsy sourceThreadId, 404 no mapping), then each active
  mapping of the source goes through setActiveChannelMapping's three
  statements (deactivate the chat/user's mappings, reactivate the target's,
  else insert one with generateId's shape), all in one transaction. The
  channel bridges read the active mapping from the database on every
  message (getActiveMapping), so nothing in Node's memory follows a switch:
  the note at "Left in Node" about runtimes is out of date. A truthy
  sourceThreadId that is not a string, a mapping row Drizzle would map
  differently (a non-text column, an is_active that is not an integer or
  null), a body that is not a JSON object and a failed transaction defer.

Tests: `internal/threadshttp/b46_test.go` (both routes against a fake
Node and a write gate), contract `TestCtThreadsB46` (golden
`threads_b46.golden`, node / go / go-proxy / TURNS), plus
TestCtChannelsClearInactiveB35, TestThreads2*, TestCtThreadsB22* and
TestCtGenB26* unchanged.

## B47: message reactions (2026-11-11)

- `POST /api/messages/:messageId/reactions` (setMessageReaction): the
  messageReactions.ts rules in Go. isValidReactionEmoji's
  `/\p{Extended_Pictographic}|\p{Regional_Indicator}/u` is a range table
  generated from V8's own regexp over every code point (b47_emoji.go;
  Extended_Pictographic pre-allocates its blocks, so the set holds across
  Unicode versions); trim and `\s` share JavaScript's WhiteSpace +
  LineTerminator set; the 32-unit cap counts UTF-16. Then getMessageById
  (404), applyReactionOp over normalizeReactions (409 at 12),
  updateMessageMetadata's `{...metadata, reactions}` with its usage
  spread and updatedAt in one transaction, and enrichMessageForBroadcast
  (slotId, depth, versionIndex/versionCount over the slot's siblings in
  timestamp order, sorted by createdAt) for the reply and the
  `message_updated` broadcast. A user-participation row gets
  updateMessageMetadata's indexMessageTimeClues through a new threads-rt
  op, `time-clues`.
- Node keeps: a message slimMessageForRenderer could rewrite (a file part,
  an image output: the gallery cache lookup), a metadata or usage value
  its spreads would turn into index keys, a sibling whose createdAt is not
  strict ISO (localeCompare), a row with a lone surrogate or one Drizzle
  cannot map, a body that is not a JSON object, a failed transaction.

Tests: `internal/threadshttp/b47_test.go` (the emoji table, every check,
the merge, the enrichment, the time-clue op, the deferrals), contract
`TestCtThreadsB47` (golden `threads_b47.golden`, node / go / go-proxy /
TURNS), plus TestCtThreadsB46, TestThreads2*, TestCtThreadsB22* and
TestCtGenB26* unchanged.

## B48: project card and run configuration (2026-11-11)

- Go (`internal/workspaces/projectcard.go`): GET and PUT
  `/api/workspaces/:id/project-card`, POST `…/project-card/propose` and
  `…/project-card/resolve-proposal`, PUT `…/project-config`.
  projectCard.ts's cleanText (JS trim, a UTF-16 slice), cleanStringList,
  cleanResume (parseReferenceUri is `refs.ParseURI`), parseProjectCard and
  parseProjectConfig are ported field for field, with JSON.stringify's
  key order and its dropping of undefined. propose counts `resume` as given
  whenever the key is there (null too), defaults the reason, and answers
  400 without brief/focus/resume; resolve-proposal answers 404 without a
  pending proposal, accepts only on `accept === true` (proposal ?? card)
  and otherwise drops the proposal. Each write is updateWorkspace (the
  column and updatedAt) and the `workspace_updated` broadcast.
- Node keeps: a card whose resume pointers carry a raw label (the URI
  itself, an `alma://…` or `@kind/…` label), which nameResumePointers
  names through the reference providers; a body or stored column holding
  an escaped lone surrogate; a cut through a surrogate pair; a column that
  is not text; a body that is not a JSON object. Consult and draft (LLM
  calls) stay in Node.

Tests: `internal/workspaces/projectcard_test.go` (parsing, raw labels,
config), contract `TestCtWorkspacesB48` (golden `workspaces_b48.golden`,
node / go / go-proxy / TURNS), TestCtWorkspacesProjectCard unchanged (its
pointer has a raw label: Node's path).

## B49: context usage (2026-11-11)

- Go (`internal/threadshttp/b49.go`): GET
  `/api/threads/:threadId/context-usage`. The active path is readThread
  (getThreadWithMessages' pure read); compaction-view.ts
  buildEffectiveMessages is ported for what the estimator reads (dead rows,
  the summary and its re-run replacing it, a partial row's live tail, a
  hollow assistant tail, a summary-less indicator), with pushRow's busy
  dispatch and reply notes and the sent-at line (formatSentAtLocal: the
  sender's zone, else the host's, ICU's longOffset as `UTC±HH:MM`).
  token-counter.ts's estimator (CJK at 2 units a token, the rest at 4, a
  ceiling per message, +10 a message, +50) and every part kind
  extractTextFromPart reads (tool args/results with the binary
  placeholders, file, source), then the stored-usage scan (both provider
  conventions, stale before the last indicator unless it names the live
  turn).
- Node, through threads-rt `context-gauge`: resolveModelCapabilities with
  effectiveContextWindow's observed rejections, the thread's fixed overhead
  and wire ratio (its memory first, then the stored metadata), and the
  host time zone.
- Node keeps: a read readThread defers; a part or field JavaScript would
  coerce (a non-string truthy text) or throw on (a part without a string
  type, parts that are not an array); a time zone that is not a plain IANA
  name Go loads, an offset with seconds, a year outside 1000–9999; a reply
  excerpt replyExcerpt would still clean; a usage that is not numbers; a
  repeated or odd query; any failure of the op.

Tests: `internal/threadshttp/b49_test.go` (tokens, sent-at, parts, reply
notes, the compaction view, the route and its defers), contract
`TestCtThreadsB49` (golden `threads_b49.golden`, node / go / go-proxy /
TURNS), TestThreads2ContextUsage unchanged.

## B50: dismiss and accept a project suggestion (2026-11-11)

- Go (`internal/threadbriefs/b50.go`): POST
  `/api/project-suggestions/:id/dismiss` and `…/accept`. projects.ts
  dismissSuggestion and acceptSuggestion are ported step for step:
  persist()'s upsert writes the kind as rowToSuggestion normalizes it and
  JSON.stringify of the parsed ids and draft. Accept takes the requested ids
  (an empty list falls back to the suggestion's), keeps the threads that
  exist, picks name/brief/focus/location with str()'s trim and UTF-16 cut,
  makes the folder, finds the newest unarchived workspace at that path or
  creates one (`workspaces.ProjectAt`), writes the confirmed card and the
  name (`ConfirmCard`), links each thread with skipUpdatedAt
  (`threadshttp.LinkWorkspace`, broadcast as thread_updated), then
  project_suggestion_updated and workspaces_updated.
- Node keeps: a body express.json would refuse or that is not an object; a
  stored row JavaScript would coerce or throw on (a draft that is not an
  object, draft fields that are not strings, thread ids that are not an
  array of strings, a column that is a BLOB, an empty-string workspace id);
  requested ids that are not strings; a location that is relative or not
  clean, or a folder Go cannot make; a stored workspace id with no row; a
  cut through a surrogate pair. Revise (an LLM call) stays in Node.

Tests: `internal/threadbriefs/b50_test.go`, contract
`TestCtProjectSuggestionsB50` (golden `projectsuggestions_b50.golden`,
node / go / go-proxy / TURNS), TestProjectSuggestionsLifecycle unchanged.

## B51: a thread's agent crew (2026-11-12)

- Go (`internal/threadshttp/b51.go`): GET `/api/threads/:threadId/agent-crew`.
  getAgentCrewTimelineByThreadId is read in one transaction (missions by
  updated_at desc, runs and handoffs by created_at, the summary counts), a
  harness mission adds getHarnessDataByMissionId's sprints, contracts and
  evaluations. The hydration from Node's task records (prompt → inputSummary
  and the mission objective, output → outputSummary and the spawned
  handoff's resultSummary) ports summarizeAgentCrewMarkdown /
  truncateAgentCrewText in UTF-16 units; the records come from the existing
  go-bridge(b35) op "list" in one call, made only when a mission has runs.
- Node keeps: a task record Node would throw on (a non-string prompt, a
  truthy non-string result or error) or holding a lone surrogate, a summary
  cut through a surrogate pair, the bridge failing.

Tests: `internal/threadshttp/b51_test.go`, contract `TestCtThreadsB51`
(golden `threads_b51.golden`, node / go / go-proxy / TURNS).

## B52: delete a secret, change its note or env (2026-11-12)

- Go (`internal/secrets/b52.go`): DELETE `/api/secrets/:name` and the
  metadata-only POST `/api/secrets` (no value or an empty one:
  secretsService.updateMeta — the 400s for a missing name, a non-string
  value and an unknown secret, note string/null else kept, env boolean else
  kept). No value is read or written, so no safeStorage call is needed.
  After the write, go-bridge(secrets-written) runs
  `secretsService.invalidate()` (the `this.cache = null` the service makes),
  so shell env injection and output redaction read the table again.
- Node keeps: a POST with a value (safeStorage encrypts it); a body
  express.json would refuse, that is not an object or that holds a lone
  surrogate; a URL name that is not valid UTF-8; a row List cannot read.

Tests: `internal/secrets/b52_test.go`, contract `TestCtSecretsCRUD` (now also
checks the Go log lines; node / go / go-proxy / TURNS).

## B53: usage statistics (2026-11-12)

- Go (`internal/usage/stats.go`): GET `/api/usage/stats`. The period or
  explicit dates (local midnight / the 1st / Jan 1 / now-7d, as ISO), the
  provider and model filters, getUsageStatsFromTable's two queries over
  usage_records, mergeAuxUsageStats over aux_usage_records (an aux error
  leaves the main stats), calculateCost, pricingStatusOf, the byProvider /
  byModel / byDate groups (JS object key order, then the cost/tokens sort),
  the summary counts and the year of activity levels.
- One narrow op, go-bridge(usage-pricing): `isCapabilitiesCacheReady()`
  (starting the load when not ready), resolveModelPricing per model and the
  registered plugin provider's name per provider id. The price list and the
  plugin registry stay in Node.
- No 60s answer cache in Go: every request reads the tables, so a new
  record shows at once (Node replayed its cached answer for up to a minute).
- Node keeps: a migration that has not completed (the json_extract scan of
  chat_messages); a query string Go's parser could read differently; a row
  whose model is not text or whose date is not YYYY-MM-DD; a price that is
  not a number; any database or bridge error (Node's 500 carries its text).

Tests: `internal/usage/stats_test.go`, contract `TestCtUsageStatsB53`
(golden `usage_b53.golden`, node / go / go-proxy / TURNS).

## B54: thread archiver (2026-11-12)

- Go (`internal/archiver`) runs the whole ThreadArchiver service. Node's
  initializeThreadArchiver steps aside when ALMA_GO_ARCHIVE_URL is set.
  - It writes to `<workspace>/threads` (settings workspace.path, else
    `<data>/workspaces/default`) and keeps `.archive-state.json`'s
    lastArchiveTime.
  - Passes: a full pass 2 minutes after start, then an updated-since-watermark
    pass every 30 minutes. One pass runs at a time.
  - Each thread is one markdown file: Node's frontmatter, its file name (60
    UTF-16 units of the safe title), the [System: …] prefix stripped, text
    parts joined, local "YYYY-MM-DD HH:mm" times. Cron threads and threads
    with no text are left out.
- POST `/api/threads/archive` runs a full pass in Go. It answers 503 before
  start and after stop.
- A turn's end (Node's finalizeTurn, which covers Go turns too) posts
  `{op:'thread'}` to go-bridge(archive) `/__alma_go/archive-node`. Go
  debounces per thread (20 s), as Node did.
- Node keeps: a body that is too large or not JSON (express.json's error).
  When Go owns the archiver, Node's answer to that body is 503.

Tests: `internal/archiver/archiver_test.go`, contract `TestCtThreadArchiveB54`
(golden `archive_b54.golden`, node / go / go-proxy / TURNS).

## B55: usage migration (2026-11-12)

- Go (`internal/usage/migrate.go`): POST `/api/usage/start-migration` and
  the startup run, 2 s after the server is ready (Node's
  startBackgroundUsageMigrationIfNeeded steps aside when
  ALMA_GO_USAGE_MIGRATION is set). It is runUsageMigration:
  - the running flag;
  - the count of messages with a metadata.usage;
  - batches of 500 messages, ordered by id and joined to their thread;
  - INSERT OR IGNORE in one transaction per batch;
  - the status row's updates (the row is created when missing);
  - usage_migration_progress on /ws/threads after each step.
- Like Node, it answers only after the first batch: Node's synchronous part
  runs up to its first yield.
- JS semantics are kept:
  - `?? 0`;
  - `"7" + 3` gives "73";
  - a usage that is not an object has no fields;
  - better-sqlite3's bind error for a boolean or an object fails the batch
    with its own message, which the contract checks against Node;
  - SQLite's own text for a malformed metadata.
- Shutdown stops the run at its next batch, leaving the status as
  running, as when Node quits. The next start begins again.
- Node keeps: a body that is too large or not JSON.

Tests: `internal/usage/migrate_test.go`, contract `TestCtUsageMigrationB55`
(golden `usage_migration_b55.golden`, node / go / go-proxy / TURNS).

## B56 — TTS sentence split in Go

- `internal/speechtext` ports electron/tts/sherpa/text-clean.ts whole: markdown
  stripping, dominant-language detection, acronym spelling, dash/interpunct
  rewrites and the zh/en chunk splitter, with JS `\s`/`\S` and `/gm` line
  anchors (\n, \r, U+2028, U+2029) kept exact.
- `POST /api/tts/speech/split` (group `tts`): 400 `text is required` for a
  missing or non-string text; a body with a `\uD8xx`-style escape defers so a
  lone surrogate keeps Node's UTF-16 semantics.
- Contract `TestCtTtsSplitB56`: a 36-text corpus plus the 400s, one golden in
  node / go / go-proxy / turns.

## B57 — remote host test / browse over ssh in Go

- `remotehosts/ssh.go` ports execOnHost, testConnection and browseDirectory
  (electron/remote/remoteHostService.ts): the same ssh flags and
  ControlMaster socket dir (ALMA_USER_DATA_DIR or ~/.config/alma, ssh-cm),
  ALMA_SSH_BIN, the 255 = connection-failed rule with classifySshError, the
  15s/20s kill + `ssh -O exit` reset, the ENOENT message.
- `POST /api/remote-hosts/:id/test`, `GET /api/remote-hosts/:id/browse`.
  Connection status stays in Node (the exec layers there share it): the
  markStatus calls a Go run makes are replayed in order through the narrow
  `/__alma_go/remote-hosts-report` op (applyGoHostReport), before the
  answer, so the remote_host_status broadcasts are Node's own.
- Contract `TestCtRemoteSSHB57` uses a fake ssh first on PATH; one golden in
  node / go / go-proxy / turns.

## B58 — settings/test-proxy in Go

- `providers/proxytest.go` ports testProxyConnection: the body's proxy
  (normalizeProxySettings) on a fresh dispatcher from netfetch's
  transports (CONNECT / TLS-to-proxy / SOCKS5, the stored custom CA), a
  bare fetch of the test URL, then the api.country.is lookup and the flag
  emoji; one timer ("Proxy test timeout") covers both. `HTTP n`,
  `fetch failed`, the empty-IP and odd-country cases match Node.
- Defers: the `system` type, a fractional port, a host `new URL()` would
  reject or rewrite, a non-string url, a non-number timeoutMs.
- Contract `TestCtProxyTestB58` runs through the loopback-only fake proxy
  (country lookup and default URL refused); one golden in node / go /
  go-proxy / turns.

## B59 — worktrunk status/install in Go

- `internal/worktrunk`: GET /api/worktrunk/status and POST /api/worktrunk/install
  (group `worktrunk`), electron/worktrunkRuntime.ts: detection order
  (~/.alma/bin, PATH, the usual install paths; existsSync semantics, a cached
  path kept while it exists), `wt --version` (5s, first x.y.z, else the trimmed
  output), the managed install from the GitHub release (Alma-App UA, 301/302
  up to 5, tar.gz with the nested-binary move, zip on Windows, chmod 755),
  errors answered as `{isInstalled:false,installing:false,error}`.
- State is on disk; Node's own worktree creation re-detects, so nothing is shared
  in memory. A body that isn't a JSON object, or a non-scalar version, defers.
- Tests: unit tests against a local TLS release server; TestCtWorktrunkB59
  (fake binaries in the sandbox HOME, never a download) passes node/go/go-proxy/turns.

## B60 — simulators list + iOS boot/shutdown in Go

- `internal/simulators`: GET /api/simulators (group `simulators`) is
  listAllSimulators: `xcrun simctl list -j devices available` (DEVELOPER_DIR
  swapped off the CLT as simctlEnv does; a failure leaves the iOS part out),
  booted-first / newest-runtime / ICU name order, then the Android SDK's AVDs
  (ini pointer + config.ini, API → version name, tablet by dp width, running from
  the emulator's pid_<pid>.ini discovery files).
- POST /api/simulators/:udid/:action: the 400 check, and for an iOS UDID
  `simctl boot` (+ `bootstatus -b`, 120s) / `simctl shutdown` with the
  already-booted/shut-down tolerance and execFile's error wording. An
  `android:` id defers: Node's live view shares that boot-in-progress map.
- Tests: unit tests with a fake xcrun and fake AVDs; TestCtSimulatorsB60
  passes node/go/go-proxy/turns.

## B61 — whisper models (list / download / delete) in Go

`internal/whisper` serves GET /api/whisper/models, POST
/api/whisper/models/:modelId/download and DELETE /api/whisper/models/:modelId
(server.ts getWhisperModels / downloadWhisperModel / deleteWhisperModel).
The three share the in-flight downloads map (progress, bytes, speed, eta,
abort), so they move together. The download is networkFetch GET through
`providers.Streamer` (which now takes a Method), streamed to `<file>.tmp`
and renamed. A missing models dir, a request networkFetch's port leaves to
Node, and an unlink Node would fail (a directory) defer to Node.
Tests: `whisper_test.go` (a local upstream: done, 404, held + cancelled);
`TestCtWhisperB61` + `whisper_b61.golden` hold the huggingface CONNECT at a
loopback proxy, then refuse it — nothing leaves the machine.

## B62 — herdr commands + pane folder (files / content / binary) in Go

`internal/herdr` now serves GET /api/herdr/commands, /api/herdr/files,
/api/herdr/files/content and /api/herdr/files/binary. The only thing Node
keeps is the pane's folder, which lives in the hub's snapshot: one narrow
bridge op, `/__alma_go/herdr/pane-cwd` (`herdrPaneCwdForGo` →
`service.cwdOf(pane)`, `{found:false}` before the herdr routes exist).
In Go:
- `commands.go` ports listAgentCommands: Claude's project/config commands
  (nested 3 deep, `folder:name`) and skills, Codex's `prompts:<n>`, pi's
  prompts and `skill:<n>`. The frontmatter regexes and the JS trim/`.`
  semantics are ported, and so is the UTF-16 `slice(0, 200)`. A cut that
  would split a surrogate pair defers, and so does a relative
  CLAUDE_CONFIG_DIR/CODEX_HOME/cwd, which resolves against Node's working
  directory.
- `panefiles.go` ports paneFilePath (realpath containment). The tree is
  `workspaces.Tree`; a remote-host workspace path defers. The text preview
  is `workspaces.Preview`, which is getFileContent for an absolute path.
  The binary route is res.sendFile with dotfiles allowed and no-store, with
  send 1.2 / mime-types 3 content types for the extensions checked. Any
  other extension, a conditional or ranged request, and Windows defer.
- `workspaces/shared.go` exports those pieces; textPreview now sits on
  readPreview.

Tests: `commands_test.go` covers describeCommand cases, the three agents'
order and dedupe, the defers, and the pane-file containment through a
symlink. `TestCtHerdrCommandsB62` with `herdr_commands_b62.golden` seeds
the sandbox HOME's .claude/.codex/.pi and passes node/go/go-proxy/turns.

## B63 — tool-model git routes (commit message, AI conflict resolve) in Go

`internal/workspaces/gitai.go` serves POST
/api/workspaces/:id/git/generate-commit-message,
/git/conflicts/resolve-ai and /git/conflicts/resolve-all-ai. The model call
is `toolgen.Service` (getAIModelByProviderId + generateText), which gains
`TextMax` for the routes' `maxOutputTokens` (500 / 8000).
- The tool model is getEffectiveToolModel, and the error texts are Node's:
  no model, a bad `provider:model` string, and a provider that is missing,
  disabled or not signed in. A non-string model setting defers.
- The commit message takes `git diff --cached`. It cuts the diff at 8000
  UTF-16 units and adds the "(diff truncated)" note, then strips one
  leading and one trailing quote. A cut through a surrogate pair defers.
- The conflict prompt is Node's template word for word. Each side is cut at
  4000 units, the base block appears only when there is a base, and the
  context is spread (a non-object adds nothing, so the branch is the
  worktree branch or "unknown"). The reply is split at
  `---EXPLANATION---`, and the confidence is `/CONFIDENCE:\s*(HIGH|MEDIUM|LOW)/i`
  with JS `\s`.
- resolve-all-ai turns one file's failure into a low-confidence result that
  keeps the markers. It writes every result except a low one that still has
  markers. A path that may leave the root defers before any model call.
- A plugin or unsupported provider (`toolgen.ErrNode`) defers before any
  request goes out.

Tests: `gitai_test.go` covers the quote stripping, the reply parsing
(including NBSP/BOM whitespace), the context and the prompt truncation.
`TestCtWorkspacesGitAIB63` with `workspaces_git_ai_b63.golden` records the
exact prompts and token caps, the parsed results, the files written, the
404s and the commit-message truncation. It passes in node/go/go-proxy/turns,
and so do the existing TestCtWorkspacesGitCommitMessage and
TestCtWorkspacesGitRebaseConflicts.

## B64 — POST /api/people/from-team in Go

`internal/people/fromteam.go` ports createPersonFromTeamMember. The team
state stays Node's and is read with one `TeamRead("members")`. While
hosting, the members view gives the entry, and `core.hostName()` (the team
name) is the organizer's name in that view. Outside a team the answer is
409. A member instance that relays to its host defers, and so do a bridge
error and an entry whose fields are not strings or null.
- The name is the override when it trims to something, else the member's
  name. `/[\\/:*?"<>|]/` becomes a space, JS-`\s` runs collapse to one
  space and the ends are trimmed, which leads to 400 for "", "." and "..".
- The record keeps an existing file's frontmatter (same key order, with
  team_member_id set in place, then team) and its content. A new record
  gets Node's "Member of the …" or "Team member." text.
- A 64-hex avatar with no avatar file yet is fetched from Gravatar through
  `providers.GlobalClient` (bare fetch, 8 s) into `<name>.avatar.team.jpg`.
  Any failure leaves the record without one, as Node's catch does.

Tests: `fromteam_test.go` covers cleanName, the 400/404/409 answers, the
create and merge bodies, the avatar fetch (once only) and the defers.
TestCtTeamHostLifecycle adds a name override and an unusable name. All
TestCtTeam*/TestCtPeople* pass in node/go/go-proxy/turns.

## B65 — /api/system (fonts, installed apps, site icon) in Go

- `internal/system`: the four /api/system routes, answering as the headless
  Node server the Go server always runs with.
  - fonts: font-list's platform getter (macOS: NSFontManager's families via
    JXA, the same list as its bundled fontlist binary; Linux: fc-list;
    Windows: its PowerShell command through cmd.exe), then standardize's
    quoting, the route's quote strip and a localeCompare sort. Node's
    fallbacks (system_profiler, VBS) and `\uXXXX` names defer.
  - installed-apps: `{supported:false, apps:[]}`, and the icon an empty 404
    (installedAppsSupported() is false under ALMA_HEADLESS).
  - site-icon: site-icon.ts with the headless nativeImage shim (rasters never
    decode, so only an SVG is found): page, link tags, manifest, ranking,
    6 tries, then Google's service. URLs are handled for the subset whose
    WHATWG parse is reproduced; any other URL, a br body, or the folding
    runes U+017F/U+212A defer the request to Node.
- Contract: TestCtSystemB65 (local site: redirect, manifest, raster, an SVG
  over 100 KB, a favicon that is an SVG by content). Font lists hash equal
  in node/go/go-proxy/turns; real font listing checked on Windows and Linux.

## B66 — in-app browser host (iabhost)

Go owns `/ws/iab-host`, `GET /api/iab/host`, the 26 forwarded `/api/iab/<op>`
routes (thread → workspace mapping included), the phone live relay on
`/ws/iab/<thread>` and the TURN fetch for a phone's `rtc_start` (cached for
0.8 × ttl, in-flight requests shared). Node keeps the WebRTC bridge: each host
socket opens a bridge socket to Node (`X-Alma-Go-Secret`), which sends the
welcome (with the page engine) and attaches `iabRtcBridge`; Go relays both
ways. Node's phone-removal closes go through `/__alma_go/iab-host-node`
(`close-phones`). Contract: `TestCtIabHostB66` (+ existing TestIab*/TestWsIab*)
green in node/go/go-proxy/turns.

## B67 — /api/iab/<op> with no native host

The headless Node never binds a <webview> (the shim's webContents.fromId is
null), so with no host every iabManager call fails in resolve(). Go answers
those: 500 { error } for the ops that rethrow (info, reload, back, forward,
screenshot, cdp, dom-click, dom-type), 200 { success: false, error } for the
ones that catch, cua/dialog action validation (400 Unknown … action: String(x)),
dialog stop → { success: true }, GET /api/iab/status → { targets: [] }.
navigate (opens a tab) and other methods stay Node's. Contract:
TestCtIabNoHostB67 (exact goldens, odd workspace values) green in all modes.

## B68 — computer-use approvals and action log in Go

`internal/computeruse` serves the six database routes of /api/computer-use:
GET/POST /approvals, DELETE /approvals/:bundle, GET /check_approval (strict
mode read from the stored settings; auto-approval and the usage bump share
one transaction) and GET/POST /action_log (logging gated on
computerUseActionLogging; limit is Math.min(Number(limit) || 100, 1000)).
Inputs whose better-sqlite3 binding or JS coercion is not plain — a
non-string bundle_id/app_name/tool_name/sha/error_code, a non-integer pid or
duration_ms, absent args (Node's NOT NULL 500), a fractional or -Infinity
limit, a repeated query key, a BLOB or >2^53 column, unparseable args_json,
bad settings — go to Node. The daemon-backed routes (ping, permissions,
snap, click, …) stay Node's. Contract: TestCtComputerUseB68
(computer_use_b68.golden) plus the existing TestComputerUseApprovals and
TestComputerUseActionLog, green in node/go/go-proxy/turns.

## B69 — the computer-use daemon routes in Go

`internal/computeruse` (conn.go, driver.go) now speaks the helper daemon's
line protocol itself: DaemonConnection's in-order queue, per-request
timeouts, the head-of-queue watchdog that resets the connection, event lines
skipped, ComputerUseError mapping (400 for the eight user-facing codes, 500
otherwise, internal for a bare throw, an absent data field as an empty 200).
It serves all 24 daemon routes (status, ping, permissions, grant, apps,
list_apps, launch_app, windows, snap, get_app_state, click,
perform_secondary_action, drag, type, type_text, press, press_key,
set_value, select_text, scroll, lens, raise, shot, shutdown) with Node's
argument shaping. Node keeps the daemon's lifetime (spawn, adopt/replace,
TCC attribution, shutdown) and the PIP side effect through three narrow ops
in `electron/go-computer-use-bridge.ts`: `/__alma_go/computer-use/daemon`
(helper path, ensure → socket path or the mapped failure), `/shutdown` and
`/activity`. A bridge failure defers before anything reaches the daemon.
Non-darwin answers 400 unsupported_platform. Tests: driver_test.go (args,
activity, errors, timeouts, status/shutdown against an in-process fake),
vitest go-computer-use-bridge.test.ts (5), and TestCtComputerUseB69
(computer_use_b69.golden) against `contract/fakecu`, a fake helper that
contract.sh points ALMA_TEST_COMPUTER_USE_HELPER at — green in
node/go/go-proxy/turns.

## B70 — memories embedding rebuild in Go

- `POST /api/memories/rebuild`, `POST /api/memories/cancel-rebuild`,
  `GET /api/memories/status`, `GET /api/memories/rebuild-progress` run in
  `internal/memories/rebuild.go`: the provider is resolved once
  (`embeddings.Resolve`), every memory is re-embedded (`embeddings.EmbedVia`:
  Go for the remote providers, Node's `/__alma_go/memory-embedding` for the
  local model), the vec0 table is dropped and recreated with the first
  vector's dimensions, then batches of 10 run in parallel with a cancel check
  before each; a failed item is skipped but counted.
- Go owns the progress. Each step is handed to Node through the new narrow op
  `POST /__alma_go/memory-rebuild-progress`, which keeps it as the service's
  state (isReady stays false while rebuilding, so the other memory routes still
  answer Node's 503) and broadcasts it on `/ws/memory`.
  `/__alma_go/memory-status` now also says `initialized` and `error`.
- A rebuild Go cannot start (Node not answering, a provider Go cannot resolve,
  an uninitialized or failed memory service, a memories read Go cannot do)
  goes to Node before any state changes, and the four routes then stay Node's.
- Divergence: an "unusual" vector (not finite numbers) fails the rebuild with
  `invalid embedding` where vec0 would have thrown its own message.
- Tests: `internal/memories/rebuild_test.go`; contract
  `TestCtMemoriesRebuildB70` (exact bodies, every WS progress event, a dead
  embedder keeping the old vectors) in node, go, go-proxy and turns modes.

## B71 — chrome-relay click, type, read, read-dom

- `POST /api/chrome-relay/{click,type,read,read-dom}` run in Go
  (`internal/chromerelay/element*.go`): the AX-tree walk, refs (`e0`, `e1`…
  kept per tab in Go, resolved through `DOM.resolveNode`), the hidden-element
  refusal, the post-click tab settle, the typed-value check and the JS
  fallback when the AX tree fails. The page scripts are Node's template
  literals copied verbatim into `element_scripts.go`.
- Node's agent tools (ChromeRelayClick/Type/Read/ReadDom interactive) forward
  to Go via the relay op `element`, so the refs one tool prints are the ones
  the next resolves.
- Narrow Node ops kept: `html-to-markdown` (Turndown) and
  `readability-source` (the bundled Readability text, cached by Go).
- Tests: `internal/chromerelay/element_test.go`; contract
  `TestCtChromeRelayB71` records every request the page saw with each script
  as its sha256, so Go sends Node's JS byte for byte; node, go, go-proxy and
  turns modes, with the existing chrome-relay suites.

## B72 — project-card consult + draft

- `GET/POST/DELETE /api/workspaces/:id/project-card/consult` and
  `POST …/project-card/draft` run in Go (`internal/workspaces/consult.go`):
  the transcript file (`.alma/project-card-consult.json`, written as
  `JSON.stringify(t, null, 2)`), the consultant's system prompt (saved card
  and run config, the unsaved draft with its diff, the legal options, the
  folded summary), compaction of an outgrown transcript, model resolution
  (pick → project default → chat default → tool model → first enabled
  model), and the draft's prompt, parse and proposal. The prompt texts are
  Node's, copied verbatim.
- The tool-model slot defers only when plugin providers would decide it:
  with none registered (`/__alma_go/plugin-providers` empty) Go goes on.
- Narrow Node ops (`electron/go-b72-bridge.ts`): `references`
  (buildReferencedSection — the @-pointers resolved by Node's reference
  providers) and `propose`, for a proposal the Go propose handler leaves to
  Node. `refs.ExtractInline` exposes extractInlineReferences with canonical
  URIs.
- Tests: `internal/workspaces/consult_test.go`; contract
  `TestCtProjectConsultB72` records every model request (consult,
  compaction, draft) and the answers, transcript and proposal, in node, go,
  go-proxy and turns modes, with the existing consult/draft and project-card
  suites; the go-mode log shows each route served in Go.

## B73 — preview servers: start, stop, status, /ws/preview

- `POST /api/workspaces/:id/preview/start`, `POST …/preview/stop`,
  `GET …/preview/status` and `WS /ws/preview/:workspaceId` run in Go
  (`internal/workspaces/previewserver.go`), which now owns every preview
  server: the dev script under the bundled bun (`bun install` first, 120 s
  timeout, bounded logs as in PM-214; spawned through the shell in its own
  process group, ready on the vite/dev pattern, 60 s start timeout), the
  built-in static server (anti-scroll script injection, the MIME map, CORS,
  SPA fallback, 400/403/404/500 as Node answers), and a remote workspace's
  dev server over `ssh -tt -L` (the probe script, package-manager runner,
  python3 static fallback; `remotehosts.LookupHost` / `Host.Exec` with the
  host-status marks replayed on Node). Ports are found the way Node finds
  them (127.0.0.1, ::1 and 0.0.0.0 free).
- Status JSON keeps Node's key order (lastError/logOutput where first set;
  logOutput undefined drops out); every change is pushed to the workspace's
  `/ws/preview` sockets, and a new socket gets the current status first.
- The router gained `HandleWSPrefix` for Node's `path.startsWith('/ws/x/')`
  sockets; exact paths win.
- Defers only before anything changed: a body express.json() would inflate
  or reject, a folder with a non-UTF-8 name, no answer about the bundled bun,
  and a non-string entryFile that would reach the static URL (Go stops its
  own server first, as startServer does, and Node throws its TypeError).
- Tests: `internal/workspaces/previewserver_test.go` (injection, extname,
  logs, info JSON, remote probe parse, static handler, body, a fake-bun dev
  server; green on macOS, Windows and Linux); contract `TestCtPreviewB73`
  records the static server's pages and headers, a one-file restart, a dev
  script under a fake bun with every status event, stop, an early exit, a
  failing install and an empty folder, in node, go, go-proxy and turns
  modes, with the existing preview and WS suites; the go-mode log shows each
  route and socket served in Go.

## B74 — MCP OAuth sign-in

- `GET /api/mcp-servers/:id/oauth/status`, `DELETE …/oauth`,
  `POST …/oauth/start`, `GET …/oauth/flow`, `POST …/oauth/cancel` and
  `GET /mcp/oauth/callback` run in Go (`internal/mcpoauth`), registered with
  the mcp-client group, since the reconnect after sign-in needs Go to own
  the connections. The flow is a port of the SDK 1.24.3 `auth()`: protected
  resource discovery (path-aware, then root), authorization server metadata
  (OAuth then OIDC, path-aware then root, the CORS retry without headers),
  the resource check, dynamic client registration, client auth selection
  (basic, post, none), PKCE, the authorization URL (prompt=consent with
  offline_access), the code and refresh grants, and the
  invalid_client / unauthorized_client / invalid_grant retries. Fetches carry
  undici's default headers.
- Tokens and client info go to the mcp_oauth_tokens rows Node reads,
  base64-encoded the way the headless server's encryptString writes them.
- The manager matches oauthManager: pending callbacks by state (5 min
  timeout, "Authorization timed out"), cancel ("Authorization cancelled"),
  the flow map, the pre-clear of client info after a redirect_uri or
  invalid_client error, the invalid_redirect_uri retry, the DCR message
  rewrite, recordError (also its loss of the error with no row) and the
  reconnect by server name. The callback pages are Node's HTML.
- Deviations: zod and JSON.parse messages aren't reproduced; the callback
  page's message is HTML-escaped; a serverUrl Go can't vouch for defers at
  start; a callback whose state Go isn't waiting on defers to Node; Node
  still does connection-time OAuth and the periodic refresh; the redirect
  URI uses the Go public port.
- Tests: `internal/mcpoauth/mcpoauth_test.go` (URLSearchParams, URL parts,
  base64 decode, resource check, auth method, token schema, error parsing,
  PKCE, URL schema; green on macOS, Windows and Linux); contract
  `TestCtMCPOAuthB74` drives a local resource + authorization server through
  sign-in, refresh, revoke, a denial, a rejected code, cancel, the
  callback's errors and a server without registration, recording every
  request it gets, in node, go, go-proxy and turns modes with the existing
  MCP OAuth suites; the go-mode log shows the flow served in Go.

## B75 — support sessions and chat

- `POST /api/support/session`, `DELETE /api/support/session/:id` and
  `POST /api/support/session/:id/message` run in Go (`internal/support`):
  the session store (ids `sup_` + 10 base36 chars, the 30-minute idle sweep
  every 5 minutes, the 60-turn limit, one turn at a time per session), the
  knowledge pack (`pack.md`, embedded; a test checks it matches
  `electron/support/pack.md`), the defense layer (`screenInbound`,
  `screenOutbound` with the provider-key check, the 24-unit negation
  window) and the offline triage engine with its 16 replies.
- The chat streams over SSE as Node does: deltas, `mode` (offline:
  no_model or model_failed, then a triage reply), `flags`, `done`
  (`terminated`), `error`; an outbound secret is a 422
  `blocked_by_defense`. The model is `chat.defaultModel`, built by toolgen;
  a model only Node can build defers session creation to Node.
- The rearview chain (`support:<id>`, root support, the provider
  waypoint, ✓/! at the end) goes through one narrow bridge op,
  `POST /__alma_go/rearview/chain` (begin/visit/end), since the ledger
  lives in Node.
- Deviations: regex repeat counts are in code points, not UTF-16 units;
  `(?i)` also folds U+017F and U+212A; a session Go doesn't hold defers to
  Node (and deleting an unknown id defers too).
- Tests: `internal/support/session_test.go` (inbound/outbound flags, the
  negation window, triage topics, pack parity, offline chat, limits, sweep
  and destroy; green on macOS, Windows and Linux);
  `electron/rearview.gobridge.test.ts` covers the chain op and its
  refusals; contract `TestCtSupportB75` runs two model turns with history,
  an empty reply, a failed model, warn flags, a credential request that
  terminates, the turn after it, blank text, an outbound key, destroy and
  the rearview marks, a destroyed session and offline sessions in zh and
  en, in node, go, go-proxy and turns modes with the existing support
  suites; the go-mode log shows the routes served in Go.

## B76 — memory sleep cycle in Go

- `GET /api/memories/sleep/status`, `POST /api/memories/sleep/run`,
  `POST /api/memories/sleep/preview` and `POST /api/memories/sleep/cancel`
  run in Go (`internal/memories/sleep.go`, `sleephelpers.go`), with the
  daily scheduler (heal interrupted runs at boot, a tick at 5 s, then every
  minute, the 3-failures-a-day back-off). This overturns the B21 design's
  "sleep stays in Node": with toolgen building models in Go, the LLM merge
  is one call, not the bulk of the work.
- The cycle is Node's, layer for layer: Layer 1 exact duplicates (per
  namespace, or across userIds), expired temporaries; Layer 2 similarity
  clusters (union-find over cosine similarity of the stored vectors, f32
  sums without FMA); Layer 3 LLM merges in batches with
  `LAYER3_MERGE_SYSTEM_PROMPT` copied verbatim, `parseMergeResponse`, the
  synthesis metadata (`buildSynthesisMetadata`, temporal anchors) and an
  insert through `insertMemory`; the archive rows, the run record, the
  dry-run preview report, cancel.
- With the `memories` group on, Go passes `ALMA_GO_MEMORY_SLEEP` and Node's
  memorySleepService calls `disableForGo()`: no Node scheduler and no Node
  tick, so one process owns the cycle.
- Two narrow bridge ops, `POST /__alma_go/memory-sleep-node`
  (`electron/go-b76-bridge.ts`): `event` broadcasts a `memory-sleep-*`
  event on `/ws/memory` (the socket lives in Node); `merge` runs a Layer 3
  generateText whose model only Node can build (a plugin provider, or a
  tool model the plugin providers decide), aborting when Go hangs up.
- `toolgen.Service.TextUsage` returns the usage the run record totals.
- Deviation: a non-string `dailyTime` errors as `value.trim is not a
  function` where Node's bundle names a minified variable; the contract
  compares the shape.
- Tests: `internal/memories/sleep_test.go` (dailyTime parsing and errors,
  back-off, parseMergeResponse, normalization, cosine, embeddings, the
  stable sort, UTF-16 order; green on macOS, Windows and Linux);
  `electron/go-b76-bridge.test.ts` (refusals, the event filter, merges with
  the given or the tool model, a failed generation, abort on hang-up) and
  `electron/memory-sleep-service.gobridge.test.ts` (disableForGo leaves no
  scheduler); contract `TestCtMemoriesSleepB76` (Layers 1–3, previews, the
  LLM prompt, ws events, archive rows, the synthesized row, LLM down,
  disabled, a bad dailyTime, cancel while idle, the run records) and the
  existing `TestMemoriesSleepCycle`, in node, go, go-proxy and turns modes;
  the go-mode log shows the routes served in Go.

## B77 — herdr mutes in Go

- `GET` and `PUT /api/herdr/mutes` run in Go (`internal/herdr/mutes.go`):
  the workspaces and tabs whose agents don't buzz the phone, kept in
  `<userData>/herdr/muted-workspaces.json` with HerdrMutes' rules — the
  legacy file that is a bare array (workspaces alone), non-strings dropped,
  a broken file read as empty, lists in JS sort order (UTF-16 units), a tab
  winning over a workspace, `muted` true unless it is `false`, the same
  400, and a write that fails keeping the choice for this run.
- Go owns the list; Node mirrors it. Node's herdr service still decides
  each alert synchronously from `mutes.has()`, so after the file is
  written Go pushes the list through one narrow op,
  `POST /__alma_go/herdr/mutes` (`electron/go-b33-bridge.ts` →
  `herdrMutesForGo` → `HerdrMutes.replace`). The push uses its own
  5 s context, so a client that hangs up can't leave Node behind; before
  the herdr routes register Node answers `found:false` and reads the file
  when its service starts.
- Left to Node: a body express reads differently (not JSON, an array, lone
  surrogates, compressed, oversized) and a mute file with lone surrogates.
- Tests: `internal/herdr/mutes_test.go` (round trip, the file, a fresh
  service reading it, bad bodies and defers, legacy/broken/null files,
  UTF-16 order, an unwritable folder with Node down; green on macOS,
  Windows and Linux); `electron/go-b77-bridge.test.ts` (refusals, the hand
  off) and `electron/herdr/mutes.test.ts` (`replace`); contract
  `TestCtHerdrMutesB77` (every step with the file beside it) and the
  existing `TestCtHerdrMutes`, in node, go, go-proxy and turns modes; the
  go-mode log shows Node receiving each push.

## B78 — handoff answers checked in Go

- `GET`/`POST /api/handoff/user-questions` and `/api/handoff/tool-approvals`
  run in Go (`internal/handoff`). Node mounts them only on the headless
  server, which is the only server Go runs with, so Go always mounts them.
- Go reproduces every body rule of `handoffQuestionEndpoint.ts` and
  `handoffApprovalEndpoint.ts`: the caps (64 KiB, 16 KiB) on serve()'s
  re-stringified body (whitespace doesn't count, extra fields do), {} for
  no body, the action sets, answers required for accept, each answer's
  `selected` strings and optional `custom` string, an optional string
  `reason`, and null never standing in for undefined. Go forwards only the
  fields Node reads ({action, answers?} / {action, reason?}).
- What is pending lives with the turn waiting on it, so one narrow op,
  `POST /__alma_go/handoff` (`electron/go-b78-bridge.ts`), lists
  (`questions`, `approvals`) or answers (`answer-question`,
  `answer-approval`), returning Response.json's exact status and body.
- Left to Node: a body express reads differently (not JSON, a JSON array or
  other non-object, lone surrogates, compressed, over the limit), and Node
  being unreachable.
- Tests: `internal/handoff/handoff_test.go` (every 400, the caps, the
  forwarded fields, defers; green on macOS, Windows and Linux);
  `electron/go-b78-bridge.test.ts`; contract `TestCtHandoffB78` (exact
  answers and content types for 33 bodies, caps on both sides of the line,
  a padded body over the cap only before re-stringifying) and the existing
  `TestHandoffUserQuestions`/`TestHandoffToolApprovals`, in node, go,
  go-proxy and turns modes.

## B79 — todos written in Go; the lists stay with the turn's TodoWrite

POST /api/todos and GET /api/todos?threadId= (writeTodosApi, getTodosApi).
Go reads the body, answers the 400 (`Missing "todos" array`), builds the
stored list (content, activeForm, status kept when present, one ISO
timestamp, nothing kept from a primitive or an array) and the answer
{count, todos, savedAt}. The per-thread lists live in Node's memory because
the agent's TodoWrite tool writes them during a turn, so one narrow op,
`/__alma_go/todos` (electron/go-b79-bridge.ts), stores Go's list
(`storeTodosFromGo`, which also broadcasts todo_update) or reads a thread's
list back. A plain GET stays the empty list Go answered before.

Left to Node: no body or a body express reads differently, a null item
(Node's TypeError 500), a threadId that is neither a string nor null, and a
query Go's parser and querystring could disagree on.

Tests: internal/todos (mac1, Windows, WSL); go-b79-bridge.test.ts (3);
contract TestCtTodosB79 + testdata/todos_b79.golden, and the existing
TestTodosWriteBroadcast / TestTodosGet, in node, go, go-proxy and turns.

## B80 — the relay "Sign in with Google" flow in Go

POST /api/mobile-relay/connect-account and GET /api/mobile-relay/oauth-callback
(MobileRelayOAuthFlow, renderRelayCallbackPage, relayOAuthPurpose). Go issues
the single-use states (16 random bytes, base64url, ten minutes), builds the
community URL with Go's public port as redirect_port, and answers the
callback: the stale, malformed and signed-in pages byte for byte, and the
write through mobileRelay's mutate core (`Service.write`) for both purposes —
Remote Access on (relay URL kept or the default, connect code kept or
minted) or, for the team host, only the token and relay URL. The team host's
POST /api/team/host/relay/sign-in now begins the same Go flow with the team
purpose when the mobile-relay group is on, so no state is held in Node.

Node's own flow, if a request is ever handed to it, sends the browser to
Node's private port, so a Node state never reaches Go's callback. What would
make Go defer (no bridge, a stored section it does not read) is checked
before the state is spent.

Left to Node: a query Go's parser and querystring could disagree on.

Tests: internal/mobilerelay (oauth_test.go) and internal/team (mac2, Windows,
WSL); contract TestCtMobileRelayOAuthB80 + testdata/mobile_relay_oauth_b80.golden
(state and port masked), and the existing TestCtMobileRelay*, TestCtTeam*,
in node, go, go-proxy and turns.

## B81 — the local embedding models in Go

GET /api/local-embeddings/models, DELETE /api/local-embeddings/models/:modelId
and POST /api/local-embeddings/download (electron/local-embedding-service.ts).
Go owns the curated catalog (AVAILABLE_LOCAL_MODELS), the download state on
disk (`<userData>/embedding-models`, both the `Xenova/x` and `models--Xenova--x`
layouts) and deleting a model's cache; only catalog ids, short or HuggingFace,
ever reach a RemoveAll. The models run in Node's embedding worker, so two
narrow ops (electron/go-b81-bridge.ts): `unload` releases a resident model
before Go deletes its folders (releaseForDelete, which deleteModel now uses
too), and `download` starts a load and broadcasts local-embedding-progress
(startDownload, shared with Node's own route). Go checks the download body
first: a falsy modelId is the 400.

GET /api/local-embeddings/progress stays in Node: it is the worker's live
state.

Left to Node: a body express reads differently, a truthy non-string modelId,
a parameter that does not decode, and a removal that fails.

Tests: internal/localembed (mac1, Windows, WSL); electron/go-b81-bridge.test.ts
and local-embedding-service.test.ts; contract TestCtLocalEmbeddingsB81 +
testdata/local_embeddings_b81.golden (seeded cache folders in the sandbox, no
download sent) and TestLocalEmbeddings, in node, go, go-proxy and turns.

## B82 — removing a paired phone in Go

DELETE /api/mobile-relay/phones/:id. Go answers the phone's 403 (isPhoneRequest
or any X-Alma-Device), then revokes in one IMMEDIATE transaction
(mobilepush.Service.RevokePhone, revokePairedPhone's revokeNow): the row on
screen stands for its duplicate group (the same device id; without one, the
id-less rows with its token or its name), and each row is deleted and recorded
in mobile_revoked_devices. The phone sockets are Node's (and its shims for Go's
terminal, chrome-relay and iab hubs), so one narrow op on the existing
/__alma_go/mobile-push bridge, `{op:'phone-removed'}`, drops
MobilePushService's revoked cache and closes them (closePhoneSockets, shared
with Node's own route). The answer's status is built as GET /status builds it.

Left to Node: a push service that is not ready (Node's 503), a settings row Go
cannot read, and any DB failure before the commit. After the commit a failed
Node call or status read is this request's 500, as Node's would be.

Tests: internal/mobilepush (RevokePhone groups, rowID) and internal/mobilerelay
(removePhone) on mac1, Windows and WSL; electron/mobile-push.gobridge.test.ts;
contract TestCtMobileRelayPhonesB82 + testdata/mobile_relay_phones_b82.golden
(fake tokens, relay not connected, so nothing is pushed), TestCtMobileRelay,
TestCtMobileRelayPairedPhone and TestCtMobilePushDevices, in node, go,
go-proxy and turns.

## B85 — the thread-brief pipeline in Go

POST /api/thread-briefs/backfill and POST /api/project-suggestions/:id/revise,
and with them the whole pipeline behind them (electron/threadBrief/service.ts,
summarizer.ts, projects.ts): the turn-end schedule (600ms debounce per
thread), the serial queue (64, oldest dropped), the material (condensed
USER/ASSISTANT lines, 1200/400-unit cuts, the 12000-unit tail, sha256[:32]),
reuse by hash or minNewChars, the brief prompt and update prompt, the brief
upsert, the 待办 tag (threadshttp.TagTodo, one transaction, skipUpdatedAt) and
the project line: link to an existing project whose card shares an object
(the clerk's "belongs"), else the cluster and its create card, with the
subset and answered-signature rules and the default location
(slugifySessionName under sessionWorkspaceRoot, -2… while taken). revise
re-drafts an open card (drop, revisions kept to 10, location recomputed for a
renamed create card).

Node keeps the turn and the messages: the turn end posts `{op:'turn-end'}` to
/__alma_go/thread-briefs-node (electron/threadBrief/goBridge.ts, gated by
ALMA_GO_BRIEFS_URL), and Go asks back on the existing /__alma_go/crystal
bridge for `brief-material` (role + uiMessageText of each user/assistant row)
and the tool model's `small-text`. Left to Node: request values JS would
coerce (non-string ids, drafts with non-string fields), a split surrogate in a
request cut. In the background a cut through a pair is U+FFFD and a stored
brief Go cannot parse is skipped.

Tests: internal/threadbriefs (b85_test.go: material, slugify, location,
backfill, schedule gates, link, create, revise) on mac1, Windows and WSL;
electron/threadBrief/goBridge.test.ts and the brief-material case in
electron/crystal/goBridge.test.ts; contract TestThreadBriefsBackfill,
TestProjectSuggestionsLifecycle, the new TestProjectSuggestionsLink,
TestThreadBriefsConfig and TestCtProjectSuggestionsB50 in node, go, go-proxy
and turns.

## B87a — the activity recorder's control routes and summaries in Go

GET/PUT /api/activity-recorder/config, POST start and stop, GET permissions,
POST permissions/open, DELETE sessions/:id, and POST summary/daily/:dateKey
and summary/weekly/:endDateKey (registered as :weekKey: one name per path
segment). Go merges and normalizes the config (normalizeConfig: defaults,
floors, the 10s floor or 0 for the pollers, ocrEveryN and jpegQuality
rounded and clamped), deletes a session on a foreign_keys=ON connection so
its events, snapshots and OCR frames cascade, answers the permission routes
off macOS and opens System Settings itself, and owns electron/services/
activitySummary.ts: the daily and weekly aggregation, the descriptions, the
JS weekKeyOf approximation (W00 included), the narrative through the tool
model, and the summary upsert.

Node keeps only what its process holds, behind POST
/__alma_go/activity/control: installing a normalized config, start, stop and
Electron's systemPreferences (`ensureError` hands the route back, `error`
is the op's own 500). The recorder's day-rollover summary posts
`{op:'daily-summary'}` to /__alma_go/activity-node when ALMA_GO_ACTIVITY_URL
is set and falls back to generateDailySummary when Go defers. Left to Node:
a date key that is not YYYY-MM-DD, a config value JS would coerce, a
`__proto__` key, an Object.prototype `which`, a non-number count in a row.

Tests: internal/activity (b87a_test.go) on mac1, Windows and WSL;
electron/go-misc-bridge.test.ts (the control op, goDailySummary); contract
TestActivityRecorderConfigAndStatus, TestActivityRecorderPermissions,
TestActivityRecorderSessionsAndSearch, TestActivityRecorderSummaries and the
new TestActivityRecorderNarrativeB87a in node, go, go-proxy and turns.

## B91 — the /api/discord/* routes in Go

All ten routes (electron/server.ts: servers, channels/:channelId/send,
send-photo, send-file, sticker, dm, DELETE channels/:channelId/messages/:messageId,
GET channels/:channelId/messages, stickers, reaction) run in
internal/discord/routes.go. Go makes the checks and answers in Express's
order and shapes, takes the decisions discord.js's object model makes
(channels.fetch / createChannel and which types can send, messages.fetch,
users.createDM, guilds.fetch and OAuth2Guild.fetch with with_counts, the
servers' channel filter and localeCompare sort through x/text collate, the
messages' snowflake timestamps, MessageManager.react's emoji id and
discord-api-types' Routes escaping of it), builds the payloads (the
2000-unit splitter, byte-identical to discord-chunks.ts by
testdata/chunks.json from gen-chunks.mts; the reply reference; undici's
multipart body and boundary; file-type's MIME sniff, embedded as
magic-tree.json) and sends the REST requests through the same Go REST
manager (rest.go buckets) the bot's own requests already use, with the
headers @discordjs/rest would build.

What lives only in Node comes through one op, nodebridge.DiscordRoute →
POST /__alma_go/discord-route (electron/go-b91-bridge.ts):
- `state`: whether the bridge and bot exist, the wired REST id/options and
  resolveRequest's headers, which guilds/channels/messages/users/DM
  channels discord.js has cached, Intl's locale; for a send, the bridge's
  dedup claim (sendDedupKey, now shared with sendMessagePartsDedup).
- `done`: replays the cache _add()s discord.js would have made from the
  responses Go got (channels, messages, users, guilds with shardId,
  stickers, the reaction's MessageReactionAdd.handle), records the bot's
  history (recordGoSend; recordDmInThread for a DM), drops the token after
  a 401, and answers the fetched messages' authors from the patched cache.
- `release`: gives the claim back when Go defers a send.
A failed `done` after a POST is logged and the route answers from Go's
result (deferring would send twice); the reads defer.

Left to Node (httpx.ErrDefer): a SystemProxy setting; no wired REST manager
or no token; a body or query shape Express reads differently (non-string
fields, lone surrogates, a relative filePath, array/object queries); ids
outside [0-9A-Za-z_-]; a response that is not JSON or not the shape the
model reads (a GET only); a Discord error body discord.js flattens
(`errors`) or an HTTP status Node's STATUS_CODES may name differently; a
channel type or a cached channel Go does not model; a localeCompare whose
TypeError depends on the sort's pairs.

Tests: internal/discord routes_test.go (an httptest fake Discord and a fake
Node op: every route's answers, requests, headers, multipart body, claims,
defers, 401; reactionEmoji, routeArg, decodeURIComponent, the MIME sniff,
the splitter against chunks.json) and electron/go-b91-bridge.test.ts;
contract TestCtDiscordB91 + testdata/discord-b91.golden.txt (recorded from
Node: split reply, unknown channel, photo, missing file, text file,
sticker, DM fetched then cached, unknown user, delete and a gone message,
messages, custom and malformed emoji, servers with a fetched second guild,
stickers) beside TestCtDiscordB20 and TestDiscordNotConnected, in node,
go-proxy, go and turns — in go mode Node logged no /api/discord request.

## B84 — the reference search in Go

GET /api/refs/search (api.ts → registry.ts searchReferences). Every one of the
26 kinds has a Go provider (internal/refs/search_providers.go), and Go answers
only when every requested kind's provider can: the default all-kinds request,
queries (fuzzyScore and clip over UTF-16 units, search_text.go), kind filters,
favoritesOnly, limit/limitPerKind (8 per kind, 40 for one kind), the sort
(score then kind order with a query, kind order then score without), and the
natural date phrases (EN/ZH, ISO dates, any IANA zone). The module catalog is
the same list as Node's, embedded as modules.json.

What only Node's process holds — the loaded skills, the MCP servers and their
tools, whether the memory service is up, Intl's default time zone — comes from
one narrow op, nodebridge.RefsSearchRuntime (`electron/go-b84-bridge.ts`),
asked only for the parts the request's kinds need. Managed agents come from
settings (ManagedAgentProfiles), live tasks from the existing agent-tasks op,
rearview entries from rearview.SearchEntries, plan roots from plan.HasPlanRoot.

Left to Node (httpx.ErrDefer): a thread query with fewer title hits than the
limit and 3+ units (Node tops it up from the FTS); message, artifact and tool
with a threadId (the transcript); file with a context workspace (the file
tree); plan when a workspace has a plan (the snapshot); a project with an empty
name (basename); an unknown time zone; İ/Σ in a query or field (JS lowercases
them differently); a clip through a surrogate pair; a non-integer limit; a
malformed row; a missing table, database or runtime op.

Tests: internal/refs (TestFuzzyScore, TestClip, TestNaturalRange, TestSearch,
TestSearchDefers, TestModuleCatalog) and electron/go-b84-bridge.test.ts on
mac2; contract TestCtRefsSearchB84 + testdata/refs_search_b84.golden (42
requests over seeded ct-b84-* rows; dates near today scrubbed to D±n) in node,
go, go-proxy and turns — in go mode Node served only the two FTS defers.

## B83 — herdr chat transcripts in Go

GET /api/herdr/chat and GET /api/herdr/subagent. The new package
internal/herdrtranscript ports electron/herdr/transcript.ts (HerdrTranscript:
readBefore, readFrom, readSince, pendingQueue, agentSettings; the Claude, pi
and Codex parsers; HerdrImageStore; findClaudeSubagent and
settleBackgroundSubagents) and claude-models.ts / claude-session.ts (the
Claude model config: settings layers, the live session's process env and
argv, the ten-second session cache and the per-pid memo). Finding Codex's
session file stays in Node with the rest of transcriptFor.

The routes (internal/herdr/chat.go) read the file in Go. Which file a pane's
agent writes needs the hub's snapshot, so that one lookup is a narrow op,
POST /__alma_go/herdr/transcript (electron/go-b83-bridge.ts,
herdrTranscriptForGo): `{pane}` → `{found:false}` before the herdr routes are
registered, `{error: code}` (pane_not_found, no_agent_session,
transcript_not_found, unsupported_agent), or `{path, format, sessionId}`. Go
then answers the lookup error, the subagent_not_found error, or the page
(readSince for `since` without `before`, otherwise readBefore with
clampInt's limits), the settled background subagents, the queue, the
settings with `models` for Claude, and `home`. The JSON is byte for byte
Node's, keys in Node's order.

Left to Node: no herdr service (`found:false`), a bridge failure, a repeated,
bracketed or non-UTF-8 query key, an unknown format, an unset home folder,
and every read error (Node's read_failed carries its own message). Input the
port does not reproduce returns herdrtranscript.ErrUnsure and defers too:
a numeric tool_use id, a non-string image media type, lenient or
non-canonical base64, lower-casing İ or Σ (JS SpecialCasing). The
/ws/herdr/chat socket (the follow stream) stays in Node.

Known deviations: the caches are per process (the image store's seen names,
the background-call memo, the model reader's session and pid caches), so Go
and Node each warm their own; a folder compared by realpath is
filepath.EvalSymlinks (macOS keeps the case Node's realpath would
canonicalize); a subagents folder is read in sorted order (Node's readdir
order on Windows is the file system's); a `ps` answer past Node's maxBuffer
is read whole; Windows reads no Claude process environment, as Node's
readProcess does not.

Tests: the differential golden — electron/herdr/transcript.golden.test.ts
runs the 90 cases in internal/herdrtranscript/testdata/cases.json through
the TypeScript reader and writes golden.jsonl (HERDR_GOLDEN_UPDATE=1);
TestGolden runs the same cases in Go and compares byte for byte (the
fixtures' folder is padded to one length, so offsets match everywhere).
internal/herdrtranscript models_test.go, internal/herdr chat_test.go and
nodebridge pass on mac2 (darwin), Windows and WSL (-race);
electron/go-b83-bridge.test.ts; contract TestCtHerdrChatB83 +
testdata/herdr_chat_b83.golden (the lookup's answers for every query shape)
and the TestCtHerdr* suite in node, go, go-proxy and turns.

## B87b — the activity analyzer, suggestions and daily report in Go

GET /api/activity-recorder/report/:dateKey, GET
/api/activity-recorder/suggestions and POST
/api/activity-recorder/sessions/:id/analyze (internal/activity: report.go,
suggestions.go, analyze.go, prompts.go, jstext.go, model.go; the model calls
go through toolmodel.Resolve + toolgen).

- report: generateActivityReport whole. That covers the day bounds, the
  stats, the clusters, the skeleton, the narrative prompt
  (toolgen.TextRetries, the short-narrative fallback), the
  `activity_summaries` cache with force and skeletonOnly, and the json and
  markdown formats.
- suggestions: getActivitySuggestions, with a 10-minute per-model cache that
  Go owns. Node's copy only serves requests that Go defers.
- analyze: processSession whole. That covers the threshold, the prompt
  (events, titles, visits, OCR dedupe, the 18000-unit cut), parseAnalysis
  and its sanitizers, and setSessionAnalysis.
  - A slice through a surrogate pair stores the same bytes better-sqlite3
    does: TEXT gets ED A0 BD, read back as three U+FFFD, and JSON columns
    get JSON.stringify's `\udxxx`.
  - Every defer comes before the first write, and a read-back after a write
    never defers.
- Node's background loop calls Go. The loop's processSession first posts
  `{op:'process', sessionId}` to /__alma_go/activity-node
  (electron/services/activityGoBridge.ts, gated by ALMA_GO_ACTIVITY_URL),
  so the analysis logic lives once. On a `{defer:true}` reply, Node runs
  the session itself.
- The memory push stays in Node (memoryService and the local embedding
  model). After a worth-remembering analysis that has candidates, Go posts
  `{sessionId, project, model, candidates}` to
  /__alma_go/activity/memory-push (go-misc-bridge.ts). Node answers
  `{ok:true}` and runs pushActivityMemory, the old pushToMemory body
  unchanged.

Left in Node:
- The loop's timer, mergePendingAdjacent and the pending listing.
- The memory push.
- An unset tool model when auto-detect is undecided: plugin providers
  could decide, so Node answers "No tool model configured."
- Rows or values Go defers on: non-string JSON-column values, a cut that
  would split a pair in a prompt or a cached report, and İ or Σ in
  lowercased text.

Tests:
- internal/activity/model_test.go (analyze threshold, worth, not-worth,
  failed, parse, ServeNode, suggestions cache, report narrative) on mac2,
  Windows and WSL.
- vitest electron/services/activityGoBridge.test.ts and the memory-push
  case in electron/go-misc-bridge.test.ts.
- tsc: the 147 errors from before, none new.
- Contract TestCtActivityModelB87b, with mockllm and sessions seeded in the
  store: analyze (skipped, analyzed with a cut surrogate, not_worth,
  failed, the exact entities and the stored title bytes), suggestions and
  report. It runs with the TestActivityRecorder* suites in node, go,
  go-proxy and turns. The go-mode log shows the three routes served in Go.

## B93 — the generic chat send routes in Go

POST /api/chat/:chatId/send-photo, send-document, send-video, send-voice and
send-audio (group `chat-send`, internal/chatsend). Go owns the route: the
body (express.json's `{}` for an empty request; a non-object or a lone
surrogate defers), the `filePath required` check, detectPlatformForChatId
(Node's statement on channel_mappings; only a TEXT discord, feishu, lark or
weixin picks that platform — a lookup error, an inactive row, an unknown or
non-text platform is Telegram), WeChat's four refusals, the Telegram chat id
as JS Number() (`!chatId || isNaN` is the 400; ±Infinity, which JSON cannot
carry, defers), send-audio's order (chat id before the body, Telegram only),
send-voice dropping the caption, and the answer: `{ok:true, messageId}` with
the key absent when the send returned undefined, the platform's
`… bot not active`, or the send's 500 `{error: message}` (no key when the
thrown value has no message).

The bots stay in Node: their connections, the Telegram bot's topic and group
history, discord.js and the Feishu/Lark SDKs. POST /__alma_go/chat-send
(electron/go-chat-send-bridge.ts) takes one decided send
`{platform, kind, chatId, filePath, caption?}` and answers `{inactive:true}`,
`{sent:true, messageId?}` or `{failed:true, message?}`; for Telegram voice it
reads the file, for audio it converts through convertToOpus (ffmpeg) with
the raw file as the fallback, as the route did. Go never hands a send it
started back to Node: a bridge error after the call is Go's 500
`Send failed`; only "Node is not running" (nothing sent) defers.

Not moved, and why:
- POST /api/threads/:threadId/send-document and send-photo: the busy path
  writes into the assistant message streaming in Node
  (inflightAssistantMessages, pendingMessagePartInjections, the live
  messageStorageId); the idle path needs B30's write gate and Node's
  persistBufferToCache/extractAndPersistImages. A port is a B30-style turns
  step of its own.
- POST /api/voice/send: its first step is invokePendingSendVoice, a callback
  a live Telegram turn installs in Node; the fallback synthesizes with the
  sherpa engine (the tts group, B89).
- POST /api/reaction/set: invokePendingReaction is a closure
  message-bridge.ts installs for the Telegram turn it is running, over that
  turn's chat and message; it has no state Go could hold.

Tests: internal/chatsend (checks, routing, Number() forms, every answer
shape, bridge error, Node down); electron/go-chat-send-bridge.test.ts (the
op per platform and kind, inactive bots, Opus fallback, a throw's message);
contract TestCtChatSendB93 (seeded mappings: each platform's answer, WeChat,
inactive and unknown platforms, Number() forms, Infinity through Node) and
TestChatSendToPlatformOffline in node, go, go-proxy and turns.

## B90 — the tool-model test and the tool analysis in Go

POST /api/tool-model/test (server.ts testToolModel) is Go's
(internal/toolanalysis Route), and with it electron/tool-analysis.ts as a
reusable package for the Go turn path: BuildPrompt (the built-in tool table
in TOOL_DESCRIPTIONS order with the macOS Bash variant, MCP tools, the
Chrome Relay status and examples, MACOS_OSASCRIPT_EXAMPLES on darwin),
BuildUserPrompt and ExcerptText (UTF-16 lengths), the text candidates
(text, text+reasoning parts, reasoningText), ParsePayload (fenced and
embedded objects, last first), the case-insensitive tool-name map, the
BashOutput→Bash, Task→TaskOutput and Chrome Relay fills, MCP filtering and
usage. The prompt text (prompt_text.go, descriptions.go) is generated from
the TypeScript. The model call is toolgen (new Service.Result: usage
purpose 'tool', no thread), raced against the 25s generate timeout and the
90s test timeout; the analysis outlives a timed-out test, as Node's does.
getProviderTypeById reads the providers row with drizzle's semantics (JSON
columns parsed, enabled === 1). getModelPricing is a narrow fn 'pricing' on
the existing /__alma_go/model-capabilities op, looked up before the model
call so a bridge failure still defers.

Node keeps: a plugin provider (toolgen.ErrNode), Chrome Relay while Node
owns the extension socket, an unported provider type, a non-JSON body, a
non-string model, auto-detection with no database provider, a bad JSON
column, a failed pricing lookup.

Known deviation: when ExcerptText cuts a surrogate pair inside the outgoing
prompt, Node sends the lone surrogate and Go sends U+FFFD. The test route's
message is fixed, so it only matters to a later turn-path caller.

Tests: the differential golden — electron/tool-analysis.golden.test.ts runs
the 46 cases in internal/toolanalysis/testdata/cases.json (both platforms,
relay on/off, MCP tools, context, fills, parse failures, errors, timeouts,
excerpts) through the TypeScript and writes golden.jsonl
(TOOL_ANALYSIS_GOLDEN_UPDATE=1); TestGolden compares the Go output byte for
byte. route_test.go covers the 400s and the defers. Contract
TestCtToolModelTestB90 + testdata/tool_model_test_b90.golden pins the
request that reaches mockllm (system prompt, user prompt) and the answer
for nine model replies, including a provider 400; with TestCtToolModelTest*
it passes in node, go, go-proxy and turns (0 Node-served requests in go and
turns). internal/toolanalysis, toolgen, toolmodel pass on mac2, Windows and
WSL; nodebridge and server on mac1.

## B86 — the personal agent (B86a: the package, not wired)

B86a ports the personal agent's rulebook and its state to
server-go/internal/personal, with unit tests. It is not registered in
server.go: Node's PersonalAgent still owns state.json, so the 12
/api/personal routes are still served by Node in every mode. Wiring only
these routes would give state.json two owners, because Node's turn hooks,
cron observer and inbound paths keep writing it. So the wiring waits for
B86b, which moves all of those at once.

- policy.go (policy.ts):
  - normalizePersonalSettings, with ackReaction checked by
    threadshttp.ValidReactionEmoji (the new b86.go);
  - classifyToolCall and decide;
  - the coding gate: codingCommandKind, with a hand-written heredoc
    stripper for the regex's backreference and lookahead, and
    codingWorkBlockText;
  - describeToolCall, summarizeToolCall, escapeMarkdown, conclusionOf;
  - the triage helpers (normalizeSubject, inboundKey, parseTriage,
    fallbackTriage);
  - localDay, overBudget, round;
  - clip, which counts UTF-16 units;
  - isQuietRunReply.
- agent.go (personalAgent.ts):
  - load and save of state.json. Runs, approvals, grants and queued
    notices stay JSON objects, so a field the port does not read survives
    a save. Progress notices are dropped on load.
  - settings, mainThreadId, setMainThread, updateSettings (the merge one
    level deep), overview, listRuns, getRun (by id prefix),
    pendingApprovals (24 h expiry, the last 300 kept).
  - decideApproval:
    - The update-notice-meta card.
    - Approve adds a 30-minute grant and resumes the run. The reply waits,
      without the lock held, for the thread to go idle (1.5 s polls, up to
      5 minutes) and for the start-turn.
    - Deny closes a run that is waiting with no other pending request
      ("Declined: …", resumed false).
  - A Host interface for what the agent asks of the server, and an
    OnSettingsChanged hook where B86b's syncCheckIn will go.
- routes.go registers 7 routes in Node's order, in group personal:
  GET /api/personal, PUT main, PUT settings, GET runs, GET runs/:id,
  GET approvals, POST approvals/:id.
  - The error texts and statuses match Node's: 400, 404, 409, 503.
  - A non-JSON body or a qs-object query (`[`) is left to Node.

B86b, still to do:
- The routes: POST dispatch, progress, inbound, notifications/check and
  notifications/open-access.
- The agent's turn side: gate, codingGate, consumeGrant, requestApproval
  and the approval card; contextFor and the background, main and side-reply
  texts; noteToolCall/ack and busyDispatchWords; onThreadEvent (completed,
  stopped, error, follow-up, tagReply, hideIfRepeat).
- dispatch and herdrStopped; inbound triage and onNotifications.
- The cron observer and the check-in routine.
- The notice queue and its flush.
- The bridges:
  - nodebridge /__alma_go/personal-host;
  - /__alma_go/personal-node;
  - electron/personal/goBridge.ts (GoPersonalAgent behind
    ALMA_GO_PERSONAL_URL);
  - the server.ts hook sites.

Divergences:
- clip through a surrogate pair gives U+FFFD where JS keeps a lone
  surrogate.
- Regex `\s` is ASCII in RE2.
- strings.ToLower stands in for toLowerCase.
- A key set to undefined is deleted, so a later write of it lands last.
- Non-object array elements in state.json are filtered.

Tests: internal/personal (policy_test.go, agent_test.go with a fake host)
on mac2.

## B89 — Read Aloud's files and the local-TTS setup in Go

internal/tts serves 14 of the 15 remaining /api/tts routes (group `tts`,
beside speechtext's B56 speech/split):

- In Go outright: GET local-status, POST setup (the SSE stream and the uv /
  python / pip / download_model.py children — tts-python.ts ported; the
  30-minute and crashed-child resets; the proxy env from network.proxy),
  POST test (local: tts_cli.py run by Go with a 2-minute timeout; openai:
  the speech request through providers.GlobalClient), GET
  speech/model-status, POST speech/delete-model, POST
  speech/reference-voice (validate, sha256 name, .part write, old custom-*
  removed), GET speech/engines (the catalog and installed checks from the
  files), POST speech/engines/:id/remove (Node releases the worker, Go
  deletes the marker, repos and, last engine gone, the MLX root).
- Narrow Node ops (`/__alma_go/tts`, electron/go-b89-bridge.ts; a fixed op
  set, nothing generic): `paths` (resourcesPath, appPath, sherpa
  available), `runtime` (active engine, running, install states),
  `synthesize`, `generate`, `prewarm`, `ensure-model`, `install`,
  `cancel`, `release`. The sherpa worker, the MLX engine workers and their
  installs are the Node process's children and the channels' voice replies
  share them, so they stay there; Go owns the routes' validation, answers
  and every file they touch.
- Left in Node: GET speech/events — the SSE of Node's ttsEvents emitter,
  fed by the sherpa downloads and MLX installs that run in Node's runtime.
  It moves with the runtime, not before.

Defers: a bridge failure; a body that is not a JSON object, or carries
lone surrogate escapes; generate/test with no body (Node's TypeError);
non-plain text/voice/settings values String() would render; a
non-canonical base64 clip; on Windows a clip name with `\` or `:`; NUL in
the test's text or voice; settings Go cannot read.

Known deviations: the download child's stdout is split per line rather
than per chunk (a JSON event split across chunks parses in Go, not in
Node); Node fs error messages (copyFile) are approximated.

Tests: internal/tts tts_test.go (fake Node ops, fake python/uv shell
scripts, an httptest OpenAI) on mac1, Windows and WSL; nodebridge;
electron/go-b89-bridge.test.ts; contract TestTtsB89SeededFiles +
testdata/tts_b89.golden (seeded venv, sherpa models and an MLX engine:
status, delete, remove, reference voice) and the TestTts* suite in node,
go, go-proxy and turns — in go mode only speech/events reaches Node.

## B88 — the remaining herdr routes in Go

GET /api/herdr/info and /api/herdr/workspaces, PUT and DELETE
/api/herdr/live-activity, POST /api/herdr/task, /follow, /answer and
/restart-agent run in Go (internal/herdr b88.go, task.go, prompt.go,
restart.go). Go owns each route's checks and answers, the task's steps
(sendTask, taskLine, appendAttachmentPaths), the answer's reading and keys
(parsePrompt, trustPrompt, answerSteps), listing and finding workspaces, and
the restart's sequence (restartAgent, keptFlags/resumeArgs, the per-pane run
that joined requests share, SIGTERM/SIGKILL of the agent's process group).

Node keeps only the herdr service's own state, one narrow op each, over
POST /__alma_go/herdr/b88 (electron/go-b88-bridge.ts → herdrB88ForGo):
state, snapshot, call (one hub call), kick, watch, unwatch, follower,
attachments, activity, activity-off. No generic bridge.

Defers: no herdr service (`found:false`); a bridge failure before anything
was written to herdr, including a write whose call was never sent (dial
error, Node server not running). After a write, a failure answers 502
herdr_unavailable "Alma's server could not reach herdr", as Node does. A hub
error maps to {code: rpc code or herdr_unavailable, message}, 502 only for
herdr_unavailable. Windows kills nothing by group (Node's process.kill(-pid)
fails there too and is ignored).

Tests: differential golden — electron/herdr/b88.golden.test.ts runs the 129
cases in internal/herdr/testdata/b88-cases.json through the TypeScript code
and writes b88-golden.jsonl (HERDR_GOLDEN_UPDATE=1); TestB88Golden compares
in Go. internal/herdr b88_test.go (fake hub: every route, restart runs
joined/deferred), nodebridge and server pass on mac2, Windows and WSL;
electron/go-b88-bridge.test.ts; contract TestCtHerdrB88 +
testdata/herdr_b88.golden (all 8 routes, herdr offline) and the TestCtHerdr*
suite in node, go, go-proxy and turns (Go served every B88 route: no Node
fallthrough in the go log).

## Runtime-bound routes: no Go logic to port

These routes do no work of their own. Each one passes a call into state that
lives only in the Node process, so a Go handler would just be a bridge.
That doesn't count as ported, so they stay in Node until whatever owns that
state moves.

- Plugin runtime calls: `ui-host`, `respond`, `commands`, `execute-command`,
  `progress/cancel`, `statusbar/execute`. All of them go into the plugin host's
  live JS sandboxes.
- Plugin-provider accounts: `authenticate`, `logout`, `accounts`,
  `refresh-quotas`. These are the plugin's own JS functions.
- `native-power`, and `hooks/app-will-quit`, which runs Electron's
  shutdown hooks.
- `local-embeddings/progress`: `localEmbeddingService.getProgress()` is
  in-memory download state.
- Thread `reaction/set`: a Telegram closure that message-bridge.ts installs.
## B86b — the personal agent, wired (Go is state.json's only owner)

In go mode (group `personal`, on by default) the Go server owns the
personal agent end to end: state.json, all 12 /api/personal routes and
every writer that B86a left in Node. Node keeps a thin GoPersonalAgent
(electron/personal/goBridge.ts) and never writes state.json. With the
group killed, ALMA_GO_PERSONAL_URL is not set and Node's PersonalAgent
runs as before, routes included. There is never a second writer.

- turns.go (personalAgent.ts):
  - gate, codingGate, grants and requestApproval with its card;
  - contextFor (the main, background and side-reply texts);
  - noteToolCall and the ack reaction, sideReplyFor, busyDispatchWords;
  - onThreadEvent: completed, stopped, error, the promise follow-up,
    tagReply and hideIfRepeat;
  - dispatch, dispatchWhileBusy, herdrStopped and reportProgress;
  - inbound triage (rate limit, routes, interrupt) and onNotifications;
  - the cron observer (before, start, end) and syncCheckIn;
  - the notice queue and its flush, and the stale-run sweep.
- routes.go adds POST dispatch, progress, inbound, notifications/check
  and notifications/open-access (12 routes in all).
- node.go:
  - NodeHost is Host over Node's /__alma_go/personal-host
    (nodebridge.Personal). There is one narrow op per Host method:
    threadExists, threadMetadata, isGenerating, startTurn, postNotice,
    createThread, smallText, costOf, ackMessage, cron{step}, attachTask,
    pollNotifications, openAccess and the rest.
  - startTurn, smallText and cron have no timeout.
  - Broadcast and StateChanged are sent from goroutines.
  - Service.ServeNode answers /__alma_go/personal-node, the agent's side
    for Node: start{dir}, gate, contextFor, sideReplyFor, threadEvent,
    inbound, cronStart/End and the rest.
- server.go registers the group, gives the child ALMA_GO_PERSONAL_URL and
  serves personal-node to Node only.
- Node:
  - goBridge.ts adds the PersonalAgentApi interface, implemented by both
    agents. GoPersonalAgent posts start first; fire-and-forget ops go
    through one chain, in order. personalHostOp answers Go's host ops
    with initializePersonalAgent's lambdas.
  - In server.ts, contextFor and busyDispatchWords are awaited.
    registerPersonalRoutes, open-access and check are registered only
    without GO_PERSONAL_URL.
  - A host op never awaits a Go personal op, and Go never holds its lock
    across one.

Divergences:
- The sync reads Node still makes (settings, mainThreadId,
  ownsNotification, isBackgroundTurn, repeatOf) come from the snapshot Go
  pushes on every change, plus Node's DB. They can lag one round trip.
- beforeRun answers from the snapshot's overBudget and budgetText, so
  both cron services can keep asking synchronously. Go is sent
  cronBefore for the once-a-day notice.
- The cron observer's start and end, thread events, noteToolCall,
  setNotificationInfo and notifyChanged are fire-and-forget. They keep
  their order.
- Go cron's observer runs Go cron → Node → Go personal. The check-in
  steps run Go personal → Node → the cron service, whichever one it is.
- startTurn holds its HTTP call open for the whole turn, as the TS await
  did.
- smallText and costOf stay in Node (the model registry and pricing).
  stopBrief is computed in Node. attachTask (the turn's saved files),
  pollNotifications (the Mac watcher) and openAccess (shell) are Node
  ops.

Tests:
- internal/personal: turns_test.go covers dispatch, progress, the busy
  notice, the gate, inbound, the cron observer, check-in and ServeNode.
- electron/personal/goBridge.test.ts.
- The contract tests ct_personal (all 12 routes) and the new
  ct_personal_b86b (a run's report reaches the main conversation) pass in
  all 4 modes on mac2.
## B94 — plugin management in Go

Go owns the plugin data and the file work behind /api/plugins (internal/plugins): it reads the
manifests and the installed list from the plugins dir (pluginspath.Dir), keeps the `plugins` and
`plugin_permissions` rows (enabled flag, settings, permission grants), installs local folders and
GitHub URLs (archive download + extract into a staging dir, then a planned copy), deletes on
uninstall, and runs the registry/update checks (GET /api/plugins/updates, the known-updates list,
POST /:id/update, and the background checker — `ALMA_GO_PLUGIN_UPDATES` tells Node not to start its
own). Routes in Go, in Express order: GET/POST /api/plugins, POST /refresh, GET /updates,
GET /updates/known, GET/DELETE /:id, POST /:id/enable, POST /:id/disable, GET/PUT /:id/settings,
GET/PUT /:id/permissions, POST /:id/update.

The JS plugin host keeps executing plugin code. Go tells it what to do through single-purpose ops
on POST /__alma_go/plugins (electron/go-b94-bridge.ts; nodebridge/b94.go): `state`, `load <id>`,
`activate <id>`, `deactivate <id>`, `enable`/`disable <id>`, `forget <id>`, `refresh`, `notify`,
`settings`, `permission`, `set-updates`, `check-updates`. No op takes a route or a body to forward.
A thrown host error comes back as `{threw}` and Go answers it the way Express would.

Answers: Go rebuilds each PluginInfo from disk + DB + the host's runtime entry (status, error,
installUrl, updatedAt, permissions) in Node's key order, and sends it only when its digest equals
the host's sha256(JSON.stringify(plugin)) — the Go encoder matches JSON.stringify on numbers, -0,
U+2028, HTML characters and integer-key order. A mismatch, an unsure manifest or an absent host
defers to Node (httpx.ErrDefer), so nothing Go cannot reproduce exactly is answered from Go.

Left to Node (runtime-bound, listed in ROUTES.md): GET /ui-host, POST /respond, GET /commands,
POST /execute-command, POST /progress/cancel, POST /statusbar/execute — each runs plugin code or
reads state only the plugin host holds.

Tests: internal/plugins unit tests with a fake host and an httptest GitHub/registry (archives built
in the test; never the real marketplace); electron/go-b94-bridge.test.ts for every op; the existing
contract tests (ct_plugins_test.go) in all four modes.

## B98

The in-app browser's state routes, the window-capture routes and the PiP routes. Go owns the
logic; Node keeps only what forwards to a live Electron BrowserWindow.

Ported (Go answers):
- `GET /api/iab/envs`: browser environments from settings (internal/browserenv); defers when a
  name or color would be cut through a surrogate pair, which JS slices differently.
- `GET /api/iab/profiles`: Chrome-family profiles from each browser's Local State
  (internal/iabstate/profiles.go), same catalog and info_cache handling as Node.
- `POST /api/iab/history`: copies History (+ -wal/-shm) to a temp dir, opens it read-only and
  returns the latest visits; Chrome microsecond times converted as Node does; BLOBs and
  non-integer limits defer; SQLite errors carry better-sqlite3's message.
- `GET /api/iab/pip/frame`: the no-window answer.
- `POST /api/iab/navigate` with no native host: thread → workspace mapping, unknown env → 400,
  else Node's "No in-app browser is open" 500 (internal/iabhost/nohost.go). With a host, the
  existing B66 forward.
- `POST /api/window-capture/native-host`: loopback check, validation and the URL parser
  (WHATWG IPv4 included); Go keeps the host and tells Node through the narrow
  `/__alma_go/capture-host` op (set/drop, electron/go-b98-bridge.ts) so Node's own capture
  path sees the same host. Bodies Go cannot be sure of hand the pair to Node for the rest of
  the run.
- `POST /api/window-capture`: POSTs the native host's /capture (25 s timeout), writes the PNG to
  `output` or the temp dir under Node's file name, maps libuv errors; a dead host is dropped
  in both servers.

Runtime-bound (stay in Node, listed in ROUTES.md):
- `GET /api/pip/frame`, `GET /api/pip/state`, `POST /api/pip/present|invalidate|hide|move|computer-use-activity`:
  pipStack's BrowserWindows.
- `POST /api/iab/pip/:action`: the preview PiP window around a bound webview.
- `GET /iab-rtc-bridge`: the page Node's hidden bridge window loads, with Node's per-run token,
  for Node's /ws/iab-rtc-bridge.
- `POST /api/iab/clipboard`: the Electron clipboard. `POST /api/iab/fetch`: a hidden
  BrowserWindow's session.

Tests: unit tests in internal/{browserenv,iabstate,capturehost,iabhost}; electron/go-b98-bridge.test.ts;
contract ct_iab_b98_test.go (TestCtIabB98, TestCtIabProfilesB98 on darwin with a fake HOME,
TestCtWindowCaptureB98 with an httptest capture host) in all four modes.
## B96 — prompt-app execute, LAN firewall allow and Android emulators in Go; the rest documented

Ported (the logic runs in Go):

- POST /api/prompt-apps/:id/execute (internal/threadshttp/b96.go). Go reads the app row, fills the
  template the way executePromptApp does (Object.entries order with integer-like keys first,
  JS `\s` around the key, fullwidth braces, String() of each value, Yes/No for booleans, one
  replace per key in order), creates the thread in the default workspace (userData/workspaces/
  default) with the app's model/tools/effort/incognito, writes the prompt_app_executions row in the
  same transaction, broadcasts thread_created and answers 201 {execution, thread, generatedPrompt}.
  Left to Node: a `$` in a value (String.prototype.replace patterns), truthy non-object
  inputValues (a string's characters, an array's indices), a count that is not a safe integer,
  odd column types, and a missing default workspace (creating it makes a directory).
- POST /api/mobile-relay/lan-firewall/allow (internal/mobilerelay/lanfirewall.go). Go runs the
  Windows Firewall scripts itself — byte copies of Node's check/allow/UAC scripts, checked against a
  Node-recorded golden (testdata/lan_firewall_scripts.golden, written by
  electron/go-b96-bridge.test.ts) — and maps the outcome (409 cancelled, 500 failed / not running /
  Windows only, {ok, blocked}). The LAN direct server lives in Node, so two narrow ops on
  POST /__alma_go/lan-firewall read and store its state: `state` → {running, port, instance,
  execPath}, `set {instance, found}` → {stored}; `instance` (serverSeq) keeps a recheck from
  landing on a server that restarted meanwhile.
- POST /api/simulators/:udid/:action for `android:<avd>` (internal/simulators/android.go). Boot and
  shutdown are Go: SDK and AVD lookup, spawning the emulator detached with Node's flags and log
  file, discovery through avd/running/pid_*.ini, the version check on emulator_controller.proto,
  getStatus polling and setVmState(SHUTDOWN) over the emulator's gRPC (h2c, bearer token), the
  SIGTERM/SIGKILL fallback, the log-tail error message and every timeout text. Node's live
  simulator view boots through the same AVD map, so one narrow op on POST /__alma_go/android-boot
  keeps the two from racing: `join {name}` awaits a boot Node started ({joined, error?}) or claims
  the name for Go ({joined:false, token}), and `release {name, token, error}` settles it for any
  waiter. A bridge failure defers the request to Node.

Runtime-bound (left in Node, listed in ROUTES.md's runtime-bound table):

- /api/plugin-themes (4): the registry is filled by plugin activation (JS contributions), and
  apply/clear push the theme into every Electron window over IPC.
- /api/plugin-sign-in/prompts* (3): each prompt is a pending JS promise a running plugin awaits
  (remoteSignIn.ts); complete/cancel resolve or reject it.
- GET /api/tools/list and POST /api/tools/invoke: the tools are JS objects the chat runtime builds
  (built-ins, MCP clients, plugin and skill tools) and invoke runs their execute() with hooks and
  the PTC session.

Tests: unit tests (threadshttp b96_test.go; simulators android_test.go with a shell-script emulator,
a fake SDK and an in-test h2c gRPC server; mobilerelay lanfirewall_test.go with faked PowerShell),
electron/go-b96-bridge.test.ts for every op, the contract test TestCtPromptAppsExecuteB96 with a
Node-recorded golden, and the existing TestCtMobileRelay / simulator contract tests in all four
modes. Nothing reaches a real emulator, firewall or network service.
## B97

The last six threads routes in node-only.txt, and POST /api/voice/send.

In Go (internal/threadshttp/b97.go, group `threads-b97`; internal/voicesend, group `voice-send`):

- POST /api/threads/:threadId/inject-test-message: the dev-only append. Go builds the message
  (id `test-<ms>-<base36>`, role default `assistant`, parts default `[]`, Node's key order), applies
  isUserParticipation, and inserts it with msgtree.Insert behind BeginWrite (TURNS mode) in one
  transaction that also appends activePath (rule 9). The threads-rt op `inject-added` makes Node
  index the row and send `message_added` on /ws/memory — Node's own channel quirk, kept and pinned by
  TestWsMemoryInjectedMessage. In production (NODE_ENV of the Node child), without TURNS, or for an
  unknown thread (the FK 500) it defers.
- POST /api/threads/:threadId/send-document: every check (filePath, caption ≤ 2000 UTF-16 units,
  messageId, thread, ENOENT → 404, not a file → 400, a messageId with no live turn → 409) and the
  idle-time append: a new assistant row with `metadata.endResources`, parented on the active path,
  then `notice-added` so Node indexes it and broadcasts with broadcastThreadSync. A relative path
  defers (Node resolves it against its own cwd).
- POST /api/threads/:threadId/send-photo: the checks, the read, the copy into
  `<dataDir>/gallery_cache/inline-<sha16>.<ext>` (Node's persistBufferToCache name), and the new
  assistant row with the file part (`http://localhost:<port>/api/gallery/cache/…`) and the trimmed
  caption part, appended as above.
- GET /api/threads/:threadId/providers/:providerId/acp-commands: provider not found, not an ACP
  provider, no command, and the agents with no slash commands (gemini, agy-acp) answer from Go.
- POST /api/threads/:id/compact: the 404 for an unknown thread.
- POST /api/voice/send: the text check, the settings read, and the fallback — ElevenLabs or OpenAI
  tts-1 (bare fetch), ffmpeg to Opus with Node's args and 15s timeout, and the multipart
  `sendVoice` to Telegram (net mode, authbase.URL for the test redirect). The pending `send_voice`
  callback is a Node closure held by the live Telegram turn, so Go first asks Node through the narrow
  op POST /__alma_go/voice-pending `{text}` → `{success}` | `{threw}`; only when it reports no
  pending callback does the fallback run, so one voice note is sent once (postmortem/071). An
  unknown settings shape or a proxied host defers.

Left to Node (runtime-bound):

- GET /api/threads/:threadId/subagents/live: lists the in-memory subagentAccumulators of running
  turns (postmortem/013, /188); there is no state to read outside the Node process.
- compact past the 404: buildEffectiveMessages, the compaction service and its summary-model call
  (postmortem/027, /249) run inside Node's turn machinery.
- acp-commands for agents that have slash commands: acpSessionManager starts the agent process to
  ask it.
- send-document while a turn is generating: the target is the live inflightAssistantMessages entry.
- send-photo with a messageId while generating: tryInjectImageIntoInflightMessage writes into the
  streaming message.

B93's chatsend package does not fit send-document/send-photo: it sends to chat platforms, while
these routes write thread rows; they reuse msgtree and the threads-rt notice ops instead.

Divergences: when the fallback's Telegram answer is not JSON, Go's 500 text approximates V8's
SyntaxError message; a voice-pending op that fails after Node answered ends in a 500 `Error: Node's
pending send_voice did not answer`.

Tests: threadshttp/b97_test.go and voicesend/voicesend_test.go (fake fetch, fake ffmpeg, never a real
TTS or Telegram); contract ct_threads_b97_test.go with the Node-recorded golden
testdata/threads_b97.golden (exact bodies, key order included), and the existing
TestThreads2{SendDocument,SendPhoto,NotifyAndInject,ACPCommands,Compact}, TestWsMemoryInjectedMessage
and TestVoiceSend, filtered, in all four modes.
## B95 — the /api/feishu/* and /api/weixin/* routes in Go

Feishu/Lark (internal/feishu). Go runs lark-cli itself, as Node's
lark-cli-manager.ts and feishu-bot.ts do: cli.go finds the binary in the same
order (resources/lark-cli, cwd/vendor, the managed ~/.config/alma/lark-cli/bin,
PATH, the npm prefixes) and runs it with the same argv, timeouts and cwd;
manager.go is the per-brand connect flow (config init --new, the app QR from
its output, then auth login --no-wait / --device-code for the user scopes
drive,docs,sheets,wiki, cancel, disconnect = auth logout + profile remove),
with the state in Node's key order and the QR drawn by internal/qrpng
(256px, margin 2, as node-qrcode's toDataURL; the PNG bytes differ, the
code reads the same). routes.go: GET connect/state, POST connect/start,
connect/cancel, disconnect, chats/:chatId/send (the 20000-unit splitter),
send-photo, send-file (the upload failure's text fallback), and
messages/:messageId/reaction, with Express's checks, answers and the bot's
parseApiResult. Node keeps the live bot through single-purpose ops on POST
/__alma_go/feishu (electron/go-b95-bridge.ts, nodebridge/b95.go): `env`
(resourcesPath, cwd), `bridges` (which brand has a bridge and a bot, and
its profile args), `done` (the bot's bookkeeping replayed after Go's sends:
recordGoReply for a reply, addToGroupHistory for media — saveState writes
groups/<brand>-state.json as before), `connected` (restartFeishuBot after a
scan), `stop` (the bridge stopped before disconnect).

WeChat (internal/weixin). Go runs the QR login against ilinkai.weixin.qq.com
(get_bot_qrcode?bot_type=3, get_qrcode_status every 2s with
iLink-App-ClientVersion and the random X-WECHAT-UIN, a refetch on expiry,
three failures in a row end it) and writes weixin-state/credentials.json
(0600, Node's layout); logout removes credentials.json and cursor.json.
Ops on POST /__alma_go/weixin: `prepare` (create the bridge lazily, as the
route did; is the bot logged in with a fresh token), `start` (adoptGoLogin:
the bot takes up the saved credentials and runs its getupdates loop),
`logout` (forgetLoginForGo: the bot's in-memory half). Deviations: the
login state (QR, token, expiry) lives in Go; one wait loop at a time (a
generation guard); the bot's loop starts at confirm.

Runtime-bound, left in Node and listed in ROUTES.md: GET /api/feishu/status
and GET /api/weixin/status — each answers the live bridge's in-memory
getStatus (the event consumer's or the getupdates loop's running, startedAt,
lastEventTime, health counters, log files); there is no Go logic to port.

Left to Node (httpx.ErrDefer): Node not reachable for an op; qs arrays or
objects in the brand query; non-string body fields Express would coerce;
lone surrogates; a chunk cut through a surrogate pair; a filePath that is
not clean and absolute.

Tests: internal/feishu (a fake lark-cli script in testdata: connect,
failure, cancel, disconnect, sends, split, media, fallback, reaction,
parseApiResult), internal/weixin (an httptest ilink fake: login, expiry,
failures, credentials, logout), internal/qrpng, electron/go-b95-bridge.test.ts;
contract TestCtFeishuWeixinB95 + testdata/feishu-weixin-b95.golden.txt
(recorded from Node; the fake lark-cli on the sandbox PATH, the auth mock
as ilink, the confirmed base URL a closed local port — no real service).
Kill-switch groups: `feishu`, `weixin`.

## Sync with main (2026-11-12) — 228 commits merged, their server changes in Go

75b5b27de merges origin/main; server.ts takes main's changes into the
branch's refactored turn and ws code. What main changed on the server side
and the Go port now has (cd2acd8d8):

- herdr: a task with no agent opens the user's coding agent
  (default-agent.ts, defaultAgentOf: chat.coderAgentProviderId → an ACP
  provider row whose command or args name codex, claude or pi; any other
  row, or a read that would throw in Node, is Claude Code).
  internal/herdr/defaultagent.go.
- turns: every model request carries `x-session-id: <threadId>`, with the
  prepare's own headers over it (turnHeaders).
- turns: activeToolSet.ts deferredToolsCalled/noteDeferredToolsLoaded — a
  direct call to a catalog tool the turn left out (the SDK's
  NoSuchToolError) loads it for the next step, and that call's error result
  is reworded to "Tool 'X' was not loaded yet; it is loaded now. Call it
  again with the same input." (deferredToolsCalled, noteDeferredToolsLoaded
  in internal/turns/runner.go).
- tts: GET /api/tts/model-status reports the active engine (`engine`,
  read from Node's `runtime` op); an MLX engine makes zh/en/available true;
  ensure-model skips the sherpa download when an MLX engine is active and
  sherpa is not installed.

- mobilerelay: relay protocol 3 (223eaf052, alma-relay >= 1.4.0) —
  per-stream credit. register offers proto 3; `registered` gives the
  protocol (capped at 3) and `window` (at least 64 KiB; none below 3); the
  relay's {t:'ack', id, n} gives credit back. A response body, a bridged
  socket and the E2E tunnel (its bodies and its bridged sockets) stop at
  their own stream's window: Go blocks the stream's sender or reader where
  Node pauses the socket. hcancel, wclose, a closed local socket, the end
  of a request and a lost connection forget the stream and let its waiters
  go. Tests: internal/mobilerelay (window, bad acks, cancel, two streams,
  proto 2 without a window); goldens mobile-relay-link and team-host-relay
  now register with proto 3.

Already shared, nothing to port: toolPartSettlement.ts (a tool part with no
result settles as an output-error, never output '') runs in finalizeTurn,
which Go turns reach through turn/finish. Title generation with
x-session-id is Node-only. The routes main added run in Go: voice notes
(B99), herdr setup and open-url (B100), herdr dirs and the herdr computer
routes (below). ROUTES.md lists them all.

contract.sh: when `pnpm rebuild:node` fails (node-pty's `prepare` running
tsc), the natives are rebuilt by hand (better-sqlite3, node-pty prebuild +
post-install).

## B99 — voice notes in Go

POST /api/voice-notes (electron/personal/voiceNote.ts, voiceAudio.ts) runs
in Go (internal/attachments/voicenote.go): the raw body and its type
(X-Alma-Filename), the conversion to AAC .m4a (afconvert on macOS, else
ffmpeg from PATH; without one the bytes are kept unanalysed), the duration
and waveform, and the gallery_cache row as persistBinaryAttachment writes
it. Tests: internal/attachments voicenote_test.go; contract TestCtVoiceB99
+ testdata/voice_b99.golden.

## B100 — herdr setup, open-url and dirs in Go

- GET /api/herdr/setup, POST setup/install and setup/start: Go answers
  ({online, ...state}, 400 unsupported with no setup in this session, 502
  when an action fails). Node keeps the setup's state machine, one bridge
  op (`setup` in go-b88-bridge.ts: state, install + waitOnline, start).
- POST /api/herdr/open-url: Go owns the URL check (openableUrl; what Go's
  parser cannot vouch for as WHATWG reads it is deferred), the system
  opener (open, xdg-open, rundll32 with execFile's error text) and the
  watch for the browser window the page landed in (openUrlHere, macOS).
  Node keeps two ops: `windows` (the screen helper's list) and
  `chrome-open` (the Chrome Relay tab). After the launch nothing defers.
- GET and POST /api/herdr/dirs (listFolders, makeFolder in files.ts):
  internal/herdr/dirs.go, libuv's errno text, ICU's order for ASCII names
  (fsbrowse.SortNames). Windows, non-ASCII names, non-string body fields
  and an errno Node's map does not know are deferred.

Tests: internal/herdr b100_test.go, dirs_test.go (open-url.test.ts and
files.test.ts cases); go-b88-bridge.test.ts; contract TestCtHerdrDirs. The
open-url contract covers only the 400 refusals: nothing may launch a
browser in a test.

## Herdr computers, and the native host behind Go

B66 left a hole: Go holds /ws/iab-host, so Node's iabNativeHost never
attached and, behind Go, `alma herdr --computer` (GET /api/herdr/computers,
/api/herdr/computers/<id>/<rest>) and the agent's native browser tool
(tools/nativeIabBrowser.ts) answered 503 with the app connected.

- The two computer routes run in Go (internal/iabhost/computers.go) on the
  hub's own request: the regex route read case-sensitively, the
  originalUrl path and query sent on, thread_id and message_id dropped
  from the body (remoteBody). In the iab group, since the socket is.
- The hub relays the host's hello/targets and any response that is not
  Go's to Node's bridge socket; Node attaches iabNativeHost to it
  (`bridged`: no second welcome, ids n<k> beside Go's r<k>). The agent's
  browser tool works behind Go again.

Tests: internal/iabhost computers_test.go and the relay in hub_test.go;
electron/iab-native-host.test.ts; contract TestCtHerdrComputers (a fake
host) in every mode.

## Parity audit after the main sync

A read of what main changed in code that Go had already ported found five
places where Go still did the old thing. Each is fixed, with a unit test:

- skills: a bundled skill's own state loses to its folder's state when
  that one is newer (newestBundledState).
- chromerelay: the extension folder is chromeExtensionDir: ~/alma on macOS
  and Windows; elsewhere ~/alma only when an earlier copy is there, else
  <userData>/chrome-extension (extensionDir; Config.DataDir).
- herdrtranscript: a torn sessions/<pid>.json is read up to the end of its
  first object (parseSessionFile), and readBefore's first chunk is sized to
  what was asked for (firstChunk) before it grows.
- personal: a finished run reports its whole final reply (ReportOf: 1500
  UTF-16 units, cut at a paragraph or sentence), and a main-conversation
  reply goes to the voice-capsule reader through the narrow voiceReply op
  (Node keeps the TTS engines).

## B101 — Go turns by default; opencode-go, aihubmix and claude-subscription turns in Go

- ALMA_GO_TURNS is on unless it is "0" (nodebridge.TurnsEnabled). The
  server hands the child ALMA_GO_TURNS=1 only when the flag allows it and
  the threads group is on (server/turnsenv.go), so the go-proxy mode
  (routes off) keeps every turn in Node. contract.sh's go mode now streams
  turns in Go; .final-rv.sh adds an ALMA_GO_TURNS=0 go run for the Node
  turn path.
- opencode-go (turns/opencodego.go): the base URL (legacy endpoints mapped),
  the per-model protocol (stored apiFormat upgraded as Node does, else the
  family), x-opencode-session (the thread id) and the user agent on every
  request, and Google's thinkingBudget → thinkingLevel retry on a 400.
- aihubmix (turns/aihubmix.go): Chat Completions with APP-Code, usage,
  structured outputs, image URLs and the orphaned tool_choice drop; the
  Responses API when the provider says so or AIHubMix's catalog lists a
  responses endpoint for the model. Node reads the catalog in prepare
  (TurnPrepareResponse.aihubmixResponses); the catalog URL goes through
  authEndpoint so the contract mock serves it.
- claude-subscription (turns/claudesubmodel.go, claudesub/cloak.go), while
  Go owns the subscription tokens: the Claude Code cloaking in Go — the
  billing header (fingerprint, cch signed with xxHash64 over the final
  bytes), the Claude Code prefix, metadata.user_id (device id file,
  per-thread session ids with a 30–300 min TTL, account uuid), the CLI and
  Stainless headers, the OAuth bearer and no x-api-key. Anthropic's base
  goes through authEndpoint on both sides, so the contract mock serves it.
- Tests: turns b6 URL/header cases and unit tests for each; claudesub
  xxHash64 / fingerprint vectors from the JS implementation, the cloaked
  body and headers; contract B101 opencode-go, aihubmix and
  claude-subscription turns against mockllm.
- Still in Node: copilot (its SDK fork is being ported: ai/copilot), acp
  and plugin providers.

## B102 — ACP turns and agents in Go

- The router group `acp` (on with the threads group while Go owns turns)
  gives the child ALMA_GO_ACP_URL (server/acpenv.go). Node then classifies
  an ACP provider's turn as a Go turn; go-turn-bridge's begin() marks its
  attempt goDriven, and prepareTurnRequest skips getAIModel for it: it
  builds the session config (buildAcpSessionConfig), records the linked
  provider's model map for the /anthropic-proxy routes, drops a session
  Node held for the thread, and hands the config over as
  TurnPrepareResponse.acp. Node's own retries are fresh attempts and run
  the agent in Node, as before; Node's getAIModel then stops Go's agent for
  the thread.
- Go owns the agents (acphost.Host over acpsession.Manager): spawn, reuse
  per thread and provider, the other providers' agents stopped, the
  session-update hooks, model pin / agy-acp config option, the turn file.
  turns runs the ACP iteration: bounded history replay, one step,
  processACPFullStream's snapshots, denied tools not pausing the timer,
  steering without the response messages, and up to three permission
  denial continuations in a new bubble (/__alma_go/turn/acp-continue: Node
  saves the 'continue' row and retargets the in-flight row).
- What stays in Node, reached from Go: the approval and question dialogs,
  a tool part's stored state (updateMessageContent + message_updated), the
  reported context window, the pending-question cancel
  (/__alma_go/acp-hooks). Node reaches Go's agents through
  /__alma_go/acp-node: a thread's cleanup, app shutdown and the
  slash-commands endpoint (GET /api/acp/:providerId/commands).
- Subagents' ACP sessions stay in Node (cleanupSessionForProvider).
- Tests: acphost (commands wait/timeout, other agents stopped, the node
  ops, denial state, the stored tool part), turns ACP (one step, the denial
  continuation and its cap, the timer pause), go-turn-bridge B102
  (goDriven attempt and wire config, acp-continue, acp-hooks).

## B103 — plugin providers' turns in Go

- classifyTurn no longer keeps a plugin provider's turn in Node. A
  Go-driven attempt's prepare reads the plugin's getSDKConfig() and
  getSDKType() and hands them over as TurnPrepareResponse.plugin {sdkType,
  apiKey, baseURL, headers, useResponsesAPI, fetch}; classifyPrepared keeps
  the turn in Node only for goTurnStreamBlocker's request-shape reasons
  (tools, proxy port, no function calling).
- Go builds getAIModelForPluginProvider's model (turns/plugin.go): google
  with the thinkingLevel fallback, anthropic, openai-compatible
  (`plugin-<id>`), openai on the Responses API; withUniversalMultimodalInput,
  no hosted provider tools (getAIModel's, not the plugin branch's).
- The plugin's JS stays in Node. A plugin that supplies its own fetch (OAuth
  headers, request rewriting, local auth proxies) keeps it: prepare
  registers wrapFetchWithProxy(sdkConfig.fetch) for the thread
  (go-plugin-fetch-bridge.ts), and every request of the Go model goes
  through POST /__alma_go/plugin-fetch (raw body, metadata in X-Alma-Fetch,
  the response streamed back with its status and headers;
  nodebridge.PluginFetch). The registration ends with the turn (finalize,
  finalizeTurnError, the abort path's releaseContexts).
- Tests: nodebridge PluginFetch (round trip, 502/404 errors), turns
  pluginModel per SDK type and the base fetch choice, go-plugin-fetch-bridge
  vitest (403/400/404, the fetch's request and streamed answer, GET without
  a body, 502, release).
- No function-calling gate for plugin turns: prepare's plugin branch never
  wraps the model in the hermes tool-call middleware, so Node sends a plugin
  model its tools natively whatever the catalog says; Go does the same.
  (The gate kept every plugin model models.dev doesn't know — i.e. most of
  them — in Node as `b3:no-function-calling`.)
- Contract: ct_b103_plugin_provider_turn_test.go — an openai-compatible
  plugin provider on mockllm whose own fetch adds a marker header; every mode
  must reach the mock through that fetch with the plugin's key and persist
  the reply (go mode: "streams in Go" and POST /__alma_go/plugin-fetch).

## nodechild: the Node child leads its own session

The child ran in a process group of its own under alma-server's controlling
terminal, i.e. as a background job: the first time it touched the terminal
the kernel stopped it (SIGTTOU/SIGTTIN, state T), and alma-server started
from a shell (the contract suite over an ssh tty on Linux) never got past
`{"status":"starting"}`. It now gets Setsid (a new session, no controlling
terminal; still its own group, so stopProcess's group kill is unchanged).
Test: nodechild TestChildLeadsItsOwnSession.

## Shipped — 0.4.589 / 0.4.590 (2026-11-14)

The branch landed on main as one squashed commit (main is linear-only;
full history on origin `server-go`) and shipped as 0.4.589: the app
starts the Go server, which runs the bundled Node as its child.

Final test pass before the merge:

- server-go: `go vet ./...`, `go test ./...` green (Go 1.26.8 and 1.27.3).
- Contract suite (WSL, after the main sync): node, go and go-proxy fail
  the same 13 Linux-environment tests; no Go-only failure.
- desktop-native e2e, Linux (WSL ubuntu-wsl): Go 250 pass, Node 248
  pass; no Go-only failure.
- desktop-native e2e, macOS (mac1): Go 268 / Node 268 pass; the one
  Go-only red (W5Mermaid, client-only) passed on its rerun.

0.4.589's mac build failed almapack's m12 check: the Go server was linked
for macOS 13.0. almapack now builds it with its own toolchain
(`GOTOOLCHAIN=runtime.Version()`, Go 1.27) and `-macos=12.0`; shipped as
0.4.590.

## Catch-up with TS fixes made during the port (2026-11-15)

TS server fixes that landed on main while the port was under way, now in Go:

- personal: a stray `(no output …)` reply counts as quiet
  (IsQuietRunReply's bracket form).
- memories: newest first (`created_at DESC, id DESC`).
- workspaces: AI commit messages follow Settings → Git
  `commitMessageLanguage`.
- personal: an email's own address (`self`) reaches the triage prompt
  ("To: the user (…)") and the incoming head.
- turns: TurnError carries `responseHeaders`, so a rate limit's resetAt
  (retry-after, *-ratelimit-reset) survives a Go turn.
- cron: GET /api/cron/jobs carries `nextRunAt` (cron pattern + timezone,
  a future one-shot, an interval's live phase; null otherwise).

## Built-in tools run by the Go turn (2026-11-17)

Toward "the whole server in Go": the built-in tools move into the Go turn
one by one, each tagged on the Node side (`tagNativeTool`) and run by
`execNative` (internal/turns/native.go), with anything Go cannot reproduce
handed back to /turn/tool.

- Read, Write, Edit, Grep, Glob, Bash, BashOutput, KillShell (local
  workspace); WebFetch, WebSearch (headless).
- AttemptCompletion, widgetReadme, widgetRenderer, pieChart, barChart
  (genui.go): no side effects; widgetReadme's guidelines are a copy in
  genui_guidelines.json, pinned by generativeUIGuidelines.go.test.ts.
- TodoWrite went native in 0.4.733 and came back out: todoWrite.ts is not
  in builtInTools (nothing registers it). Check a tool is registered
  before porting it; readThread, searchThread and readSettings are not
  either.
- Skill (native_skill.go): Node sends the skills it loaded at prepare
  (id, name, path, enabled; the offered names; the project's skill
  allow-list) and Go reads SKILL.md when the tool runs. Not for a remote
  workspace (its project skills are on the host).
- ToolSearch (native_toolsearch.go): only while the Go server owns MCP.
  Go lists the MCP tools from its own view; Node sends the built-in names
  and the plugin tools at prepare. The tool model answers through
  toolgen.Text (Runner.ToolText); a plugin provider (ErrNode) or an
  unresolvable tool model goes to Node. Go keeps its own 30-minute cache.
- SlashCommand (native_slash.go): /pwd, /ls, /cat and /todo in a local
  workspace (Node sends DEFAULT_WORKSPACE_ROOT for /pwd); readdir/readFile
  failures stay in Node.
- The todo lists moved to Go (internal/todos Store): POST /api/todos
  stores there and broadcasts todo_update through Node, GET ?threadId=
  and /todo read it. Node mirrors every todo_update it broadcasts
  (applyThreadSyncSideEffects → mirrorTodoUpdate) for the turns it runs,
  and a list Node stores (a POST Go defers) reaches Go's store through the
  same broadcast (threads.Service.OnBroadcast → Store.Observe). The
  /__alma_go/todos bridge is gone.
- The user-question dispatcher moved to Go (internal/userquestion, group
  user-questions): the pending cards, their timeouts and the cron/channel
  decline, GET/POST /api/handoff/user-questions, WS
  /ws/handoff/user-questions and the relay tunnel's in-process path. A
  Node turn's AskUserQuestion asks through ALMA_GO_QUESTIONS_URL (POST
  /__alma_go/user-questions-node, held open with keepalive spaces; the
  abort signal cancels the card); Go's ACP agents ask in process. The
  phone push for a card goes back to Node (mobile-push op question).
- A Go turn runs AskUserQuestion itself (turns/native_askuser.go) on the
  Go dispatcher: Node tags the tool native and sends nativeTools
  .askUserQuestion {source} when user-question.ts is in Go mode; Go's zod
  copy validates it (native_validate.json pins it to the real schema).
- Task's built-in subagent runs its model loop in Go (turns/subagent.go,
  electron/go-subagent-bridge.ts). executeAgent keeps the task, prompt,
  tools, compaction step, traces and progress events; it POSTs
  /__alma_go/subagent/run (ALMA_GO_SUBAGENT_URL, set when Go turns are on
  and ALMA_NODE_SUBAGENT is not 1) and reads NDJSON: `call` (tool,
  validate, compact; answered on /__alma_go/subagent/reply), `added`,
  `delta`, `tool`, `step`, `stream_error`, `end`. An abort POSTs
  `{runId, cancel:true}`: Go stops and still sends its end with the last
  message (the transport is cut 10s later if it does not). Eligible: the
  completions bridge's provider types and checks (custom, openai,
  anthropic), functionCalling on, no provider-defined tools; anything
  else, or a `fallback` event, runs the Node streamText loop as before.
  Contract: ct_subagent_task_go_test.go (pinned and inherited model).
- Go keeps a copy of taskManager's records (internal/tasks,
  electron/go-tasks-mirror.ts): with ALMA_GO_TASKS_URL set (unless
  ALMA_NODE_TASKS=1) Node POSTs /__alma_go/tasks/mirror a snapshot, then
  every changed record in order as JSON.stringify's text with and without
  messages, plus whether its background agent runs (log-only changes
  coalesced 250ms; a failed push resends a snapshot). The b35 agents,
  refs and threads routes read the copy once the snapshot is in. A Go turn
  runs TaskOutput itself (turns/native_taskoutput.go): block waits on the
  copy's running flag, a finished task sends bashOp consumed; a task not
  in the copy, or a lone surrogate, goes to Node. Contract:
  ct_taskoutput_go_test.go (background Task, GET /api/agents, TaskOutput).
- BrowserOpen, BrowserClick, BrowserType and BrowserEval in the native
  app's server
  (turns/native_browser.go). There BrowserManager hands every Browser*
  call to nativeIabBrowser.ts, which asks the in-app browser host on
  /ws/iab-host, and the Go server holds that host (iabhost.Hub,
  Runner.IAB). Node sends nativeTools.browser {} when
  usesNativeIabBrowser() and ALMA_NODE_BROWSER_TOOLS is not 1; Go builds
  the same payload (the thread's artifact workspace or workspace,
  navigate always and other ops only for a bound tab; the thread), and
  the same results and throws (the not-connected text, the host's error
  or "In-app browser <op> failed (HTTP n).", plus the WebFetch hint).
  Once a request is sent the call stays in Go. Go's zod copy validates
  the inputs. Contract: ct_browser_tools_test.go, run with
  ALMA_NATIVE_BUNDLE=1. Go's own host requests are numbered r<n>, and
  Node's bridged ones n<n>. BrowserEval trims the code like JS trim and
  drops trailing semicolons; a string value is the result as is, any
  other value is JSON.stringify(v, null, 2) (jsonx.MarshalIndent, JS key
  order), and an absent one is "". Every failure is the result's error.
- BrowserBack, BrowserForward, BrowserReload, BrowserClose, BrowserRead
  and BrowserReadDom in the native app's server, the same way.
  Back/Forward/Reload wait 800ms after the op (Back/Forward only when the
  host's success is not false; a stopped turn ends the wait) and then
  read info. Close sends nothing. ReadDom and Read eval the page scripts,
  which Go embeds as turns/browser_scripts.json, pinned to
  nativeIabBrowser.ts by nativeIabBrowser.go.test.ts
  (UPDATE_BROWSER_SCRIPTS=1 rewrites it). Read turns the HTML into
  Markdown with htmlmd (the turndown port) and cuts it at 60000 UTF-16
  units plus "\n..."; a turndown error, or a cut through a surrogate
  pair, goes to Node.
- BrowserScreenshot in the native app's server, the same way. The vision
  gate (visionToolBlockReason: the model's vision capability and the
  turn's vision input) answers the reason without asking the host; else
  Go asks for the screenshot and sets the model output Node's
  toModelOutput builds (the caption, then the image with the host's
  media type). Two Node fixes on the way: toModelOutput ran outside the
  turn's context (go-turn-bridge.ts), and a string result (the gate's
  reason) became "Screenshot failed" (BrowserScreenshot and
  ChromeRelayScreenshot). Contract: TestCtBrowserScreenshotNative.
- The 12 ChromeRelay* tools in a Go turn (turns/native_chromerelay.go,
  chromerelay/tools.go). In go mode chromeRelayManager only posts its
  requests to the Go hub, so Node sends nativeTools.chromeRelay {}
  (unless ALMA_NODE_CHROME_RELAY_TOOLS=1) and the turn calls
  Hub.RunTool, which runs chromeRelay.ts's execute on the hub's own
  ports (click, type, read, read-dom, evaluate, upload, settleTab) and
  sends the same requests; the throw is the tool's error, and a request
  Node would never settle waits for the tool's timeout. A turn's
  requests are numbered treq_<n>, Node's and the routes' req_<n>.
  ChromeRelayScreenshot keeps Node's vision gate, temp file, sips resize
  over 1024px (macOS) and toModelOutput; its model output ignores a
  non-string image_base64 or error (Node's Buffer.from takes an array).
  The hub's request is not cancelled by a stopped turn, as in Node.
  Contract: ct_chrome_relay_tools_test.go (golden, recorded in node
  mode).
- Hashline mode (Settings → Tools → hashline edit; native_hashline.go):
  Read tags each line `LINE#HASH:` and the hashline Edit (tagged kind
  EditHashline, since its name is Edit) runs in Go when Node sends
  nativeTools.hashline (a local root, the setting on at prepare, and
  ALMA_NODE_HASHLINE_TOOLS not 1). The hash, the tag parser and
  applyHashlineEdits are copies of hashline.ts, pinned by
  testdata/hashline_cases.json (electron/tools/hashline.go.test.ts,
  UPDATE_HASHLINE_FIXTURE=1). Every throw in Node (a bad tag, a line out
  of range, an inverted range, replace without pos), a line with a code
  point Go's Unicode tables don't have, invalid UTF-8 and a non-regular
  file go to Node. Known difference: Go fixes the mode at prepare, Node
  reads the setting per call, so a toggle mid-turn takes effect at the
  next turn in Go. Reachability fix in the same step: builtInTools'
  `get Edit()` was read once by wrapToolsWithHooks at import, before
  settings load, so hashline mode tagged Read lines while the model kept
  the str_replace Edit; Edit is now a getter on the wrapped set.
  Contract: ct_hashline_tools_test.go.
- PresentationListDesigns, PresentationListLayouts and PresentationListIcons
  (native_presentation.go): catalog searches with no side effects, run in
  Go when Node sends nativeTools.presentation (ALMA_NODE_PRESENTATION_TOOLS
  not 1, and Node's default collator orders the sorted Lucide names as
  their code units do — the icon ties sort by localeCompare, which a
  tailored locale such as Danish "aa" would reorder). designCatalog.ts,
  layoutCatalog.ts and the icon names are copied into
  presentation_catalog.json with 30 recorded cases
  (electron/tools/presentationCatalog.go.test.ts,
  UPDATE_PRESENTATION_CATALOG=1; it also checks every catalog word
  lowercases alike in JS and Go). JS toLowerCase is copied for A-Z only; a
  query with İ or the Kelvin sign (the code points JS lowercases into
  ASCII) goes to Node. The standard canvas' Number(x.toFixed(3)) rounds
  the double's exact value half up (big.Rat). Contract:
  ct_presentation_tools_test.go.
- BrowserRead and BrowserReadDom (and ChromeRelayRead) turn HTML into
  Markdown with internal/htmlmd, Turndown's port. Its fixtures
  (htmlmd/testdata/turndown_fixtures.json, pages_fixtures.json) were
  recorded from the real turndown; TestToMarkdownMatchesNode pins Go to
  them, and electron/tools/htmlToMarkdown.go.test.ts pins Node's live
  Turndown (one shared setup, tools/htmlToMarkdown.ts, used by
  browserManager and chromeRelayManager) to the same files, so a
  Turndown upgrade that changes the output fails in Node first.
- run_script (PTC) in a main Go turn (turns/native_runscript.go,
  bun.Sandbox.Run). Node sends nativeTools.runScript {source?} when the
  Go approval broker is on (unless ALMA_NODE_RUN_SCRIPT=1); Go asks the
  same approval (source ptc, the code preview cut at 4000 UTF-16 units,
  the denial texts), then the bridge's /turn/ptc `open` makes Node's PTC
  session in the turn's context (the denylist, threadId, messageId,
  parentToolCallId) and returns the preamble, API URL, alma bin and
  working directory. Go runs bun with Node's env and cwd, then `close`
  ends the session in Node (the inner calls, ptcStats, savings note) and
  Go shapes the result: hardCap at 256000 units with the overflow spill
  (a cut inside a surrogate pair keeps the lone half, so that result is
  cleaned in Node), the run_script clean profile, stdout always present,
  stderr only when non-empty. The sandbox's almaTool() calls still go
  to Node's /api/tools/invoke. Falls back to Node before anything is
  asked for an input Go cannot read, a preview cut inside a pair, a bun
  path that is not absolute, or a missing overflow dir. Subagents keep
  Node's run_script. Unlike Node: a timeout, a stop or the tool timeout
  kills the sandbox's whole process group, and a failed spawn says
  "spawn <bun> ENOENT|EACCES" or Go's own text. Contract:
  ct_run_script_tools_test.go (golden, recorded in node mode; a fake
  bun runs the shell after #CT-SH and writes whether it got its own
  process group, i.e. whether Go ran it).
- A Node tool's output crosses /turn/tool and /turn/tool-result as JSON
  (toWire's asJson): an undefined field is left out, as JSON.stringify
  leaves it out in node mode, where it used to arrive as null (seen as
  run_script's `"error":null` under ALMA_NODE_RUN_SCRIPT=1).
- Windows (ported from Node at 7b0d9e725): nativeTools no longer returns
  null on win32. Go runs Read, Write, Edit (str_replace and hashline),
  Grep, Glob, AttemptCompletion, widgetReadme, widgetRenderer, pieChart,
  barChart, AskUserQuestion and the three PresentationList* tools there
  (nativeKindOnPlatform in electron/tools/nativeTool.ts), and Bash,
  BashOutput and KillShell under Git Bash (next entry). run_script, Skill,
  SlashCommand, ToolSearch, Task, TaskOutput, Browser*, ChromeRelay*,
  WebFetch and WebSearch stay in Node on Windows.
  Kill switch: ALMA_NODE_WIN_NATIVE_TOOLS=1 keeps every tool call in Node
  on Windows only (ALMA_GO_NATIVE_TOOLS=0 still turns them off everywhere).
  resolve/rel moved to native_path_other.go (POSIX, unchanged) and
  native_path_windows.go: resolveWorkspacePath's `~`/`~/`, Git Bash's
  /d/x -> D:\x (msysPathToWindows, `.` stopping at line terminators), a
  drive-absolute path cleaned, anything else joined onto the root;
  relativeToWorkspace is path.win32.relative, which gives the absolute
  path for another drive. These go to Node: a rooted path with no drive
  (\x takes the Node process's current drive), C:x, UNC and \\?\ paths, a
  colon anywhere else (a: as a drive, file:stream), * ? " < > |, a segment
  ending in a dot or a space, DOS device names (CON, NUL.txt, COM1, LPT¹),
  NUL, and any letter whose case folding differs between JS toLowerCase and
  Go's EqualFold (İ, Σ/σ/ς, µ, ſ, the Kelvin sign, U+FFFD). Glob: a
  pattern with ':' and a junction or other non-file entry go to Node; on
  Windows the walk keeps the directory's native order (f.ReadDir, not
  sorted). fast-glob reads directories concurrently, so the order across
  directories is not fixed, as on POSIX, and rg searches files on several
  threads: both recorder and replay settle Glob's and Grep's order by file
  and compare the sets. CRLF: Read, Edit and Write keep Node's line-ending
  handling (the fixture's LF, CRLF and mixed files pin it). Grep spawns the
  same rg with no shell, as Node does; on Windows both print .\ and
  backslash paths. Task already went to Node on Windows (taskNeedsNode).
  The existing POSIX unit tests now run on Windows too: their expected
  paths are OS-spelled (osPaths), the Task ones skip there, and the
  hashline fixture's one subdir name is compared with backslashes on
  Windows, where Node prints it so as well.
  Check: the contract harness cannot run on Windows (contract.sh needs
  rsync, pgrep/pkill, POSIX process groups and kill -0, a native rebuild
  of better-sqlite3/node-pty and pnpm build:server; seven contract files
  use syscall, sh or SIGTERM). The closest honest check is a recording:
  electron/tools/nativeWindows.go.test.ts runs Node's real tools on NTFS
  with the real rg on windows-pc (UPDATE_NATIVE_WINDOWS=1 writes
  testdata/native_windows.json: 79 path spellings, 53 Read/Write/Edit/
  Grep/Glob calls against a tree of LF/CRLF/mixed, CJK, accented and
  dotfiles under os.tmpdir()/alma-nw-fixture, a fixed name since '..' and
  another drive's relative path carry it); native_windows_test.go
  replays it in Go on Windows. A spelling Go takes must resolve and
  relativise to Node's bytes, every call marked native must stay in Go,
  and Go's output, error text and files after each write must be Node's.
  The POSIX contract suites (node and go modes) cover the server.ts gate.
- Bash, BashOutput and KillShell on Windows (ported from Node at
  849d804a5: shellManager.ts, shellDetector.ts, runningCli.ts,
  bash-analyzer.ts): native_bash_windows.go. Node still picks the shell
  (getShellInfo: Git Bash from git.exe on PATH or the usual install paths,
  else pwsh/powershell.exe; general.windowsShell) and goNativeBashConfig
  sends Go a config only for Git Bash, so a PowerShell user's Bash stays in
  Node (its quoting, `$env:PATH` binding and RTK `& '...'` prefix are not
  ported). Go spawns as libuv does: the command line built by a port of
  quote_cmd_arg (SysProcAttr.CmdLine), HideWindow + CREATE_NO_WINDOW, the
  child in a kill-on-close job with silent breakaway, stdin a pipe already
  at EOF (all platforms now; it was the null device), the environment
  deduplicated as child_process does (keys JS-sorted, the first of each
  case-insensitive name kept, so PATH beats Path) and the block sorted by
  upper-cased name. The CLI directory goes on $PATH in toMsysPath spelling.
  Every kill (timeout, stall, abort, KillShell, both passes) is
  `taskkill /pid N /T /F`, not waited for, p.Kill only if it cannot start:
  the process exits with code 1 and no signal, as in Node. Output is
  decoded as Buffer#toString / StringDecoder (jsurl.DecodeUTF8, one U+FFFD
  per maximal invalid subpart, on every platform now; it was
  strings.ToValidUTF8), so cmd's CP936 bytes and CRLF come out as Node's.
  The approval analysis uses path.win32 (isAbsolute, resolve, normalize,
  a case-sensitive startsWith). Handed to Node (bashWinCertain): a shell
  path that is not a drive-absolute .exe, an env name that is non-ASCII or
  holds = or NUL, a libuv-required variable (HOMEDRIVE ... WINDIR) missing
  from the env, NUL in the command or args, a workspace that is not a plain
  drive path, and a write target that is X:rel on another drive, has a
  colon past the drive or a DOS device name. Kill switches:
  ALMA_GO_NATIVE_BASH=0, ALMA_NODE_WIN_NATIVE_TOOLS=1.
  Check: electron/tools/nativeBashWindows.go.test.ts records Node's
  shellManager on windows-pc (real Git Bash, controlled env with Path and
  PATH, ZED_dup/zed_DUP, a non-ASCII value): 23 foreground runs (quoting,
  $0, CRLF, cmd //c in CP936, invalid UTF-8, env, PATH head, pwd, stdin,
  exit codes, timeouts, a grandchild that must die with the tree, 305k of
  output), 8 background shells (caps on stdout/stderr in ASCII, CJK and
  astral text, timeouts, KillShell with a grandchild) and 29 approval
  cases. native_bash_windows_test.go replays it with Go's spawn on the same
  machine. Not covered: a split multi-byte character across foreground
  chunks (Node's foreground toString gives U+FFFD there, Go holds it back;
  POSIX too) and a cap cut inside a surrogate pair (Go keeps the pair).
- Still handed to Node over /turn/tool (checked against builtInTools,
  2026-11-19):
  - every Browser* tool outside the native app (Electron's
    BrowserWindow);
  - seven Presentation* tools: Create and UpsertSlide (the pptx compiler
    in a worker, renderer install), Validate (its zod contract and
    layout heuristics), Render (LibreOffice), Review (the vision model),
    InspectTemplate (JSZip, and a regex RE2 can't run) and
    ExtractMaterial (document extraction);
  - run_script in a subagent, and plugin tools.
  - notebookEdit, enterPlanMode, exitPlanMode, operateMemory,
    createThread and deleteThread are in electron/tools but not in
    builtInTools.
- turn/prepare, first piece: a turn's auto tool selection
  (analyzeToolsForMessage) runs in Go (internal/toolanalysis/bridge.go,
  electron/go-tool-analysis.ts). With ALMA_GO_TOOL_ANALYSIS_URL set
  (unless ALMA_NODE_TOOL_ANALYSIS=1) Node resolves the tool model string
  and POSTs the message, context, MCP tools and Chrome Relay state to
  /__alma_go/tool-analysis; Go builds the model with toolgen, reports
  analyzing (once the model is built), selecting and ready as NDJSON
  progress, and answers the result. A plugin provider stays in Node; a
  request toolgen does not send comes back as `fallback`, and a transport
  failure analyzes in Node. Contract: ct_tool_analysis_go_test.go.
- turn/prepare, second piece: a turn's memory retrieval
  (retrieveMemoriesForContext) runs in Go (internal/memories/retrieve.go,
  electron/go-memory-retrieval.ts). With ALMA_GO_MEMORY_RETRIEVAL_URL set
  (memories group on, unless ALMA_NODE_MEMORY_RETRIEVAL=1) Node POSTs the
  message, thread, channel user and pre-resolved memory tool model to
  /__alma_go/memory-retrieval; Go checks incognito and the memory
  settings, links the user's ids from ~/.config/alma/people, rewrites the
  query, embeds, searches (the access counts move as in Node), formats
  the context and streams retrieving/ready progress. The local embedding
  model, unusual vectors and inputs Node would answer oddly come back as
  `fallback`. Contract: ct_memory_retrieval_go_test.go.
- turn/prepare, third piece: a turn's auto skill selection
  (analyzeSkillsForMessage) runs in Go (internal/toolanalysis/skills.go,
  electron/go-skill-analysis.ts). With ALMA_GO_SKILL_ANALYSIS_URL set
  (unless ALMA_NODE_SKILL_ANALYSIS=1) Node resolves the tool model string
  and POSTs the message, the skills and the context to
  /__alma_go/skill-analysis; Go builds the model with toolgen, asks it,
  resolves the ids it names (exact, suffix, then name, case-folded as
  JS does) and streams analyzing/selecting/ready. A plugin provider, a
  skill field Node would print as undefined, or a sigma in a skill name
  stays in Node. Contract: ct_skill_analysis_go_test.go.
- turn/prepare, fourth piece: a turn's persona context (USER.md, SOUL.md,
  SECURITY.md, MEMORY.md and the daily notes, the selfie album, the
  active tasks and the travel status) is read in Go (internal/persona,
  electron/persona-context.ts). With ALMA_GO_PERSONA_URL set (unless
  ALMA_NODE_PERSONA=1) Node POSTs the workspace and its local
  today/yesterday to /__alma_go/turn/persona and gets the prompt pieces.
  Values whose JS reading Go does not reproduce (a `$` in a destination,
  an Object.prototype task status, a string step list, a non-ISO return
  date, a daily-note cut inside a surrogate pair) come back as
  `fallback`. Contract: ct_persona_go_test.go.
- turn/prepare, fifth piece: the parent-thread, emotion and fatigue
  prompts are built in Go (internal/mood, electron/mood-context.ts).
  With ALMA_GO_MOOD_URL set (unless ALMA_NODE_MOOD=1) Node POSTs the
  thread id to /__alma_go/turn/mood; Go reads the parent's title, the
  base and per-chat emotions (decayed by age, the chat from the active
  channel mapping) and the fatigue state. A date V8 reads by its own
  rules, fatigueService's auto-wake write, an odd fatigue.json and a
  Windows or HOME-less run come back as `fallback`. Contract:
  ct_mood_go_test.go.
- turn/prepare, sixth piece: the head of the system prompt and the
  dynamic context are assembled in Go (internal/turnprompt,
  electron/turn-prompt.ts). With ALMA_GO_TURN_PROMPT_URL set (unless
  ALMA_NODE_TURN_PROMPT=1) Node POSTs the thread, workspace, host, clock,
  crew catalog and shell to /__alma_go/turn/prompt; Go gathers the
  persona and mood contexts, the session scaffold, the remote host and
  the infographic setting, and assembles identity (full or minimal),
  system info, persona files, skills-first, deep links, notification,
  crew, setup, infographic, live-coding, context-recall and read-only
  sections plus the dateline. Both sides are pinned to one golden
  (testdata/cases.json, golden.jsonl). A relative workspace, an
  unparseable settings row and any persona/mood fallback stay in Node.
- turn/prepare, seventh piece: today's time-clue references and the
  ToolSearch, ACP and Artifacts guidance are assembled in Go
  (internal/turnprompt guide.go, refs.Service.TodayCluePrompt,
  electron/turn-guide.ts). With ALMA_GO_TURN_GUIDE_URL set (unless
  ALMA_NODE_TURN_GUIDE=1) Node POSTs the clock, the sender's zone (or
  Intl's own), the tool flags and the workspace to /__alma_go/turn/guide.
  A zone Go cannot stand in for, years outside 1970-2037 and the first
  read before the chip repair stay in Node. The guidance is pinned by
  testdata/guide-golden.json on both sides.
- turn/prepare, eighth piece: the Telegram, Discord and WeChat channel
  prompts are assembled in Go (internal/turnprompt channel.go,
  electron/turn-channel.ts). With ALMA_GO_TURN_CHANNEL_URL set (unless
  ALMA_NODE_TURN_CHANNEL=1) Node POSTs the turn's source to
  /__alma_go/turn/channel and gets the system and dynamic parts; Go reads
  ~/.config/alma/groups (discord_*.log ids, README.md). No home and a
  file name that is not UTF-8 stay in Node. Pinned by
  testdata/channel-golden.json, fixtures included, on both sides.
- turn/prepare, ninth piece: the turn's skills are picked in Go
  (internal/skills turn.go, electron/turn-skills.ts). With
  ALMA_GO_TURN_SKILLS_URL set (unless ALMA_NODE_TURN_SKILLS=1) Node POSTs
  the analysis picks, the explicit selection, the project allow list and
  its own enabled/held-back skill ids to /__alma_go/turn/skills; Go reads
  the skills (rescanning once when its list is not Node's), the thread's
  earlier autoSelectedSkills and its channel mapping, and answers the ids,
  the <available_skills> text and the required tools. Node keeps the tool
  activation. A remote workspace, metadata Node's for…of would throw on,
  a string allowed-tools and non-ASCII names under an allow list stay in
  Node. Contract TestTurnSkills runs in both modes.
- turn/prepare, tenth piece: the <project_card> block is rendered in Go
  (internal/workspaces turnproject.go over B48's parseCard/parseConfig;
  buildProjectContext in electron/projectCard.ts). With
  ALMA_GO_TURN_PROJECT_URL set (unless ALMA_NODE_TURN_PROJECT=1) Node POSTs
  {threadId} to /__alma_go/turn/project. A lone surrogate, a cut through a
  surrogate pair, a non-text column and a name that is not UTF-8 stay in
  Node. Contract TestTurnProject runs in both modes.
- turn/prepare, eleventh piece: the <referenced_objects> block is built in
  Go (internal/turnrefs over refs, threadshttp's ReadThread and the
  workspaces' effective pins; buildReferencedObjectsContext in
  electron/references/context.ts). With ALMA_GO_TURN_REFS_URL set (unless
  ALMA_NODE_TURN_REFS=1) Node POSTs {threadId, messages (text parts only)}
  to /__alma_go/turn/refs. Go resolves thread, message and snippet
  mentions and pins; other kinds, a thread whose read would migrate its
  active path, non-string text and a lone surrogate stay in Node.
  Contract TestTurnRefs runs in both modes.
- turn/prepare, twelfth piece: the turn's providerOptions, its reasoning
  effort and whether native context management is on are computed in Go
  (turns/provideropts.go; computeTurnProviderOptions in
  electron/turn-provider-options.ts, the "Build provider options based on
  provider type" block moved out of prepareTurnRequest verbatim). With
  ALMA_GO_TURN_PROVIDER_OPTIONS_URL set (unless
  ALMA_NODE_TURN_PROVIDER_OPTIONS=1) Node POSTs what the block read (provider
  row, plugin SDK type and Responses flag, capabilities, the requested /
  thread / project effort and the model's levels, the auto-compact settings,
  the image aspect ratio, the model's own providerOptions) to
  /__alma_go/turn/provider-options and prints the log lines Go returns. Go
  ports resolveReasoningEffort + snapReasoningLevel, the Gemini/Claude
  version parsing (the Claude minor's `(?!\d)` by hand), the Anthropic,
  Google, OpenRouter, DeepSeek, OpenAI, Copilot, plugin-compatible,
  custom-name, OpenCode Go and forced-Responses options, native context
  management and the user-options merge (nested, flat, fallback). A
  non-ASCII model id, user options that are a non-empty string or array or
  carry a top-level `__proto__`, a spread over a non-empty string and an
  availableModels Node's find would throw on stay in Node, as does a
  request with a non-finite number. Pinned by
  testdata/provider_options_golden.json (vitest records, Go replays byte
  for byte).
- turn/prepare, thirteenth piece: the turn's maxOutputTokens is computed in
  Go (turns/maxout.go; computeTurnMaxOutputTokens in
  electron/turn-max-output-tokens.ts, the "Set maxOutputTokens from model
  capabilities" block moved out of prepareTurnRequest verbatim, ported from
  Node at ce0e1167d). With ALMA_GO_TURN_MAX_OUTPUT_TOKENS_URL set (unless
  ALMA_NODE_TURN_MAX_OUTPUT_TOKENS=1) Node POSTs the model id, whether a
  database provider exists, its type, the effective SDK type, whether the
  user set a maxOutputTokens override and the merged capability value to
  /__alma_go/turn/max-output-tokens: explicit for anthropic and
  claude-subscription providers or with an override, never for Copilot GPT
  models. The capability lookup (getModelCapabilitiesWithOverrides) stays
  in Node and only its value crosses, so Go never disagrees with Node's
  in-memory models.dev cache. A capability that is null, a string or a
  non-finite number stays in Node (Go answers a fallback too). The call is
  made before generationRequestedAt, so it does not count toward TTFT.
  Pinned by contract TestTurnMaxOutputTokens
  (testdata/turn-max-output-tokens.golden.txt: anthropic, custom
  openai-chat / anthropic and openai legs with and without an override).
- turn/prepare, fourteenth piece: whether a turn runs Gemini's
  AttemptCompletion loop is decided in Go (turns/attemptcompletion.go;
  usesAttemptCompletion from completionRecovery.ts via
  electron/turn-attempt-completion.ts, ported from Node at ce0e1167d). With
  ALMA_GO_TURN_ATTEMPT_COMPLETION_URL set (unless
  ALMA_NODE_TURN_ATTEMPT_COMPLETION=1) Node POSTs the model id, provider
  type and image-output flag to /__alma_go/turn/attempt-completion: a
  "gemini" id in any case, without image output, on any provider but acp.
  A non-ASCII model id stays in Node (JS and Go lower-case some letters,
  e.g. U+0130, differently), as does an image-output flag that is not a
  boolean. Injecting the tool into selectedTools / initialActiveTools
  stays in prepareTurnRequest behind this answer: builtInTools.
  AttemptCompletion is a Node-memory tool object; the Go runner reads the
  decision back as prepared.isGeminiTextModel. Pinned by contract
  TestTurnAttemptCompletion (testdata/turn-attempt-completion.golden.txt:
  google, custom in both cases, openrouter, and a non-Gemini leg).
- turn/prepare, fifteenth piece: a Go-driven turn's prompt-cache markers
  are placed in Go (turns/promptcache.go: applyCaching and
  buildSystemWithCacheControl from server.ts, ported from Node at
  ce0e1167d; the provider-option table and merge already lived in
  stepmsgs.go for refreshCacheMarkers). Go puts ALMA_GO_TURN_PROMPT_CACHE=1
  in Node's env (unless ALMA_NODE_TURN_PROMPT_CACHE=1); a goDriven prepare
  then leaves modelMessages unmarked and systemWithCache empty and sends
  promptCacheInGo, and the runner marks the first two system and last two
  other messages (message level for anthropic/bedrock or string content,
  else the last part) and builds the system messages itself (split after
  the SYSTEM INFO line for anthropic/bedrock, blank parts dropped by JS
  trim). No bridge call: the turn's own data is all it needs. Kept in
  Node: a Google image-output turn (its thought signatures are injected
  after the markers, so the order matters), every Node-run turn, and a
  goDriven prepare Node ends up running (classifyPrepared adopts it, or a
  prepare error): streamTurn applies the deferred markers first
  (applyDeferredPromptCache). Pinned by contract TestTurnPromptCache
  (testdata/turn-prompt-cache.golden.txt: anthropic, custom openai-chat,
  custom anthropic and openrouter, second turn, every cache-key path).
- turn/prepare, sixteenth piece: the activity-recorder context
  (go-bridge(turnactivity), from Node ce0e1167d). POST
  /__alma_go/turn/activity (activity/turn.go, electron/turn-activity.ts)
  takes the last user message's content and answers the typed input (the
  last text part cut at the first `\n\n## ` / `\n\n---` line, trimmed),
  looksLikeGreeting, and for a greeting getRecentDigest (48h, 5 analyzed,
  900 chars, read from the shared SQLite file) plus the personalization
  hint; it also answers renderCapabilityHint, which the system prompt
  carries. Stays in Node: whether the store exists and the recorder is
  enabled (the caller's checks, as before), and the embedder's semantic
  path for a non-greeting (the embedder and its model are Node memory).
  Falls back to Node: text with a lone surrogate (never sent), text with ſ
  or K (RE2's (?i) folds them, a non-unicode JS /i does not), a slice
  that would cut a surrogate pair, any row the digest reads that the JS
  would throw on. ALMA_NODE_TURN_ACTIVITY=1 keeps it in Node. Contract:
  ct_turn_activity_test.go (three greetings, a question, a greeting with
  the recorder off; the digest + hint section of the user message and the
  capability section of the system prompt).
- turn/prepare, seventeenth piece: the history conversion
  (go-bridge(turnhistory), from Node 20dae1ea0). POST /__alma_go/turn/history
  (turns/history.go, electron/turn-history.ts) takes the turn's UI messages
  (after memory / compaction / plugin hooks), the selected tools whose
  toModelOutput is read.ts's (tagged NATIVE_TOOL 'Read'), the turn's
  visionInput and gallery_cache, and answers the model messages:
  normalizeMessagesForConversion (output limits, the PTC inner-call strip,
  duplicate toolCallIds, interrupted / permission-denied / approval tool
  states, blank text, hollow assistants), rehydrateToolImagesForModel,
  convertToModelMessages with Read's toModelOutput (corrupted payloads,
  the not-loaded notices) and withSanitizedModelMessages. Stays in Node,
  whoever converted: saving the user's files and the attachment notes
  (recordTurnAttachments, processFilePartsToText: DOCX via mammoth, PDFs,
  remote copies), the vision relay (preprocessImagesWithVisionModel needs a
  Node-resolved model's generateText and its LRU) and the image strip,
  which run on the converted list as before. Falls back to Node: a history
  with any other tool that has a toModelOutput (screenshot, browser,
  chromeRelay, MCP), a file URL `new URL()` would rewrite, a lone
  surrogate, an output_text part, a string tool input, a tool output past
  10M UTF-16 units, any value of a type read.ts or the normalizer would
  treat differently. ALMA_NODE_TURN_HISTORY=1 keeps it in Node. A
  Go-driven turn's model messages now cross the bridge as JSON
  (go-turn-bridge.ts toWire asJson): an undefined field in a tool output
  was sent to the provider as null, where Node's request left it out.
  Contract: ct_turn_history_test.go (an imported history with every case
  above on Anthropic, Anthropic with vision, and a no-vision chat
  provider; the provider request's history).
- turn/prepare, eighteenth piece: Gemini image models' thought signatures
  (go-bridge(turnthoughtsig), from Node 20dae1ea0). No bridge call: Go puts
  ALMA_GO_TURN_THOUGHT_SIGNATURES=1 in Node's env
  (turns.ThoughtSignaturesChildEnv), and a goDriven prepare for a google
  model with image output leaves injectThoughtSignaturesForGemini out and
  sends thoughtSignaturesInGo; the runner gives every text / image / file
  part of a user or assistant message with array content
  providerOptions.google.thoughtSignature (the dummy), unless it has a
  truthy one, after the prompt-cache markers as prepare did
  (turns/thoughtsig.go). The prompt-cache markers of such a turn now go to
  Go only together with the signatures (the order markers → signatures
  holds either way). A prepare Node ends up running (fallback) injects them
  at streamTurn's start, after applyDeferredPromptCache. Stays in Node: the
  other call site (convertChatCompletionMessages, the OpenAI-compatible
  /api/chat/completions path)
  and every non-goDriven prepare. ALMA_NODE_TURN_THOUGHT_SIGNATURES=1 keeps
  it in Node. Contract: ct_turn_thoughtsig_test.go (an imported history on
  a google image-output model and a text-only control; every content
  part's keys and signature).
- turn/prepare, nineteenth piece: a QuickChat turn's Hummingbird context
  (go-bridge(turnhummingbird), from Node 6d4b0f76e). POST
  /__alma_go/turn/hummingbird (turns/hummingbird.go,
  electron/turn-hummingbird.ts) answers the <hummingbird_context_guidance>
  section prepareTurnRequest appends to a QuickChat turn's system prompt
  and, given {frontApp, traversal}, renderHummingbirdContext's snippet
  (the <front-app> attributes, the <text-selection> cut at 1500 UTF-16
  units, the <context> dump), which prepareTurn prepends to the last user
  message. It runs for every QuickChat turn, Go-driven or not. Stays in
  Node: the quickChatInjectScreenContext setting, the pre-warm check, the
  macOS focused-window probe (its result is rendered through the same
  bridge), the permission ping to the QuickChat window. Falls back to
  Node: a captured value the JS would throw on (a truthy non-string name,
  title, URL, selection or dump), a selection the 1500 cut would split
  mid-pair, a lone surrogate anywhere in the context (never sent).
  ALMA_NODE_TURN_HUMMINGBIRD=1 keeps it in Node. Contract:
  ct_turn_hummingbird_test.go (a full context with every escape and the
  cut, a dump alone, a URL alone, nothing to render, a context the JS
  throws on, a turn not from QuickChat; the snippet and the guidance).
- turn/prepare, twentieth piece: a Go-driven turn's AI model instance
  (go-bridge(turnaimodel), from Node 760af9375). No bridge call: Go puts
  ALMA_GO_TURN_AI_MODEL=1 in Node's env (turns.AIModelChildEnv), and a
  goDriven prepare for a database provider of a type Go streams
  (GO_TURN_PROVIDER_TYPES) skips getAIModel and sends aiModelInGo. The
  runner already builds the model (t.r.Model); it now works out what
  prepare derived from Node's model, useWireSafeBinaryCompactionEstimate
  (!sendsNativeToolResultImages of the model's provider id, the ids checked
  per typed provider in aimodel_test.go), prints getAIModel's log lines,
  and sends wireSafe with every /turn/compact step request (Node's
  prepareStepCompaction uses it instead of the model). Node's model is
  built lazily where Node still needs one: the Task tool's model context
  (modelRegistry resolveModel/resolveCurrentModel, memoized so the
  parentModelContext.model identity checks hold), /turn/compact without
  wireSafe, and streamTurn's start when Node ends up streaming the prepare
  (adoption, a fallback). Stays in Node: every non-goDriven prepare, plugin
  and ACP providers, azure without a baseURL (getAIModel's throw is
  prepare's error), the hermes no-function-calling wrap (b3 blocks the Go
  stream, so Node adopts the turn and builds the model), and the summary
  model's getAIModel. ALMA_NODE_TURN_AI_MODEL=1 keeps it in Node.
  Contract: ct_turn_aimodel_test.go (an MCP tool returning a 48000-char
  base64 PDF at 140000 reported input tokens of a 200000 window: moonshot
  compacts mid-turn, anthropic does not; the [turnaimodel] line in go mode
  only).
- turn/prepare, twenty-first piece: a Go-driven turn's built-in tool
  definitions (go-bridge(turntools), from Node fdb8562c6). Go embeds a
  catalog of what toolSchemas sends for every builtInTools entry after
  normalizeToolSchemas, plus the hashline Edit (key EditHashline):
  internal/turntools/builtin_tools.json, recorded by
  electron/turn-tools.golden.test.ts (TURN_TOOLS_GOLDEN_UPDATE=1), which
  fails on any drift of Node's definitions. Go puts
  ALMA_GO_TURN_TOOLS_BUILTIN=<key>:<sha256/16 of the entry's compact
  JSON>,... in Node's env (turntools.BuiltinChildEnv); prepare's
  toolSchemas then sends `{name, builtin: key}` (native/mcp tags kept) for
  a tool that is the very builtInTools object (either Edit) and whose live
  definition hashes to the catalog's (once per tool object), and
  nodebridge.TurnPrepare fills it in. Anything else carries its own
  definition: plugin and MCP tools, run_script (its description lists the
  sibling tools), a replaced built-in, a definition that differs on this
  machine. Which tools a turn has and their order moved to Go in the
  twenty-second and twenty-third pieces. Still in Node: MCP tool schemas
  (Node builds them with jsonSchemaToZod, whose round trip back to JSON
  Schema is lossy, so Go cannot send the same declaration), plugin tools
  and their hooks (they live in the plugin host), and ACP turns (the agent
  brings its own tools). ALMA_NODE_TURN_TOOLS_BUILTIN=1 keeps it in Node.
  Contract: ct_turn_tools_builtin_test.go (every built-in asked for on
  anthropic, custom openai-chat and custom openai-chat with hashline Edit;
  each declaration's canonical JSON digest, in order).
- turn/prepare, twenty-second piece: a turn's tool keys and starting
  active set (go-bridge(turntools) op "keys", internal/turnkeys, from Node
  2af52b46c). After skills, Node POSTs /__alma_go/turn/tools with what
  only the turn knows (the analysis picks, the turn's tool-ToolSearch
  parts, the skills' required tools, the catalog's keys, the MCP state seq
  it read the analysis tools from); Go reads the thread's earlier
  autoSelectedTools (chat_messages by timestamp), enable_artifacts and
  metadata.headless itself, merges the picks (mergeAutoSelection), expands
  every MCP server named to all its tools, adds the artifact tools, the
  tools earlier ToolSearch steps found and the skills' tools, and builds
  buildInitialActiveTools (PTC from settings). Falls back to Node when Go
  does not own MCP or its seq moved, on a parts list that is not objects,
  and on any DB error. ACP turns stay in Node (turnToolKeys).
  ALMA_NODE_TURN_TOOLS_KEYS=1 keeps it in Node. Contract:
  ct_turn_tools_keys_test.go TestTurnToolsKeys (history picks with an MCP
  tool and a ToolSearch step in an artifact thread, an analysis MCP pick,
  failed analysis, explicit keys headless, an always-inject skill's
  allowed tools).
- turn/prepare, twenty-third piece: the turn's tool catalog, names and
  order (op "catalog"): built-ins (Edit as EditHashline when
  tools.hashlineEdit), the MCP tools of Go's initialized servers and the
  resource tools, the plugin tool names Node sends, run_script when PTC is
  on; then the project boundary (workspaces.ToolBoundary, with companions)
  and the sub-agents switch. Node fills the names with its tool objects
  (MCP schemas, plugin tools and run_script's closure stay Node's) and
  falls back to resolveAllAvailableTools when anything disagrees (a name
  it lacks, the Edit variant, the size, run_script). Go falls back on
  canonical-array-index names (JS orders them first) and a moved MCP seq.
  ALMA_NODE_TURN_TOOLS_CATALOG=1 keeps it in Node. Contract:
  TestTurnToolsCatalog (MCP, plugin, Task, AskUserQuestion; hashline with
  sub-agents off, a project boundary, PTC off).
- compact, first piece: a Go turn's mid-turn step answers `none` itself
  (turns/compact_gate.go) instead of POSTing /turn/compact on every step.
  With the previous step's usage known, prepareStepCompaction's first
  `none` is arithmetic: computeTotalContextTokens + the last step's tool
  results (estimateModelMessageTokens ported over the bridge JSON, binary
  placeholders and wire-safe images included) + 50 against the trigger, and
  isOverflow. Go decides only under 95% of the trigger, and only after a
  non-quiet Node call saw the same active tool set (so rememberFixedOverhead
  would change nothing). prepare sends compactOutputLimit (the output limit
  it resolved). Everything else (no usage, near the trigger, a compaction,
  values Node would coerce oddly) stays Node's. Kill switch
  ALMA_NODE_STEP_COMPACT_GATE=1. Contract: TestB6MidTurnCompactionLocalGate
  (step 2 answered in Go, step 3 compacts in Node); the estimator matches
  Node on every unit-test case (checked with tsx).
- Task subagents' file and web tools run in Go (turns/subagent.go): a Go
  subagent run takes nativeTools from Node (server.ts
  useGoSubagentNativeTools, the main turn's gating for executeAgent's
  workspace: local and absolute, no plugin tool hooks or personal-agent gate,
  Read not in hashline mode, WebFetch/WebSearch only headless) and runs
  Read, Write, Edit, Grep, Glob, WebFetch and WebSearch with native.go. The
  rest stay Node's (their bridges are the main turn's). A
  result Go cannot clean exactly goes to a new `tool-result` call
  (cleanToolResult + toModelOutput in executeAgent's context); rearview
  visits ride on the next tool call or the end event (visitRearviewForTools,
  agent:<taskId> key). Kill switch ALMA_NODE_SUBAGENT_NATIVE=1. Contract:
  TestCtSubagentNativeTools (same results and files both modes; with Node's
  tool calls sabotaged, only the missing-file Read reaches Node).
- Task subagents' Bash, BashOutput and KillShell run in Go too: the Bash
  config is the main turn's (goNativeBashConfig for executeAgent's thread);
  the gate (bashApprovalGate) and the output stream are `bash` calls on the
  run's channel, answered in executeAgent's context, so approvals and the
  streamed output land on the subagent's tool part as Node's do. A
  subagent's shells never resume the thread (bash.ts resumeThreadId); the
  ALMA_* environment is executeAgent's tool context (bashContext); the ops
  that outlive the run (done, consumed, pr, filter) go to the main bridge;
  'end' collects nothing (`alma send photo` parts wait on the parent's
  message). Same kill switches (ALMA_NODE_SUBAGENT_NATIVE=1,
  ALMA_GO_NATIVE_BASH=0). Contract: TestCtSubagentNativeTools' call_sn_bash.
- Task subagents' Skill runs in Go too (native_skill.go with the main
  turn's goNativeSkillsConfig for executeAgent's thread, so the project
  boundary is the same). Contract: TestCtSubagentNativeTools' call_sn_skill
  and call_sn_skill_missing.
- Task records are written by Go: tasks.json (the last 7 days,
  JSON.stringify(recent, null, 2) from the mirror's copy) and the
  logs/<id>.jsonl appends (internal/tasks/store.go). Go sets
  ALMA_GO_TASKS_STORE=1; Node's taskManager keeps its in-memory map and
  sends `persist` and `logs` with its mirror pushes (setTaskPersistence).
  A push Go fails to write (500, or the post throws) is written by Node,
  and Node writes locally from then on. Kill switch:
  ALMA_NODE_TASK_STORE=1. Contract: TestCtTaskStore (sabotaged store ⇒
  red in go mode).
- A Task subagent's system prompt is built by Go
  (internal/subagentprompt): the type's prompt (subagent_prompts.json,
  generated from agentExecutor.ts by scripts/gen-subagent-prompts.sh,
  TestPromptsMatchTS), the <environment> note, the managed agent profile
  and catalog (settings.SubagentManagedPrompts, fixtures from
  src/lib/managedAgents.ts) and <available_skills> (skills
  SubagentContext, checked id-for-id against Node's offerSplit()). Node
  sends the inputs as systemPromptInput and still sends its own string;
  Go uses Node's for Windows, an empty, remote or doubly registered
  workspace, an unknown type, a skills cache that differs, a non-string
  executionMode or a non-ASCII unknown delegation target. Kill switch:
  ALMA_NODE_SUBAGENT_PROMPT=1. Contract: TestCtSubagentSystemPrompt
  (sabotaged prompt ⇒ red in go mode).
- A Go turn runs the Task tool on its native dispatcher
  (turns/native_task.go). Go builds the task record as createTask does
  (randomUUID, its key order, undefined keys left out) or resumes one from
  its mirror copy as resumeTask does; it writes registerTaskCrewContext's
  agent_missions/agent_runs/agent_handoffs rows itself (internal/agentcrew:
  the summaries, the handoff packet, the mission's FK check Node's
  connection enforces, the resume path that reuses the run), applies
  updateTaskMetadata, and answers with task.ts's keys and texts. Node keeps
  two ops at /__alma_go/turn/task (go-task-bridge.ts), run in the turn's
  tool context: `begin` (the sub-agents switch, getSubagentExecutionInfo,
  the boundary thread, the parent task, the workspace, and, while Go has
  no resolver, the input resolution with task.ts's errors) and `run` (the
  record goes into taskManager's map with adoptTaskFields, then
  executeAgentWithCurrentModel or the background one runs the subagent:
  progress on the parent's tool part, traces and status stay Node's).
  Runner.TaskResolve is the hook for taskresolve; nil means Node resolves.
  Node keeps a call with handoff.harness, a resume id Go's copy does not
  hold, a summary that cuts a surrogate pair, a non-boolean
  run_in_background, Windows, and anything before begin answers. Needs the
  task mirror and ALMA_GO_TASKS_STORE. Kill switch: ALMA_NODE_TASK=1.
  Contract: TestCtTaskNative (pinned, inherited, managed "developer",
  background + TaskOutput; answer keys and texts, tasks.json record and
  key order, crew rows; sabotaged message ⇒ red in go mode).
- A Go turn decides each step's compaction itself (turns/compaction.go,
  compact_gate.go decideFull): prepare sends compactOverhead (the system
  prompt's estimate, the overhead it remembered, and each selectedTools
  entry's `"name":<JSON>` length and CJK count), so Go prices
  prepareStepCompaction's fixed overhead for any active tool set, runs the
  usage-anchored or heuristic estimate against the trigger with no margin,
  checks isOverflow and logs the "previous request measured" line. Node is
  asked only when the step compacts (quiet, with the messages) or when the
  overhead it remembered moved (quiet + rememberOverhead, so the gauge and
  manual compaction read the same fixedOverheadTokens). A need-messages
  answer still gets the messages; no compactOverhead falls back to the
  local gate above. Kill switch: ALMA_NODE_COMPACT=1 (or
  ALMA_NODE_STEP_COMPACT_GATE=1). Contract: TestB6MidTurnCompaction,
  TestB6MidTurnCompactionLocalGate (decision sabotaged ⇒ red in go mode).
- The summariser request text is in Go (internal/compaction):
  compaction_prompts.json holds COMPACTION_SYSTEM_PROMPT,
  COMPACTION_UPDATE_SYSTEM_PROMPT, buildSummarizationRequest's two prompts
  and generateSummaryText's output-limit retry, generated from
  context-compactor.ts by scripts/gen-compaction-prompts.sh (--check) and
  checked against the source by TestPromptsMatchTS; SummarizationRequest,
  RetryRequest, ClipForSummary (UTF-16, a cut inside a surrogate pair is
  not reproducible) and ExtractSummaryBody (ASCII-only /i, JS trim and /m)
  are the ports.
- A Go turn makes its mid-turn compaction's summary call itself
  (turns/compaction_summary.go): prepare sends compactSummaryInGo when
  the summary model is the turn's own DB-provider model (no ACP, no
  plugin); /turn/compact then carries goSummary, Node parks
  compactModelMessages at the call (the `summarize` hook) and answers
  `summarize` with the formatted transcript and the previous summary; Go
  builds compaction.SummarizationRequest, streams it on the turn's
  provider stack (generateSummaryText with its output-limit retry,
  x-alma-timeout-ms 300000 / retry 0, which LLMFetch now honours and
  strips; withUsageTracking's 'tool' row) and a second /turn/compact
  hands Node the text, the error (Node's deterministic fallback) or
  node:true (a shape Go cannot clip as JS does, e.g. a cut surrogate:
  Node makes the call). Node still formats the transcript and applies the
  result. Kill switch: ALMA_NODE_COMPACT_SUMMARY=1 (or ALMA_NODE_COMPACT=1).
  Contract: TestC3MidTurnSummaryRequest (both summariser requests and
  their retry, hint headers, usage rows; sabotaged retry prompt ⇒ red in
  go mode).
- A Task call's inputs are resolved by Go (internal/taskresolve, POST
  /__alma_go/task/resolve from tools/taskResolve.ts): sub-agents switched
  on, the managed agent behind agent_id (settings.ResolveManagedAgent,
  fixtures from electron/tools/managedAgents.ts), the project boundary
  (workspaces.AgentBoundary), the effective type and model
  (resolveTaskModel) and whether an explicit model exists
  (parseModelString + getAIModelByProviderId: missing or disabled
  provider, azure without a base URL). Go answers the exact error text
  Node throws; Node resolves on a fallback: plugin providers, provider
  types whose model creation awaits the network or can throw (copilot,
  aihubmix, deepseek, opencode-go, acp, unknown), custom providers with
  headers or a per-model body, non-string values, a non-ASCII agent id
  with no exact match, lone surrogates. A Go turn's native Task uses the
  same resolver (Runner.TaskResolve, with the boundary thread from
  `begin`); `begin` still resolves an argument Go reads differently (a
  non-string agent_id/subagent_type/model, or U+FFFD from a lone
  surrogate), and a resolver fallback hands the whole call to Node. Kill
  switch: ALMA_NODE_TASK_RESOLVE=1 (both paths). Contract:
  TestCtTaskResolve (sabotaged error text ⇒ red in go mode).
- The tool-approval dispatcher moved to Go (internal/toolapproval, group
  tool-approvals): the pending cards, their timeouts (timeoutMs, 10 min
  default), the allow_always grants (bash command/all, acp tool/all, ptc
  all, per thread or global), the headless policy (ALMA_TOOL_APPROVAL
  read per call), the global/subagent/channel-source/channel-mapping/cron
  skips (app_settings, channel_mappings, chat_threads read from the DB),
  GET/POST /api/handoff/tool-approvals, WS /ws/handoff/tool-approvals and
  the relay tunnel's in-process path. Node's requestToolApproval asks
  through ALMA_GO_TOOL_APPROVAL_URL (POST /__alma_go/tool-approvals-node,
  held open with keepalive spaces; the abort signal cancels the card, an
  already-fired one is sent as aborted:true). Go's ACP agents ask in
  process with the session's context. bashApprovalGate now takes the
  turn's abort signal (bash.ts execute, go-turn-bridge's gate op), so a
  Stop takes a waiting Bash card down in both modes. A Go turn's Bash part
  no longer stores approvalDecision.reason: null (toWire turned the
  undefined reason into null; the decision is kept as JSON keeps it).
  approvalWithoutAsking is Go's too in Go mode (op peek, Node's
  decideWithoutAsking): the Bash gate skips the analyzer only when Go says
  nobody would be asked, so a grant Go holds also saves the model call.
  Kill switch: ALMA_NODE_TOOL_APPROVAL=1. Contract: ct_tool_approval_test.go
  (CT_TOOL_APPROVAL=ask; approve, deny, allow_always, abort), listed in
  ROUTES.md for the handoff routes.
- A Go turn applies its mid-turn compaction itself
  (turns/compaction_apply.go, turns/compaction_format.go,
  compaction/archive.go): when Go makes the summary call (C3) and prepare
  sends compactionArchive {root, enabled}, the step is compactModelMessages
  ported — the budget-aware split (keepRecentMessages turns, then a split
  inside the turn), the latest user objective, the archive file
  (renderModelArchive, the 0001-<stamp>.md sequence, the pointer block
  carried by each summary), the transcript (formatModelMessagesForSummary
  with its input cap), the previous summary reused or updated, the
  deterministic fallback on a summary error, the summary + continuation
  messages and the tool-result image fit; then the
  context_compaction_started / context_compacted / context_usage_update
  broadcasts through Node's channel, the turn state (lastCompactionStep,
  liveCompaction) and the UI ids to persist (the UI estimator's
  budget-aware keep index). A Fence, then one /turn/compact `apply` call:
  Node invalidates the stale thinking signatures and, unless the
  compaction is live-only (a split inside the turn, an already rewritten
  model list, or the whole history compacted: liveCompaction, persisted
  at turn end as before), runs persistCompactionResult with Go's ids and
  counts (rows, indicator, message_updated/message_added), so the rows
  are Node's own.
  Go defers the whole step to Node (Node's prepareStepCompaction, as
  before) on anything it cannot reproduce: a non-ASCII role or a cut
  inside a surrogate pair, an archive root it was not given, a
  non-number keepRecentMessages, a CR/U+2028 in a pointer block.
  Kill switch: ALMA_NODE_COMPACT_APPLY=1 (or ALMA_NODE_COMPACT=1).
  Contract: TestC4MidTurnCompactionApply (two compactions in one turn —
  persisted at step 1, live-only at step 3 and persisted at turn end —
  and a failed summary's fallback; broadcasts, rows, the next requests and
  the archives against c4-apply.golden.txt; sabotaged summary text ⇒ red
  in go mode).
- Done (bash gate): a Go main turn's native Bash gate runs in Go
  (turns/bash_gate.go): bashApprovalGate and the rest of
  analyzeBashCommand — the dangerous-command verdict, the AI analysis on
  the tool model through Runner.ToolText (the exact prompt, 10s timeout,
  the reply's parse rules), the card through Runner.Approvals, the
  denial texts and the persisted decision. The part updates and the
  denial's stderr go out through Node's new bash op "part", so they keep
  the tool context's delta sequence. Node sends nativeTools.bashGate when
  Go holds the approvals; Node's gate still runs for subagents, a tool
  model Go cannot build (ErrToolTextNode), a non-string model, odd
  settings.general.language values and commands with U+0130. Kill switch:
  ALMA_NODE_BASH_GATE=1. Unit: bash_gate_test.go (the prompt against
  bash-analyzer.ts); contract: ct_bash_gate_test.go (the mock LLM as the
  tool model, CT_TOOL_APPROVAL=ask).
- A Go turn's Task runs its subagent in Go for the built-in lanes
  (turns/task_run.go: general-purpose, statusline-setup, Explore, Plan,
  alma-guide, alma-operator, a coder). Node's `run-setup`
  (go-task-run.ts, via /__alma_go/turn/task) does executeAgent's reads on
  the record without writing: the current model (none ⇒ Go writes
  executeAgentWithCurrentModel's failure), the prompt and skills, the
  preferred model, the tools, vision, stateless/reasoning options, the
  tier header, the compaction step, as a SubagentRequest. Go then runs
  runSubagent in this process and owns the bookkeeping: the crew run and
  handoff status (agentcrew.UpdateRunByTask = updateAgentRun), the
  record's running status and result (success text, the empty-result
  explanation, describeFailure's message with the cause chain, failure
  {name, stack, lastToolCall, toolCallCount}), the tool log lines and the
  answer. Node keeps what lives in its contexts, through
  /__alma_go/turn/task-run (record/call/event/finish, in the async
  context run-setup captured): adoptTaskFields + the change broadcast,
  the deferred model notes, rearview, tracing, the progress events on the
  parent's tool part, usage, the plugin hook, the completion listeners,
  runningAgents for a background run (whose Go context outlives the turn;
  the turn's abort cancels it through cancelGoSubagentRun). A coder
  without a model follows Settings' coding agent (chat.coderAgentProviderId):
  run-setup resolves executeAgent's strategy and answers the built-in one's
  request, its fallback warning ("⚠️ Configured …") the first note, as
  executeAgent appends it right after rearview.begin. Node's `run` keeps
  the Claude Code lane (acpx / the claude CLI as a subprocess: its own
  stdout parsing, task log and crash retries, no Go counterpart — B102's
  agents are ACP sessions, not this driver), the ACP-provider lane (a
  `subagent:<id>` session in Node's acpSessionManager with its update
  handler; B102 leaves subagent sessions in Node, and the contract suite
  has no fake ACP agent to hold both modes to), harness (missionHarness:
  an in-process planner/worker/grader loop over nested Node agent runs,
  the mission rows and isHarnessRunning/cancelMissionHarness's map — a
  port is a rewrite of that orchestrator, not a lane of this loop), plugin
  providers, a model Go cannot build, no function calling, provider
  tools, a crew summary that cuts a surrogate pair (Node syncs it). Kill
  switch: ALMA_NODE_TASK_RUN=1. Contract: TestCtTaskRun (a Read tool
  call, a 400 failure, a background run; answer, tasks.json result and
  log, crew rows; sabotaged log line ⇒ red in go mode);
  TestCtTaskRunCoder (`__builtin__` and an unknown provider's warning;
  a sabotaged warning in run-setup ⇒ red in go mode, green in node).
- A Go turn's turn-start auto-compaction (prepareTurnRequest's
  compactContext) runs in Go (turns/compaction_ui.go,
  turns/compaction_turnstart.go, threads/compactturnstart.go): Node keeps
  the decision (usage anchor, thrash state, churn guard), the
  started/compacted broadcasts, persistCompactionResult and the thinking
  ledger; when the summary model is a DB provider Go builds
  (goModelAdmission, the subagent's rule) it sends compact_turnstart on the
  bridge socket with the UI messages, system prompt, target, keep and
  archive root. Go plans first (ack accepted, no side effect yet; a refusal,
  no ack in 10 s or a closed socket is Node's own compactContext), then runs
  compactContext ported — fold-everything, the turn split, the
  within-turn part split (partialCompactions), the reused/updated previous
  summary, summarizeWithOneRetry, the UI archive (compaction.RenderArchive
  now reads UI messages too), the failure result — and, when the summary
  saved nothing, fallbackCompaction(…, 1); the answer is by index (head,
  turnUser, split, from) so Node rebuilds compactedMessages from its own
  objects. Kill switch: ALMA_NODE_COMPACT_TURNSTART=1 (or
  ALMA_NODE_COMPACT=1), on both sides. Unit: TestUICompactionMatchesNode
  replays testdata/c5_ui_fixture.json (Node's own results and summariser
  calls, generated by c5_ui_fixture.gen.ts; a +1 token sabotage is red).
  Contract: TestC5TurnStartCompaction (a summary, a failed summary, an
  ineffective summary and its emergency truncation; broadcasts, rows,
  summariser transcripts, the next request and the archives against
  c5-turnstart.golden.txt; sabotaged notice text ⇒ red in go mode).
  persistCompactionResult's planning and broadcasts stay Node's (they go
  through enrichMessageForBroadcast and toLocaleString); its writes now
  commit in one Go transaction (the compactpersist entry below).
- The manual compact route's compactContext (POST
  /api/threads/:id/compact) runs in Go (turns/compaction_manual.go): Node
  keeps the route — the effective messages, the summary model choice, the
  window, fixed overhead and wire ratio, keepRecentMessages, the
  started/compacted/usage broadcasts, the wire-scale counts,
  persistCompactionResult and the JSON answer — and, when the summary model
  is a DB provider Go builds (goModelAdmission; any other model since
  the C9 callback entry below), POSTs the call to
  /__alma_go/compact/manual (ALMA_GO_COMPACT_URL, set only when Go streams
  the turns; X-Alma-Go-Secret). Go answers {"node":true} at once when it
  cannot reproduce it (Node runs its own compactContext), else keepalive
  spaces and {"result":UICompactResult}, the same by-index answer as the
  turn-start frame (no emergency fallback: the manual route has none). Kill
  switch: ALMA_NODE_COMPACT_MANUAL=1 (or ALMA_NODE_COMPACT=1), on both
  sides. Unit: compaction_manual_test.go (refusals, kill switch, child
  env). Contract: TestC6ManualCompaction (a summary, a split inside an
  agentic turn's assistant row, a failed summary; answers, broadcasts,
  rows, summariser transcripts, the next request and the archives against
  c6-manual.golden.txt; sabotaged summary text ⇒ red in go mode).
  Its agentic turn streams one word per chunk (~20k chunks a step).
- prepareTurnRequest's turn-start compaction decision is made in Go
  (turns/compact_decide.go; Node side electron/turn-compact-decide.ts,
  ported from Node at 8485775d2): the last measured usage on the current
  context (the latest indicator and its liveTurnMessageId; compacted rows
  skipped), the after-summary check, the usage anchor in the request and
  the wire/estimate ratio it measures, the anti-thrash phases, the
  heuristic shouldCompact when nothing was measured, and the churn guard
  (budget-aware keep index, within-turn part split). Node extracts the
  active-path rows (ids, role, the four metadata fields the decision
  reads), the request's UI messages and its numbers, and POSTs them to
  /__alma_go/turn/compact-decide (ALMA_GO_TURN_COMPACT_DECIDE_URL); Go
  answers {shouldCompact, wireRatio, rememberWireRatio, thrash: keep |
  suspended | delete, logs} and Node applies the state (rememberWireRatio,
  compactionThrashState) and prints the [AutoCompact] lines in order. The
  state itself stays Node's (it is in-memory, per Node process, and the
  manual route and turn end read it). Fallback to Node: a lone surrogate,
  a non-number usage/threshold/window/keep, a non-object message or row
  metadata, an unknown thrash phase, no window. Note: nothing sets the
  'verify' phase any more (Node's own code at 8485775d2), so the anti-thrash
  path only runs from the fixture. Kill switch: ALMA_NODE_COMPACT_DECIDE=1
  (or ALMA_NODE_COMPACT=1). Unit: TestCompactDecideMatchesNode replays
  testdata/compact_decide_fixture.json (Node's decisions on 27 scenarios,
  generated by compact_decide_fixture.gen.ts; JSON byte-equal),
  TestCompactDecideFallsBack, TestCompactDecideChildEnv. Contract:
  TestC7TurnStartCompactDecide (below, over and compacting, churn guard,
  after a manual compact, no measured usage; broadcasts, rows and the
  [AutoCompact] lines against c7-decide.golden.txt, run-varying estimates
  masked; the log proves Go decided each send in go mode and none with
  the kill switch).
- A compaction's writes commit in ONE SQLite transaction in Go
  (threadshttp/compactpersist.go; Node side electron/compact-persist.ts and
  server.ts persistCompactionWrites, ported from Node at 8485775d2, no
  drift to origin/main): persistCompactionResult's updateMessageMetadata
  merges ({...metadata, ...patch}, usage cloned) of the rows
  planCompactionMarks marks (isCompacted / compactedPartsBefore) and the
  indicator's addMessage (msgtree.InsertTx: insert, chronology,
  updated_at, activePath append). Before, Node wrote each mark and the
  indicator as separate statements, so a thread switch between them saw
  rows marked compacted with no summary on the path (CLAUDE.md rule 9).
  Node POSTs {threadId, marks, indicator row built as goRowInsert} to
  /__alma_go/compact/persist (ALMA_GO_COMPACT_PERSIST_URL); Go answers
  {result:{timeClues}} after the commit and Node runs the post-commit
  work it always ran (indexMessageTimeClues for the user rows,
  indexInsertedMessage for the indicator) and then every broadcast, read
  from the committed rows, so the message_updated / message_added frames
  are byte-identical; they now go out after the indicator is written
  rather than before (no frame changes, only the moment). Every caller
  (manual compact, turn-start, prepareStep, the step-compaction apply the
  Go turn bridge calls, the generate path) awaits it. Fallback to Node
  (nothing written in Go): a lone surrogate in the body or in a marked
  row, a patch carrying usage, metadata or usage that is not an object
  (the spreads read a string or array differently), an indicator row that
  already exists, the indicator on another thread, any failed write.
  Stays in Node: persistLiveCompactionAtTurnEnd, and the in-memory
  compaction state. persistLiveCompactionAtTurnEnd cannot move exactly:
  it runs inside the synchronous finalizeTurn, between the bubble's final
  message_updated and generation_completed, and the next send's
  compaction decision must find its indicator. A Go write is an HTTP
  round trip, so it either lands after generation_completed (frame order
  changes, and a quick next send decides on rows without the indicator)
  or finalizeTurn turns async and every turn end waits on the bridge (the
  Go turn bridge's finalize hook and the retry loop are synchronous
  around it). What it lacked was rule 9: it wrote each mark, the bubble's
  compactedPartsBefore and the indicator one statement at a time, so the
  Go server's own connection could read this turn's rows compacted with
  no summary on the path. Its writes now run in one IMMEDIATE SQLite
  transaction in Node (databaseService.writeTransaction; addMessage's own
  transaction nests as a savepoint): same rows, same frames, same order.
  Covered by TestC4MidTurnCompactionApply (thread A's second, live-only
  compaction is persisted at turn end; its rows and frames are in
  c4-apply.golden.txt); sabotage: throwing after the writes ⇒ C4 red
  (rolled back, nothing half written). Kill switch:
  ALMA_NODE_COMPACT_PERSIST=1 (or ALMA_NODE_COMPACT=1). Unit:
  TestCompactPersist (every fallback writes nothing; the merges, the
  indicator and the path commit together), TestCompactPersistChildEnv.
  Contract: TestC8CompactionPersist (a manual compaction of four turns;
  the marked rows' and indicator's frames byte for byte and the thread
  after it against c8-persist.golden.txt, recorded in node mode; the log
  proves Go wrote it once in go mode and never with the kill switch;
  sabotage: dropping the patch merge ⇒ red in go mode, the marked frames
  gone). C3–C7 and B6 stay green in node, go, go-proxy and kill-switch
  modes.
- A compaction whose summary model only Node builds — a plugin provider's,
  an ACP provider's, any DB provider goModelAdmission refuses (custom
  headers Go cannot send, a proxy port, a provider type Go lacks) — still
  runs in Go at turn start (C5) and in the manual route (C6); Node keeps
  only the model call (turns/compaction_turnstart.go planCompactInput,
  nodebridge/compactsummary.go; Node side server.ts goSummarySpec and
  /__alma_go/compact/summarize, ported from Node at 8485775d2). Node lends
  Go the model object it already built (the plugin model, or the DB/ACP
  model wrapped in withUsageTracking) under an id for the length of the
  compaction and sends summary {providerId, modelId, node: id} instead of
  the provider config; Go runs the selection, prompt, archive, retry and
  result, and for each summariser call POSTs {id, instructions, prompt};
  Node answers {text} from context-compactor's generateSummaryText (its
  own finishReason 'length' retry included) or {error: {isError, message,
  string}} — the thrown value, read as compactContext reads it: an
  Error's message as it is ("" included), anything else "Unknown error
  during compaction", and the first-failure log line String(value).
  Fallback to Node: no callback wired, the kill switch, an input with
  neither a provider nor a Node id. Not exact (documented, not handled):
  a lone surrogate in the plugin model's reply text comes back as U+FFFD
  (Go's JSON decoding), and a bridge transport failure (Node gone
  mid-call) fails the compaction with Go's error text where Node would
  not have been asked at all. The mid-turn compaction (C3) is unchanged:
  for a summary model other than the turn's own DB model it stays wholly
  in Node (Node formats and applies it there anyway). Kill switch:
  ALMA_NODE_COMPACT_CALLBACK=1 (or ALMA_NODE_COMPACT=1). Unit:
  TestC9PlanViaNode (the call carries Node's id, instructions and prompt;
  one retry; the error mapping), TestC9PlanViaNodeRefuses,
  TestCompactSummarize. Contract: TestC9CompactionSummaryCallback (a
  plugin provider as the compaction model: a turn-start summary, a failed
  one, a manual one; every summary request goes through the plugin's own
  fetch; broadcasts, rows, summariser transcripts and the next requests
  against c9-callback.golden.txt, recorded in node mode; the log proves
  Go ran each compaction in go mode and none in go-proxy or with the
  kill switch; sabotage: a changed prompt ⇒ red in go mode). C3–C8 and B6
  stay green in node, go, go-proxy and kill-switch modes.
- Long streamed replies: a Go turn's per-chunk work no longer grows with
  the reply. Every UI snapshot was marshaled whole (even when the 1 s row
  throttle only queued it) and the delta tracker re-counted every text
  part's UTF-16 length, so a reply streamed one word a chunk went
  quadratic: four ~20k-chunk steps spun the CPU past 60 s and the turn
  never reached its fifth request. The throttle now queues the snapshot
  and marshals it when it writes; the tracker counts only the appended
  tail; the UI state and the step content grow their text in a
  strings.Builder (ai/text_grow.go: a Go concat copies the whole text, a
  JS one is a rope). Rows and deltas are unchanged. Unit:
  TestRunLongOneWordStreamFinishes (four 21k-chunk tool steps under 20 s:
  about 2 s on mac2 and 7 s on WSL fixed; over 60 s unfixed; 20 s on mac2
  with only the marshal fix) and TestTextGrowerKeepsSnapshots. The
  subagent tracker (subagent.go) still re-counts its text each chunk.
- Next: Task for harness and ACP/Claude Code lanes stays Node's.
  Tool approvals: a subagent's Bash gate is still Node's;
  Node tools and ptc ask Go over the bridge; there is no approval push to
  the phone yet.
- Thread titles: a thread's auto title (scheduleThreadTitleGeneration) and
  POST /api/threads/:id/regenerate-title run in Go
  (internal/threadshttp/title.go, electron/go-title.ts). With
  ALMA_GO_TITLE_URL set (threads-title group on, unless ALMA_NODE_TITLE=1)
  Node, once its own in-flight set is clear, POSTs the thread and its
  messages to /__alma_go/title/schedule; Go keeps the in-flight set, the
  two-attempt cap and the late fallback requests, asks the tool model
  (x-session-id, the same instructions plus the user's titleInstructions),
  writes the title only while it is still the one it started from, and
  broadcasts title_generating / title_generated as Node does; when no title
  comes back it writes Node's 48-unit fallback while the title is still
  'New Chat'. Inputs Go would read differently (lone surrogates, a cut
  inside a surrogate pair, malformed parts, a non-ASCII thread id, a
  plugin provider) come back as `fallback` or defer the route to Node.
  Known gaps: a toolgen ErrNode mid-call ends as a failed call (fallback
  title), not a hand-off; Go's and Node's in-flight sets are separate (Node
  checks its own first); a lost answer after Go accepted may run twice.
  Contract: ct_title_go_test.go (auto title, fallback title, regenerate:
  success, rename meanwhile, 502, 404, 400; sabotaged prompt, fallback cut
  and 502 text ⇒ red in go mode; green with ALMA_NODE_TITLE=1).
- Workspace favicon: GET /api/workspaces/:id/favicon is Go's
  (internal/workspaces/favicon.go): the same candidate files, then the icon
  index.html or a root route links. Node's case-insensitive regexes fold
  ASCII only (Go matches an ASCII-lowered copy, not (?i), which would fold
  U+017F and U+212A); LINK's lookaheads are spelled out (the last href=
  before the tag's first '>' wins, and its value may run past it); \s and
  trim are JS's Unicode sets. A relative workspace path and a source file
  that is not valid UTF-8 defer to Node, as do backslashes, colons and a
  leading '/' in a Windows href. Contract: ct_favicon_test.go (21 layouts;
  first-href and candidate-order sabotage ⇒ red in go mode).
- Streamed rows: a Go turn's /turn/row `stream` writes are Go's
  (internal/turns/streamrow.go; ALMA_NODE_TURN_ROW=1 keeps them in Node).
  Node's op for an existing row was UPDATE message = JSON.stringify(msg)
  plus syncGalleryImagesForMessage's DELETE, with no FTS (skipFtsIndex), no
  metadata and no broadcast. Go asks Node's new `touch` op for the abort
  gate and injected parts, then runs the UPDATE (jsjson.Normalize, so the
  bytes are JSON.stringify's) and the DELETE in one transaction, guarded by
  metadata.stopped: when the row is missing or a stop already settled it,
  nothing is written and Node's stream op decides as before. Order is
  unchanged: stream writes and the stopped write stay serialized by rowMu
  and stopTimer; `first`, `stopped`, `read` and `reindex` (and FTS) stay
  Node's. Node keeps a snapshot that needs its storage transforms: a file
  part (persistUIMessageImages), a tool output with image_base64 or
  image_cache_file (externalizeToolImages), a tool-* output over 50,000
  bytes (truncateFieldForStorage; computer-use excepted), a -0, and the
  reasoningEnded write. Contract: ct_turn_row_go_test.go (raw stored row
  while the reply is held, every row/state frame byte for byte, gallery
  rows, FTS; node / go / go-proxy and go with the kill switch green;
  Go writing without jsjson.Normalize ⇒ red in go mode).
- First row: Node's `first` row carries the first text chunk, because
  readUIMessageStream queues its one live message object and the delta from
  the same provider read has reached it by the time the loop reads the
  text-start snapshot. Go's reader yields clones, so the runner holds a
  first row whose last part is an empty streaming text/reasoning part
  (firstRowWaits) for the next snapshot; a stream that ends while one waits
  writes it after the loop (Node had written it at the text-start). Tool
  input is not coalesced in Node (parsePartialJson is awaited), so tool
  first rows are unchanged; ACP turns are unchanged. Gap left: when
  text-start and the first delta come in separate provider reads, Node shows
  the empty row earlier than Go does. message_added and the FTS row now
  match (ct_turn_row_go_test.go unmasked; no deferral ⇒ red in go mode).
- #7 proxy port: a manual http/https proxy whose port is not an integer
  (normalizeProxySettings keeps 8080.5) no longer keeps a turn in Node.
  undici's ProxyAgent cannot parse http://host:8080.5, so Node's
  networkFetch throws TypeError "Invalid URL" (ERR_INVALID_URL) before any
  request and the AI SDK passes it through; Go's LLMFetch returns the same
  error (providers.errInvalidProxyURL) for a non-loopback target, where it
  used to go direct, and toTurnError carries its `code`. A loopback provider
  takes no proxy in either. A socks5 proxy fails later, in net.connect inside
  undici's retries, so it stays in Node (`b5:proxy-port`), as does every
  such turn with ALMA_NODE_PROXY_PORT=1; plugin turns keep the old check.
  Tests: providers TestLLMFetchInvalidProxyPort; go-turn-bridge.test.ts
  (which types block, the kill switch, the deserialized error reads like
  `new URL('http://127.0.0.1:8080.5')`'s); contract TestB5ProxyPortTurn
  (http, https, loopback; node golden, go and kill-switch green; dropping
  the code ⇒ red in go mode).

- Turn finish, part 1 (usage record): a Go turn's usage_records row is Go's
  (internal/turns/usagerecord.go; ALMA_NODE_USAGE_RECORD=1 keeps it in
  Node). finalizeTurn's deferred saveUsageRecord ran when postGenMetadata.usage
  was written (totalUsage there plus a count, a cache-write count or a
  first-token/last-stream time); Go sends outcome.usageRecordByGo, Node
  skips the save, and Go writes the same row once /turn/finish answers
  without `aborted` (finalize ran): id usage_<row>, model/provider from
  prepare's ids, the date and timestamp from the assistant row's timestamp
  (now when it is gone), counts ?? 0, totalTokens ?? in + out, and an upsert
  of the counts. Contract: ct_turn_usage_go_test.go (text turn, two-step
  tool turn, stopped turn with no row; node / go / go-proxy and the kill
  switch). Still Node's in finalizeTurn: the stuck-part fix and metadata
  write (message_updated), live compaction, generation_completed,
  notifications, archive, plugin didReceive, context usage, memories,
  suggestions, end resources, skill extraction, title scheduling, and the
  turn-end gate in applyThreadSyncSideEffects (its recipes, crystal and
  brief run in Go, its goal in Node; see part 6).
- #7 custom provider without a baseURL (`b5:custom-no-base-url` is gone;
  ALMA_NODE_CUSTOM_NO_BASE_URL=1 keeps it in Node). openai-chat: the SDK's
  url() is new URL("undefined/chat/completions"), TypeError "Invalid URL"
  (ERR_INVALID_URL) before any fetch; Go's openai-chat fetch returns
  providers.ErrInvalidURL. anthropic and openai-responses ask the SDK's
  default host (api.anthropic.com / api.openai.com), as Go already did.
  Proxy tunnel parity found on the way: an http proxy that answers CONNECT
  with non-200 makes undici's ProxyAgent abort, so Node's error is
  "Cannot connect to API: Request was cancelled." (code "0", retryable,
  retried); Go's LLMFetch now maps proxyTunnelError to the same
  requestCancelledError (it was "Proxy response (403) !== 200 ..."). Tests:
  turns TestDBModelCustomNoBaseURL; go-turn-bridge.test.ts; contract
  TestB5NoBaseURLTurn (fake proxy refuses the CONNECTs; node golden, go and
  kill switch green; dropping the base=="" override or the
  requestCancelledError mapping ⇒ red in go mode).
- #7 custom headers (`b5:custom-headers-shape` narrowed;
  ALMA_NODE_CUSTOM_HEADERS=1 keeps every non-plain shape in Node).
  turns.sdkHeaders is provider-utils 5.0.10 withUserAgentSuffix +
  fetch Headers: the parsed JSON spread (object keys, array indexes, string
  code units), nulls and `__proto__` dropped, names ASCII-lowercased, String()
  of each value (jsonx.ToString: 1e+21, 0 for -0, [object Object], array
  join), ByteString over every value first ("Cannot convert argument to a
  ByteString because the character at index N has a value of V ..."), then
  "Headers.append: \"<name>\" is an invalid header name." / "... invalid
  header value." (trimmed value with NUL/CR/LF), values sent as latin1.
  A header error is the turn's TypeError before any request, in all three
  formats. The useMaxCompletionTokens spread (only when the body has
  max_tokens) keeps nulls as "null" and sends a mixed-case name twice.
  Tests: turns TestSDKHeadersShapes / TestSpreadHeadersShapes (table taken
  from the SDK in go-turn-bridge.test.ts); contract TestB5CustomHeadersTurn
  (17 legs over openai-chat, mct, anthropic, openai-responses; node golden,
  go and kill switch green; dropping the header TypeError ⇒ red in go mode).
  goModelAdmission and the plugin providerBlocker keep the old checks.
- Turn finish, part 2 (archive report): a Go turn reports its end to the Go
  thread archiver itself (internal/turns/archive.go; ALMA_NODE_TURN_ARCHIVE=1
  keeps it in Node). finalizeTurn's deferred block POSTed {op:'thread'} to
  /__alma_go/archive-node (ArchiveThread, 20 s debounce) when
  ALMA_GO_ARCHIVE_URL was set; while the archiver group is on, Go sends
  outcome.archiveByGo, Node skips the POST, and Go calls ArchiveThread once
  /turn/finish answers without `aborted` (an adopted turn too: Node had
  scheduled it before the rethrow). With the group off Node runs its own
  archiver as before. Contract: ct_archive_b54_test.go's turn now checks
  who reported it (go: Go; node, kill switch: Node), the archived file
  unchanged across modes.
- Data storage: GET /api/data/storage and POST /api/data/reclaim are Go's
  (internal/datastorage; ALMA_NODE_DATA_STORAGE=1 keeps them in Node).
  storage sums chat_threads.db and its -wal (a missing file is 0); reclaim
  is reclaimSpace on one connection: TRUNCATE checkpoint, the size, a read
  (so PRAGMA auto_vacuum answers the header as it is now, not as the
  connection last saw it — another connection may have VACUUMed since),
  auto_vacuum = INCREMENTAL unless it is 2, VACUUM, a TRUNCATE checkpoint.
  No database yet and any SQLite error defer to Node (its 500 carries
  better-sqlite3's wording); a checkpoint is idempotent and a failed VACUUM
  changes nothing. Contract: ct_data_storage_test.go + golden
  data_storage.golden (node-recorded; node, go, go-proxy and the kill switch
  green; skipping the auto_vacuum switch ⇒ red in go mode).
- Herdr PRs: GET /api/herdr/prs and POST /api/herdr/pr/merge are Go's
  (internal/herdr/prs.go; ALMA_NODE_HERDR_PRS=1 keeps both in Node, which
  keeps its own HerdrPRs). Go runs prs.ts whole: branchOf (git rev-parse,
  origin/HEAD, main/master), gh pr view's parse and check roll-up, the cache
  by folder + branch with its TTLs (2 min none, 10 min closed/merged, 30 s
  pending checks, 1 min otherwise), one lookup per key shared by callers, the
  last answer kept through a failure, the 5-minute pause when gh is missing
  or signed out, four lookups at once, and merge (forget, still on #n and
  open, squash → merge commit → rebase from gh repo view, stderr's last three
  lines). execRun is defaultRun: 15 s timeout, 4 MB per stream, prompts off,
  execFile's "spawn X ENOENT" (also for a missing cwd) and "Command failed:"
  messages. Node keeps only which panes are on this computer: the b88
  bridge's local-panes (svc.localPaneCwds) and local-cwd (svc.localCwdOf).
  Go defers before Node registered the herdr routes, when the bridge fails or
  sends an off-shape pane, and for a merge body that is not a JSON object or
  has a lone surrogate. One difference: Node adds the panes to `prs` as the
  lookups finish, Go in the panes' order (Node's order was never stable).
  Tests: parsePR and rollUpChecks in the b88 differential golden (38 cases,
  TS-recorded); prs_test.go ports prs.test.ts and adds the limit, the merge
  method, gh's error text, execRun against stand-in scripts and the routes
  over a fake bridge; go-b88-bridge.test.ts covers the two ops. Contract
  TestCtHerdrPRs (herdr offline in the sandbox: the empty list, merge's 400s
  and 404s) green in node, go, go-proxy and the kill switch; taking out the
  integer check ⇒ red in go mode. A live pane is not reachable from the
  contract sandbox (no herdr socket), so the lookups are covered by the unit
  tests only.
- Workspace PR by number: GET /api/workspaces/:id/github/pr/:number (the
  Check out pull request dialog) is Go's (workspaces.getPRByNumber;
  ALMA_NODE_WS_PR_NUMBER=1 keeps it in Node). 404 {error:'Not found'} for an
  unknown workspace or a number that is not all ASCII digits; gh pr view
  gets Number(number).toString() ("007" → 7, 24 digits → 1.23…e+23); the
  PRInfo as B33's parsePRJSON builds it; a failed gh is a 404 with runGh's
  message. Deferred as B33's routes are (Windows, a remote or missing
  folder, a gh the lookup rejects, stderr past what Node keeps), plus a
  number Number() makes Infinity and gh output that is not JSON (V8's
  JSON.parse message; gh then runs twice, read-only). POST
  .../pr/:number/checkout stays in Node: it creates a detached worktree,
  checks the PR out into it (with the cleanup and "already used by
  worktree" recovery), creates or updates the workspace row, broadcasts
  workspace_created and starts worktrunkService.runDependencySetup (the
  package-manager install), none of which Go has; it is a once-per-PR
  action. Contract: ct_ws_pr_number_test.go + ws-pr-number.golden.txt
  (node-recorded, with the fake gh of B33; node, go, go-proxy and the kill
  switch green; passing the raw number to gh ⇒ red in go mode).
- Turn finish, part 3 (trace): a Go turn's agent_op_traces op and step
  rows are Go's own (internal/turns/trace.go; ALMA_NODE_TURN_TRACE=1, read
  by Node at beginStream, keeps them in Node). The begin answer says
  traceByGo and Node marks the op external instead of start(). Go starts
  the op at Run, writes each step's row and the op's tallies/reason at the
  step's end (/turn/trace then carries only the thinking signatures), notes
  errored on a stream error, and before /turn/finish: the watchdog's
  aborted finalize (finalizeTraceAborted), then finalizeTurn's turn-end
  reason (last step's rawFinishReason, else getLiveTurnEndReason — memory,
  then the row) sent as outcome.turnEndReason/turnEndReasonTraced, and the
  completed finalize (skipped for a stopped turn, which never reaches
  finalizeTurn). Still Node's, and why:
  - recordError: moved to Go since (see "turn error trace" below).
  - The rearview provider visit and turn end: the ledger is Node memory and
    Node its only writer; ending it from Go after /turn/finish could end a
    follow-up turn's chain, and before it would precede the pending tool
    visits the finish request carries. finalizeTurn reads Go's
    turnEndReason for the mark.
  - The finalizes Node drives (user stop, finalizeTurnError, the retry
    shell's finalizeOpenOpsForThread): for an external op they read
    startedAt/errorName/the step reason from the row, and a row no longer
    'running' is final (the shared "first terminal hook wins").
  - Subagent traces (subagent.go's traceStepWire path).
  Known divergence, as before: a row the turn moved to mid-turn (steer
  fold, compaction) has no op in either mode. A stop racing the outcome
  (Go not yet aborted, Node already bt.aborted) stamps completed in Go where
  Node stamped aborted. Contract: ct_turn_trace_go_test.go (text, tool,
  truncated stream with the traced fallback, stop; node golden, go,
  go-proxy and kill switch green; dropping the step reason's normalization
  ⇒ red in go mode).
- Turn finish, images (streamed rows): a Go turn's streamed row that
  carries an image is Go's write too (internal/turns/rowimages.go, called
  from streamrow.go; ALMA_NODE_ROW_IMAGES=1, or ALMA_NODE_TURN_ROW=1, keeps
  it in Node). Node's stream op stored such a row through
  persistUIMessageImages(truncateMessageForStorage(msg)) and addMessage's
  update branch (UPDATE + syncGalleryImagesForMessage). After the `touch`
  gate Go now: writes an image file part's base64 data: URL and a flat tool
  image output's image_base64 (tool-* / dynamic-tool, state unset or
  output-available, 16+ chars) to gallery_cache as
  inline-<sha256[:16]>.<ext> (kept if present), rewrites the url to
  http://localhost:<PublicPort>/api/gallery/cache/<name> and the output to
  {...rest without image_base64, image_cache_file} (jsonx, so key order is
  the spread's); then, in the row's transaction, syncs gallery_images:
  delete, and for an assistant row one INSERT OR REPLACE per image (file
  parts with an "image" mediaType and tool images share one index; a hidden
  id, from gallery_hidden or created_at <= cleared_before, is skipped but
  counted), with the thread title, the row's created_at, the input's
  file_path basename, and for a gallery-cache url the file's dimensions
  (a prior row for the same path with dimensions is reused; a missing file
  keeps the path with null dimensions). An image output with is_image
  over 50,000 bytes is no longer sent to Node (truncateFieldForStorage
  leaves it whole). Node keeps: a data: file part that is not image/png,
  image/jpeg, image/jpg or image/gif (PDF, audio, text-like, DOCX: Node's
  isPersistableInlineFilePart / isTextLikeAttachment), a tool image of any
  other image/ type, base64 Go's strict decoder rejects (Buffer.from is
  lenient), a cache file image.DecodeConfig cannot size (image-size reads
  more formats) or whose name is not a plain file name, and a snapshot
  jsonx does not round-trip byte for byte (lone surrogates). Not
  reproduced on purpose: persistInlineDataUrlToCache's memo, keyed by the
  data URL's length + first/last 64 characters, maps two different images
  that agree there to the first one's file; Go writes each image's own
  file. Still Node's: the final (ended) and stopped writes and finalize's
  content+metadata write (persistUIMessageImages there moves with
  message_updated in step 2), and extractAndPersistImages for broadcasts.
  Contract: ct_row_images_go_test.go (Read on a PNG, the row read while the
  reply is held: stored tool output, gallery row with typeof()s, cache
  file bytes; node golden, go, go-proxy and the kill switch green; Go
  dropping the tool image's filename ⇒ red in go mode).
- Turn finish, part 4 (finalize write): finalizeTurn's read, settle and
  content+metadata write of a Go turn's row are Go's
  (internal/turns/finalize.go; ALMA_NODE_TURN_FINALIZE=1 keeps it in Node,
  as does ALMA_NODE_TURN_TRACE=1, since turnEndReason comes from Go's trace).
  Before /turn/finish (and only when the 4 h cap has not fired) Go reads the
  row, calls /__alma_go/turn/finalize {turnId, toolCallIds}: Node answers
  {aborted} for a stopped turn (Go writes nothing), else its
  performance.now() base, generationRequestedAt, the selections
  (postGenSelections: autoSelectedTools, autoSelectedSkills,
  autoSelectedSkillNames with the [Skills] log, usedMemories) and
  getSideChannelToolResult for the unfinished tool parts, and opens the
  finalize window. Go settles the parts (reasoning streaming → done;
  settleUnfinishedToolPart), builds postGenMetadata (usage and timing with
  finalizeTurn's arithmetic — Math.round, Math.max(0), toFixed(2) — the
  selections, turnEndReason), merges it as updateMessage* do ({...cur,
  ...post}, usages spread, undefined drops the key) and writes the row in one
  transaction (with syncGallery / the gallery delete and the FTS reindex for
  a content change). outcome.finalizeByGo {written}: finalizeTurn skips its
  read and write, reads the row back for message_updated
  (extractAndPersistImages + enrichMessageForBroadcast, as before) and keeps
  the rest in its one tick: the live compaction, the usage record,
  recordAcceptance, generation_completed. Ordering: the window defers every
  stop of the thread until the finish has returned (setImmediate after it):
  /turn/tool-context/close (Go's served stop/supersede then gets
  stopped:false and hands the frame to Node's idle reset), stopGeneration,
  prepareTurn and the WS send handler before the steer fold, so a stop or a
  new turn lands where one just after Node's own finalizeTurn would; 15 s
  without a finish releases it. deleteThreadCore still aborts at once (the
  row is going). Found on the way: Go's first-token/last-stream times were
  whole milliseconds, so a fast stream's streamingDurationMs was 0 and
  tokensPerSecond absent where Node (performance.now()) had it; they are
  now microsecond readings (epochMsFine). Node keeps the whole finalize for
  an abort reason, a stopped turn, a row with a lone surrogate, -0 or a
  tool output over 50,000 bytes, images rowimages.go declines, a usage or
  metadata Node would throw on (a null part, a non-string part type, no
  token details) or a non-object usage, and a Node without the route.
  Still Node's: message_updated and generation_completed themselves (their
  payloads are Node state: enrich, notification overview, channel mapping),
  the live compaction (a Node callback would split the tick), the end and
  stop row writes, channel replies and the turn-end fan-out. Tests: turns
  TestFinalizeSettleToolPart / MergeMetadata / RoundAndFixed; contract
  ct_turn_finalize_go_test.go (text, tool, reasoning, stopped; the raw
  message_updated and generation_completed frames and the stored row, run
  timings masked but their shape checked; node golden, go, go-proxy and
  the kill switch).
- Turn finish, part 5 (channel replies): stay in Node, with the bots. A
  Telegram, Discord, Feishu or Weixin reply is not sent by finalizeTurn: each
  bridge (electron/channels/*-bridge.ts) is a /ws/threads client of Node's own
  port and sends the reply when it reads generation_completed (and
  message_delta / generation_error / generation_stopped) for a mapped thread,
  reading the row from the database. A Go turn's frames are broadcast through
  Node's broadcastThreadSync (threads.Service.Broadcast), so the bridges see
  the same frames, in the same order, as for a Node turn, and part 4 keeps
  message_updated and generation_completed byte-identical and the row written
  before them. What is left is the bots' own work (the bot API sends, the
  dedup guards, the tool-wait safety net, TTS), which lives with the bot
  connections (long polling, the Discord gateway, the Feishu event consumer,
  the Weixin getupdates loop) in Node; it moves when the bots do (B95).
  finalizeTurn's only channel input, generation_completed's channelMapped
  flag, is still computed by Node with the frame.
- Turn finish, part 6 (turn-end fan-out): the gate stays in Node, the
  recipes are Go's (ported from Node at 0c1463471: recipes.ts as of
  d5bed9775, core.ts's sanitizeReferenceLabel as of ae8f9cfe4). The gate, applyThreadSyncSideEffects' non-reset
  isGenerating:false check with turnEndFannedOut, stays in Node:
  broadcastThreadSync is the one ordered choke point every thread frame goes
  through, a Go turn's included (threads.Service.Broadcast), so the fan-out
  runs once per turn end in frame order; a gate in Go's hub would miss the
  frames Node sends while the upstream is down, and reason:'reset' is
  already checked there. From the gate:
  - crystal and brief were already Go's (crystalTurnEnd, briefTurnEnd).
  - recipes (合成配方表) are Go's (refs/recipes.go): the gate's
    recipeTurnEnd posts {op:'turn-end', threadId} to
    /__alma_go/recipes-node (ALMA_GO_RECIPES_URL); Go debounces 250 ms per
    thread as scheduleRecipeEvaluation does, evaluates the signals (tool
    parts, Write paths, reference_links, attachments, correction hints,
    user turns) and marks every fresh recipe notified in one write
    transaction, then broadcasts each recipe_ready through Node's
    broadcastThreadSync. GET /api/refs/recipes and POST
    /api/refs/recipes/state are Go's on the same code; one evaluation runs
    at a time. Go hands the evaluation to Node (threads-rt "recipes-eval",
    runRecipeEvaluation) where its answer could differ: a title or message
    text whose 80-unit label cut splits a surrogate pair, a non-string text
    or toolName that is not a string, bool or null, a non-array parts value,
    a null part, a numeric reference to_kind, a metadata or recipeState Go
    cannot spread as JS would, a recipeId "__proto__"; the routes defer to
    Node in the same cases. CORRECTION_HINTS folds ASCII only (/i without
    u), as JS does. ALMA_NODE_RECIPES=1 keeps all of it in Node.
  - goal is Go's (threadshttp/goal.go; ported from Node at ce0e1167d):
    the gate's goalTurnEnd (electron/go-goal.ts) posts {op:'turn-end',
    threadId} to /__alma_go/goal-node (ALMA_GO_GOAL_URL, group
    threads-goal) and Go runs evaluateGoalAfterTurn: one evaluation per
    thread at a time (Goals.inFlight, goalEvaluationsInFlight), a running
    goal only, busy from Node's threadBusy (threads-rt "goal-busy", the
    genMirror view), the last 12 active-path rows into buildTranscript's
    12000-unit transcript, the same evaluator prompt, the tool model
    (toolmodel.Resolve, toolgen) called with the prompt alone as
    generateText({model, prompt}) is, parseVerdict, decideNext,
    applyDecision (JS spread key order) written with updateThread's
    metadata merge in one write transaction, then goal_updated through
    Node's broadcastThreadSync. A "continue" starts the next turn from Go
    (go-bridge(goal-continue), ported from Node at bc53c5916):
    continueGoal's threadBusy 'goal continue' is Go's registry
    (genreg.ClaimIdle: a turn claim taken only while the thread is neither
    running nor claimed, in one step, so no send folds into it), and Go
    hands Node's /ws/threads handler, through the bridge as a client's send
    (threads.StartTurn, client "go-goal", decision turn), the
    generate_response continueGoal's call is: the guidance as the user
    message, source 'goal', userMessageMetadata {almaGoalTurn,
    goalCondition}, goalContinue:true. Node's handler then runs its normal
    path (begin → turn_run), so the turn streams in Go where Node's turn
    path allows; source 'goal' skips forkBusyMainTurn, and a generation
    Node registered before Go's claim (activeGenerations, goalContinue)
    drops the turn (claim outcome busy) where it would otherwise fold. The
    effective frames are the same: the bridge socket as sourceClient only
    targets generation_error at an unknown client, which Go drops, and
    every other client gets it once as before. Node's continueGoal
    (threads-rt "goal-continue") still starts it for: no model or one
    without ':' (the WebSocket path would resolveUnprefixedModel), Go
    turns off (no registry), a send that never reached Node.
    ALMA_NODE_GOAL_CONTINUE=1 keeps every continuation in Node's
    continueGoal. A new goal's opening turn (setGoalCore/startGoalTurn)
    stays Node's generateChatResponse. Node evaluates instead (threads-rt
    "goal-eval", the whole evaluateGoalAfterTurn) for: a metadata column
    with a lone surrogate escape or bad JSON, a turnsEvaluated that is not
    a number or a tokensSpent that is neither absent nor a number, a
    repairing/generating thread read, a message Go cannot render as JS
    would (a string message, a non-string non-bool role, a non-array
    parts, a 500-unit output cut that splits a pair), no tool model, a
    plugin or unported tool-model provider (toolgen ErrNode, e.g.
    google), an unported request. Node decides on Go's model text
    (threads-rt "goal-decide", finishGoalEvaluation) when the verdict has
    a lone surrogate escape or its 80/200-unit cut splits a pair, or the
    write fails. Both fallbacks keep Go's in-flight slot (ThreadsRTLong,
    no timeout). Not mirrored: model text whose lone surrogate the
    provider stream already turned into U+FFFD (Go cannot see it); the
    console lines differ ("(Go)" suffix, Go logs the post-turn check
    after the busy op). ALMA_NODE_GOAL=1 keeps all of it in Node.
  - the plugin hooks stay in Node (the plugin host).
  Tests: refs/recipes_test.go (label sanitizing, the surrogate decline,
  ASCII-only hints); contract TestCtTurnRecipes (a filled recipe's
  recipe_ready frame, stored notified state and GET body; no frame on the
  next turn; dismissed via POST; a surrogate-cut title evaluated by Node;
  the log shows who evaluated) and TestCtRefsRecipes green in node, go,
  go-proxy and ALMA_NODE_RECIPES=1; a changed extract-prompt line ⇒ red in
  go mode.
  Goal: contract TestCtTurnGoal (an opening turn, a prose verdict and a
  not-met verdict that continue, a met one that ends it; a 50th turn
  exhausted; a fresh goal met at once with its reason defaulted; a reason
  cut through a pair decided in Node; a google tool model evaluated in
  Node; the evaluator prompts, frames, user rows and stored goal; the log
  shows who evaluated) green in node, go, go-proxy and ALMA_NODE_GOAL=1;
  swapping achievedAt/lastReason for "achieved" ⇒ red in go mode.
  goal-continue: TestCtTurnGoal's log checks also want a's two
  continuations started from Go and streamed in Go (go mode; none under
  ALMA_NODE_GOAL_CONTINUE=1, which passes on the same golden); the
  prefixed-model check inverted ⇒ red in go mode (0 from Go, want 2).
  Unit: genreg TestClaimIdle, threads TestStartTurnClaimsIdle /
  TestStartTurnWithoutControls, threadshttp TestGoalContinueInGo (the
  frame, busy, unsent, models, kill switch).
- Plugin-provider account routes: POST /api/providers/:id/authenticate and
  /logout, GET /api/providers/:id/accounts, DELETE .../accounts/:accountId
  and POST .../refresh-quotas are Go's for an id that is not a plugin
  provider's (providers/pluginroutes.go; ALMA_NODE_PROVIDER_PLUGIN_ROUTES=1
  keeps all five in Node): each handler's first step is isPluginProvider
  (the id starts with "plugin:"), and Go answers its 400 {error:'Not a
  plugin provider'}. A plugin id goes to Node: everything past the check
  (supportsMultiAccount, authenticate, getAccounts, removeAccount,
  refreshQuotas and the provider_updated broadcast) is the plugin's own JS
  in Node's plugin host, which is what Node stays for. A request with a
  body goes to Node too (express.json may reject it first). Tests:
  pluginroutes_test.go (ids, a %-encoded "plugin:", a body, the kill
  switch); contract TestProviderPluginRoutesRejectNonPlugin and
  TestProviderPluginRoutesUnknownPlugin green in node, go, go-proxy and
  the kill switch; answering 400 for plugin ids too ⇒ red in go mode.
- Left in Node after the low-frequency sweep (each reads state that exists
  only inside the Node process, so a Go handler would only be a bridge
  call; they move with their owners):
  - GET /api/feishu/status and GET /api/weixin/status: the live bridges'
    getStatus (the bots run in Node; B95). Rechecked 2026-11-19 (Node
    bc53c5916) after the Feishu and WeChat brains moved to Go (9517d2d66,
    acf79a5e7): getStatus is the transport's, not the brain's — FeishuBot's
    lark-cli event consumer (running, startedAt, lastEventTime,
    wsConnected, consecutiveHealthFailures, logFile) and WeixinBot's ilink
    long poll and credentials (running, loggedIn, ...), both of which stay
    in Node by design ("Stays in Node" under each brain); the only
    bridge-side field is bridgeLogFile, a dated tmp path. Go's brains hold
    none of it, so a Go route would be one bridge call for the same object:
    they stay until the transports move.
  - GET /api/local-embeddings/progress: the embedding worker's in-memory
    download progress (B81). Rechecked: downloadProgress is written only
    by the transformers.js load in Node's LocalEmbeddingService (Go's
    download route starts it through the `download` op); stays.
  - GET /api/tts/speech/events: the SSE of the speech runtime's emitter.
    Rechecked: every ttsEvents emit (sherpa downloads, MLX engine
    installs) is in Node's runtime (B89); stays with the runtime.
  - POST /api/reaction/set: past its 400 for a missing emoji, it calls the
    pending-reaction closure a running Telegram turn installed
    (tools/setReaction.ts); Go answering only the 400 would split one
    request between two servers for no gain, so it stays whole.
    Rechecked after the Telegram brain moved to Go (c8ada8e6b): Go's brain
    asks Node to install the closure (bridge call `callbacks`, with
    chatId/userMessageId) and to clear it, and the setReaction tool, which
    runs in Node's tool layer, reads that same closure. A Go copy of the
    pending target would be a second source of truth the tool never
    reads, and the ALMA_NODE_TELEGRAM=1 brain installs it with no Go
    involvement at all; stays.
  - GET /api/threads/:threadId/subagents/live: the running turns'
    subagentAccumulators. Rechecked: written only by Node's subagent
    stream handling (the task tool runs in Node, Go turns included); Go
    has no subagent state; stays.
  - POST .../github/pr/:number/checkout (see "Workspace PR by number").
  - team-host's reads and writes moved later (see "Team host listener:
    the team tables in Go"). Skipped: herdr-remote (electron/herdr-remote, ~970 lines:
    the relayed herdr HTTP and WebSocket sessions). Each is a stateful
    subsystem rather than a low-frequency route and needs its own plan. (herdr-remote: done, see
    "herdr-remote in Go".)

## Image generation in Go (handleImageGenerationRequest's provider call and gallery file)

Ported from Node e22c3dee7 (origin/main). The image code in
electron/server.ts, openrouter-images.ts and async-image-generation.ts has
not changed since bf5d2bf3d.

### What runs in Go

A chat turn on an image-output model still enters Node's
handleImageGenerationRequest. Node keeps:

- the prompt and the reference-image extraction;
- the aspect-ratio and size choice;
- the assistant row, the broadcasts and the error text.

Node then posts the call to Go: `POST /__alma_go/image-gen/run`
(internal/threadshttp/imagegen.go, electron/go-image-gen.ts). Node chooses
the branch, so its branch conditions stay the source of truth. The branches
are:

- **volcengine:** `baseURL||ark` + `/images/generations`, JSON with
  `image` (one reference) or `image_urls`.
- **openrouter:** `/images` with the custom headers merged in. It sends
  `input_references` and `aspect_ratio`, with a 180 s per-request timeout
  and no retries (Net's almaTimeoutMs/almaRetryAttempts, now
  `StreamRequest.TimeoutMs/Retries`).
- **gpt-image:** `/images/edits` as undici's FormData writes it: the
  boundary `----formdata-undici-0` + 11 digits, CRLF-normalised values,
  escaped names, the Blob type rule, `image` or `image[]`, and the
  references through a Buffer.from-compatible base64 decoder. Otherwise it
  calls `/images/generations` with `size`. Same overrides.

Go then:

- downloads a `url` result (`Failed to download generated image: <status>`;
  the content type comes from Content-Type, image/png when there is none);
- builds the data URL;
- writes an image/* result into gallery_cache as `inline-<sha256[:16]>.<ext>`,
  as persistInlineDataUrlToCache does;
- answers `{done, cacheUrl, mediaType}`.

A non-image type, such as text/plain from a download, answers
`{done, dataUrl}`, and Node keeps it as a data URL, as before.
`<Label> image generation failed: <status> <body>` (BOM-stripped, U+FFFD
for invalid UTF-8) and the "no image" messages are Go's error answers, and
Node throws them unchanged.

### Exact parity: what Go hands back

Go answers `{fallback}` only before anything is sent, and Node then runs
the branch itself. That happens for:

- a body with a lone-surrogate escape (Go cannot carry it);
- customHeaders that are not a JSON object of strings;
- a URL or a network setting the Streamer does not port (Preflight);
- `network.requestLog` on: networkFetch writes network-requests.log and the
  Streamer does not, so `Streamer.NodeLogsRequests` refuses it.

After sending, an OK body that does not parse as the plain shapes is
returned to Node as `{json: base64}`, and Node reads it with its own code.
That covers invalid JSON (V8's SyntaxError text), `null`, a number as
b64_json, and lone escapes. One log line differs: Node logs
"OpenAI responded …" only for these handed-back bodies.

### Kept in Node

- **The async (polling) branch:** its job store, its poll loop and the
  progress broadcasts live in Node's async-image-generation.ts.
- **The plugin branch:** the plugin's own JS.
- **The AI SDK generic branch** (Gemini, Grok and other generateImage
  providers): AI SDK provider code with no Go counterpart.

These move with their owners.

### Kill switch

`ALMA_NODE_IMAGE_GEN=1` stops Go from registering the bridge and from
passing `ALMA_GO_IMAGE_GEN_URL`, so every branch runs in Node.

### Tests

**Contract test.** `TestCtImageGenGolden` (ct_image_gen_golden_test.go,
golden testdata/image-gen.golden.txt, recorded in node mode) runs 24 turns
against a local stub image provider:

- openai: b64, BOM, url (webp, text/plain, no Content-Type, 404), invalid
  JSON, a number, an empty list or item, null, 500 with invalid UTF-8,
  429, and edits with one and with two references;
- volcengine: b64, url with one reference, two references, empty, 500
  with its 3 retries;
- openrouter: custom headers, a jpeg media_type, empty, 429.

The golden records the provider requests (headers, JSON body, multipart
parts, undici boundary shape), the events, the stored parts and the
gallery_cache file.

| Mode | Result |
| --- | --- |
| node | green (recorded) |
| go | green; Go sent every request, and Node sent only the 3 handed-back bodies |
| go-proxy | green; Node sent all 15 openai requests |
| `ALMA_NODE_IMAGE_GEN=1` | green; Node sent all 15 openai requests |

**Sabotage.** Renaming the download error in imagegen.go turned go mode red
on the url-404 leg.

**Unit tests.** imagegen_test.go checks nodeBase64 and imageEditsForm byte
for byte against Node 22's Buffer.from and `new Response(FormData)`.
stream_test.go covers TestStreamerNodeLogsRequests.

## Remote-workspace file tools in Go (Read, Write, Edit, Grep, Glob over ssh)

Ported from Node f14f7f3b2 (electron/remote/daemonManager.ts,
alma-remote-daemon.mjs, workspaceFs.ts, tools/{read,write,edit,grep,glob}.ts
and the hashline Edit).

### What runs in Go

A Go turn in a remote (ssh) workspace used to send every file tool back to
Node through /turn/tool. Now Node's turn gate sends
`nativeTools.remote = {root, hostId, kinds}` (no `root`: the workspace is
not local), and Go runs Read, Write, Edit, EditHashline, Grep and Glob
itself (internal/turns/native_remote.go):

- **The daemon** (internal/remotehosts/daemon.go, `Daemons`): the Go
  server keeps its own alma-remote-daemon.mjs process per host, as
  daemonManager.ts does. Same embedded file (a byte copy, pinned by
  TestDaemonSourceMatchesNode), same version hash and remote path
  (`~/.cache/alma/alma-remote-daemon-<sha12>.mjs`), same presence check
  and upload, same `sh -lc` start with the no-runtime marker, ready
  (30 s) then hello (15 s), one retry after a ControlMaster reset, 60 s
  call timeout that drops the process. Host status marks (connected, or
  error when a process with calls pending dies) go to Node through the
  B57 remote-hosts report, so Node's status and broadcasts stay the one
  source. A deleted host's Go daemon is disposed with Node's.
- **Paths** follow resolveWorkspacePath's remote rules: POSIX join/clean
  against the host root, `posix.relative` for what the model sees.
- **Read/Write/Edit/EditHashline**: the local code with stat, readFile and
  writeFile going through the daemon (`writeFile {b64, mkdirp}`).
- **Glob**: glob.ts's remote branch, the daemon's `glob {cwd, pattern,
  limit, dot:true}`.
- **Grep**: grep.ts's remote branch, the same script through execOnHost:
  `cd <root> || exit 96; if command -v rg …; then rg <args>; else <POSIX
  grep fallback | exit 94>; fi`, with buildPosixGrepFallback's flags.

### Exact parity: what Go hands back

Go handles the success paths only; Node reruns the call over its own
daemon and keeps its own error text for:

- any daemon or ssh error (missing file, permission, timeout, a dropped
  connection, no node/bun on the host);
- a `~` path (the host's home), an absolute path with a trailing slash
  (posix.normalize keeps it, Go's Clean does not), a NUL byte;
- a Read under ~/.config/alma (read.ts reads overflow/compaction archives
  on this machine whatever the host);
- a Glob path with U+FFFD (it may stand for a lone surrogate);
- Grep exits other than 0 and 1 (96 missing path, 94 rg required, rg
  errors), and non-UTF-8 output.

### Kept in Node

- **Bash, BashOutput, KillShell** in a remote workspace: moved to Go
  later (next entry), except on Windows and with stored secrets.
- **Image Read** in a remote workspace (read.ts's image branch, the
  resize pipeline): the local image path is Node's too.
- Subagents in a remote workspace: their gate (useGoSubagentNativeTools)
  sends no remote config yet.

### Kill switches

`ALMA_NODE_REMOTE_TOOLS=1` keeps every remote file tool in Node.
Per tool: `ALMA_NODE_REMOTE_READ`, `ALMA_NODE_REMOTE_WRITE`,
`ALMA_NODE_REMOTE_EDIT` (str_replace and hashline),
`ALMA_NODE_REMOTE_GREP`, `ALMA_NODE_REMOTE_GLOB`.

### Tests

**Contract test.** `TestCtRemoteTools` (ct_remote_tools_test.go, golden
testdata/remote_tools.golden, recorded in node mode on mac1). A fake ssh
first on PATH runs the remote command locally, so the real
alma-remote-daemon.mjs runs under the machine's node, with every rg
directory taken off PATH (Grep takes the POSIX grep fallback on every
machine). It logs which process started each daemon. Three turns:

- read-only: Read (offset, absolute path with limit, `~/`, missing, a
  directory), Grep (content with -i, a single file with a quote in its
  name, files_with_matches, count with glob, missing path), Glob (`**`,
  with stats, a sub-path);
- writes: Write (new nested file, overwrite, `create_directories:false`
  into a missing directory (ENOENT) and into an existing one), Edit
  (match, no match, missing file);
- hashline on: Read, a 3-op Edit, a stale tag.

The golden records each tool result and the workspace tree afterwards.
Lists are sorted (readdir order differs between file systems).

| Mode | Result |
| --- | --- |
| node | green (recorded); only node started a daemon |
| go | green; the Go server ran the daemon and the greps, and Node only the handed-back calls |
| go-proxy | green; only node started a daemon |
| `ALMA_NODE_REMOTE_TOOLS=1` | green; only node started a daemon |

**Sabotage.** Each one turned go mode red on the expected lines only:

- a byte appended in readAll (Read, Edit previews, hashline Read);
- a byte appended in writeAll (the written files);
- an extra line in remoteRg's output (every Grep);
- a changed Glob type.

**Unit tests.** native_remote_test.go covers remoteRel, remoteResolve and
the Grep script byte for byte. daemon_test.go pins the embedded daemon to
electron/remote/alma-remote-daemon.mjs.

**Fixed: `create_directories:false` in a Node turn.** A `Write` with
`create_directories:false` into a missing directory succeeded in a Node
turn but failed with ENOENT when a Go turn ran it (or handed it to Node
through /turn/tool). The tool and the bridge were right; Node's turn loop
was not. Its streaming Write tracker (server.ts, "Write tool file_path
tracking") touches a placeholder once `file_path` is stable, through
fileWatcher.ts touchFile, which made the parent directories (`mkdirp:
true` on the daemon, `fs.mkdir` locally) before the tool ran. The flag
streams after `content`, so it is not known then. The placeholder now
never makes directories (`touchFile(..., { mkdirp: false })`; ENOENT is
dropped quietly), so the tool alone decides, local and remote. A Write
into a new directory gets no placeholder while it streams; the file
appears when the Write runs. Go turns have no placeholder at all. The
case is back in the golden (re-recorded in node mode on mac2: ENOENT, no
`nodir/`). Before the fix node mode went red on exactly those lines.
Node, go (Go's daemon), go-proxy and `ALMA_NODE_REMOTE_TOOLS=1` are green
on WSL (mac1 and mac2 were over their load limits).

## Remote-workspace Bash, BashOutput and KillShell in Go

Ported from Node 09f97c7dd (electron/tools/shellManager.ts buildShellSpawn,
electron/remote/remoteHostService.ts buildRemoteShellArgs, tools/bash.ts,
bashOutput.ts, killShell.ts, rtkBridge.ts).

### What runs in Go

shellManager runs a remote workspace's command through the LOCAL ssh, so
everything after the spawn (streaming, the caps, timeouts, the process
group kill, auto-promotion, background shells, BashOutput, KillShell) is
the local native Bash Go already has. Node's goNativeRemoteConfig adds
Bash, BashOutput and KillShell to `nativeTools.remote.kinds` and sends
`remote.bash = {scratchDir, env}` (almaScratchDir() and process.env), plus
the bash gate. Go (internal/turns/native_remote_bash.go,
internal/remotehosts/shell.go):

- spawns `ssh <buildSshArgs> <target> "sh -c <script>"`, the script being
  `export CI=1 DEBIAN_FRONTEND=noninteractive GIT_TERMINAL_PROMPT=0;
  <remoteCdExpr(root)> || { echo 'alma: remote working directory is
  missing: <root>' >&2; exit 97; }; sh -lc <command>`;
- with cwd the scratch dir and env Node's process.env as sent: no ALMA_*
  extras, no RTK, and ssh looked up on that env's PATH (libuv's execvp),
  not the Go server's;
- skips PR detection (bash.ts skips it when a host is set);
- spawns every shell (local too) in its own session, as libuv's
  `detached` (setsid). Go used Setpgid before: the shell kept the
  server's controlling terminal, which ssh and ps can reach (ps under a
  Go-spawned shell printed "screen size is bogus" on Linux).

### Kept in Node

- Windows (Node sends no `remote.bash` there);
- stored secrets (Node's env would carry them; it sends no config);
- a `~` or relative root, a host Go cannot find, ssh not on the sent
  PATH, or a relative PATH entry before it;
- BashOutput / KillShell for a shell Go did not start.

### Kill switches

`ALMA_NODE_REMOTE_BASH=1` (Bash only), `ALMA_NODE_REMOTE_TOOLS=1` (every
remote tool), `ALMA_GO_NATIVE_BASH=0` (every native Bash).

### Tests

**Contract test.** `TestCtRemoteBash` (ct_remote_bash_test.go, golden
testdata/remote_bash.golden, recorded in node mode on WSL), using
ct_remote_tools_test.go's fake ssh. Turns: foreground (output and
stderr, exit 3, the host env: the three exports set and ALMA_THREAD_ID,
ALMA_TOOL_CALL_ID and RTK_DB_PATH unset, quoting, a 1.5 s timeout), two
background shells, BashOutput and KillShell on missing ids, BashOutput
after completion, KillShell, BashOutput on the killed shell and with a
filter, and Bash in a workspace whose root is missing (exit 97). The
recent-shells list in BashOutput's not-found error and the host sh's own
cd complaint are normalized (scheduling and dash vs bash).

| Mode | WSL (ubuntu-wsl) | macOS (mac2) |
| --- | --- | --- |
| node | green (recorded) | green |
| go | green; the Go server spawned all 8 ssh | green; 8 |
| go-proxy | green; Node spawned all | green |
| `ALMA_NODE_REMOTE_BASH=1` / `ALMA_NODE_REMOTE_TOOLS=1` / `ALMA_GO_NATIVE_BASH=0` | green; Node spawned all | |

TestCtNativeBash and TestCtRemoteTools stay green in go mode with the
setsid change.

**Sabotage** (each turned the contract test or the unit tests red):
ALMA_* extras forwarded to ssh, RTK applied, cwd the root instead of the
scratch dir, the Go server's env instead of Node's, the exit-97 clause
dropped, the command quoted wrongly, the remote branch skipped (0 Go
spawns), the exports dropped, Setpgid instead of setsid, ssh looked up
on the Go server's PATH, the `sh -c` wrapper dropped.

**Unit tests.** shell_test.go pins the script and the argv;
native_remote_bash_test.go covers the gate, the spawn (sent env, PATH
lookup, scratch cwd) and every hand-back case.

## Team host listener: the team tables in Go

Ported from Node 1266f697b (origin/main; electron/team/host.ts,
service.ts, policy.ts and go-team.ts unchanged since). B18 left the
member listener's answers to bridge calls (`/__alma_go/team-host-rt`, op
`view`/`auth`) and B38 sent its two writes (POST join, POST me) through
the same bridge. The listener now reads and writes the team tables in
the shared SQLite file itself; Node keeps what lives only in its memory.

### What runs in Go (internal/teamhost/reads.go, writes.go)

- **Auth:** `Bearer <token>` (Express's trim, `alma_tm_` prefix), the
  `sha256(token)` hex looked up among `status='active'` members, then
  touchMember (`last_seen_at`). The `/ws/team` upgrade does the same for
  `?token=`.
- **hostIdentity:** `settings.team.host.name` trimmed, else the OS user
  (`os/user`; Windows defers to Node); the organizer's avatar is the
  sha256 of the trimmed, lowercased `host.email`, else of the mobile
  relay's account email (`mobilerelay.StoredAccountEmail`).
- **GET /api/team/me, /members, /policy, /files/:name** and the ping,
  invite page and team name (B18's `view name`): getMember, membersView
  (online from Go's own member sockets), getPolicy/normalizePolicy,
  teamFilePath (the `instr` lookup in the channels' messages, then
  `gallery_cache/<name>` sent by team.SendFile).
- **The catch-all:** a GET with no body whose path cannot match an
  Express route (not `/api*`, `/invite*`, `/ws*`, no `%` or `\`, not
  `//…`) is Go's `404 {"error":"Not found"}`.
- **POST /api/team/join:** redeemInvite in one BEGIN IMMEDIATE
  transaction (invite check: invalid / used / expired, the member row,
  the invite's use), then the `member.join` audit row.
- **POST /api/team/me:** auth, touch, updateMemberProfile (name, then
  avatar), the `member.profile` audit row, then the bridge op
  `members-changed` (Node runs `core.membersChanged()` and waits until
  its broadcast reached Go's sockets, so the frame still precedes the
  answer).

### Kill switches

- `ALMA_NODE_TEAM_HOST_READS=1`: every read back to the bridge's `view`
  and `auth` ops, the catch-all back to Node's listener app. Writes need
  the reads, so it turns them off too.
- `ALMA_NODE_TEAM_HOST_WRITES=1`: join and me back to the bridge's `join`
  and `me` ops.
- Both are read by Go only; Node's ops stay in place for them and for
  every defer below.

### What stays in Node, and why

- Submit's write and turn. (Channels, messages and search moved to Go
  later, and so did submit's checks; see "Team host listener: channels,
  messages and search in Go" and "Team host listener: submit in Go".)
- membersChanged's broadcast and the revoke check on every broadcast
  (the member list Node mirrors), hosting and relay decisions,
  TeamClient, drafts and the loopback `/api/team/*` routes (B38's ops).

### Parity notes and defers

- Two writers: the team tables now have Go (join, profile, touch, audit)
  and Node (invites, revoke, policy, channels); SQLite serializes them.
  The B18 line "one writer, Node" no longer holds.
- Node memoizes `isTeamFile` per name (`teamFileMemo`); Go looks it up
  every time. A file whose message was deleted is 404 in Go where Node
  may still serve it until restart.
- `online` comes from Go's sockets, not Node's presence mirror (the same
  set, without the bridge's delay).
- Defers to Node (nothing written): an Authorization header with
  non-ASCII bytes (Node reads latin1); a `/ws/team` query outside
  `[A-Za-z0-9_.~=&-]` (bridge `auth`); policy data with lone-surrogate
  escapes, a topic with a non-ASCII cased letter, or a string/object
  rate; a host name containing U+FFFD; a join name whose 64-unit cut
  would split a surrogate pair; a column read as a blob; a file name
  decodeURIComponent rejects.
- Fixed on the way: electron/server.ts's team-host-rt switch had no
  `join`/`me` cases, so B38's Go path always got a 400 and the listener
  proxied both writes to Node. The ops are routed now (and kept for
  `ALMA_NODE_TEAM_HOST_WRITES=1`).

### Results

Contract TestCtTeamHostGo (testdata/team-hostgo.golden.txt, recorded in
node mode on mac1): join (fallback names, a 70-char cut, a bad avatar,
used, invalid, expired) with the member, invite and audit rows; nine 401
headers; GET me and `last_seen_at`; the hello frame; members with
online; policy rows Node normalizes (odd rates, bad mode, bad JSON);
team, private, hidden and encoded file names; POST me with its rows,
audit and the frame before the answer; revoked tokens; the catch-all.

| Mode | TestCtTeamHostGo, TestCtTeamB38, TestCtTeamHostListener, TestCtTeamHostRelay |
| --- | --- |
| node | green (recorded) |
| go | green |
| go-proxy | green |
| `ALMA_NODE_TEAM_HOST_READS=1` | green |
| `ALMA_NODE_TEAM_HOST_WRITES=1` | green |

**Sabotage:** the policy's default mode changed ⇒ red in go and with
`ALMA_NODE_TEAM_HOST_WRITES=1`, green with `ALMA_NODE_TEAM_HOST_READS=1`;
the join audit's name changed ⇒ red in go only.

**Unit tests:** reads_test.go and writes_test.go (a real SQLite file:
auth variants, touch, members, policy, files, catch-all, join and me
rows, both kill switches, normalizePolicy and hostIdentity defers);
electron/go-team.test.ts covers `GoTeamLink.membersChanged`.

## Team host listener: channels, messages and search in Go

Ported from Node 4b9a56f39 (origin/main 0.4.833; electron/team/ last
changed in 0169d24c1). The member listener's GET /api/team/channels,
GET /api/team/channels/:id/messages and GET /api/team/search are now
answered by Go (internal/teamhost/views.go) from the shared SQLite file.
Before, they were the bridge's `view` op.

### What runs in Go

- **channels:** `listChannels` (the same SQL, `created_at ASC`) and
  `toChannel`. A `thread` channel takes its thread's current title.
  `messageCount` is the length of `metadata.activePath`, and
  `lastMessageAt` is the thread's `updatedAt`.
- **messages:** `decodeURIComponent(:id)`. A channel that does not exist
  is `404 Not a team channel`. Then `getThreadWithMessages`, through
  threadshttp.ReadThread, which already adds slotId, depth, versionIndex
  and versionCount; Node's broadcast enrich re-applies the same keys.
  Then `toView`: a user message with no `teamAuthor` is the organizer
  (hostIdentity). File parts and tool-output `image_url`s that point at
  `http://localhost:<public port>/api/gallery/cache/<name>` become
  `/api/team/files/<encodeURIComponent(name)>` (galleryFileNameFromUrl).
- **search:** `q` read the way Express 5's `querystring.parse` reads it:
  exactly one `q`, `+` as a space, then decodeURIComponent, otherwise
  `''`. It is trimmed and lowercased. Every channel's text parts are
  joined with `\n` and matched. The hits get `channelName` and
  `channelKind`, are sorted by `timestamp` descending (a stable sort),
  and capped at 50.

### What stays in Node, and why

- `generating`: whether a channel's turn is running is TeamCore's memory
  (`deps.isGenerating`, i.e. `threadBusy(id, 'team')`). Go asks for it
  through a new op on the team-host-rt bridge,
  `{op:'busy', ids} → {busy:[…]}`, after the read transaction, as Node
  does. Go's genreg mirror does not see every Node turn (plugins, the
  Node fallback), so it is not used.
- Submit's write and turn: see the next section.

### Defers (Node's `view` op answers; nothing is written)

- A message whose tool output still carries `image_base64` or
  `image_cache_file`: Node's enrich slims it, which Go does not port.
- Anything ReadThread defers on: a generating thread (`is_generating`),
  a repair, a chronology mismatch, or a lone-surrogate escape.
- A channel column that is not a string; non-array truthy `parts` in
  search; a timestamp that is not an ASCII string (sort order).
- An id or `q` that decodeURIComponent rejects (Express answers its own
  400 for the id). A query with 1000 or more `&`s (querystring's
  maxKeys). A query containing İ or Σ, where JS toLowerCase differs from
  Go's.
- A gallery name that decodeURIComponent rejects or that contains `\`.
- A listener with no public port, and a malformed `busy` answer.

### Kill switches

`ALMA_NODE_TEAM_HOST_CHANNELS=1`, `ALMA_NODE_TEAM_HOST_MESSAGES=1` and
`ALMA_NODE_TEAM_HOST_SEARCH=1` send that view back to the bridge's
`view` op. `ALMA_NODE_TEAM_HOST_READS=1` turns all three off as well.

### Results

Contract TestCtTeamHostViews (testdata/team-hostviews.golden.txt) covers:
a channel and a shared thread; organizer and member posts with images
(the gallery URL rewritten); channels with counts; messages, an
`%2D`-escaped id, a channel that does not exist, a bad escape and 401;
and search with case, `+` and `%20`, other keys, a repeated `q`, an empty
or missing `q`, a bad escape, `Q=`, and 401.

| Mode | TestCtTeamHostViews |
| --- | --- |
| node, recorded twice | identical |
| go ×3 | green |
| go-proxy | green |
| the three kill switches | green |

**Sabotage:** search sorted ascending ⇒ red in go mode, on exactly the
two multi-hit search lines. Reverted.

**Unit tests:** views_test.go covers the exact channels and messages
JSON, the organizer author, the 404, search order and empty queries, and
that no view reached Node. It also covers the defers (slim, Σ, a bad
`%`, a generating thread) and the kill switch. `go vet` is clean.
**Node:** `tsc` has 145 errors, the same as the baseline. vitest
go-b38-team and threadStateLedger: 50 passed.

## Team host listener: submit in Go

Ported from Node 4b9a56f39, like the views. POST
/api/team/channels/:id/submit on the member listener
(internal/teamhost/submit.go) used to go to Node's listener app whole.
Go now reads the body and authenticates the member, touching
`last_seen_at`. It then makes every check that the route and
TeamCore.submit make before they touch state, in their order, and
answers each refusal itself:

1. a non-`data:` image URL: `400 Images must be sent inline`;
2. `404 Not a team channel`;
3. archived: `409`;
4. checkFiles: an array of at most 6; each part an object with string
   `url` and `mediaType`; `image/*` after JS toLowerCase; the
   `^data:([^;,]+);base64,…$` form; at most 8 MiB decoded (413);
5. `Empty submission`;
6. text over 20000 UTF-16 units (413);
7. a quote with no truthy `replyToSlotId`; a quote over 2000 units (413).

An accepted body goes to Node through a new team-host-rt op,
`{op:'submit', threadId, author, body}`. It runs the route's own code,
now `submitAsMember` in electron/team/host.ts, which both the Express
route and the op call. Node waits until the fan-out has reached Go's
member sockets (`goTeam.host.flushed()`) before it answers.

### What stays in Node, and why

- **The verdict and its audit rows.** decideTeamAlma counts `alma.answer`
  rows for the rate limit. Node's other submit path (the organizer's,
  B38's `submit` write op) decides and writes the audit in one
  synchronous step. If Go decided in parallel, a burst could pass the
  limit twice.
- **The inline images and the row.** persistUIMessageImages writes them
  to the gallery cache. appendTeamMessage calls addMessage, then
  broadcastThreadSync, which feeds TeamCore's member fan-out and every
  /ws/threads client.
- **The steer or the Team Alma turn.** These are Node's turn machinery.
  This port does not touch thread-state rules 1–9 or postmortems 011 and
  012: no thread state is written from Go.
- Done since: Go writes the row of a submission Team Alma does not
  answer ("Team host listener: submit writes in Go" below).

### Defers (Node's listener app answers; nothing is written)

- A body Go does not read the way express.json does: another type,
  invalid JSON, an array, Content-Encoding, or more than 40 MiB. The
  listener allows 68mb but the bridge allows 50mb, so a bigger body goes
  to Node whole.
- A body with a `\uD800`–`\uDFFF` escape. Go's JSON decoding would turn
  a lone surrogate into U+FFFD before forwarding it.
- An id decodeURIComponent rejects (Express's 400), a non-string text
  (Node's TypeError 500), and a mediaType with İ or Σ.
- A missing or non-`alma_tm_` bearer is handled the same way as for the
  reads.
- When Node is not reachable before the op is sent, the request
  defers. A bridge error after the op was sent is a 500, never a second
  try: the write may have run.

### Kill switch

`ALMA_NODE_TEAM_HOST_SUBMIT=1` sends the request to Node's listener app
whole. `ALMA_NODE_TEAM_HOST_READS=1` does too.

### Results

Contract TestCtTeamHostSubmit (testdata/team-hostsubmit.golden.txt)
covers:

- each refusal above, an id that does not exist, an archived channel,
  `files: null`, no body, a numeric text and 401;
- "rows after refusals: 0";
- two accepted posts (images, a filename cut to 120, a time zone, a quote
  with a reply target, an `%2D`-escaped id), with their `message_added`
  frames on the member socket and their `channel.submit` audit rows.

| Mode | TestCtTeamHostSubmit (+ HostViews, HostListener, HostGo, B38) |
| --- | --- |
| node, recorded twice | identical |
| go ×3 | green |
| go-proxy | green |
| `ALMA_NODE_TEAM_HOST_SUBMIT=1` | green |

**Sabotage:** the empty check flipped to `text == "" || n == 0`. go mode
went red because the text-only "second" post was refused (no
message_added frame). Reverted.

**Unit tests:** submit_test.go covers every refusal (none reaches
Node), the op's exact payload, the defers and the kill switch. `go vet`
(also `-tags contract`) is clean. **Node:** `tsc` has 145 errors, the
same as the baseline. vitest go-b38-team, go-team and threadStateLedger:
58 passed.

## Team host listener: submit writes in Go

Ported from Node 78f93f1d2 (0.4.870). The "next step" above: once Go has
answered every refusal (internal/teamhost/submitwrite.go), it decides
whether Team Alma answers (decideTeamAlma: askTeamAlma, the `@alma`
mention, a topic, the organizer, silent mode, the hourly rate counts over
`alma.answer` audit rows). When it does not (`not_addressed`, `silent`,
`rate_member`, `rate_channel`), Go writes the post:

- the inline images into gallery_cache as `inline-<sha256[:16]>.<ext>`,
  kept when the file exists (persistInlineDataUrlToCache), the part's url
  becoming `http://localhost:<port>/api/gallery/cache/<name>`;
- one transaction under `threads.BeginWrite`: the `channel.submit` audit
  row (detail key order kept) and msgtree's insert — id
  `<thread>--<generateId>`, the slot its own id, parent and depth from the
  activePath read inside the transaction, refused while `is_generating`,
  the chronology merge, updated_at and the path append;
- the metadata in Node's key order: source, teamAuthor, submittedAt,
  replyToSlotId (raw truthy value), quote, sentAtTimeZone
  (messageOriginMetadata: a canonical zone or `unknown`).

Then the new team-host-rt op `{op:'submit-added', threadId, messageId}`:
Node runs indexInsertedMessage (gallery sync, FTS, time clues),
broadcasts `message_added` with enrichMessageForBroadcast (as
appendTeamMessage did), and answers after `goTeam.host.flushed()`, so the
frame reaches Go's member sockets before the 200.

The rate limit is not split: a verdict that answers always goes to
Node's `submit` op, which decides again and writes `alma.answer` itself.
A Go "rate" verdict can only be wrong if a row aged out between the two
reads, the same window Node has.

### Defers (Node's `submit` op takes it; nothing written in Go)

A verdict that answers (steer or Team Alma turn); `BeginWrite` refused
(a Go turn) or `is_generating` set; an image type outside
AttachmentImageExtensions (Node names others by subtype) or base64 that
Go's strict decoder rejects (Buffer.from is lenient); a time zone not in
`canonicalZones` (tzcanon_gen.go, generated from Node 22 / ICU 77 by
testdata/gen-tzcanon.mjs: Intl renames `Asia/Kolkata` to `Asia/Calcutta`
and rejects unknown names); a topic, text or mediaType JS lower-cases
differently (İ, Σ); a filename whose 120-unit cut splits a surrogate
pair; a non-string text; msgtree's own defers.

Not reproduced: Node's `dataUrlToCacheUrlMemo` (keyed by length and the
first and last 64 characters) can give a second, different image the
first one's file; Go writes each image's own file, as rowimages.go does.

### Kill switch

`ALMA_NODE_TEAMHOST_SUBMIT=1` sends every accepted submission to Node's
`submit` op (the previous section's path). `ALMA_NODE_TEAM_HOST_SUBMIT=1`
still sends the whole request to Node's listener app.

### Results

Contract TestCtTeamHostSubmit grew a silent-mode mention, the stored rows
(parent, depth, own slot, message and metadata JSON in key order, the
inline image's file name) and the activePath; golden recorded in node
mode on mac1 and matched by a second node run.

- mac1: node ×2, go ×3 (each "Go wrote row" 6 times in the server log),
  go-proxy, go with `ALMA_NODE_TEAMHOST_SUBMIT=1` (0 Go writes): all green
  for TestCtTeamHostSubmit, HostViews, HostListener, HostGo and B38.
- WSL (Linux): node, go and the kill switch green for the same set after
  the checkFiles fix; the full node-mode suite no longer fails
  TeamHostSubmit (it did before: "too large -> 500 Maximum call stack size
  exceeded"). In that run TeamHostGo's profile step once saw the members
  frame after the answer (frames-before-answer 0, Node only, timing; it
  passed in the run before) and the suite hit go test's 10m timeout on WSL.
  Both fixed after: the test read the member socket's frames as soon as
  POST /api/team/me answered, a race with its own reader goroutine (Node
  writes the frame first; under CPU load 2 of 8 node runs on WSL read 0).
  It now pings that socket first (ctWS.synced: the pong is read after
  every frame sent before it) — 10 of 10 under the same load. The
  contract's default -timeout is 30m (CT_TIMEOUT).
- Sabotage: sentAtTimeZone set before quote in Go's metadata turns go mode
  red on row #1's metadata; reverted.
- `go vet` (teamhost, team, server, contract) and `go test -race
  ./internal/teamhost ./internal/team` green; vitest
  electron/team/core-inline.test.ts, go-team, go-b38-team and
  threadStateLedger green; tsc 147 errors (baseline).

### Linux: "Maximum call stack size exceeded" on an over-limit image

Node's TeamCore.checkFiles matched each inline image with
`/^data:([^;,]+);base64,([A-Za-z0-9+/=]+)$/`. The contract's "too large"
image is 11M characters (an 8 MB image plus four); in a long-running Node
server on Linux x64 V8's irregexp ran out of backtrack stack on the capture
and threw RangeError, so the member got a 500 instead of 413 "Image too
large" — and a real image near the 8 MB limit would fail the same way. A
standalone node on the same box did not reproduce it, which is why only
the full suite on WSL showed it. inlineBase64Payload (core.ts) parses the
header with indexOf and scans the payload in a loop; same accept set
(core-inline.test.ts compares it with the regex), same messages.

## herdr-remote in Go (/api/herdr-remote/ and its socket)

Ported from Node 5616f1f81 (origin/main); electron/herdr-remote is the
same there as at be941bea2, where the port began.

### What there is to port

electron/herdr-remote (index.ts, tunnel.ts: ~970 lines) proxies HTTP
and WebSockets under `/api/herdr-remote/<token>/<host>/…` to another
computer's herdr, over LAN direct or the relay (E2E frames from
src/lib/relayE2E, a heartbeat, LAN upgrade, network polling, wake
checks, an idle sweeper, herdr-remote.log and herdr-remote-lan.json).
None of it runs in the server this binary fronts:

- Only electron/main.ts calls `configureHerdrRemote` (the remembered
  hosts' pairing links, userData) and hands the per-launch token to its
  own windows over IPC (`herdr-remote-info`). That is Electron's
  in-process APIServer; bin/server.mjs, the Node child here, never
  configures a tunnel and never discloses its token.
- The native desktop app has its own Go port of the tunnel and of the
  loopback proxy (desktop-native/internal/herdr/remote_*.go) and never
  calls this server's route.
- It writes no database rows. Its files (log, LAN candidates) are
  written only by a configured tunnel.

So every request this server gets ends in one of Node's refusals, and
that is the whole of what moves:

| Request | Node | Go |
| --- | --- | --- |
| HTTP, path parseRemotePath rejects | 404 `{"error":{"code":"not_found","message":"unknown remote path"}}` | same |
| HTTP, well-formed path (right token) | tunnelFor throws: 404 `{"error":{"code":"unknown_host","message":"Remote herdr is not available"}}` | same |
| WS, pathname under the prefix, rejected | close 4404 `unknown remote path` | same |
| WS, well-formed | close 4404 `unknown host` | same |
| revoked device | 403 `device_revoked` / close 4403 | same (the server's usual check) |

The tunnel, the relay and LAN protocol, the frames, the timers and the
files stay in Electron's in-process Node: nothing in this server could
reach them, and Electron runs no Go. They move when Electron does (it is
frozen; native desktop already has them in Go).

### What runs in Go

internal/herdrremote:

- A per-launch token (24 random bytes, base64url, as Node's), never
  disclosed. `ALMA_TEST_HERDR_REMOTE_TOKEN` overrides it, in Go and in
  Node (one line in index.ts), so the contract suite can send a
  well-formed path to both.
- `ParseRemotePath`: parseRemotePath line for line (the same regexes,
  jsurl.DecodeURIComponent for decodeURIComponent, a constant-time token
  compare).
- HTTP: GET, POST, PUT, PATCH, DELETE (HEAD through GET) on
  `/api/herdr-remote/{*rest}`, group `herdr-remote`, parsing
  `r.RequestURI` as Node parses `req.originalUrl`.
- WebSocket: server.go matches `terminal.Pathname(r.RequestURI)` on the
  prefix (Node's `url.pathname.startsWith`) before the registry, checks
  the revoked device, accepts and closes 4403/4404 as Node does. Node's
  search never changes the answer (the pathname holds no `?`), so the
  pathname alone is parsed.

Kill switches: `ALMA_NODE_HERDR_REMOTE_HTTP=1` (the route is not
registered), `ALMA_NODE_HERDR_REMOTE_WS=1` (the socket is proxied);
`ALMA_GO_ROUTES=-herdr-remote` turns both off.

### Parity notes and defers

Defers to Node (the request is proxied unchanged):

- HTTP whose target does not start, case-sensitively, with
  `/api/herdr-remote/`: Express's `app.use` matches case-insensitively
  and without the slash, but the global JSON and form parsers skip only
  a case-sensitive `req.path` match, so a body there may get their 400
  first (recorded: `POST upper bad json -> 400`).
- A target with bytes outside 0x21–0x7E or a `#`; a `Content-Encoding`
  header (express.raw inflates or refuses it before the handler:
  `POST gzip -> 400`); a body over express.raw's 30mb.
- What the registry's pattern does not match: `/api/herdr-remote/`
  alone, an empty segment (`//`), a param that does not decode (Node then
  answers not_found).
- OPTIONS (cors() answers it) and methods other than the five.
- A socket whose target is not origin-form (`//…`, absolute), or whose
  Host has characters other than `[A-Za-z0-9.:-]` (Node builds
  `new URL(req.url, 'http://' + host)` from it).

Found on the way, both front-door divergences of the whole server, not
of this route (left as they are, recorded here):

- net/http answers 400 itself to a request target with a malformed
  escape (`%zz` in the path) before any handler or the proxy; Node
  passed it to Express (here: not_found / close 4404). The golden uses
  escapes that are well-formed but are not UTF-8 (`%ED%A0%80`,
  `%C0%80`, `%E0%A4`) for the decode failures instead.
- The proxy re-escapes a backslash in the path (`\` → `%5C`,
  ReverseProxy's `URL.RequestURI()`), so Node sees another path: a
  socket at `/api\herdr-remote\…` that Node closes 4404 stays open
  behind the proxy. Go's own handler answers it as Node does; the
  contract checks that case only in node and go modes.

### Results

Contract TestCtHerdrRemoteGo (testdata/herdr-remote-go.golden.txt,
recorded in node mode on mac1, raw TCP requests so every target goes out
exactly as written): 47 paths over GET (case and slash variants, bad and
near tokens, host shapes, every allowed herdr, screen, chrome and
simulator path and their near misses, encoded slashes, dot segments,
backslashes, escapes that are not UTF-8, a query), HEAD, POST (JSON, bad
JSON, gzip, identity, form), PUT, PATCH, DELETE and a conditional GET,
with every header; the same paths and dot-segment, query and encoding
variants as sockets with their close codes; a revoked phone over HTTP
and WS. TestCtHerdrRemoteUnknownPath and
TestCtHerdrRemoteSocketUnknownPath stay as they were.

| Mode | TestCtHerdrRemote* |
| --- | --- |
| node | green (recorded) |
| go | green |
| go-proxy | green |
| `ALMA_NODE_HERDR_REMOTE_HTTP=1 ALMA_NODE_HERDR_REMOTE_WS=1` | green |

**Sabotage:** ParseRemotePath without its `..` check ⇒ red in go (the
`a..b`, `a%2e%2eb` and `x/../y` answers turn unknown_host / `unknown
host`), green with both kill switches.

**Unit tests:** herdrremote_test.go (parseRemotePath's cases, the HTTP
answers and defers, the socket's ownership). tsc and
electron/herdr-remote's vitest are green.

## Channel-bot brains in Go (Telegram, Discord, Feishu, WeChat)

Status: **Telegram implemented** (`internal/telegrambridge`, ported from
Node 8485775d2, origin/main on 2026-11-19; the mirrored files last changed
in 0169d24c1). **Discord implemented** (`internal/discordbridge`, ported
from Node 5ce94c2bd, which is the first-chunk reply fix). **Feishu / Lark
implemented** (`internal/feishubridge`, ported from Node origin/main
2fd3904c5; feishu-bridge.ts last changed in 5ce94c2bd). WeChat still runs
its brain in Node.
The wires and routes from B19, B20 and B95 remain Go's.

### What is already Go's, and what the brain is

- Telegram (B19): the Bot API wire (`/__alma_go/telegram-wire`), the
  getUpdates long poll, test-telegram and detect-telegram-users.
- Discord (B20): the gateway and REST, through the discord.js seams.
- Feishu and WeChat (B95): the lark-cli routes and the QR login.

The brain is what stays in Node: `telegram-bot.ts` (2940 lines) plus
`message-bridge.ts` (2707), `discord-bot.ts` + `discord-bridge.ts` (3157),
`feishu-bot.ts` + `feishu-bridge.ts` (2263), and `weixin-bot.ts` +
`weixin-bridge.ts` (2173). The brain does four jobs:

- maps a chat to a thread;
- starts or steers the turn over `/ws/threads`;
- replies on `generation_completed` / `generation_error` / `generation_stopped`;
- serves the live-state routes, such as GET `/api/feishu/status` and
  `/api/weixin/status`.

### Why a bot cannot be split per update

All of a bot's turns share one set of in-memory state in its bridge:

- `activeGenerations`, with the typing loop, the idle watchdog and the
  tool-wait recovery timers;
- `steeredThreads`, `recentlySentThreads`, `recentlySentMessages` and
  `lastDeliveredAssistantMsgId`;
- `staleIdRetryCount`.

The bot object holds a second set:

- `groupHistory` and `lastBotReplyTime`;
- `activeTopicId`;
- the owner username and `allowedUserIds`;
- the media-group buffer;
- the chat-log appends done inside `sendMessage`.

Handling some updates in Go and the rest in Node would split this state.
A steer could then reach a thread whose turn the other process started,
and a reply could be sent twice or never. The rule is the one the task
sets: one process owns a bot's brain, chosen at startup.

### Seam (Telegram first, the same shape for the other three)

`TelegramMessageBridge` moves to Go as `internal/telegrambridge`. Its
`/ws/threads` client follows `internal/cron/ws.go`: it reconnects after 3
s, as Node's does, and on close it sends `⚠️ <reason>` to every open
generation (`cleanupAllGenerations`).

**Go owns:**

- `getOrCreateMapping` (`channel-mapping.ts`) and the steer or
  generate decision;
- the slash commands (`/start`, `/new`, `/threads`, `/thread`, `/stop`,
  `/model`) and the model-picker callbacks (`mp:`, `ms:`, `mb`);
- `activeGenerations`, the typing loop, the 30 s idle watchdog (5 min, or
  15 min after a tool call) and the tool-wait recovery;
- `handleGenerationCompleted` and `deliverResponse`:
  - the "tool already sent to this chat" check against the thread in the DB;
  - stripping the early-ack text;
  - suppressing `HEARTBEAT_OK` and "(sent)" replies;
  - truncating to 4000 characters;
  - `sendReply`'s paragraph split, with 500–2000 ms delays;
  - `sendGeneratedImages` and `sendFilesFromToolResults`;
- `handleGenerationError`:
  - the stale `msg_` itemId strip, with one retry;
  - the string-too-long move to a fresh thread;
  - the `出了点问题[model: …]：…` text.

**Node keeps, called from Go as `/__alma_go/telegram-rt` ops:**

- **Update preprocessing (`TelegramBot.handleUpdate`)**: group detection
  and its LLM queue, media downloads, the stranger-DM refusal, and owner
  learning. Node hands Go a finished `{chatId, userId, text, parts,
  topicId, isVoiceInput, ...}` in place of calling `onMessage`.
- **`sendMessage` and the other send methods**: they write
  `groupHistory` and the chat logs as a side effect, so they stay in the
  bot. Go calls one `send` op. The wire under it is already Go's.
- **The calls that depend on an LLM or on Node**: voice transcription,
  TTS and `convertToOpus`, `detectAndReact`, `detectCommitment`,
  `shouldSendVoiceSmart`, `fatigue`, and the `ephemeralContext` builder
  (platformHint, peopleContext, group history and rules, sender profile,
  link auto-fetch). Go calls one `context` op per turn.
- **The pending callbacks for the in-process Node tools**:
  `tools/createThread.ts`, `tools/setReaction.ts` and `tools/sendVoice.ts`
  call `setPendingSwitchCallback` / `setPendingReactionCallback` /
  `setPendingSendVoiceCallback` on the bridge object. In go mode Node keeps
  a stub bridge, and its callbacks call a Go op.

**Other pieces:**

- **The server.ts call sites**: 35 `this.messageBridge` call sites (pin,
  unpin, group send/photo/document/video, the status reads) become calls to
  the Go bridge, behind the same stub.
- **Kill switch**: `ALMA_NODE_TELEGRAM=1` gives Node the whole brain, as
  today. Go then starts neither its ws client nor its bridge.
- **Discord, Feishu and WeChat**: these follow with `ALMA_NODE_DISCORD`,
  `ALMA_NODE_FEISHU` and `ALMA_NODE_WEIXIN`. Their status routes move with
  their bridges, because they read live bridge state.

### Thread-state rules (postmortems 011 and 012)

- The Go bridge is a `/ws/threads` client, like the Node one. It never
  writes ChatLayout state, so ledger rules 1–5 do not reach it.
- Rule 7 applies: completion side effects (the reply and the commitment
  follow-up) are gated on `reason !== 'reset'` and are never hung on a
  bare `thread_generating:false`.

### Telegram, as built

- **Ownership, chosen at startup.** Go's `telegramChildEnv` gives the Node
  child `ALMA_GO_TELEGRAM_BRAIN=1` only when the telegram group is on and
  `ALMA_NODE_TELEGRAM` is not 1 (any inherited value is stripped). Node
  reads it once (`useGoTelegramBrain`) and deletes it. Then
  `MessageBridge.start()` starts the TelegramBot (the update
  preprocessing) and registers a brain with Go through
  `/__alma_go/telegram-brain {op:'start'}`. Each `onMessage`,
  `onCommand`, `onCallbackQuery` and the send-voice tool callback is posted
  to Go (`message`, `command`, `callback`, `voice-sent`) instead of running
  in Node. Go starts a `/ws/threads` client per brain. Without the flag,
  Node runs the whole bridge as before, and Go starts nothing.
- **Go → Node: `/__alma_go/telegram-rt {op:'bridge', id, call, args}`**,
  on a client with a 15-minute timeout (voice, TTS and media can be slow).
  The calls are:
  - the bot's send methods (`bot`, whitelisted), which keep the chat-log
    and group-history side effects;
  - `transcribe`, `fatigue`, `workspace`, `react`, `turn-input` (the
    ephemeralContext builder and image parts), `image-parts`,
    `commitment`;
  - the voice calls `voice-smart`, `voice-send`, `voice-fallback`;
  - `deliver-media` (generated images and tool files), `images`
    (watchdog recovery), `log-sent`;
  - `create-thread`, `update-thread`, `callbacks` and `clear-callbacks`
    (the pending callbacks of the in-process tools), the model picker's
    `picker-providers`, `picker-provider` and `set-default-model`;
  - the error recoveries `strip-item-ids` and `fresh-thread`.

  The mapping SQL (`channel_mappings`) and the thread and message reads
  run in Go. Thread writes go through Node's databaseService, so the DB
  layer stays one.
- **WS concurrency.** Deltas are handled inline. The synchronous prefix of
  `generation_completed` (responseSent, toolStatus, the DB tool-wait check,
  AttemptCompletion) also runs inline, so a later frame sees the same
  state as in Node. The rest, and `generation_error`, run in goroutines.
- **Test hook.** `ALMA_TEST_TELEGRAM_SPLIT_DELAY_MS` replaces
  `sendReply`'s 500–2000 ms pause between paragraphs, on both sides.
  contract.sh sets it to 0.

### Contract (`ct_telegram_brain_test.go`, `telegram-brain.golden.txt`)

The test runs against the B16/B19 Bot API mock and mockllm, with the
classifiers answered `none`/`NO`. It covers:

- `/stop` while idle and `/threads` with no chats;
- a short turn, and a long reply split into three messages;
- `/threads`, `/new <title>`, `/thread <n>` (back to the first chat), a
  missing thread and an unknown command;
- the typing indicator per step, and the number of LLM turns.

Two known nondeterminisms are handled in the test:

- `/threads` ties: switching stamps two mappings in the same millisecond,
  and Node's order is then SQLite's. The list is recorded sorted, without
  numbers, and `/thread` picks its number from the list just sent.
- `/new`'s inherited thread ID is normalised.

Node quirk kept for parity: a text part's first chunk arrives inside the
full message (DeltaTracker's first frame), not as a delta, so the
accumulated reply drops it ("Short answer" is sent as "answer"). Go
mirrors the same accumulation; fixing it is a Node change for both.

Results: the golden was recorded in node mode, stable across two runs.
go passes three times out of three, and go-proxy and kill-switch
(`ALMA_NODE_TELEGRAM=1`, no `[TelegramBrain]` line in the log) pass. B19
stays green.

Sabotage check: with the split threshold raised to 2000 in Go, go mode
fails with "long: 1 of 3 sends", while go-proxy and kill-switch, where Node
owns the brain, still pass. The change was then restored.

What stays Node-only, with Node as the fallback: the whole of
`TelegramBot.handleUpdate` (group detection and its LLM queue, media
groups, downloads, owner learning). The server.ts group-send, pin and
leave call sites keep calling the Node bot directly, as they do today.

### Discord, as built

- **Ownership, chosen at startup.** Go's `discordChildEnv` gives the Node
  child `ALMA_GO_DISCORD_BRAIN=1` (next to `ALMA_GO_DISCORD_URL`) only when
  the discord group is on and `ALMA_NODE_DISCORD` is not 1. Inherited
  values are stripped. Node reads it once (`useGoDiscordBrain`) and deletes
  it. `DiscordBridge.start()` then starts the DiscordBot and registers a
  brain through `/__alma_go/discord-brain {op:'start'}`. The bot's
  `onMessage` and `onCommand` are posted to Go (`message`, `command`).
  `ALMA_NODE_DISCORD=1` keeps the wire and the brain in Node.
- **Go owns:**
  - the `channel_mappings` SQL (guild channels map `group`, DMs map the
    user), the busy-thread overlap, and the turn over `/ws/threads` with
    source `discord`;
  - the slash commands `help`/`start`, `new`, `stop` and `model`; an
    unknown command goes in as a DM-style message, as in Node;
  - the typing loop (5 s, 10-minute cap) and the 30 s generation
    watchdog (5 or 15 minutes idle);
  - the early send at the first substantive tool call, and the final
    reply: AttemptCompletion, the early text stripped, the dedup of
    tool-sent text and of `sent`-status replies, file paths, and the reply
    to the user's message in guilds or when overlapped;
  - the commitment follow-up turn, and the error summary.
- **Go → Node: `/__alma_go/discord-rt {op:'bridge', id, call, args}`**
  (15-minute client). The calls are:
  - `bot` (`sendTyping` and `setReaction` only);
  - `send`, the 2000-character split and the send dedup map, which the
    `/api/discord` routes share;
  - `inbound` (the chat log and the owner's selfie shortcut);
  - `workspace`, `create-thread`, `update-thread`;
  - `turn-input` (parts, images, files, people profile and avatar cache,
    ephemeral context);
  - `commitment`, `model-menu` (components), `chat-log`;
  - `media` (voice replies, generated images, tool files) and
    `fallback-image`.
- **Reply text.** The reply equals the assistant's full text, with the
  first chunk included. A turn's first row (`message_added`) already
  carries the first text chunk, and deltas only follow it. Go counts frame
  text per message id beyond what deltas counted (`countedText`, as
  bridgeEvents' `addBridgeFrameText`). The final reply reads the DB row's
  text parts, so it never depends on the stream.
- **Stays in Node, with Node as the fallback:** the whole DiscordBot
  (gateway, filters, the should-respond classifier and its debounce,
  attachments and transcription, component interactions such as the model
  menu's select), and voice/TTS.

### Contract (`ct_discord_brain_test.go`, `discord-brain.golden.txt`)

Scripted gateway (`ctDiscordGateway`, loopback) and the REST mock from B20;
nothing reaches discord.com. The user's people profile and avatar are
pre-created in the sandbox HOME, so the bridge never fetches the CDN. The
steps are `/help`, `/stop` while idle, a mentioned short turn, a long reply
in two messages (asserted equal to the full mock text, "long full true"),
`/model`, `/new <title>` and an unknown command. The test also records the
renamed `Discord: owner` thread and the number of LLM turns.

Test notes:

- A guild turn's ephemeral context holds the channel's earlier messages,
  so the mock rules are ordered with the later step's marker first.
- Each step settles 2.5 s, past the bridge's 2 s finally timer, so the
  next message does not overlap a finished turn.
- `/api/threads` hides channel threads; the titles are read with
  `showExternal=true`.
- The test switches the bot off and waits for the gateway to close, so
  `TestDiscordNotConnected` after it still finds no bot.

Results:

- The golden was recorded in node mode with Node 5ce94c2bd (the reply
  includes the first chunk), stable across two runs, "long full true".
- go passed three times out of three, with `[DiscordBrain]` in the
  server log. go-proxy passed, and so did kill-switch
  (`ALMA_NODE_DISCORD=1`, no `[DiscordBrain]` line). B20, B91 and
  `TestDiscordNotConnected` stay green in every mode.

Sabotage check: with Go's reply no longer quoting the user's message in
guilds (`isGroupChat` dropped from the replyTo condition), go mode fails at
"short" on the missing `message_reference`. go-proxy and kill-switch still
pass. The change was then restored.

### Feishu / Lark, as built

- **Ownership, chosen at startup.** Go's `feishuChildEnv` gives the Node
  child `ALMA_GO_FEISHU_URL` and `ALMA_GO_FEISHU_BRAIN=1` only when the
  feishu group is on and `ALMA_NODE_FEISHU` is not 1 (inherited values are
  stripped). Node reads them once (`goFeishuBrain.use`, the generic
  `createGoBrainWire` in `channels/go-brain-wire.ts`) and deletes them.
  `FeishuBridge.start()` then starts the FeishuBot (lark-cli event consumer)
  and registers a brain through `/__alma_go/feishu-brain {op:'start',
  platform}`; one brain per brand (`feishu`, `lark`). `onMessage` and
  `onCommand` are posted to Go. On stop, Node posts `stop` and waits for it
  before unregistering, because Go takes the typing reactions back through
  the bot while it stops.
- **Go owns:** the `channel_mappings` SQL for the brand, the busy-thread
  overlap (`Feishu: user` / `Feishu Chat`), the turn over `/ws/threads`
  with source = brand, the Chinese slash commands, the 30 s watchdog, the
  "Typing" reaction as typing indicator, the early send at the first tool
  call (as a reply when in a topic), the final reply and its dedup (tool
  sent text, `sent`-status replies, file paths, the reply-to retry without
  replyTo), and the `❌ 错误: ` summary. The /ws/threads client reconnects
  with 1–30 s backoff.
- **Go → Node: `/__alma_go/feishu-rt {op:'bridge', id, call, args}`**
  (10-minute client): `bot` (sendMessage, sendMessageWithOutcome,
  addReaction, removeReaction, sendPhoto, sendFile only), `inbound` (chat
  log and the NSFW shortcut), `workspace`, `create-thread`,
  `update-thread`, `turn-input` (reply quote, hints, history, profiles,
  people, images), `chat-log`, `tool-result-files`.
- **Stays in Node, with Node as the fallback:** the whole FeishuBot: the
  lark-cli process and its event consumer, event dedup and full-message
  fetch, group mention detection and group history, media/file/audio
  downloads and transcription, and every send (they keep the group history
  and state-file bookkeeping). lark-cli is a local binary with its own
  daemon; moving its process management buys nothing for the brain.
- Commands cannot be reached from real events (the bot prefixes every
  text, so it never starts with `/`); Go's commands are covered by unit
  tests.

### Contract (`ct_feishu_brain_test.go`, `feishu-brain.golden.txt`)

The fake lark-cli of B95, patched at test time: `event consume` follows an
events file the test appends to, `api DELETE` answers, and the log keeps
escapes. Nothing reaches open.feishu.cn. Steps: a DM short turn, a DM long
reply ("long full true"), a group message naming alma (answered as a
`/reply` to it), `/help` typed as a message (a turn) and a stream error
(`❌ 错误: …`), each with its Typing reaction added and removed; then the
thread titles and LLM turn count.

Results: the golden was recorded in node mode, identical on mac2, mac1 and
WSL. go passed three times out of three (`Started (brain in Go)` in the
log), go-proxy passed, and kill-switch (`ALMA_NODE_FEISHU=1`, no brain
line) passed. Sabotage: with Go's group reply-to dropped, go mode fails at
"group" (`/messages` instead of `/messages/om_in3/reply`); go-proxy still
passes. Restored.

### WeChat (Weixin), as built

- **Ownership, chosen at startup.** Go's `weixinChildEnv` gives the Node
  child `ALMA_GO_WEIXIN_URL` and `ALMA_GO_WEIXIN_BRAIN=1` only when the
  weixin group is on and `ALMA_NODE_WEIXIN` is not 1 (inherited values are
  stripped). Node reads them once (`goWeixinBrain.use`) and deletes them.
  In brain mode `WeixinBridge.connectWebSocket()` opens no /ws/threads
  socket; it registers the bridge and posts `/__alma_go/weixin-brain
  {op:'start'}`.
- **The reply is a promise.** WeixinBot awaits `handleMessage()` (its
  typing loop runs meanwhile) and sends what it returns. In brain mode Node
  keeps `{resolve, reject, media}` under a `reqId` and posts `{op:'message',
  reqId, conversationId, text, mediaTypes}`. Go settles it with the bridge
  call `deliver {reqId, text?, mediaFiles?, voiceFile?, tts?}`; a `deliver`
  without `reqId` (a turn that outlived its watchdog, or a steered turn's
  adopted reply) is sent by `bot.sendReply`. Node makes the voice buffer
  (a voice file Go found, or TTS of the text when Go says so).
- **Go owns:** the `channel_mappings` SQL for weixin and the thread title,
  the workspace stamp, the turn over `/ws/threads` (source = weixin) and
  steering a busy thread, the commands (/help, /new, /threads, /thread,
  /stop, /model), the idle watchdog (5 min, 15 min after a tool call; a
  detached turn's reply is delivered late, up to 2 h), the early send at
  the first tool call and the final reply without it, the dedup of a
  completion, the reply's files (file parts written to tmp, paths in tool
  output and in the text, audio as a voice file) and the error summaries.
- **Go → Node: `/__alma_go/weixin-rt {op:'bridge', id, call, args}`**:
  `deliver`, `send-text` (the early send), `turn-input` (the user parts
  with the downloaded media), `workspace`, `create-thread`,
  `update-thread`, `model-choices`, `set-model`.
- **Stays in Node, with Node as the fallback:** the whole WeixinBot: QR
  login and credentials, the ilink long poll and its cursor, debounce,
  context tokens, media download/decrypt (AES, SILK) and transcription,
  typing tickets, every send and media upload, and TTS. These are the
  transport and its crypto; the brain needs none of it.

### Contract (`ct_weixin_brain_test.go`, `weixin-brain.golden.txt`)

The test serves a fake ilink API (getupdates hands out the test's
messages, sendmessage is recorded) and writes `weixin-state/
credentials.json` pointing at it; nothing reaches ilinkai.weixin.qq.com.
Steps: a short turn, a long reply ("long full true"), a tool turn (early
send, then the rest), /help, a message starting with a path (a turn),
/stop with nothing running, /new, /threads, /thread 2, /thread 9, /model,
/model 1, a stream error; then the thread titles and LLM turn count.

The `/threads` order is a tie in Node itself (`setActiveChannelMapping`
stamps the deactivated and the new mapping in the same millisecond), so
the test checks the list as a set and `/thread 2` against the second
entry listed; the failing stream's retries are not counted (distinct
prompts only).

Results: the golden was recorded in node mode on mac1 and matched in node
mode on WSL. go passed three times out of three (`[WeixinBrain]` lines in
the log), go-proxy passed and kill-switch (`ALMA_NODE_WEIXIN=1`, no brain
lines) passed. Sabotage: with Go no longer stripping the early-sent text
from the final reply, go mode fails at "tool" (`Let me check that
first.\nChecked: …` instead of `Checked: …`). Restored.

## What still needs Node (inventory, 2026-11-19, Node 7a0760b3e)

Every place where a Go-driven turn or route still calls into Node, with
its class: **1** portable now (pure logic Go can mirror, or a pattern
already proven elsewhere); **2** portable with a narrow callback (Go owns
the flow, Node answers one call); **3** stays in Node, with the reason.
Order inside a class is by how many turns it keeps out of Go.

### Re-measured 2026-11-20 (origin/main 18e2d68da)

Measured from one full go-mode contract run's server log (WSL, 585 Go
turns; built-in providers only, no plugin installed for most tests).
What is left is no longer whole turns but per-turn callbacks and the
groups whose state still lives in Node:

- **Turns: done.** 585 streamed in Go, 4 in Node, each a forced edge case
  (2× `b5:custom-headers-shape`, `provider-unavailable`, `prepare-error`).
  Subagents: 50 in Go, 0 in Node. Hermes is Go's (ae11c0605).
- **Go-side fallbacks per run:** `[GoMemoryRetrieval] fallback` 97 (fixed,
  see below), `[recipes] evaluated in Node` 28, `[GoTaskResolve] taskresolve:
  node` 4, `[GoTurnRefs]` 2, threads-http "generation running" 3, genctl
  personal-main 2, Hummingbird / Guide / SkillAnalysis (toolgen) 1 each.
- **`/__alma_go/*` callbacks per run** (what keeps Node on the hot path):
  turn/row 2233, personal-host 1995, refs-effect 1124, crystal 961,
  memory-status 948, threads-rt 776, turn/task-run 722,
  turn/tool-context/open 583, turn/finish 582, turn/finalize 519,
  telegram-rt 304, settings-written 286, providers-written 223,
  team-write 209, plugins 188, turn/compact 136, turn/bash 136,
  turn/validate 131, turn/task 101, mcp-state 99, proxy/prepare 71.

Ranked (value ÷ size), for "Node only when a plugin needs it":

1. **Memory retrieval with no tool model (done, 2026-11-20).** With query
   rewriting on and no tool model, toolmodel.Resolve deferred because a
   plugin provider *might* decide auto-detection, so the whole retrieval
   went to Node (97 per run, every turn of a user who set no tool model
   and has no openai/anthropic/google key). It now answers null while
   Node says its plugin registry is empty (nodebridge's pluginSet, the
   same word GET /api/providers trusts); this also covers every other
   toolmodel.Resolve caller (titles, goal, bash gate, ToolSearch, git AI,
   consult, Telegram detection). Kill switch `ALMA_NODE_TOOL_MODEL_PLUGINS=1`.
   Found on the way: a retrieval Go defers after its "retrieving"
   progress (Rewrite, the query embed, a vector mismatch, the search)
   sends `memory_retrieval_progress` "retrieving" twice, once from Go
   and once from Node. The defers left after this fix are rare; moving
   the progress event after the last defer point would close it.
   Test: TestCtMemoryRewriteNoToolModel (golden recorded in node mode;
   go mode also proves from the server log that no fallback ran).
2. **memory-status (done, 2026-11-20, "memory-status in Go" below).**
   Every memory read and every retrieval asked Node `isReady()` (948 per
   run). Readiness is `initialized && !error && rebuild != rebuilding`;
   Go already runs the rebuild (B70) and tells Node each step. Go now
   asks Node for `{initialized, error}` only until Node says initialized
   with no error (once per Node child), and reads the rebuild half from
   the progress it last handed Node. No Node change.
3. **Per-turn lifecycle: turn/row, finish, finalize, tool-context/open,
   task-run, compact, bash, validate** (~5000 per run). Slice 1, the
   stream row touch, is in Go ("Stream row touch in Go" below). Node still owns
   the generation registry entry, tool contexts and the stream row's
   ledger write. Largest win, largest change: the generation registry
   and the tool-context hooks must move first (postmortem 011/012 rules
   apply to every broadcast).
4. **personal-host (1995), refs-effect (1124), crystal (961),
   threads-rt (776)**: Node-held runtime state for the personal agent,
   refs effects, Crystal and the threads realtime fan-out; each a group
   port of its own. personal-host's two read ops (threadExists,
   threadMetadata: 1780 of its ~2000 calls) are now Go DB reads
   ("personal-host thread reads in Go" below); the rest is costed there.
5. **recipes (28), taskresolve (4)**: recipe evaluation and the
   plugin-auth check; small, low traffic.
6. **Stays in Node (3):** plugin tools/hooks/providers, ACP, local ML
   (transformers.js embeddings, sherpa/whisper TTS and STT), DOCX/PDF
   conversion.

| Piece | Where Node is reached | Class | Notes |
| --- | --- | --- | --- |
| goModelAdmission: deepseek, azure, openrouter, moonshot, volcengine, zai-coding-plan, kimi-coding-plan, ollama | Task subagents and compaction summaries on these providers run their model loop / summary in Node (`provider-type:*`) | 1 | ai-model.ts's getRawAIModel and server.ts's getAIModel build these the same way, and Go's typedModel already builds them for turns. Ported below ("goModelAdmission widened"). |
| goModelAdmission: google | same | 2 → done | ai-model.ts (a preferred subagent model, a summary model) wraps the fetch in the thinkingLevel fallback, server.ts's turn model (the parent model a subagent inherits) does not; Go cannot tell which object Node would have used without Node saying so. Ported below ("google admission"): the run says so. |
| goModelAdmission: cloudflare-ai-gateway | same | 2 → done | ai-model.ts throws "Unsupported provider type" for it; a Go build would succeed where Node fails. Ported below ("cloudflare admission"): only getAIModel's build reaches Go. |
| goModelAdmission: opencode-go, claude-subscription | same | 2 → done | the model depends on a session id (x-opencode-session / the per-thread metadata.user_id) that differs between the parent's model (threadId) and ai-model.ts's (none / 'alma-default'). Ported below ("session admission"): Node sends the inherited model's thread; a preferred claude-subscription model stays in Node. |
| goModelAdmission: aihubmix | same | 2 → done | the AIHubMix catalog lookup is Node's, and only server.ts adds the 128K anthropic-beta header. Ported below ("aihubmix admission"): Node sends the catalog answer and which builder it is. |
| goModelAdmission: copilot | same | 2 → done | Copilot tokens: Go builds the turn model only while it owns them (B101); ai-model.ts builds it differently (createOpenAI, Responses by Copilot's catalog). Ported below ("copilot admission"): inherited and summary models only. |
| goModelAdmission: plugin, ACP providers | subagents in Node; compaction already lends Node's model (C9) | 3 | plugin runtime (getSDKConfig/fetch live in the plugin host); ACP agents are processes. |
| PUT /api/threads/:id/goal, the opening turn | setGoalCore → startGoalTurn → Node's generateChatResponse, so the first goal turn streams in Node | 1 | Ported below ("PUT goal's opening turn from Go"), on the continuation's path (62419b567). |
| Semantic search in /turn/prepare (the activity recorder's relevance path for a non-greeting) | `getRelevantActivityContext(activityStore, activityEmbedder, …)` | 3 | corrected 2026-11-19: ActivityEmbedder is local only (`localEmbeddingService`, transformers.js multilingual-e5-small), so there is no API-embedder case; memory retrieval's embedder is already Go's (retrieveMemoriesInGo). |
| MCP tool schemas | prepare sends each MCP tool's definition | 1, not worth it alone | re-checked 2026-11-19: jsonSchemaToZod → zod → JSON Schema is pure and Go could mirror it against a recorded golden, but Node still builds every MCP tool object (getMCPToolSet: the catalog, wrapToolsWithHooks, execute), so a Go-built declaration saves only the bridge bytes. Node cannot tell whether Go's build matches its own without serializing and hashing its definition, which is the work being saved. No turn moves; do it together with moving the MCP tool set out of Node's catalog. |
| Models without function calling (`b3:no-function-calling`) | Node adopted the turn (hermesToolMiddleware) | 1 → done (ae11c0605, "Hermes (no-function-calling) result" below) | still the only stream blocker left for database providers (goTurnStreamBlocker). @ai-sdk-tool/parser 5.1.4's dist is ~15k lines (the hermes protocol's system prompt, rjson, schema coercion, a streaming XML tool-call parser); the system prompt and tool-call text would have to match byte for byte, and unlike a callback a stream cannot fall back mid-turn once Go has sent deltas. Only a user-unchecked function-calling capability reaches it, so the turn share stays low: keep it in Node until the parser has a contract golden of its own (recorded prompt + chunked XML replies). |
| recordError | /turn/trace rebuilds the JS error for agentTracingService | 2 → done | Ported below ("turn error trace"): Go writes the op's error_name / error_message from the raw stream error and its TurnError; Node keeps the rejection ledger. |
| Transport cut mid-stream (TurnError for a body cut off) | Go's `unexpected EOF` / ECONNRESET reached Node as a plain error: not retried, generation_error with a stack | 2 → done | Ported below ("turn cut error"): Go maps it to undici's `TypeError: terminated` and captures it the way readUIMessageStream's onError does. |
| Pre-stream 4xx / RetryError detail (op row) | TurnError has no requestBodyValues; deserializeError leaves lastError a plain object | 2 → done | Ported below ("turn error detail"): Go sends the request body, and Node rebuilds lastError as an Error. |
| rearview (provider visit, turn end) | Node memory ledger, Node its only writer | 2 → done | Go owns the ledger (go-bridge(rearview ledger)); Node's turns, subagents and support sessions forward their marks over `/__alma_go/rearview-node`. |
| Telegram `handleUpdate` preprocessing | telegram-rt ops | 2 → slices 1–5d done; what is left is voice transcription (3) | Moved slice by slice ("Telegram handleUpdate in Go" below): callback_query routing, the group ledger (state.json), owner learning, the detection queue, reactions, emotion and sticker indexing, the private chat logs, all media downloads and emitDetected's text and voice branches (5d) are Go's with its state and next steps. Voice transcription needs the local whisper/sherpa runtime (3). |
| Presentation create / render tools | tools/presentation.ts in Node, through /turn/tool | 1 (low value) / 3 | re-checked 2026-11-19: the turn is already Go's (the tools run as a /turn/tool callback), so porting moves no turn. PresentationValidate (validation.ts, pure) and PresentationCreate (a mirror of the zod presentationSchema, schema.ts) are class 1 but only save the callback; Upsert, Render and Review need pptxgenjs (compiler.ts), LibreOffice and the vision model (3). The catalog tools are Go's already (native_presentation.go). |
| ACP: subagent sessions, approval/question dialogs, tool part store | cleanupSessionForProvider, /__alma_go/acp-hooks, /turn/acp-continue | 2 (low value) / 3 | re-checked 2026-11-19: turns' agents are Go's (B102), and approval/question already go to Go's toolapproval/userquestion when those groups are on (the hooks are only their fallback). Left: message-content (Node saves the tool part's row and broadcasts message_updated), reported-window and effort-levels (Node's in-memory caches its context-window and model-picker code read), cancel-questions (the fallback's), acp-continue (Node saves the continuation row with the turn's insert options). Each is one call per tool result or turn and moves no turn; they go when Node's readers of those caches and its row writes do. ACP Task subagents (agentExecutor → acp-session-manager.ts, a second process manager in Node) are class 3 with the subagent loop: see the plugin/ACP admission row. |
| Team host submit writes (a member post Team Alma does not answer) | team-host-rt `submit` op wrote the audit and the row | 2 → done | Ported ("Team host listener: submit writes in Go" below): Go writes both in one transaction; Node keeps only `submit-added` (index + message_added broadcast) and every post Team Alma answers. |
| TTS (Read Aloud, Telegram voice) | tts group | 3 | sherpa-onnx-node and the MLX engine workers (native runtimes). |
| Local embeddings | B81 download op, embedder | 3 | @huggingface/transformers (transformers.js, onnxruntime-node). |
| Plugin tools and hooks | /turn/tool, plugin hooks | 3 | plugin runtime: the plugins' JS runs in Node's plugin host. |
| Attachment conversion (DOCX, PDF) | recordTurnAttachments / processFilePartsToText | 3 | mammoth and the PDF reader are JS libraries. |

### memory-status in Go (go-bridge(memory-status))

Ported from Node 6f993ee55 (origin/main on 2026-11-20); memory-service.ts
and server.ts's /__alma_go/memory-status unchanged since.

- **What moved.** memoryService.isReady() for the memory reads, the turns'
  retrieval, the sleep cycle, data export and GET /api/memories/status
  (`internal/memories/readiness.go`). `initialized` and
  `initializationError` are set once, by initialize() in Node's database
  boot, and never change for that Node process; the rebuild state is Go's
  (B70). Go asks Node (`/__alma_go/memory-status`) until it hears
  initialized with no error, keeps that for the Node child it heard it
  from (nodechild's Starts: a restarted Node is asked again), and answers
  the rebuild half from the last step Node accepted (`Rebuild.nodeStatus`,
  set when a progress push succeeds), so Go and Node agree on the window
  even while a push is in flight.
- **Still asks Node every time:** an initialization error (never latched);
  the rebuild not Go's (no Rebuild wiring, the memories group off or
  go-proxy, or a rebuild Go handed to Node, `nodeOwned`).
- **Kill switch.** `ALMA_NODE_MEMORY_STATUS=1` (Go's env).
- **Contract.** `ct_memory_status_go_test.go`,
  `memory-status-go.golden.txt` (node mode, recorded twice, identical).
  Reads (status, list, stats, search) before, during and after a rebuild
  held on its first embedding (mockllm `HoldEmbeddings`): 503 with
  serviceStatus rebuilding:true during, 200 around it. In go mode the log
  proves Go asked Node at most once in the test (`[GoMemoryStatus] asked
  Node`) and latched; under the kill switch no `[GoMemoryStatus]` line.
- **Results (2026-11-20).** Golden recorded in node mode on WSL, node
  compare on mac1 identical; go ×3 green (0 asks in the test, 1 since
  boot), go-proxy green, go with ALMA_NODE_MEMORY_STATUS=1 green, with
  TestCtMemoriesRebuildB70 in every run. Sabotage (Ready ignoring the
  rebuild) goes red: the "rebuilding search" read is served and blocks on
  the held embedding. vet and `-race` unit tests green (memories, mockllm,
  dataexport).

### Stream row touch in Go (go-bridge(turn-touch)), lifecycle slice 1

Ported from Node 6f993ee55; go-turn-bridge.ts and server.ts's turn paths
unchanged on origin/main since (the one server.ts change, f67d476bc, is
the team host's submit-added op).

- **What moved.** Before each streaming row Go asked Node
  `/turn/row {op:'touch'}` for `{aborted, injectedParts}` (the most
  frequent lifecycle call). Node already pushes `turn_aborted`; it now
  also pushes `turn_injected` when send-photo queues a part for the
  turn's row (`GoTurnBridge.injected(messageStorageId)` from
  tryInjectImageIntoInflightMessage), and says so in the begin body
  (`touchPush`). Go skips the touch while no `turn_injected` came since
  the last one and the last one is under a minute old (the touch also
  resets Node's idle timer, 30 min; a minute keeps it fed). A skipped
  touch still honours a pushed abort. Logged once per turn: `[turn-touch]
  turn T: stream row touch answered in Go`.
- **Still asks Node:** the first streaming row; after `turn_injected`;
  after a minute; after a failed touch; an older Node without `touchPush`.
- **Kill switch.** `ALMA_NODE_TURN_TOUCH=1` (Go's env), or
  `ALMA_NODE_TURN_ROW=1`.
- **Found on the way.** A Go turn re-marshalled send-photo's injected
  file part as `{type, mediaType, filename, url}`; Node writes `{type,
  filename, mediaType, url}`. `ai.UIMessagePart` now keeps
  `FilenameFirst` from the source object (TestFilePartKeyOrderRoundTrips).
  This was older than the slice: it also failed under the kill switch.
- **Contract.** `ct_turn_touch_go_test.go`, `turn-touch-go.golden.txt`
  (node mode, recorded twice, identical): a held reply streams, send-photo
  injects into it mid-stream, the row holds the picture and the caption
  before END, then stop. In go mode the log must show a skipped touch;
  under the kill switch it must not.
- **Results (2026-11-20, WSL).** Golden recorded in node mode twice
  (mac1), identical; node, go ×3, go-proxy and go with
  ALMA_NODE_TURN_TOUCH=1 green, with TestCtTurnRowGo in every run; a
  wider go run (`Turn|Photo|File|Gallery|Attach|Image`) green. Sabotage
  (Runner.Injected a no-op) goes red: the picture never reaches the
  streamed row ("timed out ... holds the picture and END"). vet green;
  `-race` green for ai, turns, threads, nodebridge, except
  TestRunLongOneWordStreamFinishes and TestSubagentLongOneWordStreamFinishes,
  whose 20 s bound the race detector exceeds on WSL on origin/main too
  (33–37 s); without -race they take 3–4 s. tsc 147 (baseline), vitest
  go-turn-bridge + threadStateLedger 121 passed.
- **Re-measured** below: turn/row 2233 → 1772 per run.

### Re-measured after the touch slice (2026-11-20, d01485bd9)

One full go-mode contract run (WSL, 587 Go turns, all green), every
`/__alma_go/*` request counted at Go's client (a temporary RoundTripper,
not committed): 10514 in all. Against the 18e2d68da inventory:

- **turn/row 1772** (was 2233): reindex 599, first 574, touch 560 (was
  ~1020: now the first streaming row of each turn only), stopped 39.
- **Unchanged lifecycle calls:** turn/tool-context/open 585 (one per Go
  turn), turn/finish 585, turn/finalize 520, turn/task-run 722 (event 514,
  record 94, call 67, finish 47), turn/compact 136, turn/validate 131,
  turn/bash 129, turn/tool-context/close 69, turn/task 101 (begin 54,
  run-setup 47), turn/steering 32, turn/tool 30, turn/trace 27.
- **Other groups:** refs-effect 1128, threads-rt 687 (deleted 577),
  settings-written 290, telegram-rt 301, providers-written 224,
  personal-host ops in the top 60: stateChanged 141, cron 42 (1995 before its thread reads moved), team-read 136,
  activity/state 137. memory-status no longer appears (948 before).
- The Node tool entries that open contexts were called 213 times in all
  (tool 30, bash 129, task 54), so at most 213 of the 585 turns need their
  contexts: slice A below takes at least ~370 calls off every run.

### Lifecycle slicing: the generation registry and tool-context hooks move to Go (design, 2026-11-20)

Ported from Node 6f993ee55 (drift checked before each push). The calls
left per Go turn and what holds each in Node:

| Call | Per run | What Node does there | Holds it in Node |
| --- | --- | --- | --- |
| turn/tool-context/open | 585 | `setSubagentContextForThread` / `setBashStreamingContextForThread` for the turn | nothing: every Node tool entry (/turn/tool, /turn/bash, /turn/task, /turn/ptc) already opens them at its first call (`openContexts`), and only Node tools read them |
| turn/finalize | 520 | opens the finalize window (every stop of the thread waits for the finish), answers the ingredients (generationRequestedAt, selections, side-channel results) | the window: `stopGeneration`, prepareTurn's supersede and Node-side stop callers are in Node and read `activeGenerations` |
| turn/finish | 585 | finalizeTurn's broadcasts and side effects (usage, notifications, memory summarization, suggestions, skill extraction), the retry shell, unregister + `thread_generating:false` | the registry entry (`activeGenerations` is still Node's map, Go's genreg mirrors it), the retry shell, plugin/notification side effects |
| turn/task-run | 722 (event 514, record 94, call 67, finish 47) | a Go-run subagent's ops (touch, rearview, its row) | the subagent context (`getSubagentExecutionInfo`) and the task registry |

Slices, each landing on its own with a kill switch; each keeps the
postmortem 011/012 rules (below):

- **A. Lazy tool-context/open** (`go-bridge(tool-context-lazy)`). Node says
  `lazyContexts: true` in the begin body when it has the open hook; Go's
  runner then skips `/turn/tool-context/open`. Nothing else changes: the
  first Node tool opens the contexts with the same message id (set once at
  beginStream, not changed by steering), stop and supersede do not need
  them open (`closeGenerationContext` reads the registry; release clears
  what is there). Kill switch `ALMA_NODE_TOOL_CONTEXT_OPEN=1` (Go).
  Broadcasts: none added or changed.
- **B. The registry entry becomes Go's** (B31's deferred step). Today
  prepareTurn sets `activeGenerations` and `isGenerating:true` in one tick
  and Go's genreg mirrors it (gen-set ack before the stream). Go owns the
  entry: Node's map becomes a pure mirror written from Go's `gen-set` /
  `gen-clear` frames; every Node reader goes through `genMirrorRead`
  (already there for close, stop, busy, live check, cron stop) with Go's
  answer authoritative and no fallback to the Node map once Go is caught
  up. The retry shell and the shutdown clear keep going through
  `[GenSet]`. Kill switch `ALMA_NODE_GEN_REGISTRY=1`. Tests: the B28–B31
  goldens plus a stop-during-retry and a supersede-during-finalize golden.
- **C. Stops of Go turns in Go.** With B, every stop of a thread whose
  generation Go owns is decided in Go (user stop, supersede, cron stop,
  shutdown); Node's `stopGeneration` asks Go first. The finalize window
  then lives in Go (a stop waits on the turn's local finalize), so
  `/turn/finalize` carries only the ingredients; generationRequestedAt and
  selections go in the begin body, and the call is made only when the turn
  ran a Node tool with a side-channel result. Kill switch
  `ALMA_NODE_TURN_FINALIZE_WINDOW=1`.
- **D. finish.** Go writes the end state (`isGenerating:false`,
  `thread_generating` with `reason` unset — only resets carry
  `reason:'reset'`) and the usage broadcast; Node keeps the side effects
  that need plugins/notifications through one fire-and-forget push that
  carries no state Go needs back. The retry shell (empty stream, backoff,
  token-limit compaction) is ported first as its own sub-slice, since a
  finish that Node adopts must not have broadcast completion. Kill switch
  `ALMA_NODE_TURN_FINISH=1`.
- **E. task-run.** Go-run subagents' touches answered in Go like the
  stream row touch (push for aborts), leaving rearview and the row.

Postmortem 011/012 rules each slice keeps:

- No overloaded broadcast: a completion (`generation_completed`,
  `thread_generating:false` after a turn) and a reset/sync are separate
  events; a reset carries `reason:'reset'` and clients gate completion
  side effects on `reason !== 'reset'` (`isTurnTransition`).
- Every live write Go makes to a row is a live write in the renderer's
  ledger (message deltas and `message_updated` of the in-flight row);
  deletions and rollbacks broadcast so the client tombstones.
- Path replacement stays atomic (one SQLite transaction for truncate,
  insert, activePath append); no slice splits it.
- Test plan per slice: golden recorded in node mode twice; go ×3, go-proxy,
  go under the kill switch; a sabotage run; vet and `-race`; tsc ≤ 147;
  vitest for the touched files plus `src/lib/threadStateLedger.test.ts`.

### Lazy tool-context/open (go-bridge(tool-context-lazy)), lifecycle slice A

Ported from Node 6f993ee55 (go-turn-bridge.ts, server.ts unchanged on
origin/main d01485bd9 for these paths).

- **What moved.** Go's runner called `/turn/tool-context/open` once per
  turn as it started (B26). Node now says `lazyContexts: true` in the
  begin body when it has the open hook, and the runner skips the call
  (logged `[tool-context] turn T: contexts left to Node's first tool`).
  The first Node tool entry opens them, as it already did when the call
  failed. No broadcast added or changed; the registry is untouched.
- **Kill switch.** `ALMA_NODE_TOOL_CONTEXT_OPEN=1` (Go's env).
- **Contract.** `ct_tool_context_lazy_go_test.go`,
  `tool-context-lazy-go.golden.txt` (node mode, recorded twice,
  identical): a Task whose subagent runs Bash; its subagent events
  (message added, delta, completed) reach the client and the rows match.
  The log proves who opened the contexts in each mode.
- **Results (2026-11-20).** mac1: node ×2 identical; go ×3, go-proxy, go
  under the kill switch green (twice). Sabotage: Go always opening goes
  red on the log check; Node's first tool not opening goes red on the
  golden (`subagent events` empty), so the golden does depend on the
  contexts. vet green; `-race` turns + nodebridge green (LongOneWordStream
  pair run without -race, as before); vitest go-turn-bridge +
  threadStateLedger 122 passed; tsc 147. A wider run
  (`Subagent|Task|Bash|Turn|B2[4-9]|B3[01]|Gen|ToolContext`) green in go
  and node (WSL); TestTurnPromptCache failed once on mac1 at load ~20 and
  passed alone in go and under the kill switch, and in the WSL run.

### Go's registry answers every entry (go-bridge(gen-registry)), lifecycle slice B

Ported from Node 9ddee2c1d (server.ts, generation-registry.ts and
go-turn-bridge.ts unchanged on origin/main 7c3560ead).

- **What moved.** B28–B31 let Go's genreg answer `genMirrorRead` only for
  a thread Go is in (a bridged controller, a Go-owned entry, a claim);
  every other thread, and every reader that went straight to
  `activeGenerations`, was Node's. Now, with the bridge link up, every
  reader that decides something asks Go: the B28 sites (close, stop,
  busy, live check, cron stop, takeover) answer for every thread
  (`genRegistryRead`, logged `[GenRegistry] <site> thread T: Go's entry,
  unchecked|agrees`), and the direct reads go through `genHas` /
  `genHolds` / `genController` (file attach and delivery, voice note,
  goal busy/claim/post-turn, fold and steer's bg-resume checks, the
  steer-queued follow-up, prepareTurn's generating/supersede/stop checks,
  bg-resume deferral, subagent resume, startup recovery, the personal
  agent's steer, go-turn-bridge's `ownsThread`, and the retry shell's
  after-error and after-backoff checks). Go's answer stands whenever Go
  has applied the thread's frames; while Node's own write is in flight
  (not acked) Node's map is the newer state and answers (logged as
  in flight, not a warning). A sampled compare that disagrees is Go's and
  warned `[GenRegistry] … DISAGREES`.
- **What stays in Node, honestly.** The entries are still created in
  Node: prepareTurn and the retry shell set the AbortController (tools,
  bash and subagents listen on its signal) and each set/delete goes to Go
  as a numbered frame (B31's "a pure mirror is not literal"). Node keeps
  the controller objects for abort, `.signal`, the shutdown clear, the
  sync frames' source, the full-state compare, turn_run's gid and
  genSetAcked's own-write check, and B31's `deleted` guard. Moving the
  writes themselves into Go is what slices C and D do with the stop and
  finish.
- **Kill switch.** `ALMA_NODE_GEN_REGISTRY=1` (Node's env, inherited from
  Go): B31's gate comes back and no `[GenRegistry]` line is logged.
- **Broadcasts.** None added or changed; the retry shell's stop keeps
  its `generation_stopped` and bare `thread_generating:false` (a user
  stop, not a reset).
- **Contract.** `ct_lifecycle_b_test.go`, recorded in node mode before
  the slice (twice, identical): `lifecycle-stop-retry.golden.txt` (503s
  until the retry shell backs off with a new controller; a stop there
  ends the turn: three provider requests, no retry, the user row on the
  path) and `lifecycle-supersede-finalize.golden.txt` (an edit of the
  second user message while its Go turn is held in the finalize window,
  `ct-hold-finalize`; the held turn completes, the edit replaces the
  exchange). In go mode the log proves the stop and the retry's give-up
  were Go's answers; under the kill switch, that none was.
- **Results (2026-11-20).** node: recorded, then compared green (both
  goldens). WSL: go ×3 and a wide run (`TestCtGen|TestCtLifecycle|
  TestCtTurn|Steer|Goal|Cron|Retry|Stop|Supersede|Delete|BgResume|
  ToolContext`) green in go, go-proxy, node and go under the kill switch;
  the wide go log has 509 `[GenRegistry]` lines, none DISAGREES, five
  in-flight answers (Node's own delete not yet acked). Sabotage: Go's
  genreg skipping Node's delete of a Node-owned entry turns
  `TestCtLifecycleStopDuringRetry` red (the retry shell does not give up:
  Go still names its generation). mac1: vet green; `-race` genreg, turns,
  nodebridge green; vitest go-turn-bridge + generation-registry +
  threadStateLedger 142 passed; tsc 147.

### The finalize window is Go's (go-bridge(finalize-window)), lifecycle slice C

Ported from Node 6718249da (server.ts and go-turn-bridge.ts; origin/main
moved to 9b2effe12 meanwhile with no change to either window site).

- **What moved.** Node opened the finalize window (`/turn/finalize`) and
  deferred every stop of the thread until `/turn/finish` returned. Now
  every stop of a live Go turn asks Go first (`turns/finwindow.go`
  `Runner.StopGate`): Go-served stops and supersedes in-process
  (`genctl.serveStop` / `serveSupersede`), Node's `stopGeneration`, the
  generate_response steer/claim and prepareTurn's start through
  `/__alma_go/turn/stop-gate` (`goTurnBridge.stopGate`, one call per
  turn, later callers wait on the same answer). Go answers `waited` when
  the window is open (after the finish; bounded at 15 s), else `claimed`
  (the window never opens: that turn's finalize stays Node's one tick),
  or `gone`. finalizeTurn's ingredients come with the begin
  (`finalizeWindow {perfOffsetMs, generationRequestedAt, selections}`);
  `/turn/finalize` (`ingredientsOnly`, no window) is called only when the
  row has an unfinished tool part (side channel), a Recall changed the
  selections (`selectionsChanged` on the tool answer) or the begin had
  none. Node keeps only the window's tail: from a finish carrying
  `finalizeByGo` to the end of its broadcasts (`openFinishTail`).
  `ctFinalizeHold` now holds inside Go's window.
- **Kill switch.** `ALMA_NODE_TURN_FINALIZE_WINDOW=1` (Go's env): no
  `ALMA_GO_TURN_STOP_GATE_URL`, no `finalizeWindow` in the begin, Node's
  window as before; StopGate answers `claimed` without a claim.
- **Broadcasts.** None added or changed: a stop in the window still lands
  as the idle reset after the finish.
- **Contract.** `ct_lifecycle_c_test.go`, `lifecycle-stop-finalize.golden.txt`
  (recorded in node mode twice, identical): a user stop while the Go turn
  is held in its finalize window; the turn completes untouched, the stop
  is the reset after it. With the slice on the log shows one stop-gate
  wait, no ingredient call to Node and the finalize written in Go; slice
  off, none of the first two.
- **Results (2026-11-20).** node: recorded twice, identical. WSL
  (mac1 and mac2 over their load caps): Lifecycle go ×3 green; the wide
  set (`TestCtGen|TestCtLifecycle|TestCtTurn|Steer|Goal|Cron|Retry|Stop|
  Supersede|Delete|BgResume|ToolContext`) green in go, go-proxy, node and
  go under the kill switch. Wide go log: 2 stop-gate waits, 38 claims, no
  ingredient call to Node, no window bound hit, no DISAGREES; kill switch:
  no waits, no DISAGREES. Sabotage: StopGate claiming an open window
  turns `TestCtLifecycleStopInFinalize` and
  `TestCtLifecycleSupersedeInFinalize` red (the stop lands in the window).
  vet green (turns, threads, server, nodebridge, contract); `-race`
  threads, nodebridge, server green, turns green but for the two
  stream_long timing bounds on WSL under -race (green without -race;
  they fail the same on the base 3149f878d under -race on WSL, twice:
  TestRunLongOneWordStreamFinishes 25.8/27.1 s, TestSubagentLong…
  31.6/30.7 s — the host, not slice C);
  vitest go-turn-bridge + generation-registry + threadStateLedger 148
  passed; tsc 147.

### goModelAdmission widened (deepseek, azure, openrouter, moonshot, volcengine, zai-coding-plan, kimi-coding-plan, ollama)

- **What moved.** server.ts `goModelAdmission` admitted only the completions bridge's types (custom, openai, anthropic). It now also admits `GO_ADMISSION_TYPED_PROVIDER_TYPES` (electron/go-subagent-bridge.ts, `goModelAdmissionType`). For these types ai-model.ts's getRawAIModel (a Task's named model) and server.ts's getAIModel (the inherited parent model) build the same object, and Go's `typedModel` (internal/turns/providertypes.go) already builds it for turns. So a Task subagent on one of them runs its model loop in Go (`[Subagent …] runs in Go`), and compaction summarizes with Go's model instead of lending Node's (C9). No Go change.
- **Fallbacks (stay in Node):** azure without a baseURL (`azure-no-base-url`: createAzure needs the resource endpoint); the other blockers (custom headers, proxy port, plugin/ACP) unchanged. google (thinkingLevel fallback only in ai-model.ts), cloudflare-ai-gateway (ai-model.ts throws), opencode-go and claude-subscription (session ids differ between the two builders), aihubmix (catalog lookup, 128K beta header only in server.ts) and copilot (token owner) stay class 2.
- **Kill switch.** `ALMA_NODE_MODEL_ADMISSION=1` (Node's env) admits only custom/openai/anthropic again.
- **Contract.** `ct_model_admission_test.go`, `model-admission.golden.txt` (node mode, recorded twice, identical): deepseek, openrouter, moonshot, volcengine, zai-coding-plan, kimi-coding-plan (Anthropic wire) and ollama, each with the Task naming the model and with the parent running on it. Each subagent request's path, sorted body keys, scalars, auth headers, message roles/parts and tool names, plus the parent's follow-up carrying the subagent's text. The server log check: go mode runs all 14 subagents in Go; go-proxy, node and the kill switch run none. Azure is left out (ai-model.ts has no test fetch for it, so node mode would resolve a fake host). Sabotage: openrouter built with the deepseek client in Go → go mode red on the openrouter lines (stream_options, assistant text content).

### PUT goal's opening turn from Go (go-bridge(goal-start))

- **What moved.** B31's goalSetGo wrote a new goal and let threads-rt `goal-written` broadcast it and run startGoalTurn, so the opening turn was Node's generateChatResponse and streamed in Node. Now, for a new goal whose model (`body.model || thread.model`) is a prefixed string, `goal-written` carries `goStarts: true` and Node only broadcasts. Go then releases its write gate and sends startGoalTurn's turn itself: user message `Work toward this goal until it holds:\n\n<condition>`, source 'goal', no metadata, flag `goalStart`. It goes through `threads.Service.StartTurn`, the continuation's path (62419b567): a `genreg.ClaimIdle` claim taken only while the thread is idle, then a generate_response to Node's handler, so the turn streams in Go. Node's handler drops a `goalStart` turn when a generation it registered first holds the thread, as it does for `goalContinue`.
- **Outcomes.** busy in Go → `started:false`, as startGoalTurn's busy check. A send that never reached Node → threads-rt `goal-start` (startGoalTurn with goBusy=false). An unprefixed or non-string model, Go turns off (no StartTurn), or the goal group off (ALMA_NODE_GOAL=1) → Node's goal-written starts it as before.
- **Kill switch.** `ALMA_NODE_GOAL_START=1` (Go's env).
- **Contract.** TestCtTurnGoal's golden already pins the opening turn (PUT body, goal_updated before the user message, the message text, no metadata); unchanged. Its log check now expects `[Goal] thread <a>: opening turn started from Go` once, and 3 of a's turns streaming in Go (was 2), in go mode; 0 and 2 under the kill switch; none in go-proxy and node. Unit: goalstart_test.go (frame, busy, unsent, models).

### google admission (go-bridge(google admission))

- **What moved.** `goModelAdmissionType` admits google. Which builder Node uses depends on the call site. A Task's preferred model (task.model or an agent profile's) comes from ai-model.ts's getRawAIModel, whose fetch is `wrapFetchWithGoogleThinkingLevelFallback`. The parent model a subagent inherits, and every DB summary model of the main turn's compactions (auto, manual, turn-start), come from server.ts's getAIModel, which has no fallback. A subagent's compaction step stays in Node (its getAIModelByProviderId summary model). The narrow piece Go lacked is just "which one": `goSubagentModelFlags(providerType, preferred)` adds `googleThinkingLevelFallback: true` to the run request (agentExecutor's and go-task-run's), and Go's `subagentModel` passes it to `typedModel`, whose google branch then wraps the fetch in `googleThinkingLevelFallback` (already ported for plugins and opencode-go). Compaction specs carry no flag, matching getAIModel.
- **Parity fix in the fallback.** Go's retry re-marshalled the body from a `map[string]any` (sorted keys). It now parses and writes with jsonx, so key order and numbers are JSON.parse/JSON.stringify's and `thinkingLevel` goes last in thinkingConfig (`{...rest, thinkingLevel}`). This also applies to the plugin and opencode-go google paths.
- **Kill switch.** `ALMA_NODE_GOOGLE_ADMISSION=1` (Node's env); `ALMA_NODE_MODEL_ADMISSION=1` also keeps google in Node.
- **Contract.** `ct_google_admission_test.go`, `google-admission.golden.txt` (node mode, recorded twice, identical), with three variants: the Task names the model; the parent runs on it; an agent profile pins it with reasoningEffort high. In the profile variant the subagent's first request carries `thinkingBudget:32768`, the mock answers Google's 400 "Thinking budget is not supported", and the resend carries `thinkingLevel:"high"`. Log check: go mode runs all 3 in Go; node and go-proxy run none; both kill switches keep all 3 in Node (`provider-type:google`, counted per subagent since Go's Task run and executeAgent's fallback each log it). go ×3, go-proxy, both kill switches green. Sabotage: Go's googleModel ignoring the flag → go mode red on the profile variant (1 request, the 400 ends the subagent, the parent gets no subagent text). Unit: the key-order case in TestGoogleThinkingLevelFallback; vitest `admits google under its own kill switch…`.

### aihubmix admission (go-bridge(aihubmix admission))

- **What moved.** `goModelAdmissionType` admits aihubmix, so a Task subagent on it runs its model loop in Go and a turn's compaction summarises with Go's model instead of lending Node's (C9). Node's two builders differ in two places. Both look the model up in AIHubMix's catalog and use the Responses API when it lists a responses endpoint (or the provider says isResponseAPI). Only server.ts's getAIModel adds `anthropic-beta: output-128k-2025-02-19` for Claude 3.7; ai-model.ts's getRawAIModel (a Task's or profile's model) does not. Node keeps the lookup and tells Go the answer. `goSubagentModelFlags(type, modelId, preferred)` (now async) returns `aihubmixResponses` from the cached catalog and `aihubmixNoOutput128k` for a preferred model. Both go on the subagent run request (agentExecutor's and go-task-run's). `goSummarySpec` (now async) adds `aihubmixResponses` to an admitted summary spec. Go reads them in `subagentModel` and `planCompactInput` (`TurnStartSummaryModel.AihubmixResponses`), then `aihubmixModel` skips the beta when `AihubmixNoOutput128K` is set.
- **Kill switch.** `ALMA_NODE_AIHUBMIX_ADMISSION=1` (Node's env); `ALMA_NODE_MODEL_ADMISSION=1` also keeps aihubmix in Node.
- **Contract.** `ct_aihubmix_admission_test.go`, `aihubmix-admission.golden.txt` (node mode, recorded twice, identical). It reuses B101's catalog mock. There are four subagents, claude-3-7-sonnet and ct-gpt-r (catalog: responses), each pinned by the Task and inherited from the parent. A manual compaction runs on a ct-gpt-r thread. For each subagent request it records the path, sorted keys, scalars and headers (app-code, anthropic-beta), and it records the parent's follow-up. pinned 3.7 sends no beta and inherited 3.7 does. ct-gpt-r and its summary call go to /v1/responses. Log check: go mode runs all 4 in Go, with the compaction in Go (`Go compacts`) and no `[compactcallback]` lend. The kill switch keeps 4 in Node (`provider-type:aihubmix`) and lends the summary call once. node and go-proxy run none in Go. Passed: go ×3, go-proxy, both kill switches, and neighbours (B101, model admission, google admission, C5, C6). Sabotage, both red in go mode: (1) the summary spec's flag ignored makes the summary path wrong; (2) the 128K beta sent for a raw build gives the pinned 3.7 lines `anthropic-beta=…`. Unit: b6_test `aihubmix claude 3.7 raw`; vitest `admits aihubmix under its own kill switch…`.

### rearview ledger (go-bridge(rearview ledger))

- **What moved.** The Go server owns the rearview ledger while the rearview group is Go's: the open chains, the queue and its 500 ms flush, the count, the milestone, the hourly-stale sweep, and the only writes of `rearview/ledger.jsonl` and `meta.json` (`internal/rearview/ledger.go`, RearviewLedger's twin: the same line shape and key order, `rv_` ids, minute times, meta keeping the user's ackedMilestone, a bad meta.json disabling the ledger).
  - Go sets `ALMA_GO_REARVIEW_URL`; `rearview.useGoServer` then forwards begin/visit/end (waypoints checked first) and ack to `/__alma_go/rearview-node` on one promise chain, in call order, and loads nothing itself. Node's readers (its /api/rearview routes, the reference provider, the support export) `await rearview.syncFromGo()` first: the chain drains, Go writes its queue out and answers the folder, count and milestone.
  - Go's own readers (the /api/rearview routes, B84's search) flush and hold the files; ack and freeze hold them alone. Go's support sessions mark the ledger directly instead of over `/__alma_go/rearview/chain`.
  - A milestone shows Node's Electron notification over `/__alma_go/rearview/milestone`.
  - Known divergence: Go keeps open chains across a Node restart (they close as `?` when reopened or after an hour), where Node lost them.
- **Kill switch.** `ALMA_NODE_REARVIEW_LEDGER=1` (Go's env): Node owns the ledger and Go reads it through `/__alma_go/rearview` as before.
- **Contract.** `ct_rearview_ledger_test.go`, `rearview-ledger.golden.txt` (node mode, recorded twice, identical). Five turns: a plain reply, Bash then TaskOutput, a turn whose provider answers 400 (its chain stays open) followed by another on its thread (the first closes as `?`), and a Task subagent running Bash. It records each new line oldest first (chain, mark, whose thread, keys, id/time shape, entry/:id), the count's and stats' growth, and the ack. TestCtSupportB75, TestCtRefsSearchB84 and the TestRearview* tests also pass in every mode. Log check: go mode logs `[Rearview] the ledger is Go's` and no failed forward; the kill switch and go-proxy do not.

### copilot admission (go-bridge(copilot admission))

- **What moved.** `goModelAdmissionType` admits copilot, so a Task subagent that inherits a copilot parent model runs its model loop in Go and a turn's compaction summarises with Go's model instead of lending Node's (C9). That model is server.ts's getAIModel (createCopilotSDK: chat completions, Responses for GPT-5 and later but gpt-5-mini, createCopilotFetch's headers and x-initiator), which Go's `copilotmodel.go` already builds for turns (B102). No Go change.
  - ai-model.ts's getRawAIModel builds a preferred copilot model (a Task's or agent profile's) with createOpenAI on the stream-fixing fetch and picks Responses by Copilot's model catalog (`copilotService.isModelUsingResponses`), so it stays in Node (`raw-build:copilot`).
  - copilot is admitted only while Go owns the accounts (`ALMA_GO_COPILOT_URL`; else `copilot-accounts-in-node`).
- **Kill switch.** `ALMA_NODE_COPILOT_ADMISSION=1` (Node's env); `ALMA_NODE_MODEL_ADMISSION=1` also keeps it in Node.
- **Contract.** `ct_copilot_admission_test.go`, `copilot-admission.golden.txt` (node mode, recorded twice, identical). A fake GitHub account and token exchange on the suite's auth mock, which hands `/api.githubcopilot.com/{chat/completions,responses}` to mockllm. Three Task variants inherit a copilot parent (gpt-4o, claude-sonnet-4.5 with its anthropic-beta, gpt-5.2 over Responses), then a manual compaction on a copilot gpt-4o thread. For each request it records the path, sorted keys, scalars, auth headers, message items, tool names and Copilot's headers (the user-agent's runtime masked). Log check: go mode runs all 3 in Go with the compaction in Go and no lend; the kill switch keeps all 3 in Node (`provider-type:copilot`) and lends the summary once. node and go-proxy run none in Go.

### session admission (go-bridge(session admission))

- **What moved.** `goModelAdmissionType` admits opencode-go and claude-subscription, so a Task subagent on either runs its model loop in Go and a turn's compaction summarises with Go's model instead of lending Node's (C9). Both types name a session after the thread a model was built for: opencode-go's `x-opencode-session` (none: a random `alma-<uuid>` per model), claude-subscription's cloaking session key (`thread-<id>`, none: `alma-default`). server.ts's getAIModel gets the thread for a turn's model (the parent model a subagent inherits) and for every summary model; ai-model.ts's getRawAIModel (a Task's or agent profile's model) gets none.
  - Node: `goSubagentSession` sends `sessionThreadId` (the parent model context's thread) for an inherited model, nothing for a preferred one (agentExecutor, go-task-run). Go: `SubagentRequest.SessionThreadID` is the model's `ThreadID` in `subagentModel`, and `planCompactInput` builds the summary model with the compaction's thread. Go's empty session is random per model, as Node's.
  - A preferred claude-subscription model stays in Node (`raw-build:claude-subscription`): getRawAIModel sends no anthropic-beta header and uses the SDK's own base URL, which no test can reach. claude-subscription is admitted only while Go owns its tokens (`ALMA_GO_CLAUDE_SUB_URL`; else `claude-sub-tokens-in-node`).
  - The cloaking session lives in the process that cloaks: under the kill switch a Go turn and Node's subagent (or lent summary) have different claude sessions, as before this port.
- **Kill switches.** `ALMA_NODE_OPENCODE_GO_ADMISSION=1`, `ALMA_NODE_CLAUDE_SUB_ADMISSION=1` (Node's env); `ALMA_NODE_MODEL_ADMISSION=1` keeps both in Node.
- **Contract.** `ct_session_admission_test.go`, `session-admission.golden.txt` (node mode, recorded twice, identical). Three Task variants: an agent profile pins an opencode-go model (preferred: a random session, the same for both of the subagent's requests), the subagent inherits an opencode-go parent (the thread's session) and a claude-subscription parent (fake tokens from the suite's auth mock, which hands Anthropic's API to mockllm). Then a manual compaction on a thread of each type. For each request it records the path, sorted keys, scalars (claude's device and session ids masked), auth headers, message items, tool names and the named session; the claude session header must equal the parent's (outside the golden, and not under its kill switch). Log check: go mode runs all 3 in Go with 2 Go compactions and no lend; each kill switch keeps its type's inherited (and opencode-go's profile) runs in Node and lends its summary once.

### cloudflare admission (go-bridge(cloudflare admission))

- **What moved.** `goModelAdmissionType` admits cloudflare-ai-gateway, so a Task subagent on it runs its model loop in Go and a turn's compaction summarises with Go's model instead of lending Node's (C9). Only server.ts's getAIModel builds the type (the gateway path picks createAnthropic for `/anthropic`, createGoogleGenerativeAI for `/google`, else createOpenAI's Responses model), and Go's `typedModel` already builds it that way for turns (B6). ai-model.ts's getRawAIModel throws "Unsupported provider type", so a model Node would build with it never reaches a run: a Task naming one is refused (taskResolve's "is not available"), and an agent profile pinning one falls back to the parent's model (resolvePreferredBuiltinModel). `goSubagentPreferredBlocker` keeps a preferred cloudflare model in Node anyway (`raw-build:cloudflare-ai-gateway`), in agentExecutor and go-task-run. No Go change.
- **Kill switch.** `ALMA_NODE_CLOUDFLARE_ADMISSION=1` (Node's env); `ALMA_NODE_MODEL_ADMISSION=1` also keeps it in Node.
- **Contract.** `ct_cloudflare_admission_test.go`, `cloudflare-admission.golden.txt` (node mode, recorded twice, identical). Five Task variants: the Task names a cloudflare model (refused, no subagent); an agent profile pins one (the subagent runs on the parent's custom model); and the parent runs on each gateway route (anthropic, google, openai Responses) and the subagent inherits it. Then a manual compaction on a cloudflare `/anthropic` thread. For each subagent request it records the path, sorted keys, scalars, auth headers, message items and tool names, plus the parent's follow-up. Log check: go mode runs all 4 subagents in Go, with the compaction in Go (`Go compacts`) and no `[compactcallback]` lend. The kill switch keeps the 3 inherited ones in Node (`provider-type:cloudflare-ai-gateway`), runs the profile one in Go (custom) and lends the summary call once. node and go-proxy run none in Go.

### turn error trace (go-bridge(turn error trace))

- **What moved.** recordError's row half for a Go turn whose op Go owns (traceByGo). streamTurn's onError in Go (`onStreamError`) notes errored, then `opTrace.recordError` writes `error_name` / `error_message` the way agentTracingService.recordError did over what Node saw. A Go error goes through its wire TurnError, as /turn/trace's deserializeError rebuilt it: the name, else 'Error'; the message plus taskManager.ts's `formatCauseChain` (task_run.go's port); sliced to 2000 UTF-16 units. A provider's in-stream error object (a plain JS object in Node, `*jsjson.Object` in Go: the chat error chunk, the Responses `response.failed` event) takes the name it carries, else 'Object' (its constructor), and its message, else JSON.stringify of it (unless '{}', then '[object Object]'), with no cause chain. Go leaves any other value, and a message-less Error, to Node. /turn/trace then carries `errorTraced: true`, and server.ts's `recordStreamError` keeps only the context-window rejection ledger (recordRejection). /turn/trace also carries such an object as `rawError`, and Node hands it to recordStreamError as is. Before this, the bridge rebuilt it as an Error (deserializeError), and Node recorded 'Error' plus its JSON where node mode records 'Object' and its message. So the kill switches now match node mode too.
- **Kill switch.** `ALMA_NODE_TURN_ERROR_TRACE=1` (Go's env); `ALMA_NODE_TURN_TRACE=1` keeps the whole op in Node.
- **Contract.** `ct_turn_error_trace_test.go`, `turn-error-trace.golden.txt` (node mode, recorded twice, identical). It covers a chat stream ending in an error chunk and a Responses stream ending in response.failed. The retry shell makes 24 attempts of each, and each distinct op row (status, error_name, error_message) is printed with its count. Log check: in go mode at least one op per thread logs `[Trace] op O: error recorded in Go` (the first attempt; the retry shell's later attempts run in Node). With either kill switch, and in node and go-proxy, none does. Not covered: a 4xx before the stream (no onError; the retry shell's finalizeOpenOpsForThread stamps the row with formatGenerationError, including the stack) and a transport cut (Go's and undici's errors differ before this piece). Unit: `TestTraceRecordError` (cause chain, slicing, objects, kill switch); vitest `trace() records a step…` (errorTraced passes through).
- **Pass.** node record, then node compare: same; go ×3, go-proxy, `ALMA_NODE_TURN_ERROR_TRACE=1` and `ALMA_NODE_TURN_TRACE=1`: green (go: 1 of 24 ops per thread in Go; the rest 0). Sabotage: Go's 'Object' fallback made 'Error'. Go mode went red on exactly the Go-written op (`ops x1 … error_name=Error`), then reverted. tsc 145; vitest go-turn-bridge + threadStateLedger green.

### turn cut error (go-bridge(turn cut error))

- **What moved.** A Go turn's response body cut off mid-stream. In node mode undici errors the provider's pipe with `TypeError: terminated` (cause `SocketError` UND_ERR_SOCKET "other side closed", or ECONNRESET). streamText's onError never sees it, so there is no trace record and no rejection check. readUIMessageStream's onError captures it if nothing came first. The op ends "completed", and the retry shell's isRetryableError (isStreamTerminationError) retries it from the partial. In Go the SSE reader's `io.ErrUnexpectedEOF` / ECONNRESET came out as a StreamError part, went through onStreamError and reached Node as a plain `Error: unexpected EOF`. That was not retried, and generation_error carried its stack. Now `cutError` maps it, unless it is an APICallError, a cancel or a deadline (a failure before the response stays as it is). `onStreamError` captures it without the trace record, and `toTurnError` sends the undici shape. The retry itself (resume from partial) runs in Node, as before.
- **Kill switch.** `ALMA_NODE_TURN_CUT_ERROR=1` (Go's env).
- **Contract.** `ct_turn_cut_error_test.go`, `turn-cut-error.golden.txt` (node mode, recorded twice, identical). It covers a chat stream and a Responses stream, each cut by mockllm (`Cut: true`) after some text. It prints generation_error with stack frames stripped and the ids masked, and each distinct op row with its count. Log check: go mode logs `is undici's terminated` once per thread (the first attempt). go-proxy logs none. The kill switch logs none and skips the golden, because it brings back Go's unretried error, which node mode never shows. Unit: `TestToTurnErrorTransportCut` (EOF bare and wrapped, ECONNRESET, APICallError cause, cancel, io.EOF, kill switch).
- **Pass.** node ×2: same; go ×3, go-proxy, `ALMA_NODE_TURN_CUT_ERROR=1`: green. Sabotage: cutError matching io.ErrNoProgress instead of ErrUnexpectedEOF. Go mode went red on both cases (`generation_error {"error":"Error: unexpected EOF\n…`), then reverted. tsc 145; vitest go-turn-bridge + threadStateLedger green.

### turn error detail (go-bridge(turn error detail))

- **What moved.** A Go turn's API call error now reaches Node with what the AI SDK's APICallError carries. When the call fails before the stream (a 4xx, or a 5xx the SDK retried into a RetryError), the retry shell's `finalizeOpenOpsForThread` writes the op row with formatGenerationError. In go mode that row had no `requestBody:` line, because TurnError had no requestBodyValues, and it dumped a RetryError's lastError as JSON, because deserializeError left lastError a plain object. Now `toTurnErrorAsIs` sends an APICallError's `RequestBodyValues` as `requestBodyValues`, marshalled with jsjson in the body's own key order, on a RetryError's lastError too. `deserializeError` rebuilds `lastError` as an Error. The two halves go together. With the body on a plain-object lastError, isTokenLimitError JSON-stringifies it, matches "context window" in the system prompt and ends the turn as TOKEN_LIMIT_ERROR: the compact loop generation-error.ts warns about.
- **Kill switch.** `ALMA_NODE_TURN_ERROR_DETAIL=1`, read by Go (no body) and Node (lastError left a plain object).
- **Contract.** `ct_turn_error_detail_test.go`, `turn-error-detail.golden.txt` (node mode, recorded twice, identical). It covers chat 400, responses 400 and chat 500 (RetryError after 3 attempts) from mockllm. It prints generation_error and each op row with stack frames stripped and the host and date masked. Each row is compared up to a 160-char prefix of its request body; a RetryError row stops after lastError's first two lines, because there node mode's stacks fill the 2000-char slice. The kill-switch run skips the golden and checks that the 400 rows carry no request body. Unit: `TestToTurnErrorRequestBody` (key order, the RetryError's lastError, the wire form, the kill switch); vitest `a Go RetryError's lastError is an Error…` (also: as a plain object it counts as a token-limit error).
- **Pass.** node ×2: same, then node compare; go ×3, go-proxy, `ALMA_NODE_TURN_ERROR_DETAIL=1`: green. Sabotage, both red in go mode, then reverted: (1) Go sending no body makes the 400 rows show `responseBody:` where `requestBody:` should be; (2) Node leaving lastError plain turns the 500 into `Error: TOKEN_LIMIT_ERROR`. tsc 145; vitest go-turn-bridge + threadStateLedger green (119).

### Telegram handleUpdate in Go (go-bridge(tg handleUpdate))

Ported from Node 65b3cbc48 (origin/main on 2026-11-19); telegram-bot.ts,
message-bridge.ts and telegram-wire.ts last changed in 5ce94c2bd.

**Seam.** Go's getUpdates poll (internal/telegram) learns the bot's brain:
Node's `startGoPoll` sends `brain` (MessageBridge.startGoBrain's id, passed
to TelegramBot as `goBrainId`) on `{op:'start'}`. For each update of such a
bot the poll asks `telegrambridge.Service.Claim`. The batch still goes to
Node with `claim: [update_id…]`; Node's `ingestGoUpdates` advances its
offset and marks the seen set for every update (the transport stays in
Node), skips handleUpdate for the claimed ones, and answers
`go: [ids not seen before]`. Go then runs `Service.HandleUpdate` for those,
in batch order. A redelivered batch is therefore never handled twice, and
an old Node (no `go` in the answer) means Go handles nothing. Claim is false
for a brain Go does not hold, so Node's path (and its 410) is unchanged.
Each slice's kill switch is Go's env `ALMA_NODE_TG_<X>=1`;
`ALMA_NODE_TELEGRAM=1` keeps everything in Node (no brain, no claim).

**Still Node's, on purpose (transport).** The Bot API request composition
in the send methods (they write groupHistory and the chat logs), the
offset and the `seenUpdates` set (ingestGoUpdates), getMe at start, and the
Node pollLoop fallback when Go cannot poll (`defer`). The long poll itself is
Go's (B19).

**Map of handleUpdate (telegram-bot.ts), with the state each branch uses.**

| Branch | Reads | Writes / effects | Slice |
| --- | --- | --- | --- |
| `callback_query` | — | onCallbackQuery (the brain) | 1, **done** |
| `message_reaction` (handleReactionUpdate) | botId, lastPassiveReactionTime, groupHistory (last 5) | tool-model LLM (getEffectiveToolModel → getAIModelByProviderId: plugin providers possible), setReaction, lastPassiveReactionTime | 4 (sentiment) |
| forum topic | — | activeTopicId (read by every send method) | 2 |
| bot added to a group | botId | updateGroupMeta (groups/meta files), addToGroupHistory (System line), onMessage (the invite prompt) | 2 |
| owner learning | ownerId(), ownerUsername | ownerUsername, saveState (state.json, shared with groupHistory and lastBotReplyTime) | 2 |
| stranger DM | allowedUserIds | sendMessage refusal, onExternal `stranger_dm` | 2 |
| ignored group user | isUserIgnored (ignore list file) | updateGroupMeta, addToGroupHistory | 2 |
| group, every message | botId/botUsername, the directed flags | updateGroupMeta; media download (photo, document, video, voice, sticker); transcribeGroupVoice (whisper/sherpa); autoIndexStickerSet; addToGroupHistory; extractAndInjectLinkContent; debouncedEmotionAnalysis (LLM); maybePassiveReaction (LLM); ensureUserProfile, cacheUserAvatar, enrichUserProfile (profile files, getChatMember) | 2, 4, 5 |
| group, not directed | ownerUsername, reply_to.from | onExternal `owner_reply` / `owner_mention`; queueForDetection → 1.5 s debounce → processDetectionQueue (LLM; skippedMessages, lastBotReplyTime, groupHistory) | 2, 3 |
| directed / private | — | buildReplyContext, getForwardPrefix, downloadReplyPhoto | 5 |
| voice / photo / album / video / document / sticker | mediaGroupBuffer (800 ms) | downloads to ~/.config/alma/{groups,chats}/media, appendToChatLog, onMessage | 5 |
| text | botUsername | sender tag, @bot strip, onCommand or appendToChatLog + onMessage | 5 |

**Why the rest is not moved yet, and what each next slice needs.**

- **2, group ledger and owner detection.** `groupHistory` is read
  synchronously in about 30 places: the detection queue, the emotion and
  reaction classifiers, the turn's ephemeralContext builder in
  message-bridge.ts (`getRecentGroupMessages`,
  `getRecentGroupContextForUser`), and written by every send method (the
  bot's own lines). Moving it means: Go keeps the ledger (and state.json,
  which also holds ownerUsername and lastBotReplyTime, so the file has one
  writer), Node's readers become one async `group-history` call, and the
  send methods report their lines to Go. Owner learning goes with it, since
  saveState writes the three together. activeTopicId is read by every
  Node send method, so it moves only with the sends or as a value Go passes
  on each send.
- **3, detection queue.** Its LLM call can use a plugin provider
  (getEffectiveToolModel → getAIModelByProviderId), which only Node can
  build: Go would own the debounce and the queue and ask Node for the
  decision when the tool model is not Go-buildable (fall back, never
  diverge). Needs slice 2's ledger first.
- **4, sentiment, reactions and stickers.** Same tool-model constraint;
  autoIndexStickerSet writes the sticker index files and calls getStickerSet.
- **5, media download.** Portable (getFile + download through the wire Go
  already owns, written under the same media dirs with the same names), but
  each branch ends in appendToChatLog and onMessage with Node-built text;
  voice transcription stays Node's (3: local whisper/sherpa runtime).

**Slice 1: callback_query routing (done).**

- **What moved.** An inline keyboard press of a bot whose brain is Go's no
  longer goes through Node's handleUpdate and its `callback` post: Go's poll
  claims it and `HandleUpdate` calls the brain's `handleCallbackQuery`
  directly, with handleUpdate's guard (`cq.message.chat.id && cq.data`,
  JavaScript truthiness) and a log line
  `[TelegramBrain] callback_query <id> handled in Go`.
- **Kill switch.** `ALMA_NODE_TG_CALLBACK=1` (Go's env).
- **Contract.** `ct_telegram_updates_test.go` (TestCtTelegramUpdatesCallback,
  with a harness the next slices reuse), `telegram-updates-callback.golden.txt`
  (node mode, recorded twice, identical; the provider id masked as `<pid>`).
  It covers `mp:`, `ms:` (and the settings it writes), `mb`, an expired
  `ms:`, a press without data and one without its message (dropped), a
  redelivered batch (dropped by the seen set), and a press after it. Log
  check: go mode handles 5 presses in Go; node, go-proxy and the kill switch
  none. Passed: go ×3, go-proxy, the kill switch, and neighbours
  (TestCtTelegramBrain, TestCtTelegramB19). Sabotage: the `cq.data` guard
  dropped in Go → go mode red on "dropped: 1 requests, want 0" (the dataless
  press answered). Unit: telegram `TestPollClaimsForTheGoBrain`,
  telegrambridge `TestClaimAndHandleCallbackQuery`; vitest
  `hands the Go brain the updates it claims…`.

**Slice 2: group ledger and owner learning (done).**

- **What moved.** The Go server owns TelegramBot's `groupHistory`,
  `lastBotReplyTime` and `ownerUsername`, and is the only writer of
  `~/.config/alma/groups/state.json` (`internal/telegrambridge/ledger.go`):
  load with the 2 h TTL, at most 50 entries per chat, a save 2 s after the
  last change keeping the last 30 per chat, `MarshalIndent` with two spaces,
  JS Map insertion order and JS object key order (integer-like keys first),
  `ownerUsername` null when unset. Brain `start` reloads it (a pending save
  is written first), as each new TelegramBot's constructor called loadState,
  and answers `{ok:true, ledger:true}`; Close flushes it. Node passes
  `goLedger` to TelegramBot, which then loads and saves nothing and calls
  ServeNode `{op:'group-history', call}`: `add` (addToGroupHistory, including
  the send methods' own lines), `replied` (sendMessage), `voice`
  (updateGroupVoiceTranscription), `owner` (owner learning: Node decides that
  the sender is the owner, since the owner id is MessageBridge's; Go learns
  and saves the username) and `view` (one chat or all). All calls go through
  one promise chain, so writes stay in order and a read sees the writes
  before it. The readers (the detection queue, the reaction and emotion
  classifiers, isDirectedAtBot, the owner-mention check, message-bridge's
  `getRecentGroupMessages`/`getRecentGroupContextForUser`/`getGroupChatStatus`
  and the heartbeat's group status) became async and read `view`; in Node
  mode `ledgerView` hands back the live Maps.
- **Still Node's, on purpose.** groupMeta (README.md), the group and chat
  logs and the member list: they are written by the send methods and the
  media branches alongside Bot API composition, which stays Node's
  (transport). activeTopicId: read by every Node send method.
- **Kill switch.** `ALMA_NODE_TG_LEDGER=1` (Go's env): start answers
  `ledger:false`, and TelegramBot loads and saves state.json itself.
- **Contract.** TestCtTelegramUpdatesLedger, `telegram-updates-ledger.golden.txt`
  (node mode, recorded twice, identical). A seeded state.json (one stale and
  one fresh entry), USER.md naming the owner, then three group messages: the
  owner talks (nothing sent), a member asks Alma (reply one), a member
  @mentions the owner and asks again (reply two). It records each
  sendMessage, the turn prompt's group history (clocks masked; the bot's own
  line from the ledger), and state.json after the save (times masked).
  Log check: go mode logs `[TelegramBrain] group ledger loaded: 0 reply
  times, 1 group histories` once and node mode TelegramBot's `Loaded state`
  once; every mode logs one `owner_mention` external message. Passed: go ×3,
  go-proxy, the kill switch, and neighbours (TestCtTelegramUpdatesCallback,
  TestCtTelegramBrain). Sabotage: learnOwner's change check inverted → go
  mode red on `"ownerUsername": null`, then reverted. Unit:
  `ledger_test.go` (load order and TTL, the writes, the debounce and close,
  op/view).

**Slice 3: the group detection queue (done).**

- **What moved.** queueForDetection and processDetectionQueue
  (`internal/telegrambridge/detect.go`). Per bot, Go owns the pending
  messages per chat, the 1.5 s debounce timer (restarted by each message,
  stopped with the bot) and `skippedMessages` (last 20 per chat, Map order).
  Node posts `{op:'group-history', call:'detect', id, chatId, senderName,
  text, msg, botId, botUsername}` instead of queueing. When the timer fires,
  Go makes the media dir, runs the filters (explicit mention, bub/bob, reply
  to Alma or to another bot, with JS lowercasing and `===` on ids) and the
  2-minute continuity check against the ledger's lastBotReplyTime. Then it
  decides, and either hands the latest message to Node or keeps the batch
  as skipped. isDirectedAtBot is ported for a batch without photos: the
  prompt (a 1,500-char history budget counted in UTF-16 units, the cooldown,
  group-size, emotion and reply hints), getEffectiveToolModel, the call
  through toolgen with `maxOutputTokens: 16`, the YES check with JS
  uppercasing, and group-settings.json's `randomBoostRate ?? 0.2` boost.
  `view` also answers `skipped`, so getGroupChatStatus (heartbeat) reads it.
  `clear-skipped` is clearSkippedMessages. Brain `start` answers
  `detect:true` and Node passes `goDetect` to TelegramBot.
- **Still Node's, on purpose.** Each of these is a bot method Go calls over
  the `bot` call (GO_BRAIN_BOT_METHODS):
  - `goDetected`: the directed branch (downloads the media of the latest
    message, builds the turn's text, onMessage). That is slice 5's media path
    plus Node's turn entry.
  - `goDecideWithImages`: a batch with photos. Their bytes go to a
    multimodal generateText call, and toolgen has no image input. Node logs
    the `Debounced detection` line for that batch.
  - `goIsDirected`: isDirectedAtBot when Go cannot build the tool model.
    This covers a plugin provider (toolgen.ErrNode), getEffectiveToolModel
    deferring to plugin providers, and a model build error. Nothing is sent
    before Go falls back.
  - `groupMemberCount`: groupMeta's member count. groupMeta is Node's.
- **Kill switch.** `ALMA_NODE_TG_DETECT=1` (Go's env): start answers
  `detect:false` and the queue runs in Node. `ALMA_NODE_TG_LEDGER=1`
  implies it.
- **Contract.** TestCtTelegramUpdatesDetect, `telegram-updates-detect.golden.txt`.
  It was recorded twice in node mode, and the two recordings are identical.
  The tool model is set explicitly, and group-settings.json sets
  `randomBoostRate: 0`. There are three steps, all from a group member:
  - "bob": no classifier call, nothing sent.
  - A message the classifier answers NO: kept as skipped, nothing sent.
  - Two messages in one batch: one combined classification answered
    " yes." (trimmed and uppercased), then one reply to the latest message.

  The test records the sends, the classifier call count after each step,
  and each classifier request: max_tokens, the model, the system prompt's
  length and the full user prompt. Log check:
  - go mode: two `[TelegramBrain] Debounced detection` lines and one Go
    bob skip;
  - node mode, go-proxy and both kill switches: none, and two from
    TelegramBot.

  Passed: go ×3, go-proxy, `ALMA_NODE_TG_DETECT=1`, `ALMA_NODE_TG_LEDGER=1`,
  and the neighbours (TestCtTelegramUpdatesCallback,
  TestCtTelegramUpdatesLedger, TestCtTelegramBrain). Sabotage: the "bob"
  filter broken in Go turned go mode red on "classifier calls 1, want 0",
  then was reverted. Unit tests in `detect_test.go`: case mappings,
  `===`/UTF-16, randomBoostRate, the emotion files, and skipped order and
  cap.

**Slice 4: sentiment, reactions and stickers (done).**

- **What moved.** maybePassiveReaction, handleReactionUpdate,
  debouncedEmotionAnalysis/analyzeContextEmotion and autoIndexStickerSet
  (`internal/telegrambridge/sentiment.go`). Per bot, Go owns their state:
  lastPassiveReactionTime (the 30 s cooldown both reactions share), the 5 s
  emotion debounce per chat (stopped with the bot) and the sticker sets
  indexed this session. Node posts `{op:'group-history', call, id, ...}`
  instead: `passive {chatId, messageId, senderName, text, messageDate}`,
  `reaction {reaction, botId}`, `emotion {chatId}`, `sticker {setName}`;
  Go answers at once and works off the request, as Node's fire-and-forget
  calls did. Go does the filters (stale after 120 s, the cooldown, under 4
  UTF-16 units or a command, group-settings.json's `reactionRate ?? 0.6`),
  the tool-model call through toolgen with Node's instructions and
  `maxOutputTokens` (20, 20, 50; the reactions split the model at the first
  `:`, the emotion parses it with parseModelString), the answer checks, the
  setReaction call through Node, the emotion file
  (`emotions/context/<chatId>.md`, parseInt with its `0x` case, `|| 5` and
  the clamp) and `stickers/index.json` (read, merged, written with 2-space
  JSON). The emoji test is `[\p{Emoji_Presentation}\p{Extended_Pictographic}]`
  as a RangeTable generated from V8's own regexp over every code point
  (Node 22.23, ICU 78.3, Unicode 17.0). The reaction's first grapheme is
  segmented in Go for the clusters it splits the same way as Intl.Segmenter.
  Brain `start` answers `sentiment:true` and Node passes `goSentiment`.
- **Still Node's, on purpose** (bot methods in GO_BRAIN_BOT_METHODS):
  - `goToolText`: the whole getEffectiveToolModel → getAIModelByProviderId
    → generateText when Go cannot build the tool model (a plugin provider,
    toolgen.ErrNode, a build error). Nothing is sent from Go first.
  - `goStickerSet`: getStickerSet, which goes through Node's Bot API
    transport (networkFetch, its proxy).
  - `goIndexStickerSet`: the whole indexing when index.json is unreadable
    or not a JSON object (null, an array, a primitive): JS assignment on
    those does things Go would not write the same way.
  - `goFirstGrapheme`: Intl.Segmenter for an answer holding a ZWJ, conjoining
    jamo, Indic or other SMP scripts, Prepend characters.
- **Kill switch.** `ALMA_NODE_TG_SENTIMENT=1` (Go's env): start answers
  `sentiment:false` and all four run in Node. `ALMA_NODE_TG_DETECT=1` and
  `ALMA_NODE_TG_LEDGER=1` imply it.
- **Contract.** TestCtTelegramUpdatesSentiment,
  `telegram-updates-sentiment.golden.txt`, recorded twice in node mode (the
  two identical). group-settings.json sets `reactionRate: 1` and
  `randomBoostRate: 0`; index.json is seeded with one known set. Steps:
  - a group message: the passive reaction (the answer " ❤️!\n" reacts ❤️),
    then 5 s later the emotion file (`amused | 0x7 |ct reason|tail` gives
    valence 7, reason `ct reason|tail`);
  - three reactions: the bot's own in a second group (ignored), a member's
    there (followed with 🎉, "(no recent messages)" context), and one in
    the first group inside the cooldown (ignored);
  - three stickers: a new set twice (one getStickerSet, merged into
    index.json beside the known set, undefined fields dropped) and the
    known set (not fetched).

  It records each reaction and fetch, both files, and each tool-model
  prompt with its max_tokens (the emotion prompt's lines sorted: one
  batch's updates are handled concurrently). Log check: the four Go lines
  from TelegramBrain in go mode, from TelegramBot in node mode, go-proxy and
  the kill switches.

  Unit tests in `sentiment_test.go`: firstEmoji and firstGrapheme against
  V8's answers, parseInt, `reactionRate` with null and string values.

**Slice 5a: the private chat logs (done).**

- **What moved.** appendToChatLog's writes
  (`internal/telegrambridge/chatlog.go`): `~/.config/alma/chats/<chatId>_<date>.log`,
  the same line (`[HH:MM:SS]`, ` [msg:N]` for a truthy messageId,
  `[Alma]` for the bot, `[from (@username||unknown) [id:U]]` for a sender
  with a truthy userId, newlines as spaces) and the same file (the UTC date
  of the call's timestamp). Every Node call site (the media and text
  branches, sendMessage's bot replies, MessageBridge's logSentMessageId,
  updateGroupVoiceTranscription) posts
  `{op:'group-history', call:'chat-log', chatId, from, text, isBot, timestamp, messageId, userId, username}`
  through the ledger's promise chain, so the lines land in call order and
  Go is the file's only writer. timestamp is Node's Date.now() at the call.
  Node's line has no dedup (each call appends one), and neither has Go's.
  Brain `start` answers `chatLog:true` and Node passes `goChatLog`.
- **Still Node's, on purpose.** A line whose timestamp toISOString would
  not write with a four-digit year (not a finite number, or out of range):
  Go answers false and Node writes it. A non-string text writes nothing,
  as Node's catch does.
- **Kill switch.** `ALMA_NODE_TG_CHATLOG=1` (Go's env): start answers
  `chatLog:false`. Independent of the ledger switch.
- **Contract.** TestCtTelegramUpdatesChatLog,
  `telegram-updates-chatlog.golden.txt`, recorded twice in node mode (the
  two identical): a private two-line text and its two-line reply, then a
  group message aimed at the bot and its reply. It records both sends and
  every line of the private and group logs (clocks and dates masked),
  `[sent text]` lines included. Log check: one `chat log written in Go`
  for the private file in go mode, none in node mode, go-proxy and the
  kill switch. Sabotage: keeping the newline as two spaces fails go mode
  on the golden's log lines.

  Unit tests in `chatlog_test.go`: the line for a user, no username, the
  bot, no ids, no text, a null and a far timestamp; two appends to a
  HOME tempdir.

**Slice 5b: private and directed media (done).**

- **What moved.** handleUpdate's media branches for a private message or a
  group message aimed at the bot (`internal/telegrambridge/media.go`):
  getFile + the file download through providers.NetForward, Node's file
  names under `~/.config/alma/chats/media/` (`alma-telegram-photo-<ms>-<msgid><ext>`,
  `alma-telegram-video-<ms>.<ext>`, `alma-telegram-<ms>-<name>`,
  `alma-telegram-sticker-<ms>.<ext>`, `alma-telegram-reply-photo-<ms><ext>`),
  the turn text (caption, fwdPrefix, replyContext, the video System hint,
  the document's `[file: …]` text), the chat log line (private only), the
  sticker index, and the album buffer (800 ms per media_group_id, flushed
  as one turn with `[album: N photos]`). Node posts
  `{op:'group-history', call:'media', id, msg, isGroup, replyContext, fwdPrefix, token}`
  directly (not through the ledger chain, so a download does not hold it)
  and returns when Go answers true. Brain `start` answers `media:true`.
- **Still Node's, on purpose.** Voice/audio transcription: Go downloads
  the reply photo and hands the voice file id to handleMessage, which calls
  Node's transcription as before. A message Go does not read the same way
  (non-object msg, a non-string file id or name, an unported transport) is
  answered false and Node runs its own branch.
- **Kill switch.** `ALMA_NODE_TG_MEDIA=1` (Go's env): start answers
  `media:false`. It needs the chat-log and sentiment slices on.
- **Contract.** TestCtTelegramUpdatesMedia,
  `telegram-updates-media.golden.txt`, recorded twice in node mode: a
  photo, a two-photo album, a video, an image document, a text document, a
  sticker and a voice message replying to a photo, against a fake
  getFile/file host with a fake token. It records each turn's text and
  images, the sends, the chat log and the files written. Node handles a
  batch's updates concurrently, so the requests, the album's paths and its
  log line's msg id (42|43, the photo downloaded first) are sorted or
  masked. Log check: eight `media taken in Go` lines in go mode, none in
  node mode, go-proxy and the kill switch.

  Unit tests in `media_test.go`: isImageName, photoExt, largestPhotoID,
  voiceFileID, and mediaJob handing bad shapes back.

**Slice 5c: group media (done).**

- **What moved.** handleUpdate's group-history downloads
  (`internal/telegrambridge/groupmedia.go`): photo, document, video,
  voice/audio and sticker, in Node's order and with Node's names under
  `~/.config/alma/groups/media/` (`<chat>_photo_<ms>.jpg`,
  `<chat>_doc_<ms>_<name|file_<ms>>`, `<chat>_video_<ms>.<ext>`,
  `<chat>_audio_<ms>.<ogg|mp3>`, `<chat>_sticker_<ms>.<ext>`), a failed
  download ignored as Node's catch does, and the sticker index. Node posts
  `{op:'group-history', call:'group-media', id, msg, token}` and gets
  `{info, audioPath}`: info is groupMediaInfo for its addToGroupHistory,
  audioPath goes to transcribeGroupVoice. And emitDetected's photo, video
  and document branches: Node posts
  `{call:'detected-media', id, msg, senderName, replyContext, token}`
  before downloadReplyPhoto; Go downloads the reply photo and the file,
  builds the `[From: …]` text and hands the turn to handleMessage. Brain
  `start` answers `groupMedia:true`.
- **Still Node's, on purpose.** transcribeGroupVoice (the whisper runtime),
  emitDetected's voice and text branches (collectRecentGroupImages), and
  any shape Go does not read the same way: a document name path.join would
  resolve (`/`, `\`, `..`), a non-string id, name, mime type, caption or
  emoji, a fractional id, an unported transport. Those answer null/false
  and Node runs its own code.
- **Kill switch.** `ALMA_NODE_TG_GROUPMEDIA=1` (Go's env): start answers
  `groupMedia:false`. It needs the 5b switch on.
- **Contract.** TestCtTelegramUpdatesGroupMedia,
  `telegram-updates-groupmedia.golden.txt`, recorded twice in node mode: a
  group photo, document, video, voice message and sticker the classifier
  answers NO for, then a photo replying to the first photo that it answers
  YES for, against a fake getFile/file host and a fake token, with
  whisper off. It records the sends, the turn's history, text and images,
  the group log and the files written. Log check: six `group media taken
  in Go` and one `detected media taken in Go` in go mode, none in node
  mode, go-proxy and the kill switch.

  Unit tests in `media_test.go`: safeName, groupMediaJob and
  detectedMediaJob handing bad shapes back, and the voice and text
  branches staying Node's (until 5d).

**Slice 5d: emitDetected's text and voice branches (done, go-bridge(tg detected text)).**

- **What moved.** Node's emitDetected now posts `detected-media` for every
  detected message while `groupMedia` is on, not only photo/video/document.
  Go (`detectedMediaJob`) downloads the reply photo and then:
  - voice (a voice/audio file id): text = the reply context, images = the
    reply photo, voiceFileID set; handleMessage transcribes it as before
    (Node's whisper runtime; only the transcription stays Node's);
  - text (no photo, video or document): `[From: …] [reply context] text`,
    images = the reply photo, then `recentGroupImages`, a mirror of
    collectRecentGroupImages: `<chat>_photo_*.(jpg|jpeg|png)` (ASCII,
    case-insensitive) in groups/media whose `_photo_(\d+)\.` timestamp is
    within 60 s, sorted in UTF-16 order, the last five; none gives no
    images (undefined).
  Log: `detected text|voice taken in Go: message N`.
- **Still Node's.** The transcription, and any shape Go does not read the
  same way (a non-string voice id or text answers null and Node runs its
  own branch).
- **Kill switch.** `ALMA_NODE_TG_DETECTEDTEXT=1` (Go's env): text and voice
  answer null and Node runs emitDetected itself; photo/video/document stay
  under 5c's switch.
- **Contract.** TestCtTelegramUpdatesDetectedText,
  `telegram-updates-detectedtext.golden.txt`, recorded twice in node mode
  (identical): a group photo answered NO, then a text and a voice message
  replying to it answered YES, with whisper off and seeded group photos
  (six recent in mixed extension case, one too old, a .gif, one without a
  timestamp, another chat's). Go ×3, go-proxy and the kill switch green;
  breaking the last-five cut in Go turns go mode red on the turn's image
  list. Unit tests: TestRecentGroupImages (window edge, /i, Kelvin sign,
  UTF-16 order, the cut) and TestDetectedTextAndVoiceKillSwitch.


## Hermes (no-function-calling) result

`b3:no-function-calling` no longer keeps a turn in Node. `internal/hermes`
ports the parts of @ai-sdk-tool/parser 5.1.4 that Alma's streaming turns
use: the Hermes system prompt (with input examples), the prompt conversion
(tool calls to `<tool_call>` text, tool results and approvals to
`<tool_response>` user text), the Hermes stream parser, the bare-JSON
stream recovery, RJSON, argument coercion and the prototype-key policy.
runner.go wraps the DB model with it when Node sends
`hermesToolMiddleware: true`.
- Kept in Node: a tool schema with `patternProperties`
  (`b3:no-function-calling:pattern-properties`), a schema that `asSchema`
  cannot convert, and every turn under the kill switch
  `ALMA_NODE_HERMES=1`. Generate calls and a forced toolChoice
  (tool/required) return `hermes.ErrUnsupported`; Alma's turns send
  neither.
- Tests: `TestTurnHermes` (golden recorded in node mode; it passes in go
  and go-proxy, and under the kill switch the turn stays in Node).
  `internal/hermes` checks its middleware against a corpus recorded from
  the real library (`testdata/gen-middleware.mjs`, 24 cases), and RJSON
  against `TestRjsonCorpus`.


## Full go-mode run on Linux (WSL ubuntu-wsl, 2026-11-20)

A full `contract.sh go` on WSL failed 20 tests. Each one was rerun in node
mode on WSL and in go mode on mac1. None of the 20 was a Go bug:

| Test | Class | What it was / what changed |
| --- | --- | --- |
| CtGenB29GoalStart, CtGenB31Goal | test drift | go-bridge(goal-start) opens a goal's turn from Go; the log expectations follow `goalStartGo()` (kill switch `ALMA_NODE_GOAL_START=1` keeps Node's lines). Failed on mac too. |
| CtSubagentSystemPrompt | Linux env | "Platform: macOS." vs "Platform: Linux." from the runtime OS. |
| CtRemoteSSHB57 | Linux env | `"platform":"Darwin|Linux"` masked to `<os>` in the golden. |
| CtChromeRelayB37 | Linux env | Node's extension dir is `~/alma/chrome-extension` on darwin/win32, `<data>/chrome-extension` on Linux: `<EXTDIR>` and its Content-Length masked. |
| CtRefsB44 | Linux env | Native Calendar is macOS-only: off darwin the unsupported answer is checked directly, not recorded. |
| CtWorkspacesGitRebaseConflicts | Linux env | git's "no rebase in progress" wording differs by version (case, "?"). |
| EmailB15MailFlow | Linux env | Connection-error text differs; checks the IMAP/SMTP prefixes and ECONNREFUSED. |
| ComputerUseHelperMissing | darwin-only feature | Off darwin each daemon route answers 400 `unsupported_platform`; that is asserted. |
| IabStateRoutes | darwin-only feature | Browser history is macOS-only; the error answer is asserted off darwin. |
| CtNativeTools, CtSubagentNativeTools | Linux env | No `rg` on WSL: Grep answers Node's "ripgrep (rg) is not installed" error (`ctRgWant`). |
| CtRunScriptTools | Linux env | The compaction marker carries the sandbox HOME path (`/var/folders/…` vs `/tmp/tmp.X`), so counts are written as `n+<home>`. The fake `ps` stderr is silenced. Golden re-recorded on mac1 (node ×2). |
| B7MCPTurnChat, B7MCPTurnAnthropic | Linux env | Same HOME-length shift moves the compaction cut: compacted strings are compared head/tail (`b7Preview`). |
| CtVoiceB99 | Linux env | With ffmpeg on PATH (WSL), a WAV voice note becomes m4a, as in Node; asserted and mapped back to the darwin line. |
| TtsB89SeededFiles | darwin-only feature | The MLX engine reads only on Apple Silicon; elsewhere model-status is sherpa without English, asserted directly. |
| CtToolModelTestB90 | Linux env | The prompt's tool list is per platform: `tool_model_test_b90.linux.golden` recorded on WSL in node mode. |
| CtWSTerminalGolden | Linux env | Ubuntu's /bin/sh is dash: no line editing, so type-ahead output lands after the `$ ` prompt (go mode hit this; node by timing didn't); `ps` names it "sh" so the session is idle where macOS's bash-as-sh is busy; the flood replay holds 6 more x (shorter prompt). |
| CtWeixinBrain | test leak (both OSes) | Counted the Discord/Telegram brains' own "Second chat" threads; now counts only threads it made. Failed on mac1 too when run after them. |

Node-only failures on Linux, not Go's: TeamHostSubmit (Node "Maximum call
stack size exceeded": core.ts checkFiles ran /^data:([^;,]+);base64,([A-Za-z0-9+/=]+)$/
over the 11M-character over-limit image; fixed with a linear scan,
inlineBase64Payload, see "Team host listener: submit writes in Go"),
VisionPastedImageDeepSeekChat (go-only path).

## personal-host thread reads in Go (2026-11-20, Node a93035f74)

Cost of the four Node-held groups, from one full go-mode run on WSL
(a temporary per-op tally on `/__alma_go/*`) and reading their handlers:

| Group | Calls (inventory) | What the calls are | Cost to port |
| --- | --- | --- | --- |
| personal-host | 1995 | threadExists 1247, threadMetadata 533, stateChanged 141, cron 42, smallText 8, costOf 5, the rest ≤ 3 each | threadExists/threadMetadata: one `chat_threads` read each, smallest. stateChanged is a Node broadcast; cron/smallText reach Node runtimes |
| refs-effect | 1124 | resolve-cache invalidation and a `/ws/threads` broadcast | Small handler, but the broadcast is on Node's `/ws/threads` hub, so it waits for the hub (postmortem 012) |
| crystal | 961 | turns, brief material, small text, local embeddings | embed-local stays in Node (transformers.js); the rest needs the model plumbing |
| threads-rt | 776 | a grab bag of thread runtime ops | Many unrelated ops, each its own port |

So the first piece is personal-host's two reads: 1780 of its ~2000 calls,
no broadcast, no runtime state.

- `personal.NodeHost` gets `DB`; `ThreadExists`/`ThreadMetadata` read
  `SELECT title, metadata FROM chat_threads WHERE id = ?`. ThreadMetadata
  is Node's `{ ...(t.metadata ?? {}), title: t.title }` over drizzle's
  JSON.parse: an object is copied in JSON.parse key order and `title` set
  in place (spread then assignment keeps an existing key's position);
  NULL, JSON null, a number or a bool give `{title}`.
- It asks Node instead (the old op) where the copy is not plain or Node
  would throw: metadata that is a JSON string or array (spread adds index
  keys), metadata that is not JSON, and any DB error.
- Kill switch `ALMA_NODE_PERSONAL_THREAD_READS=1`: both ops go to Node.
- Tests: `internal/personal/threadreads_test.go` (key order, a stored
  `title` key, NULL/null/number, a NULL title, the three fallbacks, a
  missing thread, the kill switch). `TestCtPersonalPastMain` now checks
  the past thread's title against `GET /api/threads/:id`.
- Results (WSL ubuntu-wsl): TestCtPersonal* node ×2, go ×3, go-proxy,
  and go with the kill switch all pass (the same set passed on mac1
  before the title assertion was added); go vet and `-race` on the
  package pass on mac1. Sabotage: appending "!" to the Go title makes
  TestCtPersonalPastMain fail ("past title: … ct thread-…!").


## Node-held callbacks after 0.4.872: per-op counts (2026-11-20, Node 0a856e7d7)

One full go-mode run on mac1, with a temporary tally on every
`/__alma_go/{threads-rt,crystal,personal-host}` call (registered before
all routes):

| Op | Calls | Where it can go |
| --- | --- | --- |
| threads-rt deleted | 575 | Holds: thread_deleted on the `/ws/threads` hub, ACP session cleanup, aborting a late generation |
| crystal turns | 435 | Go (below) |
| crystal small-text | 257 | Go's tool model (next) |
| crystal brief-material | 163 | Go (below) |
| personal-host stateChanged | 141 | Holds: personal_state_changed on the `/ws/threads` hub |
| threads-rt inject-added | 43 | Needs a Go indexInsertedMessage first |
| personal-host cron | 42 | Node's cron facade |
| threads-rt notice-added / loop-written / goal-written | 27 / 20 / 16 | Hold: `/ws/threads` broadcasts |
| everything else | ≤ 15 each | |

personal-host threadExists/threadMetadata are 0 now (278774ed4). Nothing
high-volume is left in personal-host outside the hub. threads-rt's
top ops are hub broadcasts, so they wait for the hub.

## crystal turns and brief-material in Go (2026-11-20, Node 0a856e7d7)

- `internal/server/crystalreads.go`: `crystalReads` wraps the bridge for
  the extractor (`crystal.Bridge`) and the brief pipeline (`Material`).
  Both read the thread through `threadshttp.ReadThread` (Node's
  getThreadWithMessages, deferring wherever Node's read would write: a
  generating thread, the activePath migration, a message it does not read).
- turns: the user rows (`row.message.role === 'user'`) not in
  `crystal_processed_anchors`; the last three carry
  `uiMessageText(row.message)` (`refs.UIMessageText`) and
  `String(row.timestamp ?? new Date().toISOString()).slice(0, 10)`.
- brief-material: every user or assistant row's role and uiMessageText.
- Node answers (logged `[GoCrystalReads] … node`) on any defer, a null
  message (Node's `row.message.role` throws), a non-string text part, and a
  non-ASCII or non-string timestamp. `ALMA_NODE_CRYSTAL_READS=1` keeps both
  ops in Node.
- Tests: `internal/server/crystalreads_test.go`, covering the cut at three,
  processed anchors, roles, empty and non-text parts, a missing thread, a null
  timestamp's UTC day, every fallback and the kill switch.
- Results (WSL): TestCtCrystal*, TestThreadBriefs*, TestProjectSuggestions*,
  TestCtProjectSuggestions* and TestCtProjectConsult* (13 tests) pass in
  node ×2, go ×3, go-proxy and go with the kill switch. In go mode, turns
  never fell back. brief-material fell back 7 times per run, all on imported
  threads, where ReadThread defers (Node's read would run the activePath
  migration). Sabotage: ignoring processed anchors fails
  TestCtCrystalPassivePipeline ("the clerk was asked 3 times for this
  thread, want 2").

## crystal small-text in Go (2026-11-20, Node 0a856e7d7)

- `crystalReads.CrystalSmallText` is crystalSmallText: getEffectiveToolModel
  (`toolmodel.Resolve`) → parseModelString → getAIModelByProviderId
  (`toolgen.Service.Model`, usage tracked as 'tool') → generateText with a 30 s
  timeout, trimmed. Node's null (no tool model, an unparsable one, a missing
  or disabled provider, an empty answer, a failed call, which is logged
  `[Crystal] small-model call failed`) is answered in Go.
- Node answers (logged `[GoCrystalReads] small-text: node`) when Go does not
  build the model: a plugin provider, an unreadable settings or providers
  row, plugin auto-detection, or any `toolgen.ErrNode`.
  `ALMA_NODE_CRYSTAL_SMALLTEXT=1` keeps the op in Node.
- Results (WSL, the same 13 crystal, brief and suggestion tests): node ×2,
  go ×3, go-proxy, and go with both kill switches all pass, with 0 small-text
  fallbacks. Sabotage: a prefixed answer fails TestCtCrystalPassivePipeline
  (no nucleus formed) and TestCtCrystalMaterialAndPrefill (502).
  `TestCrystalSmallTextFallbacks` passes under `-race` and vet.
- That leaves crystal with embed-local only, which stays in Node.

## threads-rt brief-enabled in Go (2026-11-20, Node 0a856e7d7)

- PUT /api/thread-briefs/config with `enabled: true` stamps
  `thread_brief_meta.enabledAt` with Go's `ensureEnabledAt` (the same row
  and SQL as Node's ensureEnabledAt, kept on later PUTs, errors logged and
  swallowed), so it no longer calls threads-rt `brief-enabled`. Without a DB,
  or with `ALMA_NODE_BRIEF_ENABLED_AT=1`, Node stamps it.
- Results (WSL, TestThreadBriefs*, TestCtThreadsB22*, TestCtCrystal* and
  TestProjectSuggestions*, 16 tests): node ×2, go ×3, go-proxy and go with
  the kill switch all pass. TestPutConfig passes under `-race` and vet.
  Sabotage (skip Go's stamp without falling back): TestPutConfig fails
  (`enabledAt ""`). The contract cannot see it, because the brief pipeline's
  own ensureEnabledAt (pipeline.go) has stamped the row before that PUT.
- The other threads-rt ops stay in Node for now. deleted (575 a run),
  notice-added, loop-written and goal-written broadcast on the `/ws/threads`
  hub, and deleted also cleans up ACP sessions and aborts generations.
  inject-added and index-messages need a Go indexInsertedMessage plus the
  hub's message_added. context-gauge, goal-busy and goal-set read Node's
  in-memory turn state (the lifecycle work). These wait for the hub and
  lifecycle ports.

## What is left off the hub, and GET /api/hooks in Go (2026-11-20, Node 5eb5b4009)

Tally from the full go-mode WSL run (850 s, all green), the bridge calls
left once the hub, broadcasts and the turn lifecycle are set aside:

| Node call | calls | cost to port | decision |
| --- | ---: | --- | --- |
| mcp-state | 101 | none to port: Go pushes its MCP state to Node for Node's tool sets | goes when tool execution moves (lifecycle) |
| plugins state / load / activate / deactivate / forget, plugin-providers, execute-command, ui-host | 88 / ~20 each / 87 / 19 / 17 | the plugin JS runtime is Node by design | stays in Node |
| hooks get | 19 | low: read hooks.json as loadConfig does | **ported (below)** |
| hooks apply / reload | 19 / few | handlers run in Node's agentExecutor | stays in Node |
| tts runtime / paths | 11 / 8 | MLX and sherpa engines are native, in-process | stays in Node |
| presentations/model | 10 | medium-high: a faithful port of the zod schema (11 element types, hex transforms, refinements) plus model.ts | later, if ever |
| presentation Upsert / preview-render / Review | few | pptxgenjs compile, LibreOffice/renderer | stays in Node |
| indexInsertedMessage (index-messages 6, inject-added 43) | 49 | high: FTS tokenizing uses jieba for CJK, time clues use the tool model plus src/lib's date grammar, gallery sync lives in the lifecycle turns package | waits for the lifecycle work; jieba and time clues stay in Node until ported |
| voice transcription | 0 | — | — |

GET /api/hooks: Go reads `~/.config/alma/hooks.json` the way
hooksManager.loadConfig does (no file → `{ hooks: {} }`; a falsy `hooks`
becomes `{}` in place) and answers `{ config, configPath }`. The file is
what hooksManager holds: it loaded it, reloads it 300 ms after a change,
or was handed the config Go's PUT just wrote. Go is the fresher of the two
in that 300 ms window. A read error, a parse error, a lone surrogate,
invalid UTF-8, a BOM or a non-object top level go to Node (loadConfig
answers `{ hooks: {} }` there, and the file and its memory may differ).
Kill switch `ALMA_NODE_HOOKS_GET=1`.

Tests: TestGetFromFile (no file, key order, duplicate keys, number forms,
null/missing hooks, every defer case); contract TestCtHooks*|TestCtB10 in
node ×2, go ×3, go-proxy and go with the kill switch. Sabotage: dropping
configPath from Go's answer fails TestCtHooksConfig.

## POST /api/presentations/model in Go, and message-index helpers (2026-11-20, Node 720a0fbe5)

presentations/model: Go reads `.alma/presentations/*/presentation.json`
and builds the element model itself (internal/presentations/schema.go,
model.go). schema.go validates against presentationSpecSchema
(electron/presentations/schema.ts, zod 4.3.5): the 11 element types,
hex colors, hyperlink/bullet unions, safe integers, finite numbers,
UTF-16 lengths, and datetimes (`YYYY-MM-DDTHH:MM[:SS[.fff]]Z`,
calendar-checked). Go may be stricter than zod but never looser. When a
state matches the requested path and Go has any doubt, the request goes
to Node. model.go is findPresentationStateByOutputPath plus model.ts.
The presentationId fast path is tried first. The latest state wins by
updatedAt, then revision, then slide count. Labels use the JS trim and an
80-unit UTF-16 cut. Chart-point geometry wraps every product in
float64() so arm64 does not fuse it into FMA.

Go hands the request to Node for:

- a read, UTF-8 or parse error, or a lone surrogate escape;
- a matching state that fails the schema;
- more than 500 entries in the directory, or a full tie (both cases
  depend on readdir order);
- a label cut through a surrogate pair;
- a series with fewer values than categories;
- any non-finite geometry, such as 1e308 bars, where Node writes null;
- an id that is not a plain path segment;
- Windows (path.win32).

Upsert, render and review stay in Node. Kill switch:
`ALMA_NODE_PRESENTATION_MODEL=1`.

Tests:

- TestLocalModel and TestSchemaEdges in Go.
- Contract test TestCtPresentationModelGolden, with golden file
  `presentation-model.golden.txt`. It covers every element type, both
  chart geometries, state selection and the deferred cases. It passed,
  together with TestPresentationsModel and TestCtMediaB32, in node ×2,
  go ×3, go-proxy and go with the kill switch.
- Sabotage: leaving seriesColor in lower case fails the golden test.

internal/msgindex: the pieces of indexInsertedMessage that do not depend
on the lifecycle. They are standalone and not wired in yet:

- Text and TextFromJSON are extractTextFromMessage{Object,Json}.
- Tokenize is tokenizeForIndex. CJK text is segmented by
  internal/jieba (next section).
- WriteFTS is updateFtsForMessage's FTS delete and insert.
- ReferenceLinks is indexReferenceLinksForMessage: the slot lookup, the
  self-link skip, first-URI-wins dedupe, and the same-source replace in
  one transaction.

Gallery sync and time clues stay where they are.

## jieba in Go (2026-11-20, Node db746778c)

internal/jieba is a pure-Go port (no cgo, no wasm) of the one jieba call
Alma makes: `cut(text, true)` from jieba-wasm 2.4.0 in
electron/tokenizer.ts. jieba-wasm 2.4.0 is built from the jieba-rs
submodule at 7f3b27375b63 (jieba-rs 0.7.0, fengkx fork), with the default
dictionary. The port covers:

- RE_HAN_DEFAULT / RE_SKIP_DEFAULT block splitting, with Rust's Unicode
  `\s` spelled out;
- the prefix-dictionary DAG, using a sorted word blob with a narrowing
  binary search in place of cedarwood;
- the max-probability route;
- HMM Viterbi on single-character runs the dictionary lacks, with hmm.rs's
  RE_HAN / RE_SKIP.

Two details had to match exactly:

- Ties. Rust's max_by compares `(prob, state)` and `(prob, end)` tuples,
  so a tie goes to the higher state index or the longer word, not to the
  last candidate. Runs of characters missing from the HMM tables all tie
  at -3.14e100 sums, and there this decides the split.
- ln. wasm32 has no log instruction, so f64::ln is compiler-builtins'
  libm log, musl's simplified e_log.c. Go's math.Log and V8's Math.log
  differ from it in the last bit for 13 of the dictionary's 5,087
  frequencies, including 14, 176 and 185. log.go ports musl's version,
  with every product wrapped in float64() so arm64 does not fuse it into
  an FMA.

Data: jieba-rs's src/data/dict.txt (349,045 lines, sha1 2c7b138f) and
hmm.model (sha1 a0208d32) are embedded `gzip -9n`: 1,904,854 + 200,934
bytes. They are parsed on the first Cut, which takes about 95 ms on mac1
and keeps about 8 MB of heap (sorted word blob, offsets, frequencies and
the HMM tables). With msgindex reachable, cmd/alma-server grows by
2,119,329 bytes (52,292,049 to 54,411,378 bytes, linux/amd64,
-trimpath). Today nothing in the server calls msgindex, so the shipped
binary does not change yet.

Wiring: msgindex.Tokenize (and so WriteFTS) segments CJK in Go. The kill
switch `ALMA_NODE_JIEBA=1` restores the old behaviour: !ok, then ErrNode.
CJK text that is not valid UTF-8 also returns !ok.
tokenizeForIndex/tokenizeForSearch (one function) is internal/tokenizer
(ForIndex); msgindex.Tokenize wraps it. msgindex could not be imported by
threadshttp (msgindex → refs → threadshttp is a cycle), hence the package.

Search: GET /api/search/threads segments a CJK query with
tokenizer.ForIndex and builds the FTS MATCH from its words, as
searchThreads does; the title LIKE and the excerpts keep the raw query.
Kill switch `ALMA_NODE_SEARCH_CJK=1` (or `ALMA_NODE_JIEBA=1`) defers the
query to Node and logs `[search] CJK query deferred to Node`. Contract
test TestSearchCJK (golden search_cjk.golden, recorded from Node): rows
seeded in tokenizeForIndex form, ten queries (自然语言处理, 分词问题,
迁移失败, a CJK run glued to Latin text, 한국어, 东京都天气, 今天天气 as one
word that finds nothing, a title-only match, an AND that spans two rows).
In go mode it also reads the server log: no deferral line, or one per
query with a kill switch on.

The Go turn's settle-time reindex (nodebridge.RowReindex, from
turns/runner.go and turns/finalize.go) moved to Go afterwards: see "A Go
turn's search reindex in Go (go-bridge(row-reindex))".

Tests (differential corpus in internal/jieba/testdata):

- inputs.jsonl has 4,021 lines from gen-inputs.py, seeded:
  - 1,373 locale strings (src/ and desktop-native zh/ja, mygo zh-Hant);
  - 740 lines and paragraphs from postmortem/ and docs/;
  - 1,908 synthetic lines: dictionary-word runs, random Han, invented names,
    Latin, digits, decimals and percents, emoji (ZWJ, flags), full-width
    characters, kana, hangul, CJK Ext A/B and compatibility characters,
    and assorted whitespace (\t, \r\n, U+3000, NBSP, ZWSP).
- expected.jsonl.gz holds jieba-wasm's `cut(s, true)` and
  tokenizeForIndex(s) for each line, written by gen.mjs on WSL.
- log.json holds the wasm's own log, found by its fdlibm coefficients,
  exported and called, for every frequency and the total.
- TestCutCorpus, TestTokenizeCorpus and TestLn require exact equality.
  They pass with -race on linux/amd64 and on darwin/arm64.
- Sabotage checks:
  - a plain `>` HMM tie rule: 3 lines differ;
  - Viterbi replaced by single characters: 1,028 lines differ.

## A Go turn's search reindex in Go (go-bridge(row-reindex), 2026-11-20, Node 3149f878d)

- **What moved.** A Go turn asked Node, once at settle (runner.go) and once
  after Go's finalize write (finalize.go), to run
  reindexMessageSearchIndex (= updateFtsForMessage: the FTS row, tokenized
  by jieba for CJK, and the message's reference_links) over the row op
  `reindex`. Go now does it: `msgindex.Reindex` reads the row's
  thread_id and message JSON and runs `WriteFTS` + `ReferenceLinks`, as
  Node's string/object branches do. turns cannot import msgindex
  (msgindex → refs → threadshttp → toolgen → turns), so server.go hands
  it in as `Runner.RowReindex`. Logged `[turns] turn X: settle|finalize
  reindex of R in Go`.
- **Back to Node** (`… deferred to Node`, then the row op as before):
  `msgindex.ErrNode` — JSON that does not parse (drizzle throws), a lone
  surrogate escape, a value neither object nor string, CJK under
  ALMA_NODE_JIEBA=1, an alma:// link with a non-string role. A subagent
  run never reindexes (its row op was a no-op). An SQL error in Go is
  logged and skipped, as Node logs and skips its own.
- **Kill switch.** `ALMA_NODE_ROW_REINDEX=1` (Go's env): every reindex is
  Node's row op again.
- **Broadcasts.** None.
- **Contract.** `ct_turn_reindex_test.go`, `turn-row-reindex.golden.txt`
  (node mode, recorded twice, identical): three Go turns — plain English,
  CJK mixed with English, and two alma:// links — each with its FTS row,
  its reference_links rows and an FTS MATCH read back from SQLite. In go
  mode the log shows every row reindexed in Go and none deferred; under
  the kill switch and in go-proxy, none in Go.
- **Results (2026-11-20).** node: recorded twice, identical. WSL: go ×3
  (`TestCtTurnRowReindex|TestCtTurnRowGo|TestSearch`) green; the wide set
  (Gen, Lifecycle, Turn, Steer, Goal, Cron, Retry, Stop, Supersede,
  Delete, BgResume, ToolContext, TestSearch) green in go, go-proxy, node
  and go under the kill switch. Wide go log: 155 reindexes in Go, none
  deferred, no Go error, no DISAGREES; kill switch: none in Go. Sabotage:
  Reindex writing the links from empty text turns `TestCtTurnRowReindex`
  red (both link rows gone). mac1: vet (msgindex, turns, server,
  contract) green; `-race` msgindex (TestReindex) and turns
  (TestTurnReindex, TestStopGate, TestFinalize*, TestRun*) green. No
  TypeScript change.



## Lifecycle slice D: the finish (plan, 2026-11-20, Node 3c069df7f)

Today a Go turn's finish is one call: `/__alma_go/turn/finish` runs
Node's `finishTurn` — finalizeTurn (outcome) or finalizeTurnError
(error), and when finalizeTurnError rethrows a retryable kind, `adopt()`
hands the turn to Node's `generateChatResponse` retry shell, whose next
attempts run in Node (prepareTurnRequest + Node's streamTurn); then
settleTurnEnd. Slice D moves it to Go in sub-slices, each landing on its
own with its own kill switch; `ALMA_NODE_TURN_FINISH=1` (Go's env) turns
every one of them off at once. What needs plugins, notifications or
`/ws/threads` stays in Node behind one narrow call each and is not ported
here.

- **D0. Goldens and the captured-value fix** (done, below).
- **D1. The retry shell in Go** (`ALMA_NODE_TURN_RETRY=1`). Node's
  finalizeTurnError runs up to its classification (stuck-tool repair,
  the empty-stream rollback/discard and their `message_deleted` /
  `thread_updated`) and, where it would rethrow, answers
  `{retry: kind, retryAfterMs, message}` instead of adopting. Go keeps
  the counts (empty stream: 3 attempts, 500 ms; retryable:
  GenerationRetryBudget 6 in a row / 24 total, 1 s exponential,
  Retry-After capped at 60 s) and sleeps the backoff under the turn's
  stop gate (a stop during the backoff ends the turn without another
  attempt, `lifecycle-stop-retry`). The next attempt is a narrow Node
  call, `/turn/retry-attempt`: the new controller (gen-set `retry`),
  the `genHolds` check, `refreshMessagesForRetry`, prepareTurnRequest,
  and `begin`'s tail factored into `beginAttempt` — it answers a new go
  body, or `node` and Node adopts as today. The give-up is one Node call
  for its cleanup and `generation_error` (thread_generating false first,
  as Node's order). Token-limit compaction and image / thinking rejection
  stay adopt (fallback) in D1. A finish Node adopts has broadcast no
  completion, so nothing changes for the client.
- **D2. The end state** (`ALMA_NODE_TURN_END_STATE=1`). Go clears the
  registry entry and writes `isGenerating:false` and a bare
  `thread_generating:false` (no `reason`: only resets carry
  `reason:'reset'`, postmortem 012) when the turn was not taken over;
  Node's finally block skips it when Go says it did.
- **D3. Completion** (`ALMA_NODE_TURN_COMPLETED=1`). Go broadcasts
  `generation_completed` (usage, toolCallsCount, durationMs,
  turnEndReason, quiet/channelMapped/notificationOverview) and the
  turn-end `context_usage_update`; one fire-and-forget Node push carries
  what needs Node (reply notification, `chat.message.didReceive`, memory
  summarization, suggestions, endResources, skill extraction, title)
  and returns nothing Go reads.
- **D4. The terminal error** (`ALMA_NODE_TURN_ERROR_END=1`).
  finalizeTurnError's non-retryable end: `toPublicGenerationError`'s
  details, `generation_error`, and the automated-turn failure notice.
- **D5. settleTurnEnd** (`ALMA_NODE_TURN_SETTLE=1`): the late-steer
  follow-up turn and the isGenerating safety net.

Every sub-slice keeps the postmortem 011/012 rules above: completion and
reset are separate events; the final row's `message_updated` is a live
write; a rollback broadcasts `message_deleted` so the client tombstones;
path replacement stays one transaction.

### D0: finish goldens, and a captured stream error chunk stays a plain value

- **Contract.** `ct_lifecycle_d_test.go`, six goldens recorded in node mode
  twice (identical): `lifecycle-finish-normal` (generation_completed's
  keys and usage, the turn-end context usage), `lifecycle-finish-error`
  (a 400 before output: generation_error's details),
  `lifecycle-finish-error-output` (text, then a non-retryable in-stream
  error: finalizeTurn's captured error), `lifecycle-retry-success`
  (three 503s, one backoff, then the answer), `lifecycle-retry-giveup`
  (three empty streams) and `lifecycle-finish-abort` (a user stop
  mid-stream). The mock's usage is fixed (`Reply.Usage`); a
  `context_usage_update` without the API's usage is an estimate and
  projected as `<estimate>`. mockllm gained `Reply.StreamErrorType` (the
  in-stream error's type/code; default `server_error`, which the retry
  shell retries).
- **What changed.** `lifecycle-finish-error-output` was red in go mode:
  Node's onError keeps an openai-compatible stream's error chunk as the
  plain object, and finalizeTurn reports it as
  `JSON.stringify(value, null, 2)`; a Go turn's captured error arrived as
  an Error, reported as `Error: <json>` plus a Node stack. Go now sends
  the plain value (`TurnError.value`, runner.go `capturedTurnError`) and
  Node's finishTurn keeps it as the captured error
  (`capturedPlainValue`). Kill switch `ALMA_NODE_TURN_CAPTURED_VALUE=1`
  (Go's env). Broadcasts: generation_error's text only.
- **Results (2026-11-20).** node: the six goldens recorded twice,
  identical. WSL: the new tests green in go ×3 and go-proxy; the wide set
  (Gen, Turn, Steer, Goal, Cron, Retry, Stop, Supersede, Delete,
  BgResume, ToolContext, Lifecycle, Search) green in node, go and
  go-proxy, no DISAGREES. Under the kill switch the wide set is green
  except `TestCtLifecycleFinishErrorAfterOutput`, red for exactly the old
  `Error: <json>` text (the sabotage check). vet (turns, nodebridge,
  mockllm, contract) green; unit + `-race` nodebridge, mockllm and
  turns' `TestCapturedTurnError` green. vitest go-turn-bridge,
  generation-registry, threadStateLedger green (149); tsc 147.

### D1: the retry shell in Go (2026-11-20, Node 84be06355)

- **Shape.** Go's finish sends `retryByGo` (unless `ALMA_NODE_TURN_RETRY=1`
  or `ALMA_NODE_TURN_FINISH=1`) and the turn's counts (`retryState`:
  empty-stream count, the budget's streak and total). When
  finalizeTurnError rethrows an empty stream or a retryable error (not an
  image / thinking-binding rejection, not token limit), Node's finishTurn
  runs the shell's head (`genHolds('retry error')`, else the
  stopped/superseded cleanup; `finalizeOpenOpsForThread`) and answers
  `{retry, retryId, retryAfterMs, errorType}` instead of adopting.
  Anything else adopts as before, now seeded with Go's counts
  (`AdoptedTurn.retry`, `GenerationRetryBudget.from`).
- **Go (turns/retry.go).** After the failed turn ends (EndGo: the registry
  is Node's for the backoff, as on adopt), Go logs the shell's `[RETRY]`
  lines, keeps the counts (3 empty streams, 500 ms; budget 6 in a row / 24
  a turn, 1 s·2^n capped at 30 s, Retry-After at most 60 s) and calls
  `/__alma_go/turn/retry`: `giveup` (the shell's give-up broadcasts),
  `reset` before a backoff (new controller, gen-set `retry`; the Waiting
  line comes after it), then `attempt` after the wait (genSetAcked, the
  `holds` check after the backoff, `refreshMessagesForRetry`, and
  `beginAttempt` — `begin`'s tail). A go body carries `retry` (counts,
  `progressed` = a new streak) and Node sends it as a new `turn_run`
  (`runTurn` hook, on the acked gid); a `node` answer adopted as today.
  Every op re-checks `holds`, so a stop between calls ends the turn in
  Node (`stopped`). A retry Go never calls back for is stopped after
  120 s; dispose stops pending retries.
- **Contract.** New golden `lifecycle-retry-budget` (503 with
  Retry-After: 0 every attempt: five backoffs 1–16 s, then "Generation
  failed after 6 retries" with details; `resetAt` normalized), recorded in
  node mode twice, identical.
- **Results (2026-11-20, WSL).** node: the new golden recorded twice,
  identical. The wide set (Gen, Turn, Steer, Goal, Cron, Retry, Stop,
  Supersede, Delete, BgResume, ToolContext, Lifecycle, Search) green in
  go ×3, go-proxy and node, no DISAGREES; the go logs show the empty,
  retryable, stop-during-backoff and give-up paths running in Go. Under
  `ALMA_NODE_TURN_RETRY=1` the wide set is green with every retry adopted
  (0 Go retries). Sabotage (Go's budget at 5 in a row):
  `TestCtLifecycleRetryBudget` red (4 backoffs, no exhaustion line at 6),
  the other retry goldens green. vet (turns, nodebridge, contract) green;
  `-race` turns (Retry|Runner) and nodebridge green; vitest
  go-turn-bridge (5 new D1 cases), generation-registry, threadStateLedger
  green (154); tsc 147.

### D2: the end state in Go (2026-11-20, Node c0382c23a)

- **Shape.** Go's finish with an outcome sends `endStateByGo` (unless
  `ALMA_NODE_TURN_END_STATE=1` or `ALMA_NODE_TURN_FINISH=1`, and only when
  the runner has the DB, the broadcaster and the bridge's /turn/end-state;
  Node drops it without `host.writeEndState`). finalizeTurn keeps its
  takeover check and Node's in-memory cleanup (registry delete, timer
  refs, ACP denials, tool hooks, model/subagent/bash contexts) in its one
  tick, and where it would write `isGenerating:false` and the bare
  `thread_generating:false` it sets `endStateByGo.deferred`. The finish
  then answers `{ok, endState: id}` without settling: the finish's tail
  (slice C's `finalizingThreads`) stays open, so every stop of the thread
  and every new turn or steer (`stopGate` in prepareTurn,
  generate_response, stopGeneration) lands after the end state, as after
  Node's tick.
- **Go (turns/endstate.go).** On `endState`: `UPDATE chat_threads SET
  is_generating = 0, updated_at` (Node's updateThread), Broadcast
  `thread_generating {id, isGenerating:false}` (no `reason`), fence, then
  `/__alma_go/turn/end-state {id, written}`. Node closes the tail and runs
  `settleTurnEnd` (its safety net reads the row Go wrote). `written:false`,
  no call in 10 s, or dispose: Node writes the end state itself. The error
  path's end state (before generation_error) stays Node's until D4.
- **Contract.** The goldens are unchanged (same broadcasts, same order);
  `TestCtLifecycleFinishNormal` checks the "end state written by Go" line
  once in go mode and never under the kill switches.
- **Results (2026-11-20, WSL).** The wide set (Gen, Turn, Steer, Goal,
  Cron, Retry, Stop, Supersede, Delete, BgResume, ToolContext, Lifecycle,
  Search) green in go ×3 (89 end states written by Go each), go-proxy,
  node, and go under `ALMA_NODE_TURN_END_STATE=1` and
  `ALMA_NODE_TURN_FINISH=1` (0 by Go); no DISAGREES, no "no end state from
  Go" warning. Sabotage (Go reports written without broadcasting): the
  finish/finalize goldens red, each waiting for `thread_generating false`.
  vet (turns, nodebridge, threads, contract) and turns/nodebridge tests
  green; vitest go-turn-bridge (4 new D2 cases), generation-registry,
  threadStateLedger green (158); tsc 147.

### D3: the completion in Go (2026-11-20, Node c2920a8e5)

- **Shape.** With `endStateByGo`, Go's finish also sends `completedByGo`
  (unless `ALMA_NODE_TURN_COMPLETED=1` or `ALMA_NODE_TURN_FINISH=1`; the
  bridge drops it without the end state). finalizeTurn still builds the
  `generation_completed` payload (it reads Node-only state: the
  notification overview, channel mappings, the quiet-heartbeat check,
  cron ids, the tool timing tracker) and the turn-end context usage (the
  capabilities lookup, the effective window, the post-response overflow
  check), but stashes them in `outcome.completedByGo` instead of
  broadcasting; the usage becomes a promise of `{update, overflow?}`.
  Where the end state is deferred, the finish waits for that promise (up
  to 1 s) and answers `{ok, endState, completed?, contextUsage?}`. A turn
  another generation took over, or a finalize that threw (the
  persisted-message check), broadcasts in Node at once, as before.
- **Go (turns/endstate.go).** Broadcast `generation_completed` (Node's
  payload, raw), then the end state (D2), then `context_usage_update` and
  `context_overflow_detected` — Node's order: the usage came from an
  async lookup after the end state's tick. Then fence and
  `/turn/end-state {id, written, completed, contextUsage}`. What Go did
  not send, Node sends at end-state in the same order (completion, end
  state, usage); a completion Go could not send leaves the rest to Node
  too. A usage resolving past 1 s is Node's, after the end state.
- **A D2 order fix.** With the end state Go's and the completion Node's
  (`ALMA_NODE_TURN_COMPLETED=1`), the context usage's async broadcast
  could beat Go's end state (`context_overflow_detected` before
  `thread_generating false`: the overflow golden caught it). The bridge
  now gives such a finish `completedByGo: {usageOnly}`: finalizeTurn
  broadcasts the completion as before and the usage waits for the end
  state, then goes out from Node.
- **Side effects stay in finalizeTurn's tick.** The plan's
  fire-and-forget push is not needed: the reply notification,
  `chat.message.didReceive`, memory, suggestions, endResources, skill
  extraction and the title read nothing the broadcast writes, so they
  keep running from finalizeTurn (setImmediate / their own promises), and
  Go's broadcasts still go through Node's `broadcastThreadSync`
  (`applyThreadSyncSideEffects` sees the same events).
- **Contract.** New golden `lifecycle-finish-overflow` (usage 120000 of a
  128000 window: `context_overflow_detected` in the ws order, after
  `thread_generating false`), recorded in node mode twice (identical).
  `TestCtLifecycleFinishOverflow` checks the "completion broadcast by Go"
  line once in go mode and never under the kill switches.
- **Results (2026-11-20, mac1 + WSL).** The wide set green in go ×3 (89
  completions broadcast by Go each), go-proxy, and go under
  `ALMA_NODE_TURN_FINISH=1`; Lifecycle green under
  `ALMA_NODE_TURN_COMPLETED=1` (after the order fix above) and
  `ALMA_NODE_TURN_END_STATE=1`; no DISAGREES. Sabotage (Go reports the
  completion sent without broadcasting): FinishNormal, FinishOverflow,
  RetrySuccess, StopInFinalize and SupersedeInFinalize red, each waiting
  for `generation_completed`. vitest go-turn-bridge (8 new D3 cases),
  generation-registry and threadStateLedger green; tsc 147; vet green;
  turns -race only the two known stream_long failures (WSL).

### D4: the terminal error end in Go (2026-11-20, Node c2920a8e5)

- **Shape.** A Go turn's finish with an error (no outcome) sends
  `errorEndByGo` (unless `ALMA_NODE_TURN_ERROR_END=1`,
  `ALMA_NODE_TURN_END_STATE=1` or `ALMA_NODE_TURN_FINISH=1`, and only with
  the D2 prerequisites). The bridge passes `errorEnd` to
  finalizeTurnError, which runs as before up to its end: the stuck-tool
  repair, the empty-stream rollback, every rethrow (retry, token limit,
  image / thinking rejection), the takeover check and Node's in-memory
  cleanup, the trace's finalize. Where it would write the end state it
  sets `errorEnd.deferred`, and it builds `generation_error`'s payload into
  `errorEnd.generationError` instead of broadcasting it (an AbortError
  sends none). The finish answers `{ok, endState, generationError?}` and
  holds the tail as in D2.
- **Go.** `writeEndState` writes the end state, then broadcasts
  `generation_error` (Node's payload, raw) — Node's order — then fences
  and calls `/turn/end-state {…, errorSent}`; what Go did not send, Node
  sends there, after the end state.
- **Stays Node's.** An automated turn (cron, background-resume,
  steering-followup, team): its failure notice's `message_added` goes
  between the end state and the error. A targeted error (a sourceClient
  that is not a Go bridge socket). The
  D1 retry give-up (`giveUp`, its own Node call).
- **Contract.** The goldens are unchanged; `TestCtLifecycleFinishError`
  checks the "generation_error broadcast by Go" line once in go mode and
  never under the kill switches.
- **Results (2026-11-20, mac1 + WSL).** The first go run left every WS
  turn's error Node's: a WS turn's sourceClient is Go's bridge socket, and
  Node's targeted send there (target + exclude of the same socket) is a
  plain broadcast, so only a socket other than the bridge keeps it Node's.
  After that: the wide set green in go ×3 (4 generation_errors and 94 end
  states by Go each), go-proxy and go under `ALMA_NODE_TURN_FINISH=1`;
  Lifecycle green under `ALMA_NODE_TURN_ERROR_END=1` and
  `ALMA_NODE_TURN_COMPLETED=1`; no DISAGREES, no "no end state from Go".
  Sabotage (Go reports errorSent without broadcasting):
  TestCtLifecycleFinishError red, waiting for `generation_error`. vitest
  (3 new D4 cases), tsc 147, vet green.

### D5: settleTurnEnd in Go (2026-11-20, Node f1959ca22)

- **Shape.** After `writeEndState` (D2–D4), a Go turn whose end state Go
  wrote settles the turn's end itself (`turns/settle.go`), unless
  `ALMA_NODE_TURN_SETTLE=1` or `ALMA_NODE_TURN_FINISH=1`. Go waits (5 ms
  polls, at most 2 s) until its registry no longer names this turn (Node's
  delete frame, sent by finalizeTurn), then reads what settleTurnEnd reads:
  aborted, taken over (an entry is back), the steering queue. A follow-up
  is due when the turn was not aborted, not taken over and steers are
  left. The safety net: a thread still `is_generating=1` that was not
  taken over gets 0 and the bare `thread_generating:false`. The reads go
  to `/turn/end-state` as `settle`.
- **Node.** `settleTurnEndByGo` (through genMirrorDefer) reads the same
  things and compares: aborted, takeover (the 'turn end' and 'safety net'
  reads), `steerMirrorCompare`, follow-up vs its queue, isGenerating. When
  all agree, Node deletes its queue, logs the `[Steering] N steering
  message(s) left at turn end` line, does its safety-net in-memory cleanup
  and answers `{settled:'go', followUpModel}`; it does not start the
  follow-up. Any read that differs: "Node's turn-end reads differ from
  Go's — Node settles it", settleTurnEnd as before, `{settled:'node'}`.
- **The follow-up.** Only after `settled:'go'` with a model does Go claim
  the thread (`ClaimIdle`) and send the `generate_response` frame
  (`source:'steering-followup'`, `goSettle:true`) as client `go-turn-end`
  (`SendClaimed`), so a fallback never races a Go claim. A busy thread
  (a newer turn already claimed it) drops it: the steers are in history.
  Node's generate_response answers a `goSettle` send on a busy thread
  with `claimOutcome='busy'`.
- **Contract.** `ct-hold-finish` now holds in node mode too
  (`ctFinishHold` between streamTurn and finalizeTurn,
  `ALMA_CT_FINISH_HOLD_MS=1500` in contract.sh), so a steer can land late
  in both modes. `TestCtLifecycleLateSteer`,
  `lifecycle-late-steer.golden.txt` (node mode, recorded twice,
  identical): a steer sent while the finish is held is answered by a
  second turn (`source` in its generation_completed), 4 rows, 2 provider
  requests. In TURNS mode the log must show "turn end settled by Go" and
  "follow-up turn started from Go", never "reads differ";
  `TestCtGenB28SafetyNet` checks the settle line too.
- **The `-race` timeout in turns.** No deadlock. Under `-race`,
  TestRunLongOneWordStreamFinishes and TestSubagentLongOneWordStreamFinishes
  take 20–40 s (their bound was 20 s), and a full pass is 53–56 s on mac1,
  ~100 s on WSL; `-count>1` also failed on global state
  (TestReserveCitationBlock's fixed key, TestToolSearchRun's cache). The
  time bound is skipped under race (`raceEnabled`, build-tagged), the
  key is unique, the cache reset. WSL `-race -count=2`: turns 186 s green,
  threads, genreg, nodebridge green.
- **Validated.** Wide set (Gen, Turn, Steer, Goal, Cron, Retry, Stop,
  Supersede, Delete, BgResume, ToolContext, Lifecycle, Search) on WSL: go
  ×3, go-proxy, `ALMA_NODE_TURN_SETTLE=1`, `ALMA_NODE_TURN_FINISH=1`, 0
  DISAGREES, 0 "reads differ", ~97 ends settled by Go per go run. The
  steer is sent once the log shows "finish held" (sent earlier it can be
  folded mid-stream); with that, LateSteer + B28 3× green in all three
  modes. Sabotage (Go never sends the follow-up): LateSteer and B28
  LateSteer go red in go mode.

### E1: a Go-run subagent's progress events pushed (2026-11-20, Node f1959ca22)

- **Before.** Every progress event of a Task subagent run Go drives
  (added, delta, step, stream_error, the tool log lines) was one
  `/turn/task-run {op:'event'}` POST — 514 of the run family's 722 calls —
  whose answer is never read. Its one side effect besides the event: the
  bridged turn's idle timer (`touch`).
- **Shape.** Node's run-setup answer says `eventPush: true`. Go then sends
  each event on the bridge socket, `{type:'__alma_go', op:'task_event',
  taskId, turnId, event}` (`threads.Service.PushTaskEvent`); Node's socket
  handler hands it to `GoTurnBridge.taskEventPushed`, which touches the
  turn (not aborted) and runs `goTaskRunOp({op:'event'})` at once, so
  events are handled in socket order with Go's broadcasts. The answered
  ops (record, call, finish) need every earlier event handled — the
  finish completes the last added message — so the first one after a push
  fences the socket (`fenceEvents`): one round trip per answered op at
  most, instead of one per event. A push that fails sends that event and
  the run's later ones as calls (logged once).
- **Kill switch.** `ALMA_NODE_TASK_EVENT=1` (Go's env): every event a
  call, as before. An older Node without `eventPush` gets calls too.
  `ALMA_NODE_TASK_RUN=1` leaves the whole run Node's.
- **Contract.** `ct_task_event_go_test.go`, `task-event-push.golden.txt`
  (node mode, recorded twice, identical): a Task whose subagent runs Bash;
  the client's event order (subagent added > delta > completed between the
  parent's rows and generation_completed, completed carrying the final
  text), the task log's roles and its tool line. In TURNS mode a Go-run
  task must log "progress events pushed to Node", never under the kill
  switch, and Node must log no failed pushed event. Unit:
  `TestTaskEventPush` (pushed, older Node, kill switch, push fails; no
  answered op right after a push without a fence), vitest
  `task-event: a pushed subagent progress event…`.
- **Validated.** Wide set + Task/Subagent on mac1: go ×3 (72 green, 17
  runs push), go-proxy (71), `ALMA_NODE_TASK_EVENT=1` (72); 0 DISAGREES,
  0 failed pushes. Task-run POSTs over the set: 214 → 59. Sabotage (Go
  sends the push under a wrong op): TestCtTaskEventPush and TestCtTaskRun
  go red. `-race` turns/threads/nodebridge green; vitest 170; tsc 147.

## Lifecycle endgame: a Go turn's generation is Go's (plan, 2026-11-20)

Goal: for a Go turn, Go creates and owns the generation-registry entry;
Node's `activeGenerations` is a mirror written from Go's frames (its
AbortController included, which stop and supersede abort), and a Go turn
needs no Node call to start or end besides the Node-only pieces (plugin
hooks, notifications, memory) behind one-way pushes. Each sub-slice has
its own kill switch; `ALMA_NODE_GEN_OWNER=1` turns the whole endgame off,
and slice B's `ALMA_NODE_GEN_REGISTRY=1` implies it. Node inherits Go's
env, so every switch is read in Go (Go simply does not send the new
field / frame) and Node follows what arrives.

Rules every sub-slice keeps (postmortems 011/012): no overloaded
broadcast (a reset carries `reason:'reset'`); every live write marked,
every deletion tombstoned; path replacement atomic; `currentThread` never
set from a snapshot. None of the sub-slices changes a broadcast: the
goldens of every turn path stay as recorded, and the checks are log lines.

Rejected: an await-based create (Node asks, Go mints, Node inserts on the
reply). A stop inside that window (B31's held set is one) would find no
Node entry and be lost, and ws can deliver several frames in a tick, so
any mirror insert must be synchronous in the handler anyway.

- **F1 — Go mints the generation.** Go reserves an id (above 2^40, a
  Go-only namespace far above Node's counter) when it claims a send
  (`claim`, `SendClaimed`) and when its retry resets the controller
  (`/turn/retry {op:'reset', gid}`), and hands it to Node with the
  envelope. Node's prepareTurn / resetController give the new controller
  that id (`assignGenerationId`, never twice) before the set, and the set
  goes out as `{op:'gen', action:'create', gid}`; Go applies it against
  its reservation (`genreg.Create`, "generation G created from Go's
  reservation"; one it did not reserve is applied and warned). The entry
  is the same one the set made, so B28–B31 (acks, held sets, placeholder
  reads) hold as they are. Kill switch `ALMA_NODE_GEN_CREATE=1`.
- **F2 — Go aborts.** A stop or supersede of a Go generation aborts
  Node's mirror controller from Go's frame (`{op:'gen', action:'abort',
  gid}`), not through `/turn/tool-context/close`'s abort. Kill switch
  `ALMA_NODE_GEN_ABORT=1`.
- **F3 — Go deletes at the end.** Go deletes the entry in writeEndState,
  before `thread_generating:false`; Node's mirror deletes the controller
  silently (no abort) on Go's frame, and finalizeTurn skips its delete
  for a Go-minted controller. Kill switch `ALMA_NODE_GEN_DELETE=1`.
- **F4 — the finish as a push.** `/turn/finish` + `/turn/end-state` become
  one push with a reply frame for the Node-only effects (hooks,
  notifications, memory). Kill switch `ALMA_NODE_GEN_FINISH_PUSH=1`.

### F1: Go mints a Go turn's generation (2026-11-20, Node 7417c1055)

- **Shape.** `genreg.Reserve(thread, claim)` / `Create(thread, gid)`
  (`internal/genreg/create.go`). `threads.Service.claim` and
  `SendClaimed` put the reserved id on the forward envelope (`gid`);
  `ReserveGeneration` gives `turns.Runner`'s retry its reset's id
  (`TurnRetryRequest.Gid`). A reservation outlives its claim (a turn Node
  queues may make its controller after claim_end); unconsumed ones are
  bounded (4096, swept at twice that). Node: `GoClaim.gid` →
  `turnOpts.goGid` → prepareTurn's `assignGenerationId`; the bridge's
  reset passes `gid` to `host.retry.resetController(turn, gid)`;
  `sendGenerationChangeToGo` sends a Go id's set as `create`, which
  `PendingGenSets` records as it does a set (B31). A Node fallback that
  runs prepareTurn twice gets a Node id the second time (an id is never
  given to two controllers).
- **Kill switch.** `ALMA_NODE_GEN_CREATE=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): Go reserves nothing, Node's counter names
  every controller, every frame is a set.
- **Contract.** Goldens unchanged (every Go turn's start and the retry
  goldens run through F1). `ct_lifecycle_f_test.go`:
  FinishNormal must log one create from Go's reservation in go mode,
  RetrySuccess two (the send's and the reset's) when Go runs the retry,
  none under the kill switch; `b31NoWarn` rejects a create Go did not
  reserve. Unit: `TestReserveCreate`, `TestReserveOutlivesClaim`,
  `TestReserveBounded`; vitest `lifecycle endgame F1` (registry,
  bridge reset).
- **Validated** (WSL ubuntu-wsl; mac1 and mac2 were over their caps).
  Wide set (Gen|Turn|Steer|Goal|Cron|Retry|Stop|Supersede|Delete|BgResume|
  ToolContext|Lifecycle|Search|Task|Subagent): go ×3, 531/532/531
  generations created from Go's reservation, 0 unreserved, 0 DISAGREES;
  `ALMA_NODE_GEN_CREATE=1` and go-proxy: 0 creates, 0 DISAGREES. The same
  tests are red in every mode there, kill switch and go-proxy included
  (WSL's herdr and the C4/C5/tools-keys/prompt-cache goldens), so they
  are not F1's. Sabotage (Go sends no gid on the forward): FinishNormal
  and RetrySuccess red ("timed out … created from Go's reservation").
  `-race` genreg/threads/turns/nodebridge green; vitest 172; tsc 148
  (= origin/main's 148, per-file identical).

### F2: Go aborts a Go generation by frame (2026-11-20, Node 87c464c0a)

- **Shape.** A stop or supersede Go serves (`threads/genctl.go`) runs its
  Node phases through `closeTurn` (`threads/genabort.go`): the context
  phase as `{op:'gen', action:'abort', reqId, turnId, gid, reason}` on the
  bridge socket, answered by `{op:'gen_aborted', reqId, stopped,
  threadId, inflight}`; a stop's row phase as `{op:'gen',
  action:'settle', turnId}` (no answer), in order after Go's stop
  broadcasts. Node (`handleGoThreadsBridge` → `GoTurnBridge.genFrame`)
  aborts only the controller of generation `gid` — the one Go's registry
  names —, otherwise answers `stopped:false` and Go hands the client's
  frame to Node as before. The abort's registry delete reaches Go as
  Node's numbered gen frame before the answer. A bridge that goes down
  fails the pending aborts (`failAborts`). Only a turn whose begin said
  `genFrames` (`TurnPrepareResponse.GenFrames`, `Runner.GenFrames`) is
  aborted this way: an older Node gets the HTTP call.
- **Kill switch.** `ALMA_NODE_GEN_ABORT=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): `/turn/tool-context/close` as before.
- **Contract.** Goldens unchanged. `lifecycleF2Check`
  (`ct_lifecycle_f_test.go`), hooked into B24's served-in-Go stop and
  B27/B28's supersedes: exactly one "[genctl] … aborted by Go's frame"
  and one "[GoTurn] … aborted from Go's frame" line per stop/supersede in
  go mode, none under the kill switch. Vitest `lifecycle endgame F2`.
- **Validated** (WSL ubuntu-wsl; mac1 and mac2 were over their caps).
  Wide set (Gen|Turn|Steer|Goal|Cron|Retry|Stop|Supersede|Delete|BgResume|
  ToolContext|Lifecycle|Search|Task|Subagent): go ×3 all green, each with
  35 aborts by Go's frame (35 taken by Node, 0 naming another
  generation) and 29 stop settles from Go's frame, 0 DISAGREES;
  go-proxy and `ALMA_NODE_GEN_ABORT=1` green with 0 frames, 0 DISAGREES.
  Sabotage (`abortByFrame` always false): B24ServedBy and B27 red
  ("timed out … aborted by Go's frame"). `-race`
  genreg/threads/turns/nodebridge green; vitest 173; tsc 148 (= origin/main).

### F3: Go deletes a Go generation at its end (2026-11-20, Node 4baf50f89)

- **Shape.** When Go writes a Go turn's end state (D2, or D4's error end)
  and Node's begin said `genDelete`, the runner deletes the registry entry
  first (`turns/gendelete.go` → `threads.Service.EndGeneration`): the
  frame `{op:'gen', action:'delete', threadId, turnId, gid}` goes to Node
  on the bridge socket, then `genreg.EndGoTurn` drops the entry — only the
  turn's own Go-owned one — ("[genreg] … go turn X ended in Go
  (generation G)"), all before generation_completed and
  `thread_generating:false`. `TurnFinishRequest.GenDeleteByGo` tells
  Node's finish: finalizeTurn / finalizeTurnError leave a Go-minted
  controller registered (`endStateByGo.genLeft`), and Node's mirror
  deletes it silently, keyed on the gid, when Go's frame comes
  (`deleteGenerationFromGo`, "[GoTurn] … generation G deleted from Go's
  frame"); a controller another generation replaced is kept. Node's
  delete echo reaches Go as its usual numbered frame and finds nothing.
  If Go's frame never came (no end state from Go, a failed send), the
  end-state settle deletes it ("Go's delete frame did not come").
- **Kill switch.** `ALMA_NODE_GEN_DELETE=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): finalizeTurn deletes, as before.
- **Contract.** Goldens unchanged. `lifecycleF3Check`, hooked into
  FinishNormal and FinishError: one Go and one Node delete line in go
  mode, none under the kill switch, never Node's fallback. Unit
  `TestEndGoTurn`; vitest `lifecycle endgame F3`.
- **Validated** (WSL, wide set Gen…Subagent): go ×3 — 72 pass each,
  113 Go deletes and 113 Node mirror deletes per run, 0 kept, 0 fallback,
  0 DISAGREES; one go run had a single `TestCtGenB28LateSteer` red ("turn-end
  compares with the late steer: 0 of 1") that did not come back in 9 reruns
  (6 go, 3 with the kill switch) — its log shows the late steer compared and
  followed up as it should; go-proxy and `ALMA_NODE_GEN_DELETE=1` green with
  no F3 lines. Sabotage (endGeneration never sends the frame): FinishNormal
  and FinishError red, "waiting for generation deleted by Go". vet, `-race`
  on genreg/threads/nodebridge/server/turns, vitest 174, tsc 148.

### F4: a Go turn's finish and end state are pushes on the bridge socket (2026-11-21, Node 4baf50f89)

- **Shape.** When Node's begin says `finishPush`, the runner sends the
  turn's finish and its end state as frames on the `/ws/threads` bridge
  socket instead of POST `/__alma_go/turn/finish` and
  `/__alma_go/turn/end-state` (`turns/finishpush.go` →
  `threads.Service.PushTurnCall`):
  `{op:'turn_call', reqId, call:'finish'|'end-state', body}` goes out in
  order with Go's other frames, and Node answers `{op:'turn_reply', reqId,
  status, body}`. The bodies and answers are the HTTP calls' own:
  `GoTurnBridge.pushedCall` runs `finish` / `endState` and logs "[GoTurn]
  turn X: finish pushed by Go" / "end state pushed by Go". A non-200
  answer is a `TurnHTTPError`, as over HTTP. When the bridge drops, the
  pending calls fail (`failCalls`), and Node's END_STATE_HOLD_MS fallback
  writes the end state. The fences stay where they were. A subagent
  Runner has no PushCall and keeps HTTP.
- **Kill switch.** `ALMA_NODE_GEN_FINISH_PUSH=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): the HTTP calls.
- **Contract.** Goldens unchanged. `lifecycleF4Check`, hooked into
  FinishNormal and FinishError: in go mode one pushed finish, plus one
  pushed end state when Go writes the end state; none under the kill
  switch. vitest `lifecycle endgame F4`.
- **Validated** (WSL, wide set Gen…Subagent): go ×3 — 72 pass each, ~265
  pushed finishes and ~119 pushed end states per run, 0 POSTs to
  /turn/finish or /turn/end-state, 0 failed pushes, 0 DISAGREES; go-proxy
  green with no pushes; `ALMA_NODE_GEN_FINISH_PUSH=1` green, all over HTTP
  (265 / 119). Sabotage (finishPush on the wrong begin flag): FinishNormal
  and FinishError red, "waiting for finish pushed by Go". vet, `-race` on
  genreg/threads/nodebridge/server/turns (turns once red under load in the
  first run, which did not show the test name; then green 4 times in a row), vitest 175, tsc 148.

### F5: a Go turn's row ops are pushes on the bridge socket (2026-11-21, Node 9dd5b691c)

- **Shape.** When Node's begin says `rowPush`, the runner's row ops
  (first, stream, stopped, read, reindex, touch — `t.row()` and the
  streaming row's touch) go to Node as `turn_call` frames with call `row`
  on the bridge socket (`turns/rowpush.go` → `PushTurnCall`) instead of
  POST `/__alma_go/turn/row`. Body and answer are the HTTP call's:
  `GoTurnBridge.pushedCall('row')` runs `row()` and logs "[GoTurn] turn
  X: row <op> pushed by Go" (not for touch / stream). The row writes, their
  broadcasts (message_added / message_updated through
  enrichMessageForBroadcast) and their order are Node's as before; the
  calls now land in socket order with Go's other frames, and each still
  waits for its answer, so no live write or tombstone moves. A subagent
  Runner has no PushCall and keeps HTTP.
- **Kill switch.** `ALMA_NODE_GEN_ROW_PUSH=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`).
- **Contract.** Goldens unchanged. `lifecycleF5Check` in FinishNormal: one
  pushed first row and no `/turn/row` request in go mode; none pushed
  under the kill switch. vitest `lifecycle endgame F5`.
- **Validated:** go mode on mac1: 72 pass, 0 DISAGREES; 259 first and 35 stopped rows pushed, 0 `/turn/row` requests for them (545 with the kill switch). go2/go3 on WSL 72/72, go-proxy 71/71, 0 DISAGREES; sabotage (`!t.p.RowPush`) fails FinishNormal on "row first pushed by Go". vet, -race turns/threads/nodebridge (turns once red on TestTaskEventPush, whose call:* fence check raced the stream's events; narrowed, then -count=400 green), vitest 176, tsc 148.

### F6: refs effects are pushes on the bridge socket (2026-11-21, Node 9dd5b691c)

- **Shape.** `nodebridge.Client.RefsEffect` (and `ThreadSync`, its
  broadcast-only form; plan, cron, crystal, workspaces, remote hosts,
  refs, thread routes, briefs, email, usage migration) sends
  `{op:'refs_effect', invalidate?, broadcast?}` on the bridge socket and
  then a fence (`threads.Service.PushRefsEffect`), so the effect is done
  when the call returns, as it was when POST `/__alma_go/refs-effect`
  answered. Node runs the HTTP handler's code (resolve-cache invalidate,
  broadcastThreadSync) and logs "[GoBridge] refs effect pushed by Go:
  <type>". The fence wait is capped at 10s (the HTTP client's timeout;
  some callers' contexts have none). A frame that could not be sent (the
  socket is down, go-proxy mode, startup) goes over HTTP.
- **Kill switch.** `ALMA_NODE_GEN_REFS_PUSH=1` (or `ALMA_NODE_GEN_OWNER=1`).
- **Contract.** Goldens unchanged. `lifecycleF6Check` in TestPlanLifecycle
  (plan_update pushed in go mode, none under the kill switch). Go unit
  test `TestRefsEffectPush` (push, fallback, push error, kill switch).
- **Validated:** with F7, below.

### F7: threads-rt calls are pushes on the bridge socket (2026-11-21, Node 9dd5b691c)

- **Shape.** `nodebridge.Client.ThreadsRT` / `ThreadsRTLong` send the op
  as `turn_call` call `threads-rt` (`threads.Service.PushThreadsRT`) and
  wait for its `turn_reply`, instead of POST `/__alma_go/threads-rt`.
  Node's handler is the route's own (`threadsRt`, now shared by the route
  and `goThreadsRt`), so every op answers as before, status included; it
  logs "[GoBridge] threads-rt <op> pushed by Go". ThreadsRT keeps its 10s
  deadline on the push; ThreadsRTLong none. Not sent: HTTP.
- **Kill switch.** `ALMA_NODE_GEN_RT_PUSH=1` (or `ALMA_NODE_GEN_OWNER=1`).
- **Contract.** Goldens unchanged. `lifecycleF7Check` in TestCtGenB30Notice
  (notice-added pushed in TURNS mode, none under the kill switch). Go unit
  test `TestThreadsRTPush`.
- **Validated:** first wide run red: the frames went through encoding/json, which writes a `*jsonx.Object` body or broadcast data as {} (threads-rt "unknown op", empty plan_update) — frames are now built with jsonx (`refsEffectFrame`, `pushBody`; unit test `TestPushFramesEncodeJSONXObjects`). Then on mac2, wide set + TestPlan: go ×3 75/75, 0 DISAGREES, refs effects pushed 235, threads-rt pushed ~175, HTTP refs-effect and threads-rt 0; bridge calls 1005 → 638. go-proxy 74/74 (nothing pushed); both kill switches 75/75 (235 refs-effect + 175 threads-rt over HTTP, 1047 calls); ALMA_NODE_GEN_OWNER=1 75/75 (2037 calls). Each kill switch alone (mac1) 75/75, 0 DISAGREES (REFS_PUSH=1: 0 refs pushed, 173 threads-rt pushed, 859 calls; RT_PUSH=1: 235 refs pushed, 0 threads-rt pushed, 797 calls). Sabotage (each push condition inverted, go mode): TestPlanLifecycle fails on "refs effect pushed by Go: plan_update", TestCtGenB30Notice on "threads-rt notice-added pushed by Go". vet, -race turns/threads/nodebridge (turns once red on TestTaskEventPush, whose call:* fence check raced the stream's events; narrowed, then -count=400 green), vitest 176, tsc 148.

### F8: retry steps are pushes on the bridge socket (2026-11-21, Node 1e16e852b)

- **Shape.** When Node's begin says `retryPush` (the host has a retry
  host), `Runner.runRetry`'s steps (giveup / reset / attempt) go to Node
  as `turn_call` frames with call `retry` (`turns/retrypush.go` →
  `PushCall`) instead of POST `/__alma_go/turn/retry`. Body and answer are
  the HTTP call's: `GoTurnBridge.pushedCall('retry')` runs `retry()` and
  logs "[GoTurn] thread X: retry <op> pushed by Go". A frame that could not
  be sent goes over HTTP; one sent and then failed does not (the step may
  have run). The steps land in socket order with the turn's row/finish
  frames, so a reset can no longer overtake the failed attempt's last row
  push.
- **Kill switch.** `ALMA_NODE_GEN_RETRY_PUSH=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`).
- **Contract.** Goldens unchanged (lifecycle-retry-success / giveup /
  budget cover the paths). `lifecycleF8Check` in RetrySuccess (reset,
  attempt) and RetryGiveUp (attempt ×2, giveup): each step pushed and no
  `/turn/retry` request in go mode; none pushed under the kill switch. Go
  unit test `TestRetryPush`, vitest `lifecycle endgame F8`.
- **Validated:** go mode on mac1, wide set + TestPlan: 75/75, 0 DISAGREES; 100 reset, 103 attempt and 6 giveup steps pushed, 0 `/turn/retry` requests; bridge calls 633 → 419 (go2 421, go3 422, both 75/75). go-proxy 74/74 (none pushed); ALMA_NODE_GEN_RETRY_PUSH=1 75/75, 0 pushed, 625 calls; ALMA_NODE_GEN_OWNER=1 75/75 on F8 (2074 calls; its one red was the S1 golden, not yet recorded in that tree). Sabotage (`!p.RetryPush`): RetrySuccess and RetryGiveUp fail on "retry steps pushed by Go", RetryBudget passes. vet (+ -tags contract), -race turns/threads/nodebridge, vitest 177, tsc 148.

  Remaining calls in go mode after F8 (wide set + TestPlan): personal-host 66, turn/trace 62, turn/task-run 59, cron 51, turn/task 37, plugin-providers 33, turn/steering 27, turn/validate 20, crystal 17, providers-written 14, settings-written 11, turn/bash 9, skills-effect 4, ≤ 2 each for turn/compact, plugins, memory-status, skills-env, rearview/milestone, mcp-state.

### Turn begin: what needs the plugin runtime (2026-11-21, Node 1e16e852b)

A Go turn's begin is Node's `GoTurnBridge.begin` → `prepareTurn` +
`prepareTurnRequest`. Phase by phase, with what each needs:

| Phase | Plugin runtime? | Go today |
| --- | --- | --- |
| supersede gate, settings read | no | stop gate is Go's (slice C) |
| bg-resume / ephemeral context (platformHint, group chat) | no | — |
| save the user message + message_added | no | Go's row writes exist (B27/F5) |
| history load + compaction view (`buildEffectiveMessages`) | no | C5 turn-start compaction |
| QuickChat Hummingbird live context | no (Electron renderer IPC) | Electron-only, absent from the server |
| controller + `thread_generating` | no | F1 (Go mints the gid) |
| artifacts / auto worktree (`gitService.createWorktree`) | no | git exec, not ported |
| session workspace + **slug** (tool model) | only for a `plugin:` tool model | **S1, below** |
| workspace snapshot (`snapshotService`, 897 LOC) | no | not ported |
| thinking binding | no | — |
| provider config (`providerRegistry.isPluginProvider`) | yes for a `plugin:` chat model | Go builds non-plugin models |
| MCP servers / skills resolution | no (MCP is Go's B7; skills Go's) | partial |
| `chat.message.willSend` hook | **yes** — but a no-op without subscribers (`pluginHooks.getHooks(name).length`) | — |
| tool / memory / skill analysis | no (tool model; plugin tool model → Node) | Go endpoints exist |
| tool catalog (`getPluginToolsForAISDK`) | **yes** when a plugin registers tools | built-ins Go's |
| system prompt | no | Go endpoints exist |
| capabilities / provider options | plugin providers only | Go's for the rest |
| AI model | plugin providers only | Go's (aiModel) |

So a turn needs the plugin runtime at begin only when (a) the chat or tool
model is a `plugin:` provider, (b) a plugin subscribes to
`chat.message.willSend`, or (c) a plugin registers tools. Everything else
is Node only because the code lives there. Order to port, smallest and
most independent first: **S1** slug (the only LLM call at begin), **S2**
snapshot, **S3** auto worktree, **S4** the message save + history view
(needs the ledger's live-write rules, postmortem/011), then the rest of
the request build behind one "no plugin touches this turn" check that Go
asks Node once (hooks + tools + providers), so a plugin-free turn begins
with no Node work.

### S1: the session-workspace slug is Go's (2026-11-21, Node 1e16e852b)

- **Shape.** prepareTurn's first-turn workspace provisioning asks Go
  (`POST /__alma_go/turn/slug {text}`, `electron/go-slug.ts`, handed
  `ALMA_GO_SLUG_URL`) before its own `generateSlugFromUserMessage`. Go
  (`threadshttp/slug.go`) resolves the tool model (`toolmodel.Resolve`),
  builds it with toolgen (usage 'tool', no thread), sends Node's
  instructions with an 8 s deadline, and reads the answer as Node does
  (trim, one quote off each end, `sanitizeBranchName`, ≥ 2 chars). It
  answers `{slug}` (null = Node's null → `chat-<id>` folder) or
  `{fallback}` when nothing was sent (a `plugin:` tool model, a provider
  type toolgen does not build, a lone surrogate, unreadable settings) and
  Node runs its own. Divergence: Node leaves a timed-out request running;
  Go cancels it.
- **Kill switch.** `ALMA_NODE_GEN_SLUG=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): Go does not hand Node the URL. go-proxy
  mode (route group `turn-slug` off) keeps it in Node too.
- **Contract.** New golden `turn-slug.golden.txt` (TestCtTurnSlug,
  recorded twice in node mode): five first turns — a quoted, non-ASCII
  answer; a stray quote; a too-short answer; a 400; a title as the hint —
  each with the tool-model request body, the folder and the workspace
  name. Go unit tests `TestSlugSanitize`, `TestServeSlugFallback`,
  `TestSlugEnabled`; vitest `go-slug`.
- **Validated:** go 77/77 ×2 (one run had a TestCtTitle/regenerate race:
  the test read the title broadcasts before they arrived on the socket;
  the test now waits for them, and TestCtTitle+TestCtTurnSlug then went
  green in node mode and 5/5 in go mode on mac2). DISAGREES 0 everywhere.
  Go answered the slug in each case it could; `[GoSlug] fallback:
  unported` once per go run (the provider type toolgen does not build).
  proxy 76/76, kill switch 77/77, OWNER 77/77, all with no Go slug
  answers. Bridge calls go 436–439. Sabotage (different instructions)
  fails TestCtTurnSlug on the golden. vet and -race (threadshttp, server)
  OK; vitest 180 (go-slug, go-turn-bridge, generation-registry,
  threadStateLedger); tsc 148.

### S2: the workspace snapshot is Go's (2026-11-21, Node 1e16e852b)

- **Shape.** prepareTurn's pre-generation snapshot asks Go
  (`POST /__alma_go/turn/snapshot {workspacePath, message}`,
  `electron/go-snapshot.ts`, handed `ALMA_GO_SNAPSHOT_URL`) before its own
  `snapshotService.createSnapshot`. Go (`internal/snapshots`, a mirror of
  snapshotService + snapshotIgnore: config.json, the ignore globs and
  .gitignore, the sha256 object store, index.json, history.json, the
  100000-file cap) answers `{snapshot}`, `{error}` (Node's catch logs it as
  its own failure) or `{fallback}` (unreadable body; Node snapshots
  itself). Node still writes the id into the user message and broadcasts
  message_updated, and still owns rollback/restore; Go re-reads index.json
  by its stamp because a Node rollback rewrites it.
- **Kill switch.** `ALMA_NODE_GEN_SNAPSHOT=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): Go does not hand Node the URL. go-proxy
  mode (route group `turn-snapshot` off) keeps it in Node too.
- **Contract.** New golden `turn-snapshot.golden.txt` (TestCtTurnSnapshot,
  recorded twice in node mode): four turns in one workspace — the first
  snapshot, a change set, a files-only rollback by Node, a turn after the
  rollback — with config.json, history.json, the snapshot's keys, stats,
  parent and index, the .gitignore, and the files after the rollback. Go
  unit tests `TestCompileIgnoreGlob`, `TestCreate`,
  `TestCreateTooLargeAndShared`; vitest `go-snapshot`.
- **Validated** (WSL; mac1 and mac2 were over their caps): wide set +
  TestPlan go 78/78 ×3, 161 snapshots made in Go per run, bridge calls
  448–458; proxy 77/77, kill switch 78/78, OWNER 78/78, none made in Go.
  DISAGREES 0 everywhere. Sabotage (no index reload) fails
  TestCtTurnSnapshot on the after-rollback stats. vet (+ -tags contract)
  and -race (snapshots, threadshttp) OK; vitest 181 (go-snapshot,
  go-turn-bridge, generation-registry, threadStateLedger); tsc 148.

### S3: the auto worktree is Go's (2026-11-21, Node 1e16e852b)

- **Shape.** Node's prepareTurn still decides that a turn gets an auto
  worktree (thread `useWorktree` ?? project `autoWorktree` || Settings →
  `general.autoWorktreeAll`; first message; not a worktree; not remote),
  then asks Go (`POST /__alma_go/turn/worktree {threadId, workspaceId,
  userText}`, `electron/go-worktree.ts`, handed `ALMA_GO_WORKTREE_URL`).
  Go (`workspaces/autoworktree.go`, `depsetup.go`,
  `threadshttp/turn_worktree.go`) does what Node's block did: isGitRepo, an
  adjective-animal name, `~/alma/worktrees/<sanitized project>/<name>`,
  fetchAndGetLatestRef (remote default branch, the project's base branch,
  or HEAD without a remote), `git worktree add -b`, the dependency install
  in the background, the workspaces row, the thread's workspaceId,
  `workspace_created` + `thread_updated`, and in the background the tool
  model's branch name (Node's instructions, ≥ 3 chars) → `git branch -m`,
  the row's worktreeBranch/name, `workspace_updated`. It answers
  `{workspacePath}` (the worktree, or the project's own path when it is not
  a repository or a step failed — logged as Node's catch does) or
  `{fallback}` before doing anything (bad body, no workspace, or a tool
  model toolgen does not build while there is text to name the branch
  from — a `plugin:` tool model stays Node's). threadshttp cannot import
  workspaces (cycle through refs), so server.go injects Create/Rename
  (`threadshttp.Worktrees`). Divergence: Go's exec finds `npm.cmd` on
  Windows where Node's shell-less spawn fails.
- **Kill switch.** `ALMA_NODE_GEN_WORKTREE=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): Go does not hand Node the URL. go-proxy
  mode (route group `turn-worktree` off) keeps it in Node too.
- **Contract.** New golden `turn-worktree.golden.txt` (TestCtTurnWorktree,
  recorded twice in node mode), against a local bare origin: a rename from
  a quoted non-ASCII request; a second turn (no new worktree); a too-short
  answer and a 400 (no rename); the project's base branch; no remote; not a
  git repository; the thread's `useWorktree: false`; Settings →
  autoWorktreeAll. Each case keeps the new row, the thread's workspace, the
  worktree's files and history, the branch-name request body and the
  rename. In go mode each worktree is made in Go (`[AutoWorktree] in Go`),
  in every other mode none. Go unit tests `TestSanitizeWorkspaceName`,
  `TestWorktreeName`, `TestDepProjectType`, `TestBranchFromAnswer`,
  `TestServeWorktreeFallbacks`; vitest `go-worktree`.
- **Validated:** (WSL; mac1 and mac2 were over their caps): wide set +
  TestPlan go 79/79 ×3, 7 worktrees made in Go per run (the seven cases
  that reach git), bridge calls 453–456; proxy 78/78, kill switch 79/79,
  OWNER 79/79, none made in Go. DISAGREES 0 everywhere. Sabotage (the
  row's name as `<project> [<name>]`) fails TestCtTurnWorktree on the
  golden. vet (+ -tags contract) and -race (workspaces, threadshttp) OK;
  vitest 184 (go-worktree, go-snapshot, go-turn-bridge,
  generation-registry, threadStateLedger); tsc 148.

### S4a: a Go turn's user row is saved by Go (2026-11-21, Node 5f105c51f)

- **Shape.** prepareTurn's step 1 for a Go-bridged turn (`goRowWrites`,
  `ALMA_GO_TURNS=1` and Go's `ALMA_GO_USER_SAVE=1`) sends a `user_save`
  frame on the bridge socket (`{reqId, threadId, message: {id, role,
  parts} before persistence, metadata: messageOriginMetadata,
  replaceMessageId?, userParticipation}`) and waits ≤ 10 s for
  `user_saved`. Go (`threads/usersave.go` → `threadshttp/turn_user.go`)
  does what Node's block did: persistUIMessageImages
  (`turns.PersistUIMessageImages`, gallery cache), the insert position
  (the edited row's parent/slot/depth, else the activePath's tail and
  length), the row insert + activePath append/replace in one transaction
  (`msgtree.Insert`, B25's line and B26's hold kept), the gallery delete,
  the FTS and message index (`msgindex.Reindex`), the user
  `message_added` (enriched: slotId, depth, versionIndex, versionCount),
  pushed ahead of the answer so Node's later events keep Node's order.
  It answers `{ok, id, broadcast}`: `broadcast:false` when the index needs
  Node (`msgindex.ErrNode`) or a tool part makes the row Node's to enrich
  — Node indexes and broadcasts.
  `{ok:false, fallback}` (no db, a data URL Go does not persist, a missing
  replace target, an insert error) writes nothing and Node saves the row
  as before, with the same ui id. Still Node's: the time clue
  (`indexMessageTimeClues`, no Go extractTimeClues yet), the title
  scheduling (Node's title chain orders the user-message pass before the
  completion pass — a Go-scheduled pass outside it raced the session
  slug's title read, TestCtTurnSlug; with the Go title path on the work is
  Go's `/turn/title` anyway), the history read and `thread_updated`, and
  the compaction view.
- **Kill switch.** `ALMA_NODE_GEN_USER_SAVE=1` (or `ALMA_NODE_GEN_OWNER=1`,
  `ALMA_NODE_GEN_REGISTRY=1`): Go does not set `ALMA_GO_USER_SAVE` for
  Node. go-proxy mode has no Go turns, so Node saves it.
- **Contract.** New golden `turn-user-save.golden.txt`
  (TestCtTurnUserSave, recorded twice in node mode, identical): a first
  send with userMessageMetadata, a second, an edit of the second (version
  1 of 2, savedTails) and an inline PNG (rewritten to a gallery cache URL
  that serves 200). Each send keeps the user message_added and
  thread_updated payloads, the event order up to `thread_generating:true`,
  the activePath and savedTails; the edited text is found by the thread
  search; `wireTokenRatio` (usage calibration) is normalised. In go mode
  each row is saved in Go (`[turns-s4] ... saved in
  Go`), in every other mode none. Go unit tests `TestUserSaveChildEnv`,
  `TestSaveTurnUser`.
- **Validated:** (mac1): wide set + TestPlan + TestCtTurnUserSave go
  80/80 ×3, 174 user rows saved in Go per run, bridge calls 442 (S4a adds
  none: the frames ride the bridge socket); proxy 79/79, kill switch
  80/80, OWNER 80/80, none saved in Go. DISAGREES 0 everywhere. Sabotage
  (versionIndex + 1) fails TestCtTurnUserSave on the golden. vet
  (+ -tags contract) and -race (threads, threadshttp, turns, server) OK;
  vitest 177 (go-turn-bridge, generation-registry, threadStateLedger);
  tsc 148.

### S4b: a Go-saved user row's time clues are read by Go (2026-11-21, Node cf1b82a2b)

- **Shape.** Node's order after the user row is saved stays: message_added,
  then `void indexMessageTimeClues(id).then(count → time_clues_changed)`,
  then the title scheduling and the history read. When Go saved the row
  (S4a) and it is a user participation, Go's `user_saved` says
  `timeClues:true` and Go reads the clues after answering
  (`refs.IndexMessageTimeClues`, `refs/timeclue_read.go`): the incognito
  and source-hash state checks, the tool model's reading
  (timeClueModel.ts: the cheap gate, the anchor, the SYSTEM prompt
  verbatim, the zod schema, the trim/verify against the text, two readings
  at a time), the offline grammar when the model has no usable answer
  (src/lib/references/timeClues.ts: dates, spans, relative words, clocks,
  Chinese numerals, date chips; offsets in UTF-16 units), the hash
  re-check, and the clue rows + `time_clue_index_state` in one transaction.
  Go then sends `time_clues_read {messageId, count, hasMore, parser}`.
  Node's user_saved handler, before the save resolves, registers that
  answer as the message's in-flight reading (`adoptTimeClueReading`), and
  prepareTurn runs its `indexInsertedMessage` and its own
  indexMessageTimeClues call with that reading as the in-flight one
  (`shareTimeClueReading`) even when Go's answer has already landed, so
  they share it as they share Node's own reading of a row Node saved; the
  broadcast stays Node's, from the same `.then`. Without that, a grammar
  reading Go had settled (parser grammar, model available: Node's reuse
  rule says re-read) cost a third model request.
- **The later reading stays Node's, in both modes.** The pre-generation
  snapshot's `updateMessageMetadata({snapshotId})` fires
  `invalidate_time_clue_state_update` (any metadata write drops the index
  state) and re-indexes the row: Node reads it again with the tool model
  after the turn's reading settled, with no broadcast. Go owns the turn's
  reading only; that one is what the dialog sees first.
- **Go defers** (`ErrTimeCluesNode`, nothing written, `node:true`, Node
  reads it as before) on anything whose JS behaviour Go does not copy
  byte for byte: invalid UTF-8/U+FFFD, a cut through a surrogate pair,
  U+212A/U+017F (`/iu` folding), a lower-casing that changes length, a
  zone Go rejects or an `Etc/` zone (Intl renames them), a non-ISO
  createdAt, a deferred range in a chip, a non-string source or odd parts,
  a plugin tool model (smallText not in Go), more than 4 hash re-reads.
  Node gives up on Go after 120 s (Go's own limit is 90 s) and on a
  closed bridge, and reads the row itself.
- **Kill switch.** `ALMA_NODE_GEN_TIME_CLUES=1`; also off with S4a's
  switches (USER_SAVE / OWNER / REGISTRY). go-proxy mode has no Go turns.
- **Contract.** New golden `turn-time-clues.golden.txt`
  (TestCtTurnTimeClues, recorded twice in node mode, identical): eight
  turns — plain text (no model call), a fenced model answer (trim,
  case-insensitive verify, endDate ≤ date nulled, an expression the text
  lacks dropped, a null date with a known zone dropped, a chip), garbage
  (grammar: relative words checked against today in the zone, spans,
  本周期, clocks, 12月1号上午十二点), a 400 with no zone, an unknown-zone
  model answer, a zod reject (2031-02-30), prose-wrapped JSON in
  Asia/Tokyo, and `[]` with a chip. The first clue request gets the
  answer at once, a later one waits 3 s (mockllm `Reply.Wait`, new), so
  per case the golden keeps the clues the turn's reading wrote, read at
  its time_clues_changed, then time_clues_changed's count, the clues after
  Node's later reading when they differ, the model request count (0 for
  plain text, 2 for every other case, in node and go mode alike) and the
  first request (anchor normalised). In go mode each
  case logs `[TimeClues] message M: read in Go` once, in every other mode
  never. Go unit tests `TestExtractTimeCluesGrammar`,
  `TestClueNumberQuirks`, `TestParseModelAnswer`,
  `TestParseWithModelDefersPluginModel`.
- **Validated:** go vet (and `-tags contract`); `-race` on refs, threads,
  threadshttp, server; mockllm Wait/Stall tests. The golden was recorded
  twice in node mode and the copies are identical; go mode matches it.
  Sabotage: flipping `endDate <= date` to `>=` in `verifyAgainstText`
  fails the go run on the model case. The turn's reading keeps Meeting's
  backwards endDate and drops the span's, and Node's later reading puts
  them back. Wide set (+TestPlan, RefsTimeClues, TimeCluesB42):

  | Mode | Passed | Readings in Go | Read by Node |
  | --- | --- | --- | --- |
  | go | 83/83 | 175 | 0 |
  | go2 | 83/83 | 175 | 0 |
  | go3 | 83/83 | 175 | 0 |
  | go-proxy | 82/82 | 0 | 0 |
  | kill switch (`off`) | 83/83 | 0 | 0 |
  | OWNER | 83/83 | 0 | 0 |

  DISAGREES 0 in every mode. vitest (go-turn-bridge, generation-registry,
  threadStateLedger) passes; tsc 148.

### S4c: title scheduling stays Node's (2026-11-21, Node cf1b82a2b)

Not ported, on purpose. prepareTurn's `scheduleThreadTitleGeneration(...,
{applyFallback:false})` enqueues on Node's per-thread title chain, which
orders the user-message pass before the completion pass and before the
session workspace's slug reads the title (S1). Go cannot own that queue
without owning both passes and the slug's read in one place: the
completion pass is scheduled from Node's onFinish/settle path, and S4a
measured that a Go-scheduled pass outside the chain raced the slug's
title read (TestCtTurnSlug). With the Go title path on, the work itself
is already Go's (`/turn/title`, one bridge call per pass); only the
enqueue is Node's, and it costs no LLM call or database write in Node.
It moves when the completion pass and the slug move with it.

### S4d and the no-plugin gate: where the begin stops (2026-11-21, Node cf1b82a2b)

- **S4d (history read, compaction view, thread_updated) is not moved
  alone.** prepareTurn's `getThreadWithMessages` + `buildEffectiveMessages`
  produce `turn.messages`, the input of Node's `prepareTurnRequest`
  (~1500 lines: model boundary, provider config, thinking, MCP/skills,
  the willSend hook, tool/memory/skill analysis, the tool catalog, the
  system prompt, provider options) and of every retry rebase
  (`refreshMessagesForRetry`). A Go read would ship the same rows back to
  Node and remove no Node work; the `thread_updated` push alone saves one
  `getThreadById`. Go already has the view (`threadshttp/b49.go`
  `buildEffective`, C5's turn-start compaction), so S4d lands with the
  request build, not before it.
- **The no-plugin gate needs that request build in Go.** A turn needs
  the plugin runtime only for (a) a `plugin:` chat or tool model, (b) a
  `chat.message.willSend` subscriber, (c) plugin-registered tools. Today
  the check would have nothing to switch to: the begin after the user
  row (S4a) and its time clues (S4b) is still Node's code path end to
  end. Measured with `ALMA_GO_BRIDGE_TRACE=1` (wide set + TestPlan +
  time-clue tests): go mode 470 / 468 / 469 Go→Node bridge calls over
  three runs, S4b off (`ALMA_NODE_GEN_TIME_CLUES=1`) 471, OWNER 2302,
  go-proxy 1. S4b moves the reading, not a bridge call (time_clues_read
  rides the turn socket), so before and after are the same within run
  noise. Go mode by group: personal-host 66, turn/trace 62,
  turn/task-run 59, plugin-providers 59, cron 53, turn/task 37,
  turn/steering 28, settings-written 26, turn/validate 20,
  providers-written 20, crystal 14, turn/bash 9, skills-effect 4,
  memory-sleep-node 4, turn/compact 2, plugins 2, memory-status 2, and one
  each of skills-env, rearview/milestone, mcp-state. plugin-providers (59)
  is the one a no-plugin gate would drop first; personal-host, cron and
  the turn/* groups are Node owning the turn's begin and tools.
- **What still keeps Node in a plugin-free Go turn's begin:**
  `GoTurnBridge.begin` → classifyTurn, prepareTurn (supersede gate,
  ephemeral context, title enqueue (S4c), history read + view +
  `thread_updated` (S4d), controller, artifacts, session workspace call-
  outs into Go (S1–S3)), and prepareTurnRequest whole. Port order when
  this resumes: the history view + `thread_updated` together with the
  request build's plugin-free core (model boundary, provider config,
  thinking, system prompt, tool catalog of built-ins + MCP), behind one
  `plugins_touch_turn` frame Node answers from `providerRegistry`,
  `pluginHooks.getHooks('chat.message.willSend').length` and
  `getPluginToolsInfo()`.

### What a Go turn still asks of Node (after F1, go mode, 2026-11-20)

Counted with `ALMA_GO_BRIDGE_TRACE=1` (Node logs one `[GoBridge] call`
line per `/__alma_go/` request; Node inherits Go's env).

- **A plain Go turn** (TestCtLifecycleFinishNormal, the turn alone):
  4 calls — `/turn/row` ×2, `/turn/finish`, `/turn/end-state`. Its start
  is no HTTP call but still Node's work: the forwarded ws envelope runs
  Node's `handleThreadSyncClientMessage` → `GoTurnBridge.begin`
  (classifyTurn, prepareTurn's controller — now on Go's gid —, the prompt
  build), then `turn_run` and `claim_end` frames. A retry adds
  `/turn/retry` ×2 and a second `/turn/finish`; an error end
  `/turn/trace`.
- **Still Node-side for a Go turn:** the begin (prompt build, plugin
  `beforeTurn` hooks, the controller object stop/supersede abort), the
  finish's Node-only effects behind `/turn/finish` (finalizeTurn: plugin
  hooks, notifications, memory, the registry delete), and stop/supersede
  through `/turn/tool-context/close`. F2 (abort from Go's frame), F3 (Go
  deletes at the end) and F4 (finish as a push) take these in turn.
- **Wide set, go mode, per endpoint** (514 Go turns, 4184 calls):
  turn/row 1011, turn/finish 512, refs-effect 473, threads-rt 406,
  turn/end-state 362, turn/retry 210, turn/task-run 153,
  providers-written 150, turn/validate 86, turn/trace 79, turn/task 76,
  turn/tool-context/close 69, settings-written 68, turn/bash 66,
  personal-host 66, cron 51, plugin-providers 49, turn/compact 43,
  plugins 41, mcp-state 37, turn/steering 32, crystal 26,
  activity/state 20, team-read 17, team-write 13, skills-effect 11,
  mobile-push 10, terminal 9, refs-search-runtime 9, turn/tool 8,
  memory-sleep-node 4, activity/control 4, and ≤ 2 each for
  turn/tool-result, team-host-rt, memory-status, herdr/b88, skills-env,
  rearview/milestone, plugin-fetch, mobile-relay, image/generate.
  The per-turn ones (turn/row ≈ 2, turn/finish ≈ 1, turn/end-state < 1
  per Go turn) are the endgame's F3/F4 targets.

## Request build: prepareTurnRequest to Go (plan + R1, 2026-11-21, Node b0f72dc87)

### Map: prepareTurnRequest (server.ts 24575–26080) by part

Already Go's for a Go-driven attempt (Node leaves it, `…InGo` flags):

- prompt-cache markers + system blocks (`promptCacheInGo`, turnpromptcache);
- a Gemini image model's thought signatures (`thoughtSignaturesInGo`);
- the model object (`aiModelInGo`, getAIModel / ACP session config);
- the stream, steps, retries, compaction at steps, the finish (F1–F8);
- the turn contexts (R1 below, `turnContextsInGo`).

Node-only (in order of the function):

1. model boundary (parseModelString, project allow-list, image-only →
   no tools), provider row / plugin provider SDK type;
2. analysis input (last user text, 2-message context), MCP tools for
   analysis, thread/skill settings, cron gate, skill load + allow-list;
3. the plugin `chat.message.willSend` hook (started early, awaited later);
4. the three side requests: tool analysis, memory retrieval, skill
   analysis (tool models, embeddings; 30 s cap);
5. snapshot wait, tool keys (`turnToolKeys`), the tool catalog
   (built-ins + MCP + plugin tools, activeTools);
6. system prompt: `buildBasePrompt` (identity, dynamic context, file
   memory), skills (`buildTurnSkills`), channel text, references and
   project cards;
7. willSend result applied, tool-definition tokens, pre-send
   auto-compaction (25211–25456, the largest single block);
8. capabilities, `buildTurnHistory` (UI → model messages), user-file
   saving, vision fallback, relay-filtered tools;
9. thread generating + model persist, insert options (retry slot);
10. image-output/reasoning/tier capabilities, provider options + effort
    (`buildTurnProviderOptions`), stateless Responses sanitizer;
11. activity recorder context, **turn contexts (R1: Go)**, hummingbird
    guidance, quick-chat note;
12. Gemini AttemptCompletion tool, maxOutputTokens, the return.

Port order (each its own `ALMA_NODE_GEN_*` slice, deferred-flag shape):
R1 turn contexts (done) → R2 the late, pure-data steps of 11/12 (activity
hint, hummingbird, quick-chat, AttemptCompletion, maxOutputTokens) →
R3 provider options + effort (10) → R4 history conversion (8, with S4d's
history read + view + `thread_updated`) → R5 system prompt (6) → R6 tool
catalog without plugins (5) → R7 analyses (4) and pre-send compaction
(7) → one Go prepare, then the `plugins_touch_turn` gate (plugin model,
willSend subscriber, plugin tools) that skips Node's begin.

### R1: a Go turn's turn contexts are placed by Go (2026-11-21, Node b0f72dc87)

- **Shape.** Go sets `ALMA_GO_TURN_CONTEXTS=1` in Node's env
  (`turns.TurnContextsChildEnv`). A goDriven prepare whose markers are
  Go's (`GO_TURN_PROMPT_CACHE`), whose model is not a Gemini image model,
  and whose fresh context and user ids are well-formed UTF-16 skips
  `placeTurnContexts` + save and sends `turnContexts: {userIds, memory,
  dynamic, fileMemory}` in `turn_run`. Go's runner
  (`turns/turncontexts.go`, the twin of `turnContext.ts`) reads
  `turn_contexts`, places the saved ones and the current one, saves a new
  one (`INSERT OR IGNORE`, first wins), all before its cache markers — the
  order Node keeps. A prepare Node streams itself (adopt, node fallback)
  places them at `streamTurn`'s start (`applyDeferredTurnContexts`); a
  context Go saved first is then the kept one, so the request is the same.
- **Kill switch** `ALMA_NODE_GEN_TURN_CONTEXTS=1` (or OWNER / REGISTRY):
  no env, Node places them.
- **Divergences.** Go logs a failed read/save and goes on; Node's throws
  into prepare. The save lands at Go's turn start, a moment after prepare.
- **Not covered by the golden:** the retrieved-memory dedupe (needs a
  memory hit) and the user/model count mismatch (unit-tested:
  `TestPlaceTurnContexts`).
- **Contract.** `TestCtTurnContexts` (`turn-contexts.golden.txt`, recorded
  twice in node mode on mac1 and twice on WSL, all four identical): turn 1
  (file memory v1), turn 2 (turn 1's context replayed, file memory not
  repeated), MEMORY.md → v2 + retry of turn 2 (its kept context, not v2),
  turn 3 (v2 in the fresh one); each earlier user message is compared,
  cache markers aside, to the request that first sent it. In go mode it
  asserts Go placed every turn's contexts; elsewhere, that Go placed none.
  Unit: `TestApplyTurnContext`, `TestPlaceTurnContexts` (the
  turnContext.test.ts cases), `TestTurnContextsChildEnv`.
- **Validation (WSL ubuntu-wsl; mac1 and mac2 were over their caps).**
  Wide set + TestPlan + TestCtTurnContexts:

  | mode | pass | placed in Go | bridge calls | DISAGREES |
  | --- | --- | --- | --- | --- |
  | go ×3 | 81/82 each | 303 / 302 / 303 | 479 / 481 / 483 | 0 |
  | go-proxy | 80/81 | 0 | 1 | 0 |
  | off (`ALMA_NODE_GEN_TURN_CONTEXTS=1`) | 81/82 | 0 | 481 | 0 |
  | OWNER | 81/82 | 0 | 2312 | 0 |

  The one failure in every mode is `TestCtTurnUserSave`, and it fails in
  node mode on WSL as well: the golden's `fixedOverheadTokens` (18507 on
  mac1, 18090 there) is the machine's system prompt size; not R1.
  Sabotage (Go's file-memory dedupe removed): the go run fails on the
  golden, turn 2's context repeating `FILE-BASED MEMORY`; reverted. vet
  (+contract), `-race` turns/nodebridge/server, vitest (go-turn-bridge,
  generation-registry, threadStateLedger, turnContext: 182) green; tsc 148.
  R1 moves work, not bridge calls: go mode stays ≈ 480 (personal-host 66,
  turn/trace 62, turn/task-run 60, plugin-providers 60, cron 51).

### TestCtTurnUserSave: the golden no longer holds the machine's prompt size (2026-11-21)

`fixedOverheadTokens` in the thread metadata is the size of the machine's
system prompt and tool catalog (18507 on mac1, 18090 on WSL), so the
golden failed on WSL in every mode, node included. The test now writes it
as `<n>` when it is a positive integer (a zero or missing value still fails
the golden), as it already did for `wireTokenRatio`. Green in node and go
mode on mac1 and on WSL.

### R2: a Go turn's maxOutputTokens is worked out by Go (2026-11-21, Node 1988448bc)

- **Shape.** Go sets `ALMA_GO_TURN_MAX_OUTPUT_IN_RUNNER=1` in Node's env
  (`turns.MaxOutputTokensInRunnerChildEnv`). A goDriven prepare whose
  inputs are wire-exact (`turnMaxOutputTokensWireExact`) and whose model id
  is well-formed UTF-16 skips `buildTurnMaxOutputTokens` (and with it the
  `/turn/max-output-tokens` bridge call) and sends its inputs as
  `maxOutputTokensInGo` in `turn_run`. Go's runner works it out
  (`applyMaxOutputTokensInGo`, `ComputeMaxOutputTokens`, the twin of
  turn-max-output-tokens.ts) before anything reads it, and logs Node's
  `[Chat] maxOutputTokens=… (explicit=…)` line. A prepare Node streams
  itself works it out at `streamTurn`'s start
  (`applyDeferredMaxOutputTokens`).
- **Kill switch** `ALMA_NODE_GEN_MAX_OUTPUT_TOKENS=1` (or OWNER /
  REGISTRY): no env, Node works it out.
- **Divergence.** A value Go cannot work out (a null capability) ends the
  turn as a bad `turn_run`; Node's falls back to its own. Unit-tested;
  Node never sends such a value (its wire-exact check).
- **Contract.** `TestCtTurnMaxOutput` (`turn-max-output.golden.txt`,
  recorded twice in node mode on WSL, identical): Anthropic (4096 from the
  model's capability), Anthropic with an override (3333), a custom
  OpenAI-compatible model without one (no `max_tokens`), with one (777),
  and a `gpt` id with one (555). Each request body is kept verbatim but
  for its system prompt, messages and tools. In go mode it asserts Go
  worked out every turn's value; elsewhere, none.
- **The rest of R2 moves with R5 and R6, not here.** The activity hint,
  hummingbird guidance and quick-chat note are text appended to
  `prepared.systemPrompt`, which Node also reads after prepare: the
  thinking-binding ledger hashes it (`hashSystemPrompt`, stale signatures
  and step signatures) and `compactOverheadForWire` prices it. Building
  that text in Go alone would desync both, so it moves with the system
  prompt (R5). Gemini's AttemptCompletion tool is added to `selectedTools`,
  which feeds Node's tool search list, `toolCatalog` and the active-tools
  guard; it moves with the tool catalog (R6).
- **Validation** (WSL, the wide set, 0 DISAGREES in every mode): go 83/83
  (307 values worked out in Go, 488 bridge calls), go2 83/83 (306, 489),
  go3 82/83 (308, 489; `TestCtTurnTimeClues` "prose" saw one model request
  of two: its 10 s wait for the later reading, unrelated, then green 3/3
  on a rerun at the same HEAD), go-proxy 82/82 (0, 1), the kill switch
  83/83 (0, 490), OWNER 83/83 (0, 2351). `-race` on turns, nodebridge and
  server; vitest 177/177; tsc 148. Sabotage (`p.MaxOutputTokens = nil` in
  the apply) fails `TestCtTurnMaxOutput`.

### R3: a Go turn's provider options and effort are worked out by Go (2026-11-21, Node 1988448bc)

- **Shape.** Go sets `ALMA_GO_TURN_PROVIDER_OPTIONS_IN_RUNNER=1` in Node's
  env (`turns.ProviderOptionsInRunnerChildEnv`). A goDriven prepare whose
  request Go answers without a fallback (`turnProviderOptionsGoExact`: the
  bridge's wire-exact inputs, an ASCII model id, no lone surrogate, no
  user providerOptions, no opencode-go catalog Go hands back, no
  `__proto__` provider key) skips `buildTurnProviderOptions` (and its
  `/turn/provider-options` bridge call) and the stateless strip of the
  prepared messages, and sends the request as `providerOptionsInGo`. Go's
  runner (`applyProviderOptionsInGo`) runs `ComputeProviderOptions`
  before anything reads them, logs Node's `[ProviderOptions] …` lines,
  sets `providerOptions` and `usesNativeContextManagement`, and strips the
  messages' unpersisted Responses item ids before the turn contexts and
  cache markers (prepare's order). A prepare Node streams itself works them
  out at `streamTurn`'s start (`applyDeferredProviderOptions`). A step
  Node compacts for a Go turn works the strip keys out locally
  (`computeTurnProviderOptions`, no bridge call), once.
- **Kept in Node:** ACP (the agent's level reads the effort in prepare)
  and OpenRouter (`parallelToolCalls: false` with reasoning and tools is
  read by getAIModel in prepare). They move with the model boundary.
- **Kill switch** `ALMA_NODE_GEN_PROVIDER_OPTIONS=1` (or OWNER /
  REGISTRY): no env, Node works them out.
- **Unit.** `TestApplyProviderOptionsInGo` runs every row of
  `provider_options_golden.json` through the runner's apply (Node's
  providerOptions and native flag, byte for byte; a fallback row is a bad
  `turn_run`); the Node golden test checks that `turnProviderOptionsGoExact`
  keeps every fallback row in Node and defers most of the rest.
- **Contract.** `TestCtTurnProviderOptions`
  (`turn-provider-options.golden.txt`, recorded twice in node mode on
  mac1, identical): two turns each, with reasoning on, for Anthropic
  (thinking budget), OpenAI Responses (effort, summary, encrypted
  reasoning, `store: false`), a custom chat-completions model
  (`reasoning_effort`), a custom Responses model and Google
  (thinkingConfig, safety settings). Each request body is kept verbatim
  but for its system prompt, messages and tools; turn 2 also prints its
  replayed assistant turn without the text, which shows the stateless
  strip. In go mode it asserts Go worked out every turn's options;
  elsewhere, none.
- **Validation** (WSL, the wide set + TestPlan + the two R2/R3 contract
  tests, 0 DISAGREES in every mode): go 84/84 (318 turns' options worked
  out in Go, 491 bridge calls), go2 84/84 (318, 492), go3 84/84 (317,
  494), go-proxy 83/83 (0, 1), the kill switch 84/84 (0, 494), OWNER
  84/84 (0, 2403). `-race` on turns, nodebridge and server; vitest
  177/177; tsc 148. Sabotage (Go's providerOptions replaced by `{}`)
  fails `TestCtTurnProviderOptions` on the golden (mac1); reverted. R3
  moves work, not traced bridge calls: go mode stays ≈ 490.

### R4: a Go turn's history is converted by Go's runner (2026-11-21, Node 405a35894)

- **Shape.** Go sets `ALMA_GO_TURN_HISTORY_IN_RUNNER=1` in Node's env
  (`turns.HistoryInRunnerChildEnv`). prepare's conversion step (convert,
  `recordTurnAttachments`, `processFilePartsToText`, the vision relay,
  `stripImagesForNonVisionModel`, `attempt.sentImages`, the
  `Model messages after conversion` log) is one closure,
  `convertTurnHistory`. A goDriven prepare with R1–R3 on (provider
  options, turn contexts, prompt cache all Go's) defers it when
  `turnHistoryWire` gives the bridge body (the `/turn/history` test) and
  `turnHistoryHasNoFilesOrImages` holds (no `file`/`reasoning-file` part;
  no Read tool, or a model that does not see images, so Read inlines
  none) and the activity recorder is off (`buildTurnActivity` reads the
  converted messages; until R5). `modelMessages` is `[]`;
  `ensureTurnHistory` converts in prepare after all if one of the
  readers before the request stays Node's (the stateless strip, the turn
  contexts, the cache markers, the Gemini thought signatures). The body
  goes as `historyInGo` in `turn_run`.
- **Runner.** `applyHistoryInGo`, first thing in `stream()`: `ConvertHistory`
  (as `/turn/history`), serialized as `ServeHistory` serializes it, so the
  rest of the runner (R3 strip, R1 contexts, cache markers, C4's
  `turnHistoryModelCount`) reads what it read before. A history Go does not
  convert exactly, or one that carries an image anyway, is converted by
  prepare's own closure through `POST /__alma_go/turn/history-node` (one
  bridge call, only then). The runner sends the count with each step
  compaction request (`turnHistoryModelCount`); Node uses it for a Go
  turn's `prepareStepCompaction`.
- **Stale thinking signatures.** With the history deferred,
  `buildRunParams` takes them from the UI messages
  (`signaturesInUIMessages`): a superset of the model messages' ones, and
  Go uses the list as a set of signatures to drop.
- **Node streams the prepare.** `applyDeferredHistory` runs the closure at
  `streamTurn`'s start, before the other deferred steps.
- **Kill switch** `ALMA_NODE_GEN_TURN_HISTORY=1` (or OWNER / REGISTRY).
- **Unit.** `TestApplyHistoryInGo` (a converted history byte for byte as
  `ServeHistory`; a fallback and a user image go to Node; a bad body is an
  error), `TestHistoryInRunnerChildEnv`.
- **Contract.** `TestCtTurnHistoryInGo` (`turn-history-in-go.golden.txt`,
  recorded twice in node mode on mac1, identical): `TestTurnHistory`'s
  history without the user image, on its three legs, plus a fourth with a
  string tool input (Go's fallback → Node's closure). In go mode it
  asserts the runner converted the anthropic and no-vision legs, Node the
  fallback leg, and nothing for the vision leg (Read's image goes
  inline: prepare keeps it); elsewhere, nothing.
- **Validation** (WSL, the wide set + TestTurnHistory + TestCtTurnHistoryInGo,
  0 DISAGREES in every mode): go 86/86 (320 histories converted in Go, 1 by
  Node, 503 bridge calls), go2 86/86 (318, 1, 502), go3 86/86 (317, 1, 502),
  go-proxy 85/85 (0, 0, 1), the kill switch ALMA_NODE_GEN_TURN_HISTORY=1
  86/86 (0, 0, 501), OWNER 86/86 (0, 0, 2445). The new golden was recorded
  twice in node mode on mac1 (identical) and Go's output matches it byte for
  byte. Sabotage (Go's converted messages emptied) fails
  TestCtTurnHistoryInGo. -race on turns/nodebridge/server, vitest
  (go-turn-bridge, generation-registry, threadStateLedger) and tsc (148)
  green.
- **S4d** (history read + compaction view + `thread_updated`) stays with
  the composed Go prepare: `turn.messages` feeds the analyses, the
  willSend hook and pre-send compaction, all still in Node's prepare.

### R5: a Go turn's system prompt tail is appended by Go's runner (2026-11-21, Node 99d003f64)

- **Plan.** The system prompt has a head (the base prompt, skills, memory,
  workspace sections) and a tail (the activity recorder's capability hint,
  the QuickChat Hummingbird guidance). Node reads the head before the tail
  is added: the pre-send compaction estimate and its `systemPromptTokens`,
  the willSend hook. The head moves with R7 / the composed Go prepare; R5
  moves the tail, and everything that reads the *final* prompt:
  - the compaction overhead (`CompactOverhead.SystemPromptTokens`), and
    the prompt Node's `prepareStepCompaction` prices for a step
    (`/turn/compact` carries `systemPrompt`);
  - the thinking-binding ledger (thinkingBinding.ts): a step's signatures
    are bound to `hashSystemPrompt(final prompt)`, and the history's
    signatures are stale when invalidated or bound to another hash.
- **Shape.** Go sets `ALMA_GO_TURN_SYSTEM_PROMPT_IN_RUNNER=1` in Node's env
  (`turns.SystemPromptInRunnerChildEnv`). A goDriven prepare whose cache
  markers are Go's (`promptCacheInGo`) and whose prompt is well-formed
  UTF-16 (so Go's UTF-8 copy hashes the same bytes) leaves the tail out and
  sends `systemTailInGo: {activity, quickChat}`. `streamSettings` then
  sends `thinkingLedger: {invalid, recorded}` (the ledger's entries for the
  history's signatures, `ThinkingBindingLedger.entries`) instead of
  `staleThinkingSignatures`.
- **Runner.** `applySystemTailInGo` (after R2's max-output apply, before
  anything reads the prompt): appends `"\n\n" + activityhint.Capability()`
  and `HummingbirdGuidance`, recomputes the overhead estimate, hashes the
  final prompt (`SystemHashInGo`), and works the stale set out from the
  ledger entries. Each step trace with signatures carries `systemHash`
  (Node's `recordStepSignatures` binds to it); each `/turn/compact`
  carries the final `systemPrompt` (Node sets `bt.prepared.systemPrompt`).
  The hint's text moved to the leaf package `internal/activity/activityhint`
  (turns → activity → toolgen → turns was a cycle).
- **Node streams the prepare.** `applyDeferredSystemTail` appends the tail
  in `streamTurn` right after `applyDeferredHistory`.
- **Kill switch** `ALMA_NODE_GEN_SYSTEM_PROMPT=1` (or OWNER / REGISTRY).
- **Unit.** `TestHashSystemPrompt` (Node's sha256[:16]),
  `TestApplySystemTailInGo` (each tail combination, hash, overhead),
  `TestApplySystemTailInGoLedger`, `TestSystemPromptInRunnerChildEnv`.
- **Contract.** `TestCtTurnSystemTail` (`turn-system-tail.golden.txt`,
  recorded twice in node mode on WSL, identical): three anthropic turns on
  one thread — the first thinks, the second replays its thinking block
  (bound to the same prompt), the third comes from QuickChat (the
  Hummingbird tail; another prompt, so the block is dropped as stale). The
  golden holds each request's tail and history thinking blocks; go mode
  asserts the runner appended the tail on every turn. The contract server
  has no activity store, so the activity hint is not in the golden; its
  text is Go's already (go-bridge(turnactivity) serves Node the same
  `CapabilityHint`), and the unit test covers its placement.
- **Validation** (WSL, the wide set + TestChatTurnAnthropicProvider, 0
  DISAGREES in every mode): go 87/87 (328 tails appended in Go, 505 bridge
  calls), go2 87/87 (327, 506), go3 87/87 (327, 503), go-proxy 86/86
  (0, 1), the kill switch ALMA_NODE_GEN_SYSTEM_PROMPT=1 87/87 (0, 502),
  OWNER 87/87 (0, 2457). The tail adds no bridge call (the ledger rides
  on the prepare and the trace). Sabotage (the runner skips the QuickChat
  tail) fails TestCtTurnSystemTail on the golden. -race on
  turns/nodebridge/server, vitest (go-turn-bridge, generation-registry,
  threadStateLedger, 177) and tsc (148) green.

### R6: a Go turn's Gemini AttemptCompletion is decided by Go's runner (2026-11-21, Node 99d003f64)

- **What moves, what doesn't.** Step 5 of the request build is the tool
  catalog. Its names (`goTurnCatalog`), `effectiveToolKeys` and
  `initialActiveTools` (`buildTurnToolKeys`) are Go's answers already
  (go-bridge(turntools) ops `catalog` / `keys`), but Node's prepare reads
  them before the request is built, so they cannot be deferred to the
  runner yet: the guide's ToolSearch flag (prompt body), `gateSkillTool` /
  `skillAllow`, `toolDefinitionTokens` → `fixedOverheadTokens` (pre-send
  compaction, R7), `compactOverheadForWire`, the tool context's
  `toolCatalog`, the ToolSearch config, and Node's `/turn/tool` executes
  (`bt.prepared.selectedTools[name]`). They move with R7 and the composed
  Go prepare. R6 moves the part nothing in Node's prepare reads after it:
  Gemini's AttemptCompletion decision and the tool's push onto
  `initialActiveTools`.
- **Shape.** Go sets `ALMA_GO_TURN_TOOL_CATALOG_IN_RUNNER=1` in Node's env
  (`turns.AttemptCompletionInRunnerChildEnv`). A goDriven prepare defers
  when the catalog already has `AttemptCompletion` (Go's catalog lists it
  with the built-ins, so injecting it never changes `selectedTools`, its
  readers, `hasTools` or `disableParallelToolCalls`), the model id is ASCII
  (`turnAttemptCompletionWireExact`), and the active tools are set or the
  catalog is at most 40 tools (unset active tools over a larger catalog get
  the PM-011 guard's minimal set at handoff, after this decision, so that
  case stays in Node). It sends `attemptCompletionInGo: {modelId,
  providerType, imageOutput}` with `isGeminiTextModel: false`.
- **Runner.** `applyAttemptCompletionInGo` (after R5's tail, before the
  turn starts): `UsesAttemptCompletion`; when true, `IsGeminiTextModel`
  and the push onto set `InitialActiveTools` (Node's log lines kept), and
  `": attempt completion decided in Go"` for the contract test.
- **Node streams the prepare.** `applyDeferredAttemptCompletion` in
  `streamTurn` after `applyDeferredSystemTail` (before the PM-011 guard,
  as in prepare).
- **Kill switch** `ALMA_NODE_GEN_TOOL_CATALOG=1` (or
  `ALMA_NODE_TURN_ATTEMPT_COMPLETION=1`, OWNER, REGISTRY).
- **Unit.** `TestApplyAttemptCompletionInGo` (push, already active, all
  tools, image output, claude, non-ASCII), `TestAttemptCompletionInRunnerChildEnv`.
- **Contract.** `TestCtTurnToolCatalog` (`turn-tool-catalog.golden.txt`,
  recorded twice in node mode on WSL, identical): google gemini, custom
  gemini and custom claude turns; per request the offered tools in order
  and the body without prompt and messages. The Gemini legs offer
  `AttemptCompletion` only through the push (claude's active set lacks
  it); go mode asserts the runner decided every turn.
- **Validation** (WSL, the wide set + TestChatTurnAnthropicProvider,
  TestTurnAttemptCompletion, TestB6Gemini*, 0 DISAGREES in every mode): go
  89/90 (335 decided in Go, 529 bridge calls), go2 89/90 (336, 528), go3
  89/90 (334, 529), go-proxy 88/89 (0, 1), the kill switch
  ALMA_NODE_GEN_TOOL_CATALOG=1 89/90 (0, 532), OWNER 89/90 (0, 2538). The
  one red in every mode, node included, was TestCtTurnContexts: the
  fatigue section reads the local hour (+8 at 13–14h), so its golden only
  held outside those hours. Its normaliser now folds the fatigue section to
  `FATIGUE <hour>` (golden folded the same way); rerun at 14h green in
  node, go, go-proxy, off and OWNER. R6 adds no bridge call (the decision
  was a Node→Go call, now none). Sabotage (the runner skips the push onto
  the active tools) fails TestCtTurnToolCatalog on the golden. -race on
  turns/nodebridge/server, vitest (go-turn-bridge, generation-registry,
  threadStateLedger, 177) and tsc (148) green.

### R7: status and plan (2026-11-21, against Node at 243049592; no R7 code yet)

- **What R7 is made of.** Steps 4 and 7 of the map, and step 6's body. Every
  computation in them is Go's already, reached by Node→Go calls: memory
  retrieval (`/memory-retrieval`), skill analysis (go-skill-analysis), tool
  analysis (`internal/toolanalysis`), the base prompt (`/turn/prompt`),
  skills (`/turn/skills`), tool keys and catalog (turntools ops), the
  turn-start decision (`/turn/compact-decide`) and the compaction itself
  (C5 `compact_turnstart` on the bridge socket), and its writes
  (go-bridge(compactpersist), one transaction). What stays in Node is the
  orchestration and the Node-memory state the orchestration reads and
  writes. So R7 moves no computation; it moves the order of calls, and it
  can only defer a step to the runner when every Node reader after it
  moves first.
- **The reader chain** (why the analyses cannot be deferred alone):
  analyses → tool keys / `initialActiveTools` (tool analysis), base prompt
  (memory context, `usedMemories`), `buildTurnSkills` / `skillAllow`
  (skill analysis) → `toolDefinitionTokens` + `estimateTokens(systemPrompt
  head)` = `fixedOverheadTokens` → the pre-send compaction (reads the head
  prompt, the tool tokens and `turn.messages`) → `messagesWithMemory` →
  history (R4, Go when deferred), `normalizedUserIds`, user-file saving
  (`turnUserMessages … filePartsOf`), the image-generation branch
  (`handleImageGenerationRequest`), `uiMessagesForCompaction` (returned
  for step compaction) → insert options. And `selectedTools` objects are
  what Node's `/turn/tool` executes look up.
- **Node state the pre-send compaction touches** (each needs an owner
  before the block can run in the runner):
  - `threadWireRatio` (+ `metadata.wireTokenRatio`) and
    `compactionThrashState`: also read by manual compaction (server.ts
    ~15545/15562), the context gauge (~16573), mid-turn compaction for
    Node turns (~18808, ~29550) and `~27326`. Plan: the decision's
    `rememberWireRatio` / thrash outcome rides back to Node on the turn's
    trace (as R5's `systemHash` does) so Node's maps stay the single read
    point; Go reads them from `turn_run` (`wireRatio`, `thrash`).
  - `thinkingBindingLedger.invalidate(compacted signatures)`: with R5 the
    runner already works the stale set out from ledger entries; the
    compacted messages' signatures join `invalid` in Go and go back on the
    trace.
  - `context_compaction_started/_completed` broadcasts and
    `persistCompactionResult` (P0 area: the active path is rewritten;
    CLAUDE.md rules 2, 3, 9 — Go's compactpersist transaction keeps 9;
    the marks plan, `planCompactionMarks`, and the post-commit indexing
    are Node's today and must move or be called once by Go).
- **Sub-slices, in order.**
  - **R7a: pre-send compaction in the runner.** Preconditions for a
    goDriven prepare to skip the block: R4 history and R5 tail in Go, a
    Go-capable summary model (`summaryGoModel`, the C5 conditions), no
    image-output branch, and no user files on the compacted side (else
    stay in Node). Node sends `compactInGo: {rows-free decision inputs,
    keepRecent, threshold, contextWindow, wireRatio, thrash}`; the runner
    decides, compacts (C5 code, no socket hop), persists (compactpersist +
    the marks plan ported), broadcasts, and only then converts history.
    Contract: a golden for a turn that compacts at start (request body
    after the summary, the rows' compacted flags, the broadcast order),
    and one under the threshold; sabotage = skip the persist.
  - **R7b: analyses + prompt body + catalog in Go.** Only together with
    the composed Go prepare: once R7a is in, the remaining readers of the
    analyses' results are the prompt itself, `skillAllow`, the tool
    tokens and Node's `/turn/tool` lookups (which can resolve a built-in /
    MCP tool by name on demand instead of from `prepared.selectedTools`).
  - Then the composed Go prepare and `plugins_touch_turn`. Bridge-call
    baseline for that measurement (go mode, wide set, R6): 528–529
    Go→Node calls; note the trace counts Go→Node only, so the
    before/after for the gate must also count Node→Go calls
    (`/__alma_go/` requests Go serves), which is where the prepare's
    calls are.

### R7a: a Go turn's pre-send compaction runs in Go's runner (2026-11-21, Node 243049592)

- **Gate** (Node's prepare, `presendInGo`): Go sets
  `ALMA_GO_TURN_PRESEND_COMPACT_IN_RUNNER=1` in Node's env
  (`turns.PresendCompactInRunnerChildEnv`). A goDriven prepare defers the
  block only when R4's history and R5's tail are deferred too, the read
  tools are empty, the turn has no ephemeral model, `goPresendSpec` finds a
  summary model Go builds (the C5 conditions: ws bridge socket,
  ALMA_GO_TURNS, no NODE_COMPACT kill switch) and the messages carry no
  lone surrogate. The image-output branch and a prepare that ends up
  without R4/R5 in Go run Node's own block first (`runPresendInNode`), as
  does `ensureTurnHistory`. Prepare's `markGenerating` is skipped then;
  the runner writes it after the compaction, in Node's order.
- **Runner** (`turns/presend.go`, first thing in `stream()`): the decision
  (`DecideTurnStartCompaction` on Node's rows-free input + the history's
  messages), the plan (`planPresend`: keep turns, target, UI plan and the
  fallback) before any side effect; then `context_compaction_started`,
  the compaction (C5 code, no socket hop), the persist in one transaction
  (`threadshttp.PersistCompactionBody`: marks + the indicator appended to
  the active path, CLAUDE.md rule 9) and a pushed call `presend
  {op:"persisted"}` so Node indexes and broadcasts the rows as its own
  `persistCompactionResult` did (op `persist` hands Node the writes when Go
  can't), `context_compacted`, the is_generating/model update and its
  `thread_generating`. A plan Go cannot make before a side effect hands
  the whole block to Node (pushed call `presend {op:"node"}`).
- **State back to Node** on the turn's trace (`presend`): `wireRatio`,
  `rememberWireRatio`, the thrash outcome, the compacted messages'
  thinking signatures (`thinkingBindingLedger.invalidate`) and the
  messages. `applyPresendFromGo` writes Node's tables (still their only
  reader), refreshes the prepared request and recomputes the insert
  options (the indicator is the new parent).
- **Kill switch** `ALMA_NODE_GEN_PRESEND_COMPACT=1` (or OWNER, REGISTRY).
  `ALMA_GO_BRIDGE_TRACE=1` now also logs every Node→Go call
  (`[GoBridge] node→go #n`).
- **Found on the way.** `threads.Service.Broadcast` wraps data in a
  struct marshalled by encoding/json, which writes a `*jsonx.Object` as
  `{}`: presend passes `json.RawMessage(jsonx.Marshal(o))`.
- **Unit.** `TestPresend*` (locale numbers, keep turns, marks, the rebuild
  with a split message, the usage-anchored original tokens, the child env).
- **Contract.** `TestCtTurnPresendCompaction` (`r7a-presend.golden.txt`,
  recorded twice in node mode, identical): thread A compacts at turn start
  then sends under the threshold (the wire ratio and thrash state the
  first turn left decide the second), thread U never reaches it. Go mode
  is byte-identical (WSL); the kill switch too. Sabotage (presendPersist
  returns before writing) fails it on the golden.
- **A stop during prepare.** A turn stopped while Node prepared it reaches
  Go with the thread already written idle by the stop. The bridge drops
  `presendInGo` then (and the runner skips the block when it is already
  aborted), so the runner's isGenerating write can't leave the thread
  generating (TestCtGenB31GenSet caught it).
- **Validation** (WSL, the wide set + Compact* + TestChatTurnAnthropicProvider,
  TestTurnAttemptCompletion, TestB6Gemini*, 0 DISAGREES in every mode): go
  91/91 (342 pre-send compactions in Go), go2 91/91 (343), go3 91/91 (341),
  go-proxy 90/90, the kill switch 91/91, OWNER 91/91. Go→Node bridge calls:
  go 870–871, kill switch 531 (each Go turn's trace now carries the
  presend state: one call per turn); Node→Go calls (`node→go`): go
  6206–6238, kill switch 6587, OWNER 7544, go-proxy 4321. -race on
  turns/nodebridge/threadshttp/threads/server, vitest (go-turn-bridge,
  generation-registry, threadStateLedger, 177) and tsc (148) green. A
  first mac1 run had one kill-switch red, TestCtTaskEventPush (the order of
  the assistant's message_added against a subagent's, with R7a off);
  green on the rerun.
- **Next.** The presend state could ride on the turn's first existing
  trace instead of its own (−1 call per turn). Then R7b.

## herdr pins in Go (2026-11-21, Node 02cebe3b6)

- `GET` and `PUT /api/herdr/pins` run in Go (`internal/herdr/pins.go`): the
  chats pinned to the top of the agents list, in pin order, one list per
  computer so the desktop, iOS and Android show the same pins (before this
  each device kept its own). Kept in `<userData>/herdr/pinned-tabs.json`, a
  bare array of tab ids, with HerdrPins' rules (`electron/herdr/pins.ts`):
  `{tab}` pins it last (one already pinned keeps its place) or unpins it
  with `pinned: false`; `{tabs}` replaces the whole list (prune, a client's
  one-time move of its old local pins); strings only, each once, none
  empty; anything but an array in the file is no pins; the answer is
  `{tabs}`; 400 `tab or tabs is required`.
- Go owns the list; Node only passes it on. After the file is written Go
  pushes the list through `POST /__alma_go/herdr/pins`
  (`electron/go-b33-bridge.ts` → `herdrPinsForGo` → `HerdrPins.replace`),
  and Node sends `{"type":"pins","tabs":[…]}` to every client on
  `/ws/herdr`; each socket also gets it right after it connects. Before the
  herdr routes register Node answers `found:false` and reads the file when
  its service starts. Node serves the same routes itself (node mode, or a
  body Go defers), and broadcasts the same message.
- Left to Node: a body express reads differently (not JSON, an array, lone
  surrogates, compressed, oversized) and a pin file with lone surrogates.
- Tests: `internal/herdr/pins_test.go` (round trip, the file, a fresh
  service reading it, replace, bad bodies and defers, odd files, an
  unwritable folder with Node down, not registered without the push);
  `electron/herdr/pins.test.ts`, `electron/go-pins-bridge.test.ts`;
  contract `TestCtHerdrPins` (the routes and the socket message).

### R7a follow-up: the pre-send state rides on the turn's first frame (2026-11-21, Node d905fd8a0)

- **Shape.** The runner no longer posts its own `/turn/trace` with
  `presend`. It keeps the state on the turn (`setPresendState`) and the
  turn's first frame to Node after the compaction carries it, once
  (`takePresendState`; a frame that fails puts it back): the row op (push
  or `/turn/row` — the first row needs the recomputed insert options, the
  indicator being the new parent), a step/error trace, the R4 fallback
  `/turn/history-node` (Node converts the compacted messages; the
  `presendCarrier` wrapper adds it), or the finish (a turn that wrote no
  row). Node's `GoTurnBridge.applyPresend` applies it at the head of `row`,
  `trace`, `historyNode` and `finish`, then handles the frame as before.
  Nothing of the turn reads Node's tables between the compaction and that
  frame: step compaction never runs at step 0 of a turn's first call
  (`midTurnCompaction.due`), steering is read after a step, and tool calls
  open a row first. The one wider window: a manual compaction or the
  context gauge between the compaction and the first token reads the wire
  ratio of before (it was already racy against the trace).
- **Kill switch** unchanged (`ALMA_NODE_GEN_PRESEND_COMPACT=1`, OWNER,
  REGISTRY): no pre-send state at all.
- **Unit.** `TestPresendStateRidesOnce`.
- **Contract.** `r7a-presend.golden.txt` byte-identical in go mode and with
  the kill switch (WSL). Sabotage (`takePresendState` always empty: Node
  never gets the state) fails TestCtTurnPresendCompaction on the golden.
- **Validation** (WSL, the wide set + Compact* + R7a, 0 DISAGREES in every
  mode): go 91/91 (341 pre-send compactions in Go), go2 91/91 (340), go3
  91/91 (342), go-proxy 90/90, the kill switch 91/91, OWNER 91/91.
  Go→Node calls: go 528 / 528 / 529 (R7a: 870–871; the kill switch 531;
  no `/turn/trace` with `presend` left — the 64 traces are steps with
  signatures), go-proxy 1, OWNER 2596. Node→Go calls: go 6206 / 6190 /
  6222 (R7a 6206–6238), the kill switch 6570, go-proxy 4321, OWNER 7544.
  vet, -race on turns/nodebridge/threadshttp/threads/server, vitest
  (go-turn-bridge, generation-registry, threadStateLedger, 177) and tsc
  (148) green.

### R7b: where it stands (2026-11-21, Node 9dd63a620; R7b1–R7b2 done)

- **Baseline for R7b and the `plugins_touch_turn` gate** (WSL, the wide
  set + Compact* + R7a, go mode, after the R7a follow-up): Go→Node 528
  calls; Node→Go 6206. By path, the prepare's own Node→Go calls per Go
  turn (≈349 prepares in the run): `turn/tools` ×2 (catalog, keys),
  `turn/skills`, `turn/refs`, `turn/prompt`, `turn/project`, `turn/guide`,
  `memory-retrieval` (8 per turn, ≈2800 of the 6206), plus
  `skill-analysis` (32, only with auto skill selection), `turn/snapshot`
  (231), `turn/slug` (159, first turns), `title/schedule` (427). The rest
  (`rearview-node`, `*-node` hooks, ≈3000) are not the prepare's.
- **What R7b moves** (map steps 2, 4, 5, 6): the analysis input (last user
  text, 2-message context, MCP tools for analysis, thread/skill settings,
  cron gate, skill load + allow-list), the three analyses with their
  progress broadcasts and 30 s caps, the tool keys/catalog
  (`selectedTools` → Node's `/turn/tool` must resolve a built-in or MCP
  tool by name), the prompt body (`buildBasePrompt`, skills, channel text,
  references, project cards, guide), `toolDefinitionTokens` and the head
  prompt that R7a's decide input reads. Every computation already has a Go
  endpoint; what moves is the orchestration (server.ts ≈24900–25460) and
  its readers. A composed Go prepare removes the 8 calls per turn above;
  the gate then skips Node's begin + prepare for a turn that no plugin
  touches (a `plugin:` chat or tool model, a `chat.message.willSend`
  subscriber, a plugin's tools), which Node answers once per turn or Go
  reads from a pushed plugin-state snapshot.
- **Not started in this session**: no sub-slice reached green, so nothing
  of R7b is pushed. Order to take it in, each behind its own
  `ALMA_NODE_GEN_*` switch (all off under `ALMA_NODE_GEN_OWNER=1`):
  R7b1 the analysis input + three analyses in Go (Go runs them before
  turn_run and hands the results in; Node's prepare reads them instead of
  calling) → R7b2 tool keys + catalog (by-name tool lookup in `/turn/tool`)
  → R7b3 prompt body → R7b4 one Go prepare → R7b5 the gate. Goldens to
  record first (node mode, twice): the analyses' progress broadcasts and
  the request body with auto tool/skill selection on.
- **R7b1 done (2026-11-21, Node fea30e50e): the three analyses in Go, one
  frame per turn.** A Go-driven turn's prepare sends one `turn_analyses`
  on the bridge socket (`threads/analyses.go`) with a section for each
  analysis Go's HTTP route would have run (tool/skill analysis when the
  tool model is not `plugin:`, the memory retrieval when
  `goMemoryRetrievalOn()`), in place of up to three Node→Go HTTP calls.
  Go runs them in parallel through the routes' own code
  (`toolanalysis.Bridge.Run`/`RunSkills`, `memories.Service.RunRetrieval`,
  split out of `ServeHTTP`), pushes each one's progress as Node's
  broadcast, applies the 30 s cap with its "… timed out" broadcast, and
  answers `turn_analyses_done` after all of them: per section a result,
  `timeout`, or a fallback (Node then runs its own, as after the HTTP
  route's fallback). No answer in 40 s: Node gives up as the cap does.
  Node's env `ALMA_GO_TURN_ANALYSES` (read once); kill switch
  `ALMA_NODE_GEN_ANALYSES=1` (also off under OWNER and REGISTRY). Golden
  `contract/testdata/r7b-analyses.golden.txt` (`TestCtTurnAnalyses`: two
  turns' progress broadcasts by type, the tool model's analysis requests,
  the turn requests' tools, memory section and `<available_skills>`;
  recorded twice in node mode, identical), byte-identical in go mode;
  sabotage (a progress list dropped) fails it. Wide set (WSL): go ×3 92/92
  with 352 turns analyzed in Go, go-proxy 91/91, the kill switch and OWNER
  92/92 with none, DISAGREES 0 everywhere. Bridge calls: Go→Node 537–538
  (TestCtTurnAnalyses adds its own; the kill switch 539); Node→Go 5865–5880
  (from 6206: the memory retrieval and the skill analysis per Go turn), the
  kill switch 6250, go-proxy 4337, OWNER 7574. vet, -race on
  turns/nodebridge/threads/server/toolanalysis/memories, vitest (177) and
  tsc (148) green. Next: R7b2 (tool keys + catalog: `turn/tools` ×2).
- **R7b2 done (2026-11-21, Node 9dd63a620): the tool catalog and keys in
  one frame.** A Go-driven, non-ACP turn with tools asks Go for its catalog
  and keys in one `turn_tools` frame on the bridge socket
  (`turnkeys/frame.go`, `threads/turntools.go`), sent once the turn's
  skills are known: the catalog's body (plugin tool names, MCP seq), the
  keys' body (when `toolSearchParts` is non-null), and `dropSkill` when
  `gateSkillTool` would drop Skill. Go works out the catalog, takes its
  names (less Skill when `dropSkill`) as the keys' catalog, and answers
  `turn_tools_done` with a result or a fallback for each. The two
  `/turn/tools` calls are gone in go mode. Node still builds the tool
  objects by name (`resolveTurnCatalog` with the framed answer), so the
  `/turn/tool` lookup, `toolSchemas` and the token estimate are unchanged.
  Node uses Go's keys only when its gated catalog equals Go's names;
  otherwise it falls back to `buildTurnToolKeys`. The guide, which reads
  the catalog's ToolSearch, is spliced in at its old place once the
  catalog is in. Node env `ALMA_GO_TURN_TOOLS` (read once); kill switch
  `ALMA_NODE_GEN_TOOLS=1` (also off under OWNER and REGISTRY). Golden
  `contract/testdata/r7b-tools.golden.txt` (`TestCtTurnToolsFrame`: auto
  tools and skills with an MCP server ×2, skills off with no always-inject
  skill (no Skill) ×2, artifacts; tools offered, a digest of the tools
  array, where the guide, the artifacts text and `<available_skills>` sit,
  and a digest of that span). Recorded twice in node mode with identical
  results; byte-identical in go mode. Sabotage (Go's catalog `tools`
  losing its first name) fails it. Wide set (WSL; R7b1's set plus
  TestTurnToolsKeys/Catalog, TestTurnSkillAllow, TestTurnSkills):
  - go ×3: 97/97, with 370–372 turns' tools in Go and 0 fallbacks;
  - go-proxy: 96/96;
  - the kill switch: 97/97, none in Go, `turn/tools` 740;
  - OWNER: 97/97;
  - DISAGREES: 0 everywhere.

  Bridge calls in go mode:
  - Node→Go: 5530–5543, against 5865–5880 after R7b1. The set is larger,
    and `turn/tools` is 0 where it was 740 under the kill switch, which
    totals 6257.
  - Go→Node: 596–599, the same as the kill switch (599) on this set.

  vet, -race on turns/nodebridge/threads/server/turnkeys, vitest and tsc
  (148) are green.

  Fixed (2026-11-21): `r7b-analyses.golden.txt` no longer depends on the
  run. Its analysis body digests hashed the whole selection prompt, whose
  catalog is the machine's (the bundled skills of the commit, macOS-only
  descriptions, guideline 8 and the macOS examples), so the golden held
  only where and when it was recorded. The digest now keeps, of each
  selection prompt, the lines that hold the test's own names and the
  Chrome Relay status (`r7bAnalysisBody`), plus the rest of the request;
  the prompt text itself is pinned by toolanalysis' goldens. Re-recorded
  twice in node mode alone (identical); passes alone and after
  TestMemoryRetrievalTurn in go mode, and after it in node mode (WSL).

  Next: R7b3 (the prompt body: `turn/skills`, `turn/refs`, `turn/prompt`,
  `turn/project`, `turn/guide`).
- **R7b3 done (2026-11-21, Node e2aa893bc): the prompt body in one frame.**
  A Go-driven turn asks Go for its prompt body in one `turn_prompt` frame
  on the bridge socket (`threads/turnprompt.go`,
  `server/turnprompt_frame.go`), sent once the analyses are in: the
  sections `prompt` (`turnprompt.Bridge`), `skills`, `guide` (only when
  the tools are not framed), `channel` (only for a channel source),
  `project` and `refs`, each with the body its old route took. Go runs
  each section's old handler in process and answers `turn_prompt_done`
  with a result or a fallback for each. When the tools are framed
  (R7b2), the guide rides in `turn_tools` instead: Go reads ToolSearch off
  its own catalog answer and answers `guide: {result, toolSearch}`; Node
  takes it only when that toolSearch equals its catalog's, else it asks
  the old route. A fallback runs Node's own reading, as before. The five
  routes are 0 in go mode. Node env `ALMA_GO_TURN_PROMPT_BODY` (read
  once); kill switch `ALMA_NODE_GEN_PROMPT_BODY=1` (also off under OWNER
  and REGISTRY). Golden `contract/testdata/r7b-prompt.golden.txt`
  (`TestCtTurnPromptBody`: a project thread with a card and config, a
  pick skill and an always-inject one, a message reference and a snippet
  pin; turns with no source, telegram-group and discord; each turn's
  system text from TOOL DISCOVERY to `</referenced_objects>`, line by
  line, plus digests and offsets). Recorded twice in node mode with
  identical results; byte-identical in go mode. Sabotage (the guide's
  `toolSearch` flipped in the body Go builds) fails it.

  Found on the way: `/turn/skills` answered `null` for an empty list
  (a Go nil slice), and Node read `.length` off it. The HTTP path hid it
  (the throw was inside its try, so Node fell back); the frame did not.
  `skills.ServeTurn` now answers `[]`.

  Wide set (WSL; R7b2's set plus TestTurnProject, TestTurnRefs,
  TestTurnBasePrompt, TestTurnGuide):
  - go ×3: 102/102, 379 turns' prompt bodies in Go, 0 fallbacks;
  - go-proxy: 101/101;
  - the kill switch: 101/102, the known TestCtTurnTimeClues "prose" flake;
    none in Go, the five routes 1895;
  - OWNER: 102/102;
  - DISAGREES: 0 everywhere.

  Bridge calls:
  - Node→Go in go mode: 3785–3801, against 5681 under the kill switch on the
    same set (5530–5543 after R7b2 on its smaller set).
  - Go→Node: 607–609, the same as the kill switch (608).

  That run still showed one `turn/guide` call in go mode: a project whose
  allow-list drops tools. Go read ToolSearch off the catalog's whole list,
  but Node's tools are the catalog's `tools` (after the boundary), so Node
  saw a disagreement and asked the route. Go now reads `tools`. After the
  fix: go mode 102/102 (mac2; the five routes 0, Node→Go 3807, Go→Node
  603) and the prompt goldens with 0 fallbacks and
  no `turn/guide`; the sabotage still fails. vet, -race on
  turns/nodebridge/threads/server/turnkeys/skills, vitest and tsc (146)
  are green.

  Left for R7b4 (one Go prepare): a go-mode turn still makes these
  Node→Go calls while it prepares: `turn/snapshot`, `title/schedule`, and
  `rearview-node` twice. The `toolDefinitionTokens` estimate and the tool
  objects (`/turn/tool` by name) are still Node's. After the turn,
  `rearview-node`, `title/schedule`, `goal-node`, `recipes-node`,
  `crystal-node`, `thread-briefs-node` and `personal-node` are effects,
  outside prepare. R7b5 (the `plugins_touch_turn` gate) follows R7b4.

## G9: the small broadcast sockets in Go (2026-11-21, Node b10cb3028)

- **What Go serves** (`internal/smallws`, group `small-ws`): `/ws/memory`,
  `/ws/skills` and `/ws/mcp-resources` are wshub channels with an upstream
  to Node's endpoint of the same name, and `/ws/debug-sse` is a channel
  whose upstream is dialed only while it has a client. Frames are Node's
  `JSON.stringify({type, data, timestamp: toISOString()})`, built with
  jsonx (`smallws.Frame`).
- **Go broadcasts what Go produces**, after Node applied its part:
  - skills: `skills.Service.Broadcast` takes the event out of the
    `/__alma_go/skills-effect` body; Go sends it once Node has patched its
    cache (Node broadcast after the patch too).
  - MCP resource events (`mcpclient.Manager.Emit`): Go sends
    `resources_list_changed` / `resource_updated` itself and no longer
    calls `/__alma_go/mcp-event`, whose only effect was that broadcast.
  - memory sleep (B76) events: sent by Go; `/__alma_go/memory-sleep-node`
    `op:"event"` is no longer called (it only broadcast).
  - memory rebuild (B70) progress: Go still posts it to
    `/__alma_go/memory-rebuild-progress` for Node's state (isReady), now
    with `broadcast:false` (the one Node change: the route skips its
    broadcast then), and broadcasts after Node answered.
- **What still comes from Node, through the upstream**: a skill extracted
  at the end of a Node turn (`skills_refreshed`), inject-test-message's
  `message_added` (NODE-BUG kept: on /ws/memory), the local embedding
  download progress (B81), Node's own memory/skills routes, and every
  event of a producer whose Go group is off.
- **/ws/debug-sse stays a relay.** Node starts `sse-debug.log` and the
  per-delta lines when its first listener comes and stops them with the
  last, so Go holds the upstream only while it has a client (a client is
  let in once it is connected, as on the other channels). Go turns' raw SSE
  lines keep going to Node (`sse_debug` op on /ws/threads) because the file
  log is Node's; they come back through the upstream in order with the
  delta lines. Moving the log to Go is left for when the delta lines are
  Go's.
- **Kill switch**: `ALMA_NODE_GEN_SMALL_WS=1` (or `ALMA_NODE_GEN_OWNER=1`,
  or the group off in `ALMA_GO_ROUTES`) leaves the four endpoints to Node
  through the proxy, and the producers call Node as before.
- **`/ws/workspace/:id` moved in G9b** (2026-11-22, Node c39135344). Go
  serves it (`workspaces.WorkspaceSocket`, group `workspaces`): on connect
  the tree (`buildTree`, Node's `buildFileTree`), then per watcher event a
  `file_change` frame and, 1s after the last, the tree again;
  `set_show_hidden_files` (`=== true`) rebuilds at once; an unknown id gets
  `{type:'error'}` and a close without a status (1005). Remote-host
  workspaces, and anything Go cannot look up, stay on Node's handler
  through the proxy.
  - The watcher is `internal/fswatch`, pure Go: Node's
    `WorkspaceFileWatcher` (ignore rules, 100ms per-path debounce with the
    last type winning, flood at 500 pending → one `path:""` change after
    1s quiet / 5s cap, stat to name add/addDir/change/unlink, EMFILE
    closes and does not retry, torn down with the last connection) over a
    backend per OS: inotify per folder on Linux (as `LinuxTreeWatcher`,
    8192 folders), ReadDirectoryChangesW over the subtree on Windows
    (libuv's filter), kqueue on macOS (a descriptor per folder and file,
    4096 each; a folder write rescans it and new/removed names are
    renames).
  - Differs from Node on macOS: FSEvents calls a write to a file made
    shortly before "created", so Node sends `add` where Go sends
    `change` (the golden folds the two for those writes); FSEvents also
    replays events from just before the watch started. Past kqueue's file
    cap, writes to the rest are not seen until a rename touches them.
    Node's watcher marks `buildFileTreeShared`'s cache dirty; Go builds
    each tree fresh, so Node's HTTP tree callers do not get those marks
    from Go-watched workspaces (they still have their own TTL).
  - Found on the way: `buildTree` shared one `collate.Collator`, which
    keeps state between calls; two trees built at once panicked. Each
    build now takes its own (`treeCollators` pool,
    `TestBuildTreeConcurrent`).
  - Kill switch: `ALMA_NODE_GEN_WORKSPACE_WS=1` (or `ALMA_NODE_GEN_OWNER=1`)
    leaves the socket to Node.
  - Tests: `internal/fswatch` (manager with a fake backend: debounce,
    order, flood and its cap under constant events, teardown, failed start
    and EMFILE not retried; the real backend: add/change/addDir/unlink,
    ignored paths, a file moved into a new folder, a 1200-file flood) on
    macOS, Linux and Windows. Contract `ct_workspace_ws_g9b_test.go` →
    `workspace_ws_g9b.golden` (unknown id, hidden files on/off and junk
    messages, add, modify, nested modify, mkdir, delete, two clients, a
    client leaving, a 1200-file flood), recorded twice in node mode
    (identical), byte-identical in go mode. Sabotage (a folder classified
    `add`) fails it at the mkdir step.
- **Tests.** Unit: `internal/smallws` (the frame bytes, the switches, Node's
  and Go's events on each channel, the debug upstream held only while
  there are clients), `skills.TestDeleteGoBroadcast`. Contract:
  `ct_small_ws_g9_test.go`, raw frames with only the timestamp (exact
  `toISOString` form), ids and token counts replaced —
  `small_ws_g9_{skills,memory,mcp_resources,debug_sse}.golden`, recorded
  twice in node mode (identical), byte-identical in go mode. Sabotage
  (`Frame` without milliseconds) fails the skills, memory and MCP goldens
  on Go's frames while inject's (Node's, through the upstream) still
  matches.

## G2: the built-in tool tail (2026-11-22, Node a5074fa52)

- **What was left on `/turn/tool`.** The tools the slice listed are mostly
  not there any more: NotebookEdit, operateMemory/Recall, readThread/
  searchThread, readSettings/updateSettings, createThread/deleteThread and
  enterPlanMode/exitPlanMode have not been registered since a57f1bd4e
  (Skills First: bundled skills that call `alma …` through Bash), so a
  turn never calls them and they make no bridge calls. Porting them would
  add tools, which the architecture forbids. BashOutput and KillShell were
  native already (`native_bash.go`). The one portable built-in that still
  went to Node was **PresentationValidate**.
- **PresentationValidate in Go** (`internal/presentations/validate.go`,
  `turns/native_presentation.go`): reads `.alma/presentations/<id>/
  presentation.json` in a local workspace and runs `validatePresentation`
  (validation.ts) issue for issue: same codes, messages, order and number
  forms (`jsonx.FormatNumber`, `TrimJS`, UTF-16 lengths, `/\r?\n/`, the
  unsafe_svg regexes with JS `\s`), keys in Node's order, `output_path`
  as `path.relative(root, out) || '.'`. Input validation (`z.string().uuid()`,
  zod 4.3.5's regex) is Go's too (`nvUUID`, pinned by
  `testdata/native_validate.json`); a rejected id goes to `/turn/validate`
  for zod's error text.
  Go hands the call back to Node (same result, Node's error text) on:
  Windows, a remote workspace, a relative root, an unreadable/missing
  file, a BOM, invalid UTF-8 or a lone surrogate escape, a parse error, a
  state the schema rejects (presentationSchema is not ported), a relative
  outputPath, an SVG with U+017F/U+212A (JS /i without u does not fold
  them, Go does) and an id with U+0130 (toLowerCase differs).
- **Bridge parity fix found on the way.** A tool error crossing the bridge
  lost its JS toString: Node sent `error.message`, and Go's
  `getErrorMessage` made `Error: <message>` of it, but a thrown ZodError's
  toString is its bare message. `/turn/tool` now also sends
  `errorString: getErrorMessage(error)` and Go uses it as is
  (`provider.RenderedError`); `/turn/validate`'s `cause` (already
  getErrorMessage) is no longer rendered twice. This changed what the
  model read in go mode for any Node tool that throws a ZodError or a
  non-Error, and for every schema rejection Node validated. Not done:
  the subagent bridge (`go-subagent-bridge.ts` answerGoSubagentCall,
  `errorKind: 'execution'`) still sends only the message; same fix when a
  subagent tool's ZodError shows up there.
- **Kill switch**: `ALMA_NODE_GEN_NATIVE_TOOLS2=1` (or
  `ALMA_NODE_GEN_OWNER=1`) leaves PresentationValidate to Node (Node does
  not offer `presentationValidate` in nativeTools, and Go's
  `presentations.ValidateEnabled` is off). Not on Windows
  (WINDOWS_NATIVE_KINDS).
- **Node-bound, not moved**: PresentationCreate/Upsert/Render/Review/
  Compile/InspectTemplate (pptxgenjs, LibreOffice, vision review), the
  computer-use and screenshot tools, sendVoice, setReaction and the
  managedAgents/agentCrew tools: each needs a Node-only library or Node's
  live state.
- **Tests.** Unit: `presentations.TestValidate` (the result bytes and each
  deferral), `provider.TestGetErrorMessageRendered`, the native_validate
  fixture. Contract: `ct_g2_presentation_validate_test.go` → 
  `g2-presentation-validate.golden.txt` (every issue code, an extra input
  key, an upper-case id, an outputPath outside the root, a bad state, a
  Kelvin-sign SVG, a missing deck, a non-uuid), recorded twice in node
  mode (identical), byte-identical in go, go-proxy, kill switch and OWNER.
- **Bridge calls** (`ALMA_GO_BRIDGE_TRACE=1`, mac1). For the G2 test's eight
  calls, the kill switch gives 7 `turn/tool` + 8 `turn/validate`
  (`op=tool:PresentationValidate`), and go mode gives 3 + 1: only the
  deferred cases (bad state, Kelvin SVG, missing deck; the non-uuid goes to
  `/turn/validate` for zod's text). The wide set (Gen…Native|G2) in go
  mode: 538 calls, of which 6 `turn/tool` and 24 `turn/validate`, all of
  them from the G2 test or tools outside this slice (Task's 20 validates,
  Bash/BashOutput/KillShell/Read fallbacks), the same as the baseline
  before G2 (536 without the G2 test). Go ×3, go-proxy, kill switch and
  OWNER: no DISAGREES; the only red is TestCtGenB30Notice, which go-proxy
  fails the same way.

- **R7b4 (2026-11-21, Node ffc5027cf): the prepare's last Node→Go HTTP
  calls go as frames.** `turn/snapshot`, `title/schedule` and
  `rearview-node` are now `go_call` frames on the bridge socket
  (`threads/gocall.go`, `electron/go-call-frame.ts`):
  `{op:'go_call', reqId, path, body:<JSON text>}` answered by
  `{op:'go_call_done', reqId, status, body:<response text>}`. Go runs the
  route's own handler (`Server.goCall`), so rows, broadcasts and answers
  are the route's. Each caller awaits the answer where it awaited the
  fetch, so the order stays: the rearview queue posts one mark at a time,
  and the title hand-over still runs inside `threadTitleGoChain` (the
  ordering TestCtTurnSlug checks, S4c). A 404 (no handler there) posts
  over HTTP; no answer (bridge closed, 120 s) fails as a failed fetch
  did (Node snapshots / titles itself, a rearview mark is dropped with a
  warning). Kill switch `ALMA_NODE_GEN_PREPARE=1` (off too under
  `ALMA_NODE_GEN_OWNER` / `_REGISTRY`): Go leaves `ALMA_GO_PREPARE_FRAMES`
  out of Node's env.
  - Stays in Node, on purpose: `toolDefinitionTokens` is
    `estimateTokensFromText(JSON.stringify(activeSubset))` over the AI SDK
    tool objects (zod schemas, execute closures, provider-defined tools),
    whose JSON form Go cannot reproduce byte for byte; a different count
    moves `fixedOverheadTokens` and so R7a's pre-send decision. The tool
    objects stay too (`/turn/tool` resolves by name).
  - Bridge calls (`ALMA_GO_BRIDGE_TRACE=1`, the wide set + TestRearview*,
    WSL): Node→Go in go mode 3815 before → 2307–2326 after (×3), of which
    the three prepare paths 0 (kill switch: 1576, Node→Go 3888); Go→Node
    unchanged at 615–620. DISAGREES 0 in go ×3, proxy, kill and owner.
    Sabotage (a go_call body loses `op`): go mode fails TestRearviewLedger,
    the kill switch passes.

- **R7b5 (the `plugins_touch_turn` gate): not started, where it stands
  (2026-11-21, Node ffc5027cf).** After R7b4, a Go turn's prepare makes no
  Node→Go HTTP call. What is left of Node in a plugin-free Go turn is the
  begin itself (`GoTurnBridge.begin` → `prepareTurn` →
  `prepareTurnRequest` → `adoptTurn`), and it cannot be skipped by a gate
  alone, because the gate needs every one of these first:
  - the live turn: `prepareTurn` registers the generation (controller,
    `activeGenerations`, steering queue, B28 mirror), the ephemeral
    context and the artifacts; Go's registry would have to be the only
    owner (the `ALMA_NODE_GEN_REGISTRY` path inverted);
  - the tool objects: `/turn/tool` runs a built-in or MCP tool off the
    prepared turn's `selectedTools`; without a Node prepare it must build
    the one tool it is asked for by name (built-ins + MCP), with the same
    context a prepared turn gives it;
  - the attempt loop: retries, the thinking-binding retry, the token-limit
    recovery and `classifyPrepared` read the prepared turn
    (`turn.lastSentModelMessages`, `systemPromptForRecovery`);
  - `toolDefinitionTokens` (see R7b4: stays a Node number, so a Node-free
    prepare needs an agreed Go estimate and re-recorded compaction goldens).
  The gate itself is small once those exist: one `plugins_touch_turn`
  answer (or a pushed snapshot) of `providerRegistry` for `plugin:` chat /
  tool models, `pluginHooks.getHooks('chat.message.willSend').length` and
  `getPluginToolsInfo().length`. Bridge calls per no-plugin turn today
  (the wide set, go mode, ≈350 turns): Go→Node ≈600 in all (≈1.7 per
  turn, mostly `/turn/tool` and `turn/row`), Node→Go after R7b4 in the
  numbers above; the begin's own work (classify, prepare, adopt) is not a
  bridge call but a Node round trip of the turn's whole state.

## G1: the plugin set in Go (2026-11-22, Node 72194bf23)

- **What Go reads itself** (`internal/plugins/pluginset.go`, `ReadSet`):
  the plugin dirs on disk (the global dir, as `loadPlugins` scans it at
  startup) and the `plugins` / `plugin_permissions` rows. It mirrors
  only the enable logic of `loadPlugins` + `activateEnabledPlugins`:
  `enabled = dbState?.enabled ?? true`; a permission is granted when its
  stored status is `granted`, or, with no stored record, when the
  manifest asks for it (loadPlugins auto-grants those). What an enabled
  plugin may contribute: providers when `providers:manage` is granted
  (`context.providers.register`), tools when `tools:register` is granted,
  hooks always (`context.events.on` is not gated). No plugin code runs.
  No plugin dir, or an empty one, is "known empty" without the DB, so Go
  decides "empty" before Node is up; plugins on disk with no DB yet, a
  scan error or a duplicate id is "unknown" (ask Node, as before).
- **Who uses it.** `nodebridge.Client.GoPluginSet` (wired in
  `server.go`): `PluginProvidersEmpty`, `PluginProviders`/`PluginModels`
  and `ImagePluginModels` answer "none" without asking Node when Go's set
  has no provider-capable plugin and Node's last report was not
  non-empty (a registration that outlived a revoke still shows).
  `toolmodel.SetPluginsEmpty` and the workspace consult path go through
  these, so the plugin-set cache no longer re-asks Node every 3s.
  `Set.TouchesTurn(model)` is the answer `plugins_touch_turn` (R7b5) will
  use: unknown → true; a `plugin:` model with providers possible; any
  plugin that may add tools or hooks.
- **Node's push stays** (`/__alma_go/plugin-set-node` {epoch, gen,
  count}): it still updates the cache, and is now a cross-check too: a
  count > 0 when Go's set allows no provider logs `[PluginSet]
  cross-check: Node holds …` (0 in every mode of the wide set).
- **Kill switch**: `ALMA_NODE_GEN_PLUGIN_SET=1` (also `_OWNER=1`,
  `_REGISTRY=1`) leaves the set to Node's word, as before G1.
- **Tests**: `plugins.TestReadSet` (no dir, UI plugin without/with DB,
  provider plugin, revoked `providers:manage`, disabled, duplicate id),
  `nodebridge.TestGoPluginSetSkipsNode`, and the contract
  `TestCtTurnPluginSet` (local fake plugins in a temp dir, mock LLM):
  no plugins → UI plugin only → provider plugin enabled → disabled →
  enabled again; each step records /api/providers, /api/models and how a
  DB-model and a plugin-model turn end. Golden recorded twice in node mode
  (identical), go and go-proxy byte-identical. In go mode it waits past
  the 3s Node word and asserts 0 `plugin-providers`/`plugin-models` calls
  in the no-provider steps.
- **Sabotage check**: ignoring the DB's disabled flag in `ReadSet`
  (compiles) fails go mode with "provider plugin disabled: Go asked Node
  1 time(s) for /__alma_go/plugin-providers"; reverted.
- **Numbers** (wide set, 88 tests, WSL, on 1bfa31b02): go ×3,
  go-proxy, kill, owner all green, DISAGREES 0. `plugin-providers` /
  `plugin-models` calls: go 4/2 (all six in TestCtTurnPluginSet's two
  "provider plugin enabled" steps; 0 anywhere else), kill 72/2, owner
  44/2. With a provider plugin enabled Go still asks Node for the list
  (models and auth are dynamic), which needs Node up for plugins only.

## G3: the task runtime (2026-11-22, Node 1bfa31b02)

- **G3a done: go-task-bridge's `begin` in Go.** A Go turn's Task call no
  longer asks Node for `/__alma_go/turn/task op=begin`. Node's nativeTools
  `task` carries `begin: {workspacePath}` (`turn.workspacePath ||
  DEFAULT_WORKSPACE_ROOT`, what getWorkspaceRoot() reads in the turn's
  context), and `turns.taskBegin` answers begin off the turn: thread and
  boundary = the turn's thread, parentMessageId = the turn's message
  storage id (what openToolContext puts in the subagent context), no
  parent task (a main turn has no sessionId). Subagents off is
  TaskResolve's first check, with begin's text. Node still answers it
  when Go resolves nothing (`resolve`), when the turn has no storage id
  yet, or with the kill switch `ALMA_NODE_GEN_TASK_RUNTIME=1` (also
  `ALMA_NODE_GEN_OWNER` / `_REGISTRY`). run-setup and run open the turn's
  contexts themselves, as begin did.
- **Subagent bridge errorString (the R7b5 blocker).** answerGoSubagentCall
  `tool` now also sends `errorString: getErrorMessage(error)` like
  `/turn/tool`, so a subagent's Node tool that throws a ZodError reads the
  same in go mode (Go's TurnToolResponse already used it).
- **Golden** `contract/testdata/g3_task_runtime.txt`
  (`TestCtG3TaskRuntime`): a foreground run with no workspace and in a
  workspace, a resume of it, a background run read with TaskOutput, and a
  run stopped while its subagent streams: the answers, the records'
  keys, parent thread/message/tool call and workspace. Recorded twice in
  node mode (identical), byte-identical in go, the kill switch, OWNER and
  REGISTRY. Sabotage (parentMessageId = the thread id) fails it on every
  record line.
- **Node/Go difference found, not ported**: a foreground Task stopped with
  its turn. Node does not cancel the subagent's model request (it streams
  on until the provider closes it) and the record stays `running` in
  tasks.json; a Go-driven run ends `failed` with its messages and result.
  The golden leaves the stopped record's status out; Go's is kept (Node's
  is an orphaned run).
- **Bridge calls**: the wide set (go ×3, go-proxy, kill switch, OWNER;
  DISAGREES 0) has `turn/task` 53 → 25 in go mode (53 with the kill
  switch or OWNER). Task/ptc family + G3 alone: `turn/task op=begin`
  27 → 0; still there: `turn/task op=run-setup` 24, `turn/task-run`
  record 48 / finish 24 / call 10, `turn/ptc` open 4 / close 4.
- **Left for G3b+** (each needs Node-only state moved first):
  - `turn/ptc`: the session (`ptcOpenSession`) is read by Node's
    `/api/tools/invoke` and `/api/tools/list`, which run Node tool
    objects; Go needs those routes and the tool set first.
  - `turn/task op=run-setup`: getSubagentTools/the system prompt/the
    model (SubagentRequest) are Node's.
  - `turn/task-run record/finish`: taskManager's map, rearview, tracing,
    usage, the subagent-complete plugin hook, completion listeners.
  - `turn/task-run call`: the subagent's Node tools.

## G8: /ws/settings and /ws/providers without a Node upstream (2026-11-22, Node a6c9e3e91)

- **Before**: both were wshub channels whose upstream was Node's endpoint of
  the same name. Go already broadcast what it wrote (PUT /api/settings,
  the provider routes, labels, model fetches); the upstream carried what
  Node still broadcast.
- **Now Go's hubs stand alone.** Node is told where Go is
  (`ALMA_GO_SETTINGS_WS_URL`, `ALMA_GO_PROVIDERS_WS_URL`, set when the
  group is on and the kill switch off), and `broadcastSettingsSync`,
  `broadcastProviderSync` and `broadcastPluginsSync` (the plugin lifecycle
  frames, `{type, data}` with no timestamp, go on /ws/settings too) POST
  the frame they built to `/__alma_go/sync-broadcast` as
  `{channel, message}`; Go sends `message` as is
  (`nodebridge.ServeSyncBroadcast`, `Server.syncBroadcast`), so the bytes
  are Node's. The posts are queued one at a time, in order (5s timeout,
  a failure is logged), and an Express answer waits for the frames
  broadcast before it to be in Go's hands (`res.end` held while the queue
  is not empty), as they were on the socket before the answer. That keeps
  the frame-before-answer order for Node's own routes and for the bridge
  ops Go calls (b94's plugin and provider broadcasts).
- **What still comes from Node** this way: the plugin lifecycle
  (`plugin_installed`, `plugin_enabled`, `plugin_uninstalled`,
  `plugin_updates_available`, …, through b94), a plugin provider
  registering or leaving (`providerRegistry.onProvidersChanged` →
  `provider_updated {}`), the plugin provider routes (enabled models,
  icon, authenticate), and Node-internal settings writes
  (mobile-relay settings, team-host settings, the activity recorder
  config, `labels_updated` from Node's label routes when Go's are off).
- **Unchanged**: the `settings-written`, `settings-reset`,
  `providers-written` and `secrets-written` notifications (Node keeps
  caches built from those tables); they go once Node is gone. The
  theme_preview relay was Go's already. A secrets change broadcasts
  nothing on either channel, as in Node.
- **Differences**: with no upstream a client is let in at once instead of
  after Node is ready, and `Resync` (a `settings_updated` /
  `provider_updated {}` after the upstream came back) runs only under the
  kill switch. Node broadcasts made before Go had a client are not
  replayed, as before. A revoked device that connects before the DB is
  open is let in (the revocation check needs the DB); Node waited.
- **Kill switch**: `ALMA_NODE_GEN_SETTINGS_WS=1` (or
  `ALMA_NODE_GEN_OWNER=1`) restores the upstream; Node is then not given
  the URLs and broadcasts to its own sockets.
- **Tests**: `TestCtSettingsWsG8` (golden `settings_ws_g8.golden`,
  recorded twice in node mode, identical; go mode byte-identical): a
  settings PUT (the frame held by the answer, both clients alike, its data
  the answer's bytes), the theme_preview relay, a provider create / update
  / delete (full frames, nothing on /ws/settings), a secret set / note /
  delete (no frame on either channel), and a provider plugin's install and
  uninstall (`plugin_installed`, `plugin_uninstalled`,
  `plugin_updates_available` on /ws/settings, `provider_updated {}` /
  `provider_deleted` on /ws/providers, all from Node through the bridge).
  Unit: `nodebridge.TestServeSyncBroadcast`, `TestSyncHubsOwned`,
  `server.TestSyncChildEnv`. Sabotage (Go dropping the "settings"
  channel) fails the test on the missing `plugin_installed`, with Node
  logging the 404.
  The uninstall's /ws/providers frames are compared sorted: Node sends
  `provider_updated {}` only after its plugin-set-node post to Go returns,
  so the route's `provider_deleted` may pass it (it does in go-proxy,
  where Node runs the route; the order was never fixed with Go there).
- **Results** (mac2, on 7667a8f2c+): the wide set + the settings,
  providers and plugins tests, 124 tests, in go ×3, go-proxy, kill switch
  and owner: all green, DISAGREES 0, no "not handed to Go" warning. go vet
  (with the contract tag) and -race on nodebridge, server, providers,
  settings and wshub green; tsc 146 errors (≤148); threadStateLedger
  42/42.
  After rebasing onto G1 (5ac85305d): the settings, providers, plugins,
  G9/G9b WS and TestCtTurnPluginSet tests (24) green in all six modes but
  one owner run, where TestCtTurnPluginSet's plugin-model turn came back
  "Generation failed after 6 retries: Provider … not found" instead of the
  bare error. G8 is off under OWNER; 9 owner runs of that test (alone,
  after TestCtSettingsWsG8, after TestCtPlugins; base and G8 alike) and
  two more of the full set were green: a G1 flake, not chased here.
