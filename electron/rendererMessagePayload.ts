import type { UIMessage } from 'ai';

type ToolImageOutput = Record<string, unknown> & {
    image_base64?: unknown;
    image_cache_file?: unknown;
    mime_type?: unknown;
};

const isImageFilePart = (part: unknown): boolean => {
    if (!part || typeof part !== 'object') return false;
    const candidate = part as { type?: unknown; mediaType?: unknown };
    return candidate.type === 'file' && typeof candidate.mediaType === 'string' && candidate.mediaType.startsWith('image/');
};

const getFlatToolImageOutput = (part: unknown): ToolImageOutput | null => {
    if (!part || typeof part !== 'object') return null;
    const candidate = part as { type?: unknown; state?: unknown; output?: unknown };
    if (typeof candidate.type !== 'string' || !(candidate.type.startsWith('tool-') || candidate.type === 'dynamic-tool')) return null;
    if (typeof candidate.state === 'string' && candidate.state !== 'output-available') return null;
    if (!candidate.output || typeof candidate.output !== 'object') return null;
    const output = candidate.output as ToolImageOutput;
    const hasBase64 = typeof output.image_base64 === 'string' && output.image_base64.length >= 16;
    const hasCacheFile = typeof output.image_cache_file === 'string' && output.image_cache_file.length > 0;
    return hasBase64 || hasCacheFile ? output : null;
};

export function externalizeToolImageBase64(message: UIMessage, persist: (base64: string, mediaType: string) => string | undefined): UIMessage {
    const parts = message.parts;
    if (!Array.isArray(parts)) return message;

    let changed = false;
    const nextParts = parts.map(part => {
        const output = getFlatToolImageOutput(part);
        if (!output || typeof output.image_base64 !== 'string') return part;
        const mediaType = typeof output.mime_type === 'string' && output.mime_type.startsWith('image/') ? output.mime_type : 'image/jpeg';
        const cacheFile = persist(output.image_base64, mediaType);
        if (!cacheFile) return part;
        const { image_base64: _discardedBase64, ...restOutput } = output;
        changed = true;
        return {
            ...(part as object),
            output: { ...restOutput, image_cache_file: cacheFile },
        } as (typeof parts)[number];
    });

    return changed ? { ...message, parts: nextParts as typeof parts } : message;
}

function getToolPartName(part: unknown): string | undefined {
    if (!part || typeof part !== 'object') return undefined;
    const candidate = part as { type?: unknown; toolName?: unknown };
    if (typeof candidate.type === 'string' && candidate.type.startsWith('tool-')) {
        return candidate.type.slice('tool-'.length);
    }
    if (candidate.type === 'dynamic-tool' && typeof candidate.toolName === 'string') {
        return candidate.toolName;
    }
    return undefined;
}

export async function rehydrateCachedToolImages(
    messages: UIMessage[],
    readBase64: (cacheFile: string) => Promise<string | undefined>,
    shouldRehydrate?: (toolName: string) => boolean
): Promise<UIMessage[]> {
    const result: UIMessage[] = [];
    for (const message of messages) {
        const parts = message.parts;
        if (!Array.isArray(parts)) {
            result.push(message);
            continue;
        }
        let changed = false;
        const nextParts = [] as typeof parts;
        for (const part of parts) {
            const output = getFlatToolImageOutput(part);
            if (!output || typeof output.image_cache_file !== 'string' || typeof output.image_base64 === 'string') {
                nextParts.push(part);
                continue;
            }
            if (shouldRehydrate) {
                const toolName = getToolPartName(part);
                if (!toolName || !shouldRehydrate(toolName)) {
                    nextParts.push(part);
                    continue;
                }
            }
            const base64 = await readBase64(output.image_cache_file);
            if (!base64) {
                nextParts.push(part);
                continue;
            }
            const { image_cache_file: _privateCacheFile, ...modelOutput } = output;
            changed = true;
            nextParts.push({ ...(part as object), output: { ...modelOutput, image_base64: base64 } } as (typeof parts)[number]);
        }
        result.push(changed ? { ...message, parts: nextParts } : message);
    }
    return result;
}

/**
 * Replace tool-result base64 with an already-persisted image URL for renderer
 * transports. The durable/model-facing message remains untouched: models still
 * receive the original image bytes, while HTTP/WS and React avoid cloning and
 * retaining the same multi-megabyte strings.
 */
export function slimMessageImagesForRenderer<T extends { message?: UIMessage }>(row: T, resolveImageUrl: (imageIndex: number) => string | undefined): T {
    const parts = row.message?.parts;
    if (!Array.isArray(parts)) return row;

    let imageIndex = 0;
    let changed = false;
    const nextParts = parts.map(part => {
        if (isImageFilePart(part)) {
            imageIndex += 1;
            return part;
        }

        const output = getFlatToolImageOutput(part);
        if (!output) return part;

        const currentIndex = imageIndex++;
        const imageUrl = resolveImageUrl(currentIndex);
        if (!imageUrl) return part;

        const { image_base64: _discardedBase64, image_cache_file: _privateCacheFile, ...restOutput } = output;
        changed = true;
        return {
            ...(part as object),
            output: {
                ...restOutput,
                image_url: imageUrl,
            },
        } as (typeof parts)[number];
    });

    if (!changed) return row;
    return {
        ...row,
        message: {
            ...row.message,
            parts: nextParts as typeof parts,
        },
    };
}
