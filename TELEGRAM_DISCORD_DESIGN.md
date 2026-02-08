# Telegram & Discord Integration Design Document

## 1. Overview

This document describes how to integrate Telegram Bot and Discord as communication channels for Alma, allowing users to interact with the AI chat/coding agent from their phones.

### Goals
- Send messages to Alma via Telegram/Discord and receive AI responses
- Manage threads (create, list, switch) remotely
- See tool execution status (bash, file edits, etc.)
- Handle streaming responses on chat platforms
- Maintain parity with the desktop experience where practical

---

## 2. Architecture Overview

### Current Architecture

```
┌─────────────────────┐     WebSocket (ws/threads)     ┌──────────────────┐
│  React Frontend     │◄──────────────────────────────►│  Express Server   │
│  (Renderer Process) │     HTTP (REST API :23001)      │  (Electron Main)  │
└─────────────────────┘                                 ├──────────────────┤
                                                        │  SQLite (Drizzle) │
                                                        │  AI SDK streamText│
                                                        │  Tool System      │
                                                        │  MCP Clients      │
                                                        └──────────────────┘
```

### Proposed Architecture

```
┌─────────────────────┐
│  React Frontend     │◄─── WebSocket ──►┐
└─────────────────────┘                   │
                                          ▼
┌─────────────────────┐           ┌──────────────────┐
│  Telegram Bot       │◄── HTTP ─►│  Express Server   │
│  (Bot Adapter)      │           │  (Electron Main)  │
└─────────────────────┘           ├──────────────────┤
                                  │  SQLite / AI SDK  │
┌─────────────────────┐           │  Tools / MCP      │
│  Discord Bot        │◄── HTTP ─►│                    │
│  (Bot Adapter)      │           └──────────────────┘
└─────────────────────┘
```

Bot adapters run **inside the Electron main process** alongside the Express server. They connect to the existing REST API + WebSocket internally, so there's no need to expose the API externally.

### Why Inside Electron?

- Alma is a **local desktop app** — the API server runs on localhost:23001
- Tools (bash, file edit, etc.) operate on local files
- No need for cloud deployment; the bots connect outbound to Telegram/Discord APIs
- The user's machine must be running Alma for bots to work (this is expected)

---

## 3. Key Abstractions in Alma

### Thread Model
- **Table**: `chat_threads` — stores id, title, model, tools, workspaceId, isGenerating, metadata
- **CRUD**: REST endpoints `GET/POST/PUT/DELETE /api/threads`
- **Messages**: `chat_messages` table with `UIMessage` (from Vercel AI SDK) as JSON, supports message graph (parentId, slotId, depth)
- **Key file**: `electron/database-schema.ts`, `electron/database-sqlite.ts`

### Message Flow
1. Frontend sends WebSocket message `{ type: 'generate_response', data: { threadId, model, userMessage } }` to `ws/threads`
2. Server calls `generateChatResponse(threadId, model, userMessage, opts)`
3. User message saved to DB, broadcasted via `message_added`
4. `streamText()` called with AI SDK, messages streamed back
5. Stream deltas broadcasted via `message_delta`, `message_streaming`
6. On completion: `generation_completed` broadcasted, `isGenerating` set to false
7. On error: `generation_error` broadcasted, cleanup runs

### Streaming Architecture
- Uses Vercel AI SDK's `streamText()` with `readUIMessageStream`
- Active generations tracked in `Map<string, AbortController>` (`this.activeGenerations`)
- Stream events: text deltas, tool calls (with states: partial-call → call → result), reasoning
- Tool permission system: some tools require user approval before execution

### Tool System
- Built-in tools: bash, read, write, edit, glob, grep, web_search, web_fetch, task (subagent), etc.
- MCP tools: external tool servers
- Plugin tools: from plugin system
- Tools execute locally on the user's filesystem

---

## 4. Thread Mapping

### Telegram
| Alma Concept | Telegram Concept |
|---|---|
| Thread | Telegram chat session (tracked via chat_id + mapping table) |
| New thread | `/new` command or automatic on first message |
| Switch thread | `/thread <id>` or inline keyboard |
| List threads | `/threads` command |
| Active thread | Last-used thread per Telegram chat_id |

### Discord  
| Alma Concept | Discord Concept |
|---|---|
| Thread | Discord thread (in a designated channel) |
| New thread | `/new` slash command → creates Discord thread |
| Switch thread | Each Discord thread maps to one Alma thread |
| List threads | `/threads` slash command |

### Mapping Storage

Add a new table to track external channel ↔ Alma thread mappings:

```typescript
export const channelMappings = sqliteTable('channel_mappings', {
    id: text('id').primaryKey(),
    platform: text('platform', { enum: ['telegram', 'discord'] }).notNull(),
    externalChatId: text('external_chat_id').notNull(), // Telegram chat_id or Discord thread_id
    externalUserId: text('external_user_id').notNull(), // Telegram user_id or Discord user_id
    threadId: text('thread_id').notNull().references(() => chatThreads.id, { onDelete: 'cascade' }),
    isActive: integer('is_active', { mode: 'boolean' }).default(true), // Active thread for this chat
    createdAt: text('created_at').notNull(),
    updatedAt: text('updated_at').notNull(),
});
```

---

## 5. Message Flow: Telegram/Discord → Alma → Response

### Inbound (User → Alma)

```
1. User sends message in Telegram/Discord
2. Bot adapter receives update
3. Look up channel mapping → find (or create) Alma threadId
4. POST /api/threads/:threadId/messages  (save user message)
5. Connect to ws/threads, send { type: 'generate_response', data: { threadId, model, userMessage } }
6. Listen for WebSocket broadcasts for this threadId
```

### Outbound (Alma → User)

```
1. WebSocket receives message_delta / message_streaming events
2. Bot adapter accumulates text chunks
3. On batch interval (every 1-2 seconds) or on generation_completed:
   - Send/edit message in Telegram/Discord with accumulated text
4. On generation_error:
   - Send error message to user
5. On tool call events:
   - Send status updates (e.g., "🔧 Running bash: `npm test`...")
```

### Streaming Strategy

Chat platforms don't support true streaming. Options:

**Progressive Edit (Recommended for MVP)**:
- Send initial message with "⏳ Thinking..."
- Edit message every ~2 seconds with accumulated text
- Telegram: `editMessageText` (rate limit: ~30 edits/min per chat)
- Discord: `message.edit()` (rate limit: 5 edits/5 seconds)
- Final edit on `generation_completed`

**Chunked Messages (Fallback)**:
- For very long responses, split into multiple messages (Telegram 4096 char limit, Discord 2000 char limit)
- Send new message when approaching limit

### Tool Call Display

```
🔧 **bash** — Running: `npm test`
📄 **read** — Reading: src/index.ts
✏️ **write** — Writing: src/utils.ts (245 bytes)
🔍 **grep** — Searching for "TODO" in src/
✅ Tool completed (3 of 5)
```

### Tool Permission Handling

When a tool requires permission (e.g., destructive bash commands):

```
⚠️ **Permission Required**
Tool: bash
Command: `rm -rf node_modules`

[✅ Approve] [❌ Deny] [✅ Approve All]
```

- Use Telegram inline keyboards / Discord buttons
- Map button callbacks to permission decision API

---

## 6. Bot Adapter Architecture

### Base Adapter Interface

```typescript
// electron/channels/base-adapter.ts
interface ChannelAdapter {
    start(): Promise<void>;
    stop(): Promise<void>;
    isRunning(): boolean;
    
    // Internal: subscribe to Alma WebSocket events for a thread
    subscribeToThread(threadId: string): void;
    unsubscribeFromThread(threadId: string): void;
}
```

### Telegram Bot Adapter

```typescript
// electron/channels/telegram-adapter.ts
import TelegramBot from 'node-telegram-bot-api';

class TelegramAdapter implements ChannelAdapter {
    private bot: TelegramBot;
    private wsClient: WebSocket; // Internal WS connection to ws/threads
    
    // Commands:
    // /start — Welcome message + create first thread
    // /new [title] — Create new thread
    // /threads — List recent threads
    // /thread <id> — Switch to thread
    // /stop — Stop current generation
    // /model [model] — View/change model
    // /workspace [path] — View/change workspace
    
    async handleMessage(msg: TelegramBot.Message) {
        const chatId = msg.chat.id;
        const userId = msg.from.id;
        const text = msg.text;
        
        // 1. Find or create thread mapping
        // 2. Save user message
        // 3. Trigger generation via WebSocket
        // 4. Stream response back via progressive edits
    }
}
```

### Discord Bot Adapter

```typescript
// electron/channels/discord-adapter.ts
import { Client, GatewayIntentBits } from 'discord.js';

class DiscordAdapter implements ChannelAdapter {
    private client: Client;
    
    // Slash commands:
    // /alma new [title] — Create new thread (creates Discord thread too)
    // /alma threads — List threads
    // /alma stop — Stop generation
    // /alma model [model] — View/change model
    
    // In Discord threads: messages sent directly trigger Alma responses
}
```

---

## 7. Configuration

### Settings Schema Addition

Add to app settings:

```typescript
interface ChannelSettings {
    telegram?: {
        enabled: boolean;
        botToken: string;
        allowedUserIds: string[]; // Security: only allow specific Telegram users
        defaultModel?: string;
        defaultWorkspaceId?: string;
    };
    discord?: {
        enabled: boolean;
        botToken: string;
        applicationId: string;
        allowedUserIds: string[]; // Security: only allow specific Discord users
        guildId?: string; // Restrict to specific server
        channelId?: string; // Designated channel for Alma
        defaultModel?: string;
        defaultWorkspaceId?: string;
    };
}
```

### Settings UI

Add a "Channels" tab in Settings with:
- Toggle for Telegram/Discord
- Bot token input fields
- Allowed user IDs (security)
- Default model/workspace selection
- Connection status indicator

---

## 8. Files to Create/Modify

### New Files

| File | Purpose |
|---|---|
| `electron/channels/base-adapter.ts` | Base adapter interface and shared utilities |
| `electron/channels/telegram-adapter.ts` | Telegram bot implementation |
| `electron/channels/discord-adapter.ts` | Discord bot implementation |
| `electron/channels/channel-manager.ts` | Manages adapter lifecycle, starts/stops based on settings |
| `electron/channels/stream-accumulator.ts` | Accumulates streaming deltas, handles batched message edits |
| `electron/channels/message-formatter.ts` | Formats Alma responses for chat platforms (markdown conversion, truncation) |
| `src/components/settings/ChannelSettings.tsx` | Settings UI for Telegram/Discord configuration |

### Modified Files

| File | Change |
|---|---|
| `electron/database-schema.ts` | Add `channelMappings` table |
| `electron/database-sqlite.ts` | Add CRUD methods for channel mappings, migration |
| `electron/server.ts` | Initialize ChannelManager, add channel settings API endpoints |
| `electron/main.ts` | Start channel manager on app ready |
| `src/pages/settings.tsx` | Add Channels tab |

### Dependencies to Add

```json
{
    "node-telegram-bot-api": "^0.66.0",
    "discord.js": "^14.16.0"
}
```

---

## 9. Implementation Phases

### Phase 1: MVP — Telegram Only (1-2 weeks)

1. Add `channelMappings` table + migration
2. Implement `TelegramAdapter` with basic commands (`/start`, `/new`, `/threads`, `/stop`)
3. Message handling: receive text → create/find thread → generate → send response
4. Progressive message editing for streaming
5. Settings UI for Telegram bot token + allowed users
6. Basic tool status display (text-only)

**Deliverable**: Users can chat with Alma via Telegram, create/switch threads, see responses.

### Phase 2: Rich Interactions (1 week)

7. Tool permission inline keyboards (approve/deny)
8. File/image attachment support (send images to Alma, receive generated images)
9. Markdown formatting adaptation (Telegram MarkdownV2)
10. `/model` and `/workspace` commands
11. Thread title display and search

### Phase 3: Discord Integration (1-2 weeks)

12. Implement `DiscordAdapter` with slash commands
13. Discord thread ↔ Alma thread mapping
14. Discord-specific formatting (embeds for tool calls, code blocks)
15. Discord buttons for tool permissions
16. Settings UI for Discord

### Phase 4: Polish (1 week)

17. Error recovery (reconnection, failed message delivery retry)
18. Rate limiting handling (respect Telegram/Discord API limits)
19. Multi-user support (different users can have separate threads)
20. Notification preferences (control what updates get sent)
21. `/status` command (current thread info, generation status)

---

## 10. Security Considerations

1. **User allowlist**: Only specified Telegram/Discord user IDs can interact with the bot
2. **Bot tokens**: Stored encrypted in SQLite (use Electron's `safeStorage`)
3. **Local execution**: All tool execution happens on the user's local machine — the user is implicitly trusting themselves
4. **No external API exposure**: The Express server stays on localhost; bots connect outbound only
5. **Tool permissions**: Same permission system as desktop UI applies to bot interactions

---

## 11. Known Issues: "Generating" Hang Bug Investigation

### Summary

The UI can get stuck showing "Generating..." when the `isGenerating` flag on a thread is never reset to `false`. Based on code analysis, here are potential causes:

### Finding 1: Race in Stream Processing

**File**: `electron/server.ts` (around line 10150-10970)

The main streaming loop processes events from `readUIMessageStream()`. If the stream hangs (e.g., network timeout with no error), the `for await` loop never exits:

```typescript
// ~line 10330 (conceptual)
for await (const part of messageStream) {
    // process parts...
}
// cleanup happens AFTER loop exits
```

**Issue**: If the underlying HTTP connection to the AI provider drops silently (no error event, no close event), the `for await` loop blocks indefinitely. The `AbortController` exists but nothing triggers it on timeout.

**Fix**: Add a **generation timeout** that auto-aborts after a configurable period (e.g., 5 minutes of no stream activity):

```typescript
let lastActivityTimestamp = Date.now();
const STREAM_TIMEOUT_MS = 5 * 60 * 1000; // 5 minutes

const timeoutChecker = setInterval(() => {
    if (Date.now() - lastActivityTimestamp > STREAM_TIMEOUT_MS) {
        console.error(`[Timeout] Stream inactive for ${STREAM_TIMEOUT_MS}ms, aborting`);
        abortController.abort();
        clearInterval(timeoutChecker);
    }
}, 30000); // Check every 30 seconds

try {
    for await (const part of messageStream) {
        lastActivityTimestamp = Date.now();
        // ... process part
    }
} finally {
    clearInterval(timeoutChecker);
}
```

### Finding 2: Error in Post-Stream Processing

**File**: `electron/server.ts` (around line 10700-10960)

After the stream completes, there's extensive post-processing: memory extraction, suggestion generation, title generation. If any of these throws an unhandled error between the stream loop ending and the `isGenerating = false` cleanup, the thread stays stuck.

Looking at the code structure:
```typescript
// After stream loop (approx line 10700+)
// ... save final message
// ... extract memories (async, but .catch'd)
// ... generate suggestions (async, but .catch'd)
// ... set isGenerating = false (~line 10965)
```

Most async operations are `.catch()`'d, but synchronous errors in between (e.g., `databaseService.updateMessageContent` throwing) could skip the cleanup. The outer `try/catch` should catch these, but if an error is thrown that matches the `LLM_EMPTY_STREAM` or `TOKEN_LIMIT_ERROR` re-throw conditions, it could propagate without cleanup.

### Finding 3: `attemptCompletion` Retry Loop

**File**: `electron/server.ts` (around line 9884)

The code has a retry loop (`attemptCompletionRetryLoop`) for the `attempt_completion` tool. If this loop gets stuck (e.g., tool keeps returning retry signals), the generation never completes.

```typescript
// ~line 9884
// Wrap streamText and stream processing in a loop to support retrying
```

**Risk**: If `attempt_completion` tool malfunctions, the retry loop could run indefinitely.

### Finding 4: Subagent Accumulator Leak

If a subagent (Task tool) starts but its `subagent_message_completed` event is never received, the accumulator stays in `this.subagentAccumulators` and the parent generation may wait indefinitely for the subagent to complete.

### Finding 5: Tool Permission Deadlock

If a tool requires permission and the user never responds (e.g., they closed the app), the generation hangs waiting for the permission decision. The `AbortController` can cancel it, but nothing auto-triggers abort on permission timeout.

### Recommendations

1. **Add stream inactivity timeout** (Finding 1) — highest impact
2. **Add generation max duration timeout** — safety net: abort any generation running > 30 minutes
3. **Add permission request timeout** — auto-deny after configurable period (e.g., 5 minutes)
4. **Startup cleanup** — on app start, reset all threads with `isGenerating = true` to `false` (stale state from crashes)
5. **Add health check** — periodic check for generations that have been running too long

---

## 12. Platform-Specific Formatting Notes

### Telegram
- Supports MarkdownV2 (must escape special chars: `_*[]()~>#+\-=|{}.!`)
- Max message length: 4096 characters
- Inline keyboards for buttons
- Supports code blocks with language highlighting
- File/photo/document sending

### Discord
- Supports standard Markdown
- Max message length: 2000 characters
- Rich embeds for structured data
- Buttons and select menus (Components API)
- Thread creation API
- Supports code blocks with language highlighting
- File attachment up to 25MB (100MB with Nitro)

### Shared Formatter

```typescript
// electron/channels/message-formatter.ts
function formatForTelegram(almaMessage: string): string {
    // Convert standard markdown to Telegram MarkdownV2
    // Escape special characters
    // Split into chunks if > 4096 chars
}

function formatForDiscord(almaMessage: string): string {
    // Standard markdown mostly works
    // Split into chunks if > 2000 chars
    // Convert tool calls to embeds
}
```
