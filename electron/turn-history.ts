/**
 * A chat turn's history conversion: normalizeMessagesForConversion →
 * rehydrateToolImagesForModel → convertToModelMessages (under
 * runWithVisionInput) → withSanitizedModelMessages, as prepareTurnRequest
 * runs it.
 *
 * go-bridge(turnhistory): the Go server converts the same history
 * (server-go/internal/turns/history.go); POST /__alma_go/turn/history answers
 * {"result": {"modelMessages": [...]}} or {"fallback": reason}, and on a
 * fallback (or a failed request) `convertInNode` runs. Go has Read's
 * toModelOutput and the default output; a history with a tool that has any
 * other toModelOutput (screenshots, browsers, MCP) stays here, as does a file
 * part whose URL `new URL()` would rewrite and a string with a lone surrogate.
 * File parts come back with their URL as text and are revived to the URL
 * object convertToModelMessages makes. Saving the user's files and the vision
 * relay run after this, in Node, whoever converted.
 * ALMA_NODE_TURN_HISTORY=1 (on the Go server) keeps it all here.
 */
import type { ModelMessage, UIMessage } from 'ai';
import { NATIVE_TOOL } from './tools/nativeTool';

export interface TurnHistoryRequest {
    messages: UIMessage[];
    tools: Record<string, any> | undefined;
    /** The turn model's vision capability (undefined = unknown). */
    visionInput: boolean | undefined;
    galleryCacheDir: string;
}

let goServer: { base: string; secret: string } | null = null;

export function useGoTurnHistory(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/** The bridge body, or null when Go would not convert this history exactly. */
function wireBody(req: TurnHistoryRequest): string | null {
    const readTools: string[] = [];
    const seen = new Set<string>();
    for (const message of req.messages) {
        if (!message || typeof message !== 'object') return null;
        if (!Array.isArray(message.parts)) continue;
        for (const part of message.parts as any[]) {
            if (!part || typeof part !== 'object') return null;
            const type = part.type;
            if ((type === 'file' || type === 'reasoning-file') && part.providerReference == null) {
                if (typeof part.url !== 'string') return null;
                let href: string;
                try {
                    href = new URL(part.url).href;
                } catch {
                    return null;
                }
                if (href !== part.url) return null;
            }
            let name: unknown;
            if (typeof type === 'string' && type.startsWith('tool-')) name = type.slice('tool-'.length);
            else if (type === 'dynamic-tool') name = part.toolName;
            else continue;
            if (typeof name !== 'string') return null;
            if (seen.has(name)) continue;
            seen.add(name);
            const tools = req.tools;
            if (!tools || !Object.prototype.hasOwnProperty.call(tools, name)) continue;
            const tool = tools[name];
            if (typeof tool?.toModelOutput !== 'function') continue;
            if (tool[NATIVE_TOOL] !== 'Read') return null;
            readTools.push(name);
        }
    }
    const body = JSON.stringify({
        messages: req.messages,
        readTools,
        visionInput: req.visionInput ?? null,
        galleryCacheDir: req.galleryCacheDir,
    });
    // JSON.stringify escapes a lone surrogate; Go's decoding would replace it.
    if (/\\ud[89a-f][0-9a-f]{2}/i.test(body)) return null;
    return body;
}

/** convertToModelMessages hands file parts a URL object. */
function reviveFileUrls(messages: ModelMessage[]): ModelMessage[] {
    for (const message of messages) {
        if ((message.role !== 'user' && message.role !== 'assistant') || !Array.isArray(message.content)) continue;
        for (const part of message.content as any[]) {
            if ((part?.type === 'file' || part?.type === 'reasoning-file') && part.data?.type === 'url' && typeof part.data.url === 'string') {
                part.data = { ...part.data, url: new URL(part.data.url) };
            }
        }
    }
    return messages;
}

export async function buildTurnHistory(req: TurnHistoryRequest, convertInNode: () => Promise<ModelMessage[]>): Promise<ModelMessage[]> {
    const server = goServer;
    const body = server ? wireBody(req) : null;
    if (server && body) {
        try {
            const res = await fetch(server.base + '/__alma_go/turn/history', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
                body,
            });
            if (!res.ok) throw new Error(`HTTP ${res.status}`);
            const answer = (await res.json()) as { result?: { modelMessages?: ModelMessage[] }; fallback?: string };
            if (Array.isArray(answer.result?.modelMessages)) return reviveFileUrls(answer.result.modelMessages);
            console.warn('[GoTurnHistory] fallback:', answer.fallback);
        } catch (err) {
            console.warn('[GoTurnHistory] bridge failed:', err instanceof Error ? err.message : err);
        }
    }
    return convertInNode();
}
