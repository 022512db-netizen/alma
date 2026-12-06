import type { ModelMessage } from 'ai';

/**
 * Old images leave a request in batches. Some relays refuse a request with
 * more than 20 images ("图片过多，单次请求上限 20 张"), and every turn replays
 * the whole history, so a long screenshot-heavy thread failed on every send
 * until it was compacted by hand. Dropping the oldest image each turn would
 * change the request's prefix every turn and miss the provider's prompt
 * cache; instead nothing changes below 16 images, and at 16 the oldest 8 go
 * at once, then the next 8 when 16 are live again — the prefix changes once
 * per 8 new images (GitHub alma-releases#897).
 */
export const IMAGE_OFFLOAD_AT = 16;
export const IMAGE_OFFLOAD_BATCH = 8;

/**
 * Settings → Chat → Advanced `chat.imageOffloadAt` (Discord: flydreamu2): the
 * image count that starts offloading, half of it going each time; 0 keeps every
 * image in the request. Unset or not a number: 16. Below 2: 2.
 */
export function imageOffloadAt(setting: unknown): number {
    if (typeof setting !== 'number' || !Number.isFinite(setting)) return IMAGE_OFFLOAD_AT;
    if (setting <= 0) return 0;
    return Math.max(2, Math.floor(setting));
}

/** How many of `total` images, oldest first, go out as a path instead; `at` 0: none. */
export function offloadedImageCount(total: number, at: number = IMAGE_OFFLOAD_AT): number {
    if (at <= 0 || total < at) return 0;
    const batch = Math.ceil(at / 2);
    return Math.floor((total - (at - batch)) / batch) * batch;
}

type Block = Record<string, unknown> & { type?: unknown };

function isImageBlock(block: unknown): block is Block {
    if (!block || typeof block !== 'object') return false;
    const { type, mediaType } = block as Block;
    if (type === 'image' || type === 'image-data' || type === 'image-url') return true;
    if (type === 'file' || type === 'file-data' || type === 'media') return typeof mediaType === 'string' && mediaType.startsWith('image');
    return false;
}

type Source = { bytes: Buffer } | { url: string } | undefined;

function sourceOfValue(value: unknown): Source {
    if (value == null) return undefined;
    if (value instanceof URL) return { url: value.href };
    if (typeof value === 'string') {
        if (value.startsWith('data:')) {
            const comma = value.indexOf(',');
            return comma > 0 && /;base64/i.test(value.slice(0, comma)) ? { bytes: Buffer.from(value.slice(comma + 1), 'base64') } : undefined;
        }
        if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) return { url: value };
        return { bytes: Buffer.from(value, 'base64') };
    }
    if (value instanceof Uint8Array) return { bytes: Buffer.from(value) };
    if (value instanceof ArrayBuffer) return { bytes: Buffer.from(value) };
    if (typeof value === 'object') {
        const tagged = value as { type?: unknown; data?: unknown; url?: unknown };
        if (tagged.type === 'data') return sourceOfValue(tagged.data);
        if (tagged.type === 'url') return sourceOfValue(tagged.url);
    }
    return undefined;
}

function sourceOf(block: Block): Source {
    if (block.type === 'image') return sourceOfValue(block.image);
    if (block.type === 'image-url') return sourceOfValue(block.url);
    return sourceOfValue(block.data);
}

/** Saves an image's bytes and gives its path; the same bytes must give the same path. */
export type SaveOffloadedImage = (bytes: Buffer, mediaType: string, filename: string | undefined) => Promise<string | undefined>;

async function placeholderFor(block: Block, save: SaveOffloadedImage): Promise<string> {
    const lead = 'An earlier image was moved out of the visual context to keep this request small';
    const source = sourceOf(block);
    if (source && 'url' in source) return `[${lead}. It is at ${source.url}; open it again if you need to see it.]`;
    if (source?.bytes.length) {
        const mediaType = typeof block.mediaType === 'string' && block.mediaType.includes('/') ? block.mediaType : 'image/png';
        const filename = typeof block.filename === 'string' ? block.filename : undefined;
        const savedPath = await save(source.bytes, mediaType, filename).catch(() => undefined);
        if (savedPath) return `[${lead}. It is saved at ${savedPath}; Read that file if you need to see it again.]`;
    }
    return `[${lead}.]`;
}

/** Each image-carrying array of `messages`, in request order, with a setter for its replacement. */
function imageArrays(messages: ModelMessage[]): Array<{ blocks: unknown[]; set: (next: unknown[]) => void }> {
    const arrays: Array<{ blocks: unknown[]; set: (next: unknown[]) => void }> = [];
    messages.forEach((message, mi) => {
        if (!message || !Array.isArray(message.content)) return;
        if (message.role === 'user' || message.role === 'assistant') {
            arrays.push({ blocks: message.content, set: next => (messages[mi] = { ...messages[mi], content: next } as unknown as ModelMessage) });
            return;
        }
        if (message.role !== 'tool') return;
        message.content.forEach((part, pi) => {
            const output = (part as { output?: { type?: unknown; value?: unknown } }).output;
            if (!output || output.type !== 'content' || !Array.isArray(output.value)) return;
            arrays.push({
                blocks: output.value as unknown[],
                set: next => {
                    const current = messages[mi] as ModelMessage & { content: unknown[] };
                    const content: unknown[] = [...current.content];
                    const currentPart = content[pi] as { output: object };
                    content[pi] = { ...currentPart, output: { ...currentPart.output, value: next } };
                    messages[mi] = { ...current, content } as unknown as ModelMessage;
                },
            });
        });
    });
    return arrays;
}

/**
 * The request with its oldest images, `offloadedImageCount` of them, put back
 * as a text note naming where each one is. Returns the same array when none go.
 */
export async function offloadOldImages(
    messages: ModelMessage[],
    save: SaveOffloadedImage,
    at: number = IMAGE_OFFLOAD_AT
): Promise<ModelMessage[]> {
    if (at <= 0) return messages;
    const total = imageArrays(messages).reduce((sum, a) => sum + a.blocks.filter(isImageBlock).length, 0);
    let remaining = offloadedImageCount(total, at);
    if (remaining === 0) return messages;
    const next = [...messages];
    for (const array of imageArrays(next)) {
        if (remaining === 0) break;
        let changed = false;
        const blocks: unknown[] = [];
        for (const block of array.blocks) {
            if (remaining > 0 && isImageBlock(block)) {
                remaining--;
                changed = true;
                blocks.push({ type: 'text', text: await placeholderFor(block, save) });
            } else {
                blocks.push(block);
            }
        }
        if (changed) array.set(blocks);
    }
    console.log(`[imageOffload] ${offloadedImageCount(total, at)} of ${total} images sent as paths`);
    return next;
}
