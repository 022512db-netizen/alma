/**
 * The images in a thread's context, and the ones the user took out of it
 * (Discord: flydreamu2).
 *
 * The context-usage popover lists every image the next request would carry —
 * the user's attachments and the images tools brought in (screenshots, Read,
 * browsers) — and each can be taken out or put back. Taking one out changes
 * only what the model is sent: the conversation keeps showing it. The set is
 * the thread's metadata.contextImageExclusions, by image key:
 *
 *   - a file part whose URL is a gallery-cache file, or a tool's
 *     image_cache_file: the cache file name (a hash of the bytes, so the same
 *     image has the same key wherever it is);
 *   - anything else (a data: URL, a remote URL, a tool's inline base64):
 *     "h:" and a hash of it.
 */
import crypto from 'node:crypto';
import type { UIMessage } from 'ai';

export interface ContextImage {
    key: string;
    messageId: string;
    role: string;
    source: 'attachment' | 'tool';
    toolName?: string;
    /** Where a client can load it: a gallery-cache path, or an http(s) URL. */
    url?: string;
    mediaType?: string;
}

const CACHE_MARKER = '/api/gallery/cache/';
export const MAX_CONTEXT_IMAGE_EXCLUSIONS = 2000;
export const REMOVED_IMAGE_NOTE = '[Image removed from the context by the user]';

const hashKey = (s: string) => `h:${crypto.createHash('sha256').update(s).digest('hex').slice(0, 16)}`;

function cacheName(url: string): string | undefined {
    const i = url.indexOf(CACHE_MARKER);
    if (i < 0) return undefined;
    const name = url.slice(i + CACHE_MARKER.length).split(/[?#]/)[0];
    return name && !name.includes('/') ? name : undefined;
}

function isImageFilePart(part: any): boolean {
    return part?.type === 'file' && typeof part.mediaType === 'string' && part.mediaType.startsWith('image/') && typeof part.url === 'string';
}

function toolNameOf(part: any): string | undefined {
    if (typeof part?.type !== 'string') return undefined;
    if (part.type === 'dynamic-tool') return typeof part.toolName === 'string' ? part.toolName : undefined;
    return part.type.startsWith('tool-') ? part.type.slice('tool-'.length) : undefined;
}

function toolImageOutput(part: any): Record<string, unknown> | undefined {
    if (toolNameOf(part) === undefined) return undefined;
    if (typeof part.state === 'string' && part.state !== 'output-available') return undefined;
    const out = part.output;
    if (!out || typeof out !== 'object') return undefined;
    const hasCache = typeof out.image_cache_file === 'string' && out.image_cache_file.length > 0;
    const hasBase64 = typeof out.image_base64 === 'string' && out.image_base64.length >= 16;
    return hasCache || hasBase64 ? out : undefined;
}

function fileKey(url: string): string {
    return cacheName(url) ?? hashKey(url);
}

function toolKey(out: Record<string, unknown>): string {
    const file = out.image_cache_file;
    if (typeof file === 'string' && file.length > 0) return file;
    return hashKey(String(out.image_base64));
}

function removedToolImageText(out: Record<string, unknown>): string {
    const lines: string[] = [];
    if (typeof out.content === 'string' && out.content.trim()) lines.push(out.content.trim());
    const title = typeof out.title === 'string' ? out.title : '';
    const url = typeof out.url === 'string' ? out.url : '';
    if (title || url) lines.push([title, url && `(${url})`].filter(Boolean).join(' '));
    if (typeof out.full_image_path === 'string' && out.full_image_path) lines.push(`Saved at: ${out.full_image_path}`);
    lines.push(REMOVED_IMAGE_NOTE);
    return lines.join('\n');
}

/** Every image in these messages, oldest first, one row per occurrence. */
export function listContextImages(messages: UIMessage[]): ContextImage[] {
    const images: ContextImage[] = [];
    for (const message of messages) {
        const parts = (message as any)?.parts;
        if (!Array.isArray(parts)) continue;
        for (const part of parts) {
            if (isImageFilePart(part)) {
                const name = cacheName(part.url);
                images.push({
                    key: fileKey(part.url),
                    messageId: message.id,
                    role: message.role,
                    source: 'attachment',
                    url: name ? CACHE_MARKER + name : /^https?:\/\//.test(part.url) ? part.url : undefined,
                    mediaType: part.mediaType,
                });
                continue;
            }
            const out = toolImageOutput(part);
            if (!out) continue;
            const file = typeof out.image_cache_file === 'string' && out.image_cache_file ? out.image_cache_file : undefined;
            images.push({
                key: toolKey(out),
                messageId: message.id,
                role: message.role,
                source: 'tool',
                toolName: toolNameOf(part),
                url: file ? CACHE_MARKER + file : undefined,
                mediaType: typeof out.mime_type === 'string' ? out.mime_type : undefined,
            });
        }
    }
    return images;
}

/** The thread's exclusion set from its metadata. */
export function contextImageExclusions(metadata: unknown): Set<string> {
    const list = (metadata as { contextImageExclusions?: unknown } | null | undefined)?.contextImageExclusions;
    return new Set(Array.isArray(list) ? list.filter((k): k is string => typeof k === 'string') : []);
}

export interface ContextImageUsageBaseline {
    messageId: string;
    excluded: string[];
}

/**
 * The exclusion state captured when the thread's latest stored usage was
 * measured, so toggling images in "Images in context" adjusts the gauge
 * immediately without losing the provider-reported baseline.
 */
export function contextImageUsageBaseline(metadata: unknown): ContextImageUsageBaseline | null {
    const raw = (metadata as { contextImageExclusionsBaseline?: unknown } | null | undefined)?.contextImageExclusionsBaseline;
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
    const obj = raw as { messageId?: unknown; excluded?: unknown };
    if (typeof obj.messageId !== 'string' || !obj.messageId) return null;
    const excluded = Array.isArray(obj.excluded) ? obj.excluded.filter((k): k is string => typeof k === 'string') : [];
    return { messageId: obj.messageId, excluded };
}

/**
 * Net change in included image occurrences between `baselineExcluded` and
 * `currentExcluded` across `messages` (negative when images were removed).
 */
export function contextImageDelta(messages: UIMessage[], baselineExcluded: Set<string>, currentExcluded: Set<string>): number {
    let delta = 0;
    for (const image of listContextImages(messages)) {
        const wasIn = !baselineExcluded.has(image.key);
        const nowIn = !currentExcluded.has(image.key);
        if (wasIn !== nowIn) delta += nowIn ? 1 : -1;
    }
    return delta;
}

/** A client's list, cleaned: strings, short, unique, bounded. */
export function sanitizeExclusions(input: unknown): string[] | null {
    if (!Array.isArray(input)) return null;
    const out = new Set<string>();
    for (const k of input) {
        if (typeof k !== 'string' || k.length === 0 || k.length > 200) continue;
        out.add(k);
        if (out.size >= MAX_CONTEXT_IMAGE_EXCLUSIONS) break;
    }
    return [...out];
}

/**
 * The messages as the model should see them: an excluded attachment becomes a
 * short note, an excluded tool image leaves the tool's other output and a
 * note. Returns the same array when nothing is excluded.
 */
export function withoutExcludedContextImages<T extends UIMessage>(messages: T[], excluded: Set<string>): T[] {
    if (excluded.size === 0) return messages;
    let changedAny = false;
    const result = messages.map(message => {
        const parts = (message as any)?.parts;
        if (!Array.isArray(parts)) return message;
        let changed = false;
        const next = parts.map((part: any) => {
            if (isImageFilePart(part) && excluded.has(fileKey(part.url))) {
                changed = true;
                return { type: 'text', text: REMOVED_IMAGE_NOTE };
            }
            const out = toolImageOutput(part);
            if (out && excluded.has(toolKey(out))) {
                changed = true;
                // Every image tool's toModelOutput reads a string output as
                // plain text, so the model gets the tool's own words and the
                // note — never a "Screenshot failed" for a missing payload.
                return { ...part, output: removedToolImageText(out) };
            }
            return part;
        });
        if (!changed) return message;
        changedAny = true;
        return { ...message, parts: next } as T;
    });
    return changedAny ? result : messages;
}
