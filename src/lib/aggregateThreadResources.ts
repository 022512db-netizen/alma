import type { ToolUIPart, DynamicToolUIPart } from 'ai';
import type { ChatMessage } from '@/types/chat';
import type { AssistantEndResource } from '../../electron/database-schema';
import { deriveEndResourcesFromMessage } from '@/components/ChatMessageEndResources/deriveEndResources';
import { collectWebSearchResults } from '@/lib/webSearchUtils';

/**
 * A single "source" the conversation drew on — either a web page the assistant
 * consulted, or an input file/image the user fed into the thread (attachments,
 * pasted clipboard images, referenced files).
 */
export interface ThreadSourceItem {
    /** Primary handle + dedup key: the web page URL, or the attachment's file/gallery URL. */
    url: string;
    kind?: 'web' | 'attachment';
    title?: string;
    /** Attachment display name (basename). */
    filename?: string;
    /** Attachment media type, e.g. `image/png`. */
    mediaType?: string;
    /** Preview image URL for image attachments (usually === url). */
    thumbnailUrl?: string;
}

export interface ThreadResources {
    /** Files written/edited, websites/previews produced, and local servers started. */
    outputs: AssistantEndResource[];
    /** Web pages the assistant searched/fetched. */
    sources: ThreadSourceItem[];
}

// Matches local dev-server URLs printed to stdout, with or without a scheme:
//   http://localhost:5173  ·  127.0.0.1:17877  ·  http://0.0.0.0:3000/foo
const SERVER_URL_RE = /(?:https?:\/\/)?(?:localhost|127\.0\.0\.1|0\.0\.0\.0)(?::\d{2,5})(?:\/[^\s"'`)\]]*)?/gi;

function normalizeServerUrl(raw: string): string {
    const trimmed = raw.replace(/[).,]+$/, '');
    return /^https?:\/\//i.test(trimmed) ? trimmed : `http://${trimmed}`;
}

/** Pull a tool part's stringifiable output text for regex scanning. */
function outputToText(output: unknown): string {
    if (typeof output === 'string') return output;
    if (output && typeof output === 'object') {
        const o = output as { stdout?: unknown; stderr?: unknown };
        if (typeof o.stdout === 'string' || typeof o.stderr === 'string') {
            return `${typeof o.stdout === 'string' ? o.stdout : ''}\n${typeof o.stderr === 'string' ? o.stderr : ''}`;
        }
        try {
            return JSON.stringify(output);
        } catch {
            return '';
        }
    }
    return '';
}

function getToolName(part: ToolUIPart | DynamicToolUIPart): string {
    if (part.type === 'dynamic-tool') return part.toolName;
    return part.type.startsWith('tool-') ? part.type.slice('tool-'.length) : part.type;
}

/** Basename of a file/gallery URL, stripped of query/hash, for display when no filename is set. */
function basenameFromUrl(url: string): string {
    try {
        const clean = url.split(/[?#]/)[0];
        const seg = clean.split('/').filter(Boolean).pop() ?? clean;
        return decodeURIComponent(seg) || 'attachment';
    } catch {
        return 'attachment';
    }
}

/** Input file/image attachments a user message carried, as source items. */
function collectInputAttachments(parts: unknown[]): ThreadSourceItem[] {
    const items: ThreadSourceItem[] = [];
    for (const part of parts) {
        if (!part || typeof part !== 'object') continue;
        const p = part as { type?: unknown; url?: unknown; mediaType?: unknown; filename?: unknown };
        if (p.type !== 'file' || typeof p.url !== 'string' || !p.url) continue;
        const mediaType = typeof p.mediaType === 'string' ? p.mediaType : undefined;
        const filename = typeof p.filename === 'string' && p.filename ? p.filename : basenameFromUrl(p.url);
        const isImage = !!mediaType && mediaType.includes('image');
        items.push({ url: p.url, kind: 'attachment', filename, mediaType, thumbnailUrl: isImage ? p.url : undefined });
    }
    return items;
}

/**
 * Aggregate every output (files, previews, local servers) and source (web pages)
 * across an entire thread, deduped — powering the per-conversation
 * "Outputs & Sources" panel.
 */
export function aggregateThreadResources(messages: ChatMessage[] | undefined, workspacePath: string | null): ThreadResources {
    const outputs: AssistantEndResource[] = [];
    const outputKeys = new Set<string>();
    const sources: ThreadSourceItem[] = [];
    const sourceKeys = new Set<string>();

    const pushOutput = (r: AssistantEndResource) => {
        const key = r.path ?? r.target;
        if (!key || outputKeys.has(key)) return;
        outputKeys.add(key);
        outputs.push(r);
    };
    const pushSource = (s: ThreadSourceItem) => {
        if (!s.url || sourceKeys.has(s.url)) return;
        sourceKeys.add(s.url);
        sources.push(s);
    };

    for (const cm of messages ?? []) {
        const contribution = collectMessageResources(cm, workspacePath);
        if (!contribution) continue;
        for (const s of contribution.sources) pushSource(s);
        for (const r of contribution.outputs) pushOutput(r);
    }

    return { outputs, sources };
}

interface MessageResourceContribution {
    workspacePath: string | null;
    outputs: AssistantEndResource[];
    sources: ThreadSourceItem[];
}

// Per-message memo. The thread's `messages` array gets a new identity on every
// streaming delta, so the aggregate above re-runs ~25×/s while generating;
// without this cache each run re-scanned every tool output in the whole thread
// (regex over megabytes of Bash stdout on long threads — a top-10 main-thread
// cost while streaming). Message objects are immutable per identity (the
// streaming one is replaced, not mutated), so keying on the object is exact:
// only the message that actually changed is re-scanned.
const messageResourceCache = new WeakMap<ChatMessage, MessageResourceContribution>();

function collectMessageResources(cm: ChatMessage, workspacePath: string | null): MessageResourceContribution | null {
    const cached = messageResourceCache.get(cm);
    if (cached && cached.workspacePath === workspacePath) return cached;

    const msg = cm.message;
    if (!msg?.parts) return null;

    const outputs: AssistantEndResource[] = [];
    const sources: ThreadSourceItem[] = [];
    const pushOutput = (r: AssistantEndResource) => outputs.push(r);
    const pushSource = (s: ThreadSourceItem) => sources.push(s);

    // 0. Input attachments the USER fed into the thread (pasted/uploaded images, files).
    if (msg.role === 'user') {
        for (const s of collectInputAttachments(msg.parts)) pushSource(s);
    }

    // 1. Explicit, model/skill-supplied end resources (files + websites).
    for (const r of cm.metadata?.endResources ?? []) pushOutput(r);

    // 2. Files derived from Write/Edit tool calls.
    for (const r of deriveEndResourcesFromMessage(msg, workspacePath)) pushOutput(r);

    // 3. Web sources from WebSearch tool results.
    for (const r of collectWebSearchResults(msg.parts as Array<ToolUIPart | DynamicToolUIPart>)) {
        if (r.url) pushSource({ url: r.url, title: r.title });
    }

    // 4. Per-part scan: WebFetch URLs (sources) + local server URLs in Bash/run_script output.
    for (const part of msg.parts) {
        if (!(part.type.startsWith('tool-') || part.type === 'dynamic-tool')) continue;
        const toolPart = part as ToolUIPart | DynamicToolUIPart;
        const toolName = getToolName(toolPart);

        if (toolName === 'WebFetch') {
            const input = (toolPart as { input?: { url?: unknown } }).input;
            if (input && typeof input.url === 'string') pushSource({ url: input.url });
            continue;
        }

        if (toolName === 'Bash' || toolName === 'run_script') {
            const input = (toolPart as { input?: { command?: unknown; code?: unknown } }).input;
            const commandText = [input?.command, input?.code].filter(v => typeof v === 'string').join('\n');
            // Remote commands: any 127.0.0.1/0.0.0.0 in the output belongs to the
            // REMOTE host — not something this Mac can open, never an output of
            // this thread (user report: `ssh vps 'ss -lntp'` filled 产出 with
            // the VPS's listen addresses).
            if (/\bssh\s/.test(commandText)) continue;
            // Network-diagnostic listings are inventories, not deliverables.
            if (/\b(ss|netstat|lsof|nmap)\b/.test(commandText)) continue;

            const out = (toolPart as { output?: unknown }).output;
            if (out == null) continue;
            const text = outputToText(out);
            if (!text) continue;
            const matches = text.match(SERVER_URL_RE);
            if (!matches) continue;
            // A dev server announces one or two URLs. Many distinct matches in
            // one output = a listing (ss/ps/logs), not "your server is up".
            const distinct = new Set(matches.map(m => normalizeServerUrl(m)));
            if (distinct.size >= 4) continue;
            for (const url of distinct) {
                // 0.0.0.0 is a bind wildcard, not an address anyone can open —
                // surface the reachable form.
                pushOutput({ type: 'website', target: url.replace('//0.0.0.0', '//localhost') });
            }
        }
    }

    const contribution = { workspacePath, outputs, sources };
    messageResourceCache.set(cm, contribution);
    return contribution;
}
