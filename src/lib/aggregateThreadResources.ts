import type { ToolUIPart, DynamicToolUIPart } from 'ai';
import type { ChatMessage } from '@/types/chat';
import type { AssistantEndResource } from '../../electron/database-schema';
import { deriveEndResourcesFromMessage } from '@/components/ChatMessageEndResources/deriveEndResources';
import { collectWebSearchResults } from '@/lib/webSearchUtils';

/** A single external reference the assistant consulted (web page). */
export interface ThreadSourceItem {
    url: string;
    title?: string;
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
        const msg = cm.message;
        if (!msg?.parts) continue;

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
                const out = (toolPart as { output?: unknown }).output;
                if (out == null) continue;
                const text = outputToText(out);
                if (!text) continue;
                const matches = text.match(SERVER_URL_RE);
                if (!matches) continue;
                for (const m of matches) {
                    const url = normalizeServerUrl(m);
                    pushOutput({ type: 'website', target: url });
                }
            }
        }
    }

    return { outputs, sources };
}
