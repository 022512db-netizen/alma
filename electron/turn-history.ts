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

/** What Go converts (the bridge body), as an object. */
export interface TurnHistoryWire {
    messages: UIMessage[];
    readTools: string[];
    visionInput: boolean | null;
    galleryCacheDir: string;
    /** Request build R4b: the old-image offload's threshold and folder, for Go's runner to run it. */
    imageOffloadAt?: number;
    attachmentsDir?: string;
    /** G247: gallery-cache file parts Go's runner processes (historyFilePartInGo), and whether the turn has files to record first. */
    files?: true;
    recordAttachments?: boolean;
}

/**
 * The bridge body and its JSON, or null when Go would not convert this
 * history exactly. JSON.stringify of `wire` is `body`.
 */
export function turnHistoryWire(req: TurnHistoryRequest): { wire: TurnHistoryWire; body: string } | null {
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
    const wire: TurnHistoryWire = {
        messages: req.messages,
        readTools,
        visionInput: req.visionInput ?? null,
        galleryCacheDir: req.galleryCacheDir,
    };
    const body = JSON.stringify(wire);
    // JSON.stringify escapes a lone surrogate; Go's decoding would replace it.
    if (/\\ud[89a-f][0-9a-f]{2}/i.test(body)) return null;
    return { wire, body };
}

/**
 * Request build R4: whether a history Go converts needs none of what
 * prepare runs after the conversion — no file part (saving the user's
 * files, processFilePartsToText, the vision relay) and no image it could
 * carry (a Read result inlines one only for a model that sees images), so
 * the strip and `sentImages` have nothing to do.
 */
export function turnHistoryHasNoFilesOrImages(req: TurnHistoryRequest, wire: TurnHistoryWire): boolean {
    for (const message of req.messages) {
        for (const part of (message?.parts ?? []) as any[]) {
            if (part?.type === 'file' || part?.type === 'reasoning-file') return false;
        }
    }
    return wire.readTools.length === 0 || req.visionInput !== true;
}

/** The old-image offload's inputs (imageOffload.ts): its threshold and where an image goes. */
export interface TurnHistoryImages {
    imageOffloadAt: number;
    attachmentsDir: string;
    /**
     * G247: Go's runner also runs the steps after the conversion of a history
     * with file parts (no remote workspace): recordTurnAttachments (when
     * `recordAttachments`), processFilePartsToText and the offload.
     */
    files?: { recordAttachments: boolean };
}

/** This server's gallery cache, a plain name: the file URL Go's runner reads from disk. */
const GALLERY_FILE_URL = /^http:\/\/(localhost|127\.0\.0\.1):[0-9]+\/api\/gallery\/cache\/([A-Za-z0-9._-]+)$/;

/**
 * G247: a file part Go's runner processes as processFilePartsToText does: a
 * user or assistant `file` part (never `reasoning-file`) with no provider
 * reference, a gallery-cache URL and a declared type other than PDF.
 */
export function historyFilePartInGo(part: any): boolean {
    if (part?.type !== 'file' || part.providerReference != null) return false;
    const m = typeof part.url === 'string' ? GALLERY_FILE_URL.exec(part.url) : null;
    if (!m || m[2] === '.' || m[2] === '..') return false;
    return typeof part.mediaType === 'string' && part.mediaType !== '' && part.mediaType !== 'application/pdf';
}

/**
 * Request build R4b: the history Go's runner converts, or undefined. One with
 * no file part and no image it could carry goes as it is. With Go's image
 * steps on (`images`), one whose replayed Read results may carry an image
 * for a model that sees images goes too: with no file part there is no user
 * image, so the vision relay has nothing to do and the strip keeps a seeing
 * model's images; the old-image offload is the one step left, and Go's
 * runner runs it with the threshold and folder the wire carries.
 */
export function turnHistoryForGo(req: TurnHistoryRequest, wire: TurnHistoryWire, images?: TurnHistoryImages): TurnHistoryWire | undefined {
    if (turnHistoryHasNoFilesOrImages(req, wire)) return wire;
    if (!images || req.visionInput !== true) return undefined;
    let files = false;
    for (const message of req.messages) {
        for (const part of (message?.parts ?? []) as any[]) {
            if (part?.type === 'file' || part?.type === 'reasoning-file') {
                if (!images.files || !historyFilePartInGo(part)) return undefined;
                files = true;
            }
        }
    }
    const out: TurnHistoryWire = { ...wire, imageOffloadAt: images.imageOffloadAt, attachmentsDir: images.attachmentsDir };
    if (files) {
        out.files = true;
        out.recordAttachments = images.files!.recordAttachments;
    }
    return out;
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
    const body = server ? (turnHistoryWire(req)?.body ?? null) : null;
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
