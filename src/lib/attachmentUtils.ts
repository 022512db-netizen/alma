import { FileUIPart } from 'ai';

export type AttachmentDraft = {
    file: File;
    dataUrl?: string;
    mediaType?: string;
    filePath?: string;
};

const FALLBACK_FILENAME = 'attachment';
const FALLBACK_MEDIA_TYPE = 'application/octet-stream';

const inferMediaTypeFromDataUrl = (url: string): string | undefined => {
    const match = /^data:([^;,]+)/.exec(url);
    return match ? match[1] : undefined;
};

const deriveFilenameFromUrl = (url: string): string | undefined => {
    if (url.startsWith('data:')) return undefined;
    try {
        const parsed = new URL(url);
        const segments = parsed.pathname.split('/').filter(Boolean);
        return segments.pop() || undefined;
    } catch {
        const segments = url.split('/').filter(Boolean);
        return segments.pop() || undefined;
    }
};

const createPlaceholderFile = (name: string, type: string): File => {
    if (typeof File !== 'undefined') {
        return new File([''], name, { type });
    }

    const blob = new Blob([''], { type });
    return Object.assign(blob, { name }) as File;
};

export const filePartsToAttachments = (fileParts: FileUIPart[] = []): AttachmentDraft[] => {
    return fileParts
        .filter(part => typeof part.url === 'string' && part.url.length > 0)
        .map(part => {
            const mediaType = part.mediaType || inferMediaTypeFromDataUrl(part.url) || FALLBACK_MEDIA_TYPE;
            const filename = part.filename || deriveFilenameFromUrl(part.url) || FALLBACK_FILENAME;

            return {
                file: createPlaceholderFile(filename, mediaType),
                dataUrl: part.url,
                mediaType,
            };
        });
};
