/**
 * References ("双链") — the shared core.
 *
 * Any object in Alma can be addressed by an `alma://<kind>/<id>` URI and
 * mentioned inline in a message as `@[label](alma://kind/id)`. This module is
 * the single source of truth for the URI grammar, the inline token syntax and
 * the kind registry. It is pure (no IO, no React, no Node) so both the main
 * process (resolver, context builder, CLI API) and the renderer (picker,
 * chips, overlay badges) import the same rules.
 *
 * Design notes:
 * - A reference is a *pointer*, never inlined content. The model receives a
 *   short card per referenced object in the system prompt and pulls the full
 *   payload on demand via `alma ref resolve <uri>` (skill-first).
 * - Messages are addressed by `slotId`, not row id: edit/retry create a new
 *   row in the same slot, so `(threadId, slotId)` survives branching and
 *   resolves to whichever version is on the active path.
 * - The `thread` namespace is shared with the pre-existing deep-link scheme
 *   (`alma://thread/<id>[/message/<id>]`) so old links keep working.
 */

export type ReferenceKind =
    | 'date'
    | 'thread'
    | 'message'
    | 'snippet'
    | 'file'
    | 'project'
    | 'host'
    | 'skill'
    | 'agent'
    | 'mission'
    | 'plan'
    | 'prompt'
    | 'mcp'
    | 'model'
    | 'memory'
    | 'artifact'
    | 'tool'
    | 'task'
    | 'provider'
    | 'cron'
    | 'module'
    | 'mail'
    | 'rearview'
    | 'crystal'
    | 'bundle'
    | 'scratch';

export const REFERENCE_KINDS: readonly ReferenceKind[] = [
    'date',
    'thread',
    'message',
    'snippet',
    'file',
    'project',
    'host',
    'skill',
    'agent',
    'mission',
    'plan',
    'prompt',
    'mcp',
    'model',
    'memory',
    'artifact',
    'tool',
    'task',
    'provider',
    'cron',
    'module',
    'mail',
    'rearview',
    'crystal',
    'bundle',
    'scratch',
];

export interface ReferenceKindMeta {
    /** English singular label; the renderer overrides via i18n. */
    label: string;
    /** Group ordering in the picker (lower first). */
    order: number;
    /** `@<prefix>:` filters the picker to this kind, e.g. `@skill:brow`. */
    prefixes: string[];
    /** One line telling the model what holding this reference lets it do. */
    modelHint: string;
    /** Search scope: 'thread' (current chat), 'project' (current workspace), 'global'. */
    scope: 'thread' | 'project' | 'global';
}

export const REFERENCE_KIND_META: Record<ReferenceKind, ReferenceKindMeta> = {
    date: {
        label: 'Date',
        order: 5,
        prefixes: ['date', '日期', '时间'],
        scope: 'global',
        modelHint:
            'An absolute date/range in a stated timezone. Resolve supplies source lookups; message dates are not event/due/completion dates. Scheduling requires an explicit request.',
    },
    file: {
        label: 'File',
        order: 10,
        prefixes: ['file', 'f', 'path', '文件', 'ファイル'],
        modelHint: 'A file or directory in a workspace. Resolve gives the absolute path (and host) — read/edit it with your file tools.',
        scope: 'project',
    },
    project: {
        label: 'Project',
        order: 20,
        prefixes: ['project', 'proj', 'workspace', 'ws', '项目', '工作区', 'プロジェクト'],
        modelHint: 'A workspace/project folder (local or on an SSH host). Resolve gives its path, host and recent threads.',
        scope: 'global',
    },
    host: {
        label: 'Host',
        order: 30,
        prefixes: ['host', 'vps', 'server', 'ssh', 'env', '主机', '服务器', 'ホスト'],
        modelHint:
            'A machine: `local` or a registered SSH host. Resolve gives the ssh target; run commands there with `ssh <target> <cmd>` or by switching the workspace to a project on that host.',
        scope: 'global',
    },
    agent: {
        label: 'Subagent',
        order: 40,
        prefixes: [
            'agent',
            'subagent',
            'sub',
            'a',
            '子代理',
            '子智能体',
            '子agent',
            '智能体',
            'サブエージェント',
            'エージェント',
            'субагент',
            'агент',
        ],
        modelHint:
            'A subagent (managed specialist profile, built-in subagent type, or custom agent definition). Delegate to it with the Task tool using the parameter shown on the card (`agent_id` or `subagent_type`).',
        scope: 'global',
    },
    skill: {
        label: 'Skill',
        order: 50,
        prefixes: ['skill', 's', '技能', 'スキル'],
        modelHint: 'An installed skill. Load it with the Skill tool (by name) before following its instructions.',
        scope: 'global',
    },
    prompt: {
        label: 'Prompt',
        order: 60,
        prefixes: ['prompt', 'rule', 'p', '提示词', '提示', 'プロンプト'],
        modelHint: 'A saved prompt / rule text. Resolve returns the full text — treat it as instructions to follow.',
        scope: 'global',
    },
    thread: {
        label: 'Thread',
        order: 70,
        prefixes: ['thread', 'chat', 't', '会话', '线程', '对话', 'スレッド'],
        modelHint: 'Another conversation. Resolve gives its title and a digest; `alma ref resolve <uri> --full` returns the transcript.',
        scope: 'global',
    },
    message: {
        label: 'Message',
        order: 80,
        prefixes: ['message', 'msg', 'm', '消息', 'メッセージ'],
        modelHint: 'A single message (addressed by slot, so it follows edits). Resolve returns its text.',
        scope: 'thread',
    },
    snippet: {
        label: 'Snippet',
        order: 90,
        prefixes: ['snippet', 'quote', 'sel', '片段', '引用', 'スニペット'],
        modelHint: 'A text selection captured from a message. Resolve returns the exact quoted text plus its source.',
        scope: 'thread',
    },
    mission: {
        label: 'Mission',
        order: 100,
        prefixes: ['mission', '任务', 'ミッション'],
        modelHint: 'An agent-crew mission. Resolve gives objective, status, sprints and runs.',
        scope: 'thread',
    },
    plan: {
        label: 'Plan',
        order: 110,
        prefixes: ['plan', '计划', 'プラン'],
        modelHint: 'A Plan Weave plan, task or block in a workspace. Drive it with `alma plan …` from that workspace.',
        scope: 'project',
    },
    mcp: {
        label: 'MCP Server',
        order: 120,
        prefixes: ['mcp', 'MCP 服务', 'MCP服务', 'MCP サーバー', 'MCPサーバー'],
        modelHint: 'An MCP server. Resolve lists its tools; call them through the normal tool surface.',
        scope: 'global',
    },
    model: {
        label: 'Model',
        order: 130,
        prefixes: ['model', 'llm', '模型', 'モデル'],
        modelHint: 'A provider:model id. Use it for Task `model` or when the user asks to run something with this model.',
        scope: 'global',
    },
    memory: {
        label: 'Memory',
        order: 140,
        prefixes: ['memory', 'mem', '记忆', 'メモリ'],
        modelHint:
            "A semantic memory card in Alma's memory store (created by `alma memory add` or auto-extraction) — NOT a Markdown file under a memory/ directory; those are plain files (@file). Resolve returns its content.",
        scope: 'global',
    },
    artifact: {
        label: 'Artifact',
        order: 85,
        prefixes: ['artifact', 'art', '制品', 'アーティファクト'],
        modelHint: 'A generated artifact (code/html/react/mermaid/svg/script) inside a message. Resolve returns its title, type and content.',
        scope: 'thread',
    },
    tool: {
        label: 'Tool Call',
        order: 86,
        prefixes: ['tool', 'call', '工具', '工具调用', 'ツール', 'ツール呼び出し'],
        modelHint:
            'One tool call made in a conversation. Resolve returns the tool name, input and result — use it to refer back to "what that search/command found".',
        scope: 'thread',
    },
    task: {
        label: 'Task',
        order: 45,
        prefixes: ['task', 'run', '子任务', 'タスク', 'задача'],
        modelHint: 'A specific subagent run. Resolve gives its agent, status and output summary; resume/inspect via the Task tooling.',
        scope: 'global',
    },
    provider: {
        label: 'Provider',
        order: 132,
        prefixes: ['provider', '服务商', 'プロバイダー'],
        modelHint: 'An AI provider configuration. Resolve lists its enabled models.',
        scope: 'global',
    },
    cron: {
        label: 'Scheduled Task',
        order: 145,
        prefixes: ['cron', 'schedule', 'routine', '定时任务', '定时', '予約タスク'],
        modelHint: 'A scheduled/cron job. Resolve gives its schedule, what it runs and last-run status; manage with `alma cron …`.',
        scope: 'global',
    },
    module: {
        label: 'Module',
        order: 150,
        prefixes: ['module', 'mod', 'settings', '模块', 'モジュール'],
        modelHint:
            "An Alma capability module — the COLLECTION of one kind of object plus its management verbs (e.g. @Themes can switch/randomize, @Remote Hosts can test all). Resolve gives the module's CLI cheatsheet; a specific object of that kind is its own @.",
        scope: 'global',
    },
    mail: {
        label: 'Email',
        order: 155,
        prefixes: ['mail', 'email', '邮件', 'メール'],
        modelHint:
            'An ingested email (inbox item / 原料仓). Resolve gives headers, body and attachment file paths. Draft a reply/forward with `alma mail draft <id> …`; the USER confirms sending — never send yourself.',
        scope: 'global',
    },
    rearview: {
        label: 'Rearview',
        order: 160,
        prefixes: ['rearview', 'rv', '倒后镜', 'リアビュー'],
        modelHint:
            'A 倒后镜 trail line — the system waypoints one run passed through (closed vocabulary; ✓ receipt, ! explicit failure, ? no reliable receipt — never coerce ? into either). Resolve gives the line and a pointer back to its thread; explore with `alma rearview show|stats|diff|filter|freeze`. Never decide to share/upload it for the user.',
        scope: 'global',
    },
    bundle: {
        label: 'Record Bundle',
        order: 164,
        prefixes: ['bundle', 'bun', '记录束', '束', '記録バンドル'],
        modelHint:
            'A 记录束 — a user-picked set of conversation turn cards, stored as POINTERS only (never copies). Lightweight by design: it exists so several turns can be referenced at once, or handed to a 结晶 as formation material, without minting a top-level object per pick. Resolve gives the turn anchors and their previews.',
        scope: 'global',
    },
    crystal: {
        label: 'Crystal',
        order: 165,
        prefixes: ['crystal', 'cry', '结晶', '晶', '結晶'],
        modelHint:
            'A 结晶 (crystallization) object — something the user kept naming (nucleus) or chose to observe (seed), condensing toward a formal @-object. Candidates can be referenced and fed materials but NEVER executed; only the user can approve crystallization, and a formal crystal still resolves to content only (promotion to Skill/rule is a separate, higher gate).',
        scope: 'global',
    },
    scratch: {
        label: 'Temporary reference',
        order: 8,
        prefixes: ['scratch', 'ref', '参考', '临时', '临时参考', '一時参照'],
        modelHint:
            'A temporary reference the user gathered for the discussion at hand (a text passage, a file, an image, a web page or a media file). It lives 30 minutes from capture: resolve gives its content/path while it lives, and for as long as a sent message quotes it; an expired one that was never sent has no content left — say so and ask the user to add it again or keep it. If one is worth keeping, SUGGEST the user keep it (升级为 @, which turns it into a snippet/file); you cannot promote it yourself.',
        scope: 'global',
    },
};

export const REFERENCE_SCHEME = 'alma://';

export interface ReferenceUri {
    kind: ReferenceKind;
    /** Kind-scoped identity, already decoded. Composite ids join segments with '/'. */
    id: string;
    /** Decoded path segments after the kind host. */
    segments: string[];
    /** Canonical serialised form. */
    uri: string;
}

const MAX_URI_LENGTH = 4096;

function encodeSegment(segment: string): string {
    // Keep URIs readable for humans and models: only escape what would break
    // the grammar (whitespace, brackets, parens, percent, hash, question mark).
    // encodeURIComponent leaves ()!'* alone; parens would terminate the
    // `@[label](uri)` token early, so escape them explicitly.
    return encodeURIComponent(segment).replace(/[()!'*]/g, c => `%${c.charCodeAt(0).toString(16).toUpperCase()}`);
}

function decodeSegment(segment: string): string {
    try {
        return decodeURIComponent(segment);
    } catch {
        return segment;
    }
}

/** Build a canonical reference URI from a kind and raw (unencoded) segments. */
export function formatReferenceUri(kind: ReferenceKind, ...segments: string[]): string {
    const parts = segments.filter(s => s !== undefined && s !== null && s !== '').map(encodeSegment);
    return `${REFERENCE_SCHEME}${kind}/${parts.join('/')}`;
}

export function isReferenceUri(value: string | null | undefined): boolean {
    return typeof value === 'string' && value.toLowerCase().startsWith(REFERENCE_SCHEME);
}

/**
 * Parse an `alma://` URI into a reference. Returns null for the non-reference
 * deep-link namespaces (`compose`, `settings`, `thread/new`) and for anything
 * malformed, so callers can fall through to the legacy deep-link parser.
 */
export function parseReferenceUri(raw: string | null | undefined): ReferenceUri | null {
    if (!raw || typeof raw !== 'string' || raw.length > MAX_URI_LENGTH) return null;
    const trimmed = raw.trim();
    if (!isReferenceUri(trimmed)) return null;

    // Manual split instead of `new URL()` — non-special schemes lower-case the
    // host in some engines and reject characters we want to tolerate.
    const rest = trimmed.slice(REFERENCE_SCHEME.length);
    const hashIdx = rest.indexOf('#');
    const queryIdx = rest.indexOf('?');
    const cut = Math.min(hashIdx === -1 ? rest.length : hashIdx, queryIdx === -1 ? rest.length : queryIdx);
    const pathOnly = rest.slice(0, cut);
    const rawSegments = pathOnly.split('/');
    const host = (rawSegments.shift() || '').toLowerCase();
    const segments = rawSegments.filter(Boolean).map(decodeSegment);

    if (!(REFERENCE_KINDS as readonly string[]).includes(host)) return null;
    const kind = host as ReferenceKind;

    switch (kind) {
        case 'thread': {
            if (segments.length === 0 || segments[0] === 'new') return null;
            if (segments.length >= 3 && segments[1] === 'message') {
                const threadId = segments[0];
                const slotId = segments[2];
                return {
                    kind: 'message',
                    id: `${threadId}/${slotId}`,
                    segments: [threadId, slotId],
                    uri: formatReferenceUri('thread', threadId, 'message', slotId),
                };
            }
            return { kind: 'thread', id: segments[0], segments: [segments[0]], uri: formatReferenceUri('thread', segments[0]) };
        }
        case 'message': {
            // Alias form: alma://message/<threadId>/<slotId>
            if (segments.length < 2) return null;
            const [threadId, slotId] = segments;
            return {
                kind: 'message',
                id: `${threadId}/${slotId}`,
                segments: [threadId, slotId],
                uri: formatReferenceUri('thread', threadId, 'message', slotId),
            };
        }
        case 'file': {
            if (segments.length < 1) return null;
            const workspaceId = segments[0];
            const relPath = segments.slice(1).join('/');
            return {
                kind,
                id: relPath ? `${workspaceId}/${relPath}` : workspaceId,
                segments: [workspaceId, ...segments.slice(1)],
                uri: formatReferenceUri('file', workspaceId, ...segments.slice(1)),
            };
        }
        case 'model': {
            if (segments.length < 2) return null;
            const providerId = segments[0];
            const modelId = segments.slice(1).join('/');
            return {
                kind,
                id: `${providerId}:${modelId}`,
                segments: [providerId, ...segments.slice(1)],
                uri: formatReferenceUri('model', providerId, ...segments.slice(1)),
            };
        }
        case 'plan': {
            if (segments.length < 1) return null;
            return { kind, id: segments.join('/'), segments, uri: formatReferenceUri('plan', ...segments) };
        }
        case 'artifact': {
            // alma://artifact/<threadId>/<messageId>/<artifactId>
            if (segments.length < 3) return null;
            return { kind, id: segments.join('/'), segments, uri: formatReferenceUri('artifact', ...segments) };
        }
        case 'tool': {
            // alma://tool/<threadId>/<toolCallId>
            if (segments.length < 2) return null;
            return { kind, id: segments.join('/'), segments, uri: formatReferenceUri('tool', ...segments) };
        }
        case 'mcp': {
            // alma://mcp/<serverId>[/<toolName>]
            if (segments.length < 1) return null;
            return { kind, id: segments.join('/'), segments, uri: formatReferenceUri('mcp', ...segments) };
        }
        default: {
            if (segments.length !== 1 || !segments[0]) return null;
            return { kind, id: segments[0], segments: [segments[0]], uri: formatReferenceUri(kind, segments[0]) };
        }
    }
}

/** File URIs take the relative path as one string; each component becomes a segment. */
export function formatFileUri(workspaceId: string, relPath: string): string {
    const parts = (relPath || '').split('/').filter(Boolean);
    return formatReferenceUri('file', workspaceId, ...parts);
}

/** Message URIs live under the shared `thread` namespace. */
export function formatMessageUri(threadId: string, slotId: string): string {
    return formatReferenceUri('thread', threadId, 'message', slotId);
}

/** Model URIs: provider + model id (which may itself contain '/'). */
export function formatModelUri(providerId: string, modelId: string): string {
    return formatReferenceUri('model', providerId, ...modelId.split('/'));
}

/** Artifact URIs: thread + message + the artifact's stable id. */
export function formatArtifactUri(threadId: string, messageId: string, artifactId: string): string {
    return formatReferenceUri('artifact', threadId, messageId, artifactId);
}

/** Tool-call URIs: thread + the tool call id. */
export function formatToolUri(threadId: string, toolCallId: string): string {
    return formatReferenceUri('tool', threadId, toolCallId);
}

/** MCP tool URIs: server + tool name. */
export function formatMcpToolUri(serverId: string, toolName: string): string {
    return formatReferenceUri('mcp', serverId, toolName);
}

/** Split a message-kind id back into its parts. */
export function splitMessageId(id: string): { threadId: string; slotId: string } | null {
    const idx = id.indexOf('/');
    if (idx <= 0) return null;
    return { threadId: id.slice(0, idx), slotId: id.slice(idx + 1) };
}

/** Split a file-kind id into workspace + relative path. */
export function splitFileId(id: string): { workspaceId: string; path: string } {
    const idx = id.indexOf('/');
    if (idx === -1) return { workspaceId: id, path: '' };
    return { workspaceId: id.slice(0, idx), path: id.slice(idx + 1) };
}

/** Split a model-kind id (`provider:model`). */
export function splitModelId(id: string): { providerId: string; modelId: string } | null {
    const idx = id.indexOf(':');
    if (idx <= 0) return null;
    return { providerId: id.slice(0, idx), modelId: id.slice(idx + 1) };
}

// ---------------------------------------------------------------------------
// Inline token syntax: `@[label](alma://kind/id)`
// ---------------------------------------------------------------------------

export const MAX_REFERENCE_LABEL_LENGTH = 80;

/** Temporary references live this long from capture (Been: "只保留 30 分钟"). */
export const SCRATCH_REFERENCE_TTL_MS = 30 * 60 * 1000;
/** The one reminder fires this long before a temporary reference expires. */
export const SCRATCH_REFERENCE_REMIND_BEFORE_MS = 3 * 60 * 1000;
/** A message may carry at most this many temporary references. */
export const SCRATCH_REFERENCE_LIMIT = 5;

export type ScratchReferenceKind = 'text' | 'file' | 'image' | 'web' | 'media';

export interface ScratchReferencePayload {
    /** text / web: the captured text (web: the page's visible text, or the selection). */
    text?: string;
    /** web / image / media: where it came from. */
    url?: string;
    /** web: the page title. */
    title?: string;
    /** file: the permanent file object this points at. */
    fileUri?: string;
    /** image / media: the stored copy (server-side absolute path), if one was made. */
    path?: string;
    /** image / media: original file name or MIME hint. */
    filename?: string;
    mediaType?: string;
}

export interface ScratchReference {
    id: string;
    uri: string;
    kind: ScratchReferenceKind;
    label: string;
    payload: ScratchReferencePayload;
    threadId: string | null;
    workspaceId: string | null;
    createdAt: string;
    /** Null once kept (promoted image/media stay as permanent scratch objects). */
    expiresAt: string | null;
    expiredAt: string | null;
    promotedUri: string | null;
    /** Set when a sent message @-mentions it: content is kept past expiry. */
    citedAt?: string | null;
}

export interface InlineReference {
    label: string;
    uri: string;
    ref: ReferenceUri;
    /** Offset of the leading '@' in the source text. */
    start: number;
    /** Offset just past the closing ')'. */
    end: number;
}

/** One materialised inline token. Anchored regex used by the scanner. */
const INLINE_TOKEN_RE = /^@\[([^\]\n]{1,200})\]\((alma:\/\/[^\s()]+)\)/;

/**
 * Try to read a materialised `@[label](uri)` token starting exactly at
 * `text[index]`. Returns null when the text there is not a token.
 */
export function matchInlineReferenceAt(text: string, index: number): InlineReference | null {
    if (text.charCodeAt(index) !== 64 /* @ */) return null;
    const m = INLINE_TOKEN_RE.exec(text.slice(index, index + 4400));
    if (!m) return null;
    const ref = parseReferenceUri(m[2]);
    if (!ref) return null;
    return { label: m[1], uri: m[2], ref, start: index, end: index + m[0].length };
}

/** Extract every inline reference token in document order. */
export function extractInlineReferences(text: string | null | undefined): InlineReference[] {
    if (!text) return [];
    const out: InlineReference[] = [];
    let i = 0;
    while (i < text.length) {
        const at = text.indexOf('@', i);
        if (at === -1) break;
        const token = matchInlineReferenceAt(text, at);
        if (token) {
            out.push(token);
            i = token.end;
        } else {
            i = at + 1;
        }
    }
    return out;
}

/** Unique canonical URIs referenced in a text, in first-seen order. */
export function extractReferenceUris(text: string | null | undefined): string[] {
    const seen = new Set<string>();
    for (const t of extractInlineReferences(text)) {
        seen.add(t.ref.uri);
    }
    return Array.from(seen);
}

/** Render a token for a label+uri pair, sanitising the label. */
export function formatInlineReference(label: string, uri: string): string {
    return `@[${sanitizeReferenceLabel(label)}](${uri})`;
}

/** Collapse a materialised text back to plain `@label` mentions (for display / search). */
export function stripInlineReferences(text: string, render: (t: InlineReference) => string = t => `@${t.label}`): string {
    const tokens = extractInlineReferences(text);
    if (tokens.length === 0) return text;
    let out = '';
    let cursor = 0;
    for (const t of tokens) {
        out += text.slice(cursor, t.start) + render(t);
        cursor = t.end;
    }
    return out + text.slice(cursor);
}

/** Make an arbitrary title safe to live inside `@[…]`. */
export function sanitizeReferenceLabel(input: string | null | undefined): string {
    const cleaned = (input || '')
        .replace(/[[\]()]/g, ' ')
        .replace(/[\r\n\t]+/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();
    if (!cleaned) return 'untitled';
    return cleaned.length > MAX_REFERENCE_LABEL_LENGTH ? cleaned.slice(0, MAX_REFERENCE_LABEL_LENGTH - 1).trimEnd() + '…' : cleaned;
}

// ---------------------------------------------------------------------------
// Composer drafts: `@label` shorthand backed by a token table
// ---------------------------------------------------------------------------

/**
 * While the user is typing, the textarea holds the short `@label` form (the
 * overlay paints it as a badge) and the composer keeps a side table mapping
 * labels to URIs. On submit the draft is materialised to `@[label](uri)`.
 */
export interface ComposerReferenceToken {
    label: string;
    uri: string;
    kind: ReferenceKind;
}

export type DraftSegment = { type: 'text'; text: string } | { type: 'token'; token: ComposerReferenceToken; text: string; start: number; end: number };

/**
 * Segment a draft into plain text and `@label` token runs. Longest labels win
 * so `@Alma Project` is not eaten by `@Alma`. Already-materialised tokens are
 * recognised as well (draft restored from a persisted message, pasted text).
 */
export function segmentDraft(text: string, tokens: readonly ComposerReferenceToken[]): DraftSegment[] {
    const segments: DraftSegment[] = [];
    if (!text) return segments;
    const byLength = [...tokens].filter(t => t.label).sort((a, b) => b.label.length - a.label.length);
    let textStart = 0;
    let i = 0;
    const flushText = (until: number) => {
        if (until > textStart) segments.push({ type: 'text', text: text.slice(textStart, until) });
    };
    while (i < text.length) {
        if (text.charCodeAt(i) !== 64 /* @ */) {
            i++;
            continue;
        }
        const materialised = matchInlineReferenceAt(text, i);
        if (materialised) {
            flushText(i);
            segments.push({
                type: 'token',
                token: { label: materialised.label, uri: materialised.ref.uri, kind: materialised.ref.kind },
                text: text.slice(i, materialised.end),
                start: i,
                end: materialised.end,
            });
            i = materialised.end;
            textStart = i;
            continue;
        }
        let matched: ComposerReferenceToken | null = null;
        for (const t of byLength) {
            if (text.startsWith(t.label, i + 1)) {
                matched = t;
                break;
            }
        }
        if (matched) {
            flushText(i);
            const end = i + 1 + matched.label.length;
            segments.push({ type: 'token', token: matched, text: text.slice(i, end), start: i, end });
            i = end;
            textStart = i;
            continue;
        }
        i++;
    }
    flushText(text.length);
    return segments;
}

/** Turn a draft into the wire form: every `@label` becomes `@[label](uri)`. */
export function materializeDraft(text: string, tokens: readonly ComposerReferenceToken[]): string {
    if (!text || tokens.length === 0) return text;
    return segmentDraft(text, tokens)
        .map(seg => (seg.type === 'token' ? formatInlineReference(seg.token.label, seg.token.uri) : seg.text))
        .join('');
}

/** The subset of tokens actually present in the draft text. */
export function tokensInDraft(text: string, tokens: readonly ComposerReferenceToken[]): ComposerReferenceToken[] {
    const present = new Map<string, ComposerReferenceToken>();
    for (const seg of segmentDraft(text, tokens)) {
        if (seg.type === 'token') present.set(seg.token.uri, seg.token);
    }
    return Array.from(present.values());
}

/**
 * Pick a label for a new token that does not collide with an existing token
 * pointing somewhere else. Same-URI re-insertions reuse the existing label.
 */
export function allocateTokenLabel(desired: string, uri: string, existing: readonly ComposerReferenceToken[]): string {
    const base = sanitizeReferenceLabel(desired);
    const same = existing.find(t => t.uri === uri);
    if (same) return same.label;
    const taken = new Set(existing.filter(t => t.uri !== uri).map(t => t.label));
    if (!taken.has(base)) return base;
    for (let n = 2; n < 100; n++) {
        const candidate = `${base} ${n}`;
        if (!taken.has(candidate)) return candidate;
    }
    return `${base} ${uri.slice(-6)}`;
}

/**
 * Rebuild the token table from a materialised text (e.g. restoring a draft
 * after reload) and return the short-form text plus its tokens.
 */
export function dematerializeDraft(text: string): { text: string; tokens: ComposerReferenceToken[] } {
    const tokens: ComposerReferenceToken[] = [];
    const short = stripInlineReferences(text, t => {
        const label = allocateTokenLabel(t.label, t.ref.uri, tokens);
        if (!tokens.some(x => x.uri === t.ref.uri)) tokens.push({ label, uri: t.ref.uri, kind: t.ref.kind });
        return `@${label}`;
    });
    return { text: short, tokens };
}

// ---------------------------------------------------------------------------
// Picker query parsing: `@skill:brow` → kind filter + query
// ---------------------------------------------------------------------------

const PREFIX_TO_KIND: Map<string, ReferenceKind> = (() => {
    const map = new Map<string, ReferenceKind>();
    for (const kind of REFERENCE_KINDS) {
        for (const p of REFERENCE_KIND_META[kind].prefixes) map.set(normalizeKindAlias(p), kind);
        map.set(kind, kind);
    }
    return map;
})();

/**
 * `<prefix>:<query>` at the start of a picker query. The prefix may be any
 * alias in the kind registry — English, 中文 or 日本語 (the picker shows the
 * kind list in the UI language, so `@片段:` must work as well as
 * `@snippet:`) — and the colon may be the full-width `：` a CJK keyboard
 * produces. Aliases are matched case- and space-insensitively. Returns
 * `(prefix, rest)` when `raw` starts with `<something>:`, else null.
 */
export function splitPickerPrefix(raw: string): { prefix: string; rest: string } | null {
    const i = raw.search(/[:：]/);
    if (i <= 0 || i > 24) return null;
    // Inner spaces are allowed so 「MCP 服务:」 works; callers decide what an
    // unknown spaced prefix means (the picker treats it as plain text).
    const prefix = raw.slice(0, i).trim();
    if (!prefix) return null;
    return { prefix, rest: raw.slice(i + 1) };
}

export function normalizeKindAlias(alias: string): string {
    return alias.toLowerCase().replace(/\s+/g, '');
}

export function parsePickerQuery(raw: string): { kind: ReferenceKind | null; query: string } {
    const split = splitPickerPrefix(raw);
    if (split) {
        const kind = PREFIX_TO_KIND.get(normalizeKindAlias(split.prefix));
        if (kind) return { kind, query: split.rest };
    }
    return { kind: null, query: raw };
}

export function kindForPrefix(prefix: string): ReferenceKind | null {
    return PREFIX_TO_KIND.get(normalizeKindAlias(prefix)) ?? null;
}

// ---------------------------------------------------------------------------
// Resolver contracts shared by server + renderer
// ---------------------------------------------------------------------------

/** A search hit shown in the picker. */
export interface ReferenceCandidate {
    uri: string;
    kind: ReferenceKind;
    id: string;
    title: string;
    subtitle?: string;
    /** Higher wins within a kind; the server already sorts. */
    score?: number;
    /** Optional kind-specific extras for the picker row (e.g. file path, host name). */
    meta?: Record<string, string | number | boolean | null | undefined>;
}

/**
 * A user-facing action on a resolved object that routes to a specific Alma
 * workbench surface. `actions` (below) are model-facing CLI hints; these are
 * rendered as buttons on the object's `@` page: @ answers "which object",
 * the button answers "what to do with it", and the surface field answers
 * "where in Alma that happens".
 */
export interface ReferenceSurfaceAction {
    /** i18n key under references.surfaceActions.* (falls back to the key itself). */
    labelKey: string;
    surface: 'terminal-ssh' | 'settings' | 'files' | 'browser' | 'route';
    params?: {
        /** browser */
        url?: string;
        /** files */
        filePath?: string;
        workspaceId?: string;
        /** route */
        route?: string;
        /** settings */
        settingsSection?: string;
        settingsAnchor?: string;
        /** terminal-ssh */
        sshTarget?: string;
        hostId?: string;
    };
}

/** A fully resolved object. `summary` is model-facing; `payload` is structured. */
export interface ResolvedReference {
    uri: string;
    kind: ReferenceKind;
    id: string;
    exists: boolean;
    title: string;
    subtitle?: string;
    /** Short model-facing description (≤ ~600 chars) used in the system-prompt card. */
    summary?: string;
    /** Full text body, only returned when `full` is requested (transcripts, file contents, prompt bodies…). */
    body?: string;
    /** Kind-specific structured data for UI and scripts. */
    payload?: Record<string, unknown>;
    /** Concrete next-step hints for the model ("run: ssh foo", "Task agent_id=researcher"). */
    actions?: string[];
    /** Where the renderer should navigate on click. */
    nav?: { route?: string; settingsSection?: string; settingsAnchor?: string; filePath?: string; workspaceId?: string; threadId?: string; messageId?: string };
    /** User-facing workbench-surface actions, rendered as buttons on the object's `@` page. */
    surfaceActions?: ReferenceSurfaceAction[];
    /** Unix ms of the underlying object's last change, when known. */
    updatedAt?: number;
}

export interface ReferenceBacklink {
    /** Canonical URI of the mentioning message. */
    fromUri: string;
    threadId: string;
    threadTitle?: string;
    messageId: string;
    slotId: string;
    role: 'user' | 'assistant' | string;
    /** Short excerpt around the mention (materialised tokens collapsed to `@label`). */
    excerpt: string;
    createdAt: string;
}

export interface ReferenceGraphNode {
    uri: string;
    kind: ReferenceKind;
    title: string;
    exists: boolean;
}

export interface ReferenceGraphEdge {
    from: string;
    to: string;
    threadId: string;
    messageId: string;
    createdAt: string;
}
