# CLAUDE.md

**Note**: This project uses [bd (beads)](https://github.com/steveyegge/beads) for issue tracking. Use `bd` commands instead of markdown TODOs. See AGENTS.md for workflow details.

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## ⛔ The desktop UI is `desktop-native/` — the Electron UI is retired (READ FIRST)

Since 0.4.491 (2026-11-07) the Alma desktop app every user runs is the
**native app in `desktop-native/`** (Go + MyGo, drawn on the GPU). Electron
installs update into it through Electron's own feeds; Electron Alma is no
longer built or shipped.

| You want to change… | Do it in | Not in |
| --- | --- | --- |
| Anything users see in the desktop app (sidebar, chat, composer, settings, dialogs, menus, windows, tray, shortcuts) | `desktop-native/` | `src/` — **the desktop app does not load it**; such a change ships to nobody |
| The backend (API routes, database, agents, MCP, bots, CLI) | `electron/` — it is the `alma-server` sidecar the native app starts | — |
| The browser Web UI of `alma-server` (`web/`, `pnpm build:web`) or the project handoff page (`connected.html`, `pnpm build:connected`) | `src/` | — |

- **`src/` is frozen.** It stays only because the Web UI and the handoff page
  are built from it. Change it only for those, and say so: a PR touching
  `src/` must carry `[web-ui]` in its title or description, or the
  **Frozen Electron UI** check fails. A desktop feature or fix that also
  needs the Web UI is done in `desktop-native/` first.
- **The Electron shell is dead code**: `electron/main.ts`, `electron/preload.ts`,
  window/tray/menu/IPC code, electron-vite and electron-builder. Don't fix or
  extend it; the native app owns those jobs (`desktop-native/internal/app`).
- Native docs: `desktop-native/PARITY.md` (what the native app covers, with
  Electron file references for behaviour), `desktop-native/PACKAGING.md`
  (building, signing, the Electron→native takeover), `desktop-native/ALIGNMENT-BACKLOG.md`.
- The rules below that talk about React, shadcn/ui, Tailwind or the
  renderer apply to `src/`, i.e. to the Web UI only.

## Core Architecture Principle

**Alma must be skill-first architecture! Never depend on or add any built-in tools — this is how it evolves itself.** Skills are self-contained and use CLI commands (e.g. `alma browser`) via `Bash`, never depend on AI tool selection or add new built-in tools.

## Important: Check Postmortem Reports First

**Before investigating issues, fixing bugs, or implementing new features**, always search the `postmortem/` directory for related postmortem reports. These reports document past incidents with:
- Root cause analysis
- Code snippets showing problematic patterns and fixes
- Lessons learned and prevention measures

Be careful not to repeat the same mistakes. Learn from historical issues to write more robust code.

## ⚠️ Thread Message State (P0 — MUST follow, see postmortem/011)

The renderer's thread message list has ONE reconciliation rulebook:
`src/lib/threadStateLedger.ts`. The recurring P0 bug family ("streamed
messages vanish until reload", "a new message wipes previous turns") was
caused by code paths replacing ChatLayout's live `currentThread` state with
stale snapshots. These rules are NON-NEGOTIABLE:

1. **NEVER call `setCurrentThread(<snapshot object>)` directly.** Server
   fetches must go through `reconcileSnapshot(prev, snapshot, requestedAt)`
   where `requestedAt` is captured BEFORE the fetch starts. Cache-originated
   objects (SWR pre-warms, flag patches) must go through
   `applyCacheMetadata()` — they may never touch the message array.
2. **A snapshot may only remove a message with proof**: the id is tombstoned
   (`addTombstone`) or the snapshot is a server fetch requested after the
   message's last live write. Everything else is merge-only.
3. Every live WebSocket write must call `markLiveWrite(messageId)`;
   deletions/rollbacks must call `addTombstone(messageId)`.
4. **Never overwrite `activePathRef` from an event/snapshot alone** — derive
   it from the reconciled message list (or union with the live path).
5. The VanishGuard effect in ChatLayout self-heals violations and fires the
   `thread_messages_vanish_guard_triggered` PostHog event. If you EVER see
   its console.error or that event, treat it as a new P0: find and fix the
   offending state transition — do not silence the guard.
6. Any change to this area must keep `src/lib/threadStateLedger.test.ts`
   green and should extend it with the new scenario.
7. **Broadcast events must not overload semantics** (see postmortem/012).
   A "state reset/sync" broadcast must carry `reason: 'reset'` and clients
   must gate completion-type side effects on `reason !== 'reset'`
   (`isTurnTransition` in Chat.tsx). Never hang a "turn finished" side
   effect on a bare `thread_generating:false`.
8. **A route-entry cache is never submit-capable history.** When entering a
   thread, an old SWR object may supply metadata or the explicit new-chat
   handshake only; normal history must wait for a fetch requested after that
   navigation's entry fence. Otherwise `prev=null` bypasses the live-message
   ledger and revives partial message arrays.
9. **Path replacement must be atomic.** Never persist `beginReplaceAtSlot()`
   at retry/edit start and insert the replacement later. The path truncation,
   replacement row insert, and activePath append must share one SQLite
   transaction so thread switching cannot observe the destructive midpoint.

## ⚠️ Per-message UI identity (see postmortem/364)

The sent bubble "floats in twice" bug came back through Electron, the native
port and the mobile herdr view, each time by a new path. Rules for every client:

1. **Per-message UI state and list row identity use the send identity,
   never the raw message id.** On desktop that is `ledger.SendKey(m)`
   (`metadata.optimisticId`, else the id): the optimistic bubble and the
   server's row that replaces it share it, so animations, measured heights,
   expansion and scroll anchors survive the swap. iOS: `ChatMessage.sendKey`
   / `RowKeys.keyed` (chat `ForEach` + `.id`, scroll targets via
   `RowKeys.key(of:in:)`); Android: `ChatMessage.sendKey` / `RowKeys.of`
   (chat `LazyColumn` keys and the tail's `key()`), both in `ThreadLedger`.
2. **Entry motion is earned by an event (this client's send, a live
   `message_added`), never inferred at draw time** ("first drawn + recent
   timestamp"). A message first drawn with no event is latched still.
   Desktop: `mpNoteWrite` / `mpNoteArrival`; `mpEntryOf` only starts it.
3. `desktop-native/internal/app/sent_float_once_test.go` must stay green
   (CI job "Desktop-native fences"); extend it for any new path that writes
   a user row. Mobile guards: `ios-native/AlmaTests/RowKeysTests.swift`,
   `android-native/.../chat/RowKeysTest.kt`.

## Development Commands

Desktop app (native, `desktop-native/`):

- `cd desktop-native && go run .` - Run the app; it attaches to a healthy server on 23001, else starts `alma-server` (`pnpm build:server` first)
- `cd desktop-native && go test ./...` - Unit tests; `scripts/e2e.sh` - E2E against a headless server
- `cd desktop-native && scripts/package.sh` - Build a distributable app (see `PACKAGING.md`)

Backend and Web UI (repo root):

- `pnpm build:server` / `pnpm serve` - Build / run the headless `alma-server`
- `pnpm dev:web` / `pnpm build:web` - The browser Web UI built from `src/`
- `pnpm lint` - ESLint; `pnpm typecheck` - TypeScript type checking

`pnpm dev`, `pnpm build`, `pnpm package` and `pnpm make` still run the retired
Electron app (electron-vite / electron-builder). Don't use them to check a
desktop change.

## Releasing (MUST follow)

**写完就发版，不要等确认**——攒着不发会漏掉改动。

**所有改动都要立刻提交并发版，中途不要停**：改完一处就提交、合进 `main`、发版、核对线上，一口气走完整个流程。不要停下来问"要不要提交/发版"，不要把改动留在工作区或分支上等下一轮，也不要做完一半就汇报收工。

1. 改动先合进 `main`（PR 的 CI 必须全绿：Unit tests / Native-runtime tests / Frozen Electron UI / Workers Builds）；
2. 升 `package.json` 的 `version`，提交信息直接用版本号（例如 `0.4.239`）；
3. `git push origin main && git tag vX.Y.Z && git push origin vX.Y.Z`——tag 触发 `.github/workflows/release.yml`，它 dispatch 到 `yetone/alma-releases` 构建四平台并发布；
4. 发完必须**独立核对**线上，不以 CI 绿灯为准：`pnpm verify:release --version X.Y.Z`（四份 feed 版本一致、每个 url 200 且字节数与 feed 一致），再确认 mac dmg 可挂载、`spctl` 公证通过。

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

## Project Architecture

The desktop app is a native Go program (`desktop-native/`, UI drawn with
MyGo) with a Node backend (`alma-server`, built from `electron/`) as its
sidecar; they talk over the HTTP and WebSocket API on port 23001. The
backend's code still lives in `electron/` for history's sake: it runs under
Node with `ALMA_HEADLESS=1`, not inside Electron.

### Core Structure

- **Desktop app**: Go + MyGo (`desktop-native/`, vendored MyGo in `desktop-native/third_party/mygo`)
- **Backend**: TypeScript on Node (`electron/`, bundled by `pnpm build:server` into `bin/server.mjs`)
- **Web UI** (frozen, see the top of this file): React 18 + TypeScript + Vite, Tailwind CSS v4 + shadcn/ui, in `src/`
- **Package Manager**: Uses pnpm (preferred) with lockfile

### Key Directories

- `desktop-native/` - The desktop app
    - `internal/app/` - Views, windows, tray, menus, the app's state
    - `internal/sidecar/` - Starting or attaching to `alma-server`
    - `cmd/almapack/` - Packaging, signing, update feeds
- `electron/` - The backend (`server.ts`, database, agents, MCP, bots, CLI); its Electron shell (`main.ts`, `preload.ts`, windows/IPC) is retired
- `src/` - The React renderer, frozen: built only into the Web UI (`web/`) and the handoff page (`connected.html`)
- `ios-native/`, `android-native/` - The mobile apps

### Web UI (`src/`) Architecture Patterns

- **Path Aliases**: Uses `@/` for `src/` directory imports
- **Component Library**: shadcn/ui with class-variance-authority for component variants
- **Styling**: Tailwind CSS with dark mode support, utility classes
- **Type Safety**: Strict TypeScript configuration with path mapping
- **Electron IPC**: Main process communicates with renderer via preload script

### Data Fetching

- **IMPORTANT**: Always use API client services (e.g., `chatApiClient`, `settingsApiService`) instead of direct `fetch()` calls. The Vite dev server runs on port 5173 while the API server runs on port 23001, so relative URLs like `/api/...` will fail. API clients handle the correct base URL automatically.
- **IMPORTANT**: Always use `useSWR` for all GET API requests to prevent duplicate requests and leverage caching. Example:
  ```typescript
  import useSWR from 'swr';
  import { chatApiClient } from '@/services';

  const { data, error } = useSWR<ResponseType>(
      shouldFetch ? ['cache-key', param1, param2] : null,
      () => chatApiClient.someMethod(param1, param2),
      { revalidateOnFocus: false, dedupingInterval: 5000 }
  );
  ```
- Use `null` as the key to conditionally disable fetching
- Set `revalidateOnFocus: false` to avoid unnecessary refetches when window regains focus
- Use `dedupingInterval` to prevent duplicate requests within a time window

### Web UI (`src/`) Style Guidelines

- **⚠️ Icon-only buttons MUST use an `icon-*` size variant (`size="icon-xs"`, `size="icon"`) — NEVER `size="sm"` + `h-* w-* p-0` className overrides.** The UI-density CSS in `src/index.css` force-inflates every non-icon `[data-slot='button']` with `!important` min-height/padding, so className geometry silently loses and the button renders as a pill/ellipse instead of a square/circle (this bug recurred many times before the `icon-*` exemption existed). The contract: `icon-*` sizes own their exact square geometry and density never touches them; add new fixed-geometry needs as new `icon-*` variants in `button.tsx`, never as per-button counter-`!important` CSS.

- **Menu/Dropdown hover states**: Use `focus:bg-muted focus:text-foreground` instead of `focus:bg-accent focus:text-accent-foreground`. The `--accent` color in dark mode is a bright green (#98c379) which is too vibrant for hover backgrounds. The `--muted` color provides a subtle, consistent hover effect across light and dark modes.

- **Destructive/Delete buttons in dialogs**: Use `className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"` for all destructive action buttons (delete, uninstall, revoke, etc.) in AlertDialog components. This provides a consistent outline style that fills on hover.

- **Flex container text alignment**: When using `flex-1` on text elements (spans, divs with text) inside flex containers, always add `text-left` to ensure text stays left-aligned. Without explicit alignment, text in flex-expanded elements can appear centered in some contexts. Example:
  ```tsx
  // ❌ Bad - text may appear centered
  <span className="flex-1 truncate text-sm">{filename}</span>

  // ✅ Good - explicitly left-aligned
  <span className="flex-1 truncate text-left text-sm">{filename}</span>
  ```

- **⚠️ Dialog content padding (CRITICAL - DO NOT FORGET)**: When adding custom content between `DialogHeader` and `DialogFooter`, the content wrapper **MUST** have horizontal padding (`px-6`). This is the #1 most commonly forgotten rule. DialogHeader and DialogFooter have their own padding, but **custom content in between does NOT** - it will touch the dialog edges without `px-6`.

  **EVERY TIME you write a Dialog, immediately add `px-6` to the content wrapper.**

  ```tsx
  // ❌ BAD - content extends to dialog edges (THIS IS WRONG)
  <DialogContent>
      <DialogHeader>...</DialogHeader>
      <div className="space-y-4 py-2">        // ← MISSING px-6!
          <Input ... />
      </div>
      <DialogFooter>...</DialogFooter>
  </DialogContent>

  // ✅ GOOD - content wrapper has horizontal padding
  <DialogContent>
      <DialogHeader>...</DialogHeader>
      <div className="space-y-4 py-2 px-6">   // ← px-6 is REQUIRED
          <Input ... />
      </div>
      <DialogFooter>...</DialogFooter>
  </DialogContent>
  ```

### AI Provider Management System

This application serves as an AI provider management desktop app that provides unified access to multiple LLM providers:

- **Supported Providers**: OpenAI, Anthropic, Google Gemini, and custom OpenAI-compatible APIs
- **Provider Configuration**: Stored in SQLite database with CRUD operations via REST API
- **API Compatibility**: Exposes OpenAI-compatible endpoints for chat completions
- **Streaming Support**: Real-time streaming responses via Server-Sent Events
- **Multi-Provider Support**: Route requests to different AI providers based on model selection

### Backend Architecture

- **Express API Server**: `alma-server`, started (or attached to) by the native app, on port 23001
- **Database**: SQLite with Better-SQLite3 and Drizzle ORM
- **WebSocket Support**: For real-time chat thread synchronization
- **AI SDK Integration**: Uses Vercel AI SDK (@ai-sdk/\*) for provider integrations

### Database Schema

The application uses SQLite for local data persistence:

- **Provider Configurations**: API keys, base URLs, model settings per provider
- **Chat Threads**: Conversation sessions with metadata
- **Chat Messages**: Individual messages within threads
- **Database Location**: Local file in app data directory

### Database Migrations (IMPORTANT)

**When adding or modifying database schema fields, you MUST also add migration logic in `electron/database-sqlite.ts`.**

The project uses a lightweight migration pattern with try-catch `ALTER TABLE` statements. Example:

```typescript
// Migration: Add new_column to some_table
try {
    this.sqlite.exec('ALTER TABLE some_table ADD COLUMN new_column TEXT');
} catch {}
try {
    this.sqlite.exec('ALTER TABLE some_table ADD COLUMN another_column INTEGER NOT NULL DEFAULT 0');
} catch {}
```

**Why this is critical:**
- Users have existing databases with data they cannot lose
- Without migrations, the app will crash with "no such column" errors
- Schema changes in `database-schema.ts` alone are NOT enough - they only apply to new databases

**Location:** Add migrations in the `runMigrations()` method in `electron/database-sqlite.ts`, following the existing pattern.

### Windows, Title Bar, Tray

Owned by the native app (`desktop-native/main.go`, `internal/app`). The
Electron window chrome, preload bridges and IPC are retired.

### Build & Distribution

- `desktop-native/cmd/almapack` builds every platform's app (dmg/zip on macOS, NSIS installer/zip on Windows, AppImage/deb/rpm/zip on Linux) with `alma-server`, a Node runtime and the native modules inside, and writes Electron-compatible `latest*.yml` feeds
- Release builds run in `yetone/alma-releases` (see Releasing)

### API Endpoints & WebSocket Architecture

The Express API server (port 23001) provides the following key endpoints:

#### Provider Management

- `GET /api/providers` - Get all provider configurations
- `POST /api/providers` - Create new provider
- `PUT /api/providers/:id` - Update provider configuration
- `DELETE /api/providers/:id` - Delete provider
- `GET /api/providers/:id/models` - Get available models for provider
- `PUT /api/providers/:id/models` - Update enabled models for provider

#### Chat Thread Management

- `GET /api/threads` - Get all chat threads
- `GET /api/threads/:id` - Get specific thread with messages
- `POST /api/threads` - Create new chat thread
- `PUT /api/threads/:id` - Update thread metadata
- `DELETE /api/threads/:id` - Delete thread

#### Chat Messages

- `GET /api/threads/:threadId/messages` - Get messages for thread
- `POST /api/threads/:threadId/messages` - Add message to thread
- `DELETE /api/messages/:messageId` - Delete specific message

#### AI Chat Completions

- `POST /api/chat/completions` - OpenAI-compatible streaming/non-streaming chat completions
- `GET /api/models` - Get all available models across providers

#### Settings & Health

- `GET /api/settings` - Get application settings
- `PUT /api/settings` - Update settings (broadcasts via WebSocket)
- `POST /api/settings/reset` - Reset settings to defaults
- `GET /api/health` - API health check

#### WebSocket Endpoints

- `/ws/threads` - Real-time chat thread synchronization and streaming responses
- `/ws/settings` - Settings synchronization across windows
- `/ws/providers` - Provider configuration synchronization

### Key Technical Details

- **Database ORM**: Uses Drizzle ORM with Better-SQLite3 for type-safe database operations
- **Model Format**: Models are referenced as `providerId:modelId` format throughout the app
- **Streaming Architecture**: Uses Vercel AI SDK's streamText with UIMessage format for real-time chat
- **Generation Management**: Active generations tracked with AbortController for cancellation
- **Multi-Window Support**: The native app's windows (`desktop-native/internal/app`)
- **Internationalization**: Uses i18next with language detection, supports EN/JA/ZH locales
Use 'bd' for task tracking
