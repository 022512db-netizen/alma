import i18n from '@/lib/i18n';
import { apiClient } from '@/services';
import type { TeamSubmitFile } from '@/services/teamApiClient';

/**
 * An image on its way into a channel. It goes to THIS machine's gallery
 * first (the same store the private composer uses); the loopback server
 * inlines it for the host when the post is submitted. Photos are shrunk
 * before upload — the host caps a file at 8 MB and members on the relay
 * would otherwise wait on every multi-megabyte screenshot.
 */

/** Mirrors the host's MAX_TEAM_FILES. */
export const MAX_TEAM_IMAGES = 6;
const MAX_EDGE = 1600;
const KEEP_AS_IS_BYTES = 600 * 1024;

export function isImageFile(file: File | null | undefined): file is File {
    return !!file && file.type.startsWith('image/');
}

function shrink(file: File): Promise<Blob> {
    return new Promise((resolve, reject) => {
        const img = new Image();
        const objectUrl = URL.createObjectURL(file);
        img.onload = () => {
            URL.revokeObjectURL(objectUrl);
            let { width, height } = img;
            const scale = Math.min(1, MAX_EDGE / Math.max(width, height));
            width = Math.round(width * scale);
            height = Math.round(height * scale);
            const canvas = document.createElement('canvas');
            canvas.width = width;
            canvas.height = height;
            canvas.getContext('2d')?.drawImage(img, 0, 0, width, height);
            canvas.toBlob(blob => (blob ? resolve(blob) : reject(new Error(i18n.t('team.images.encodeFailed')))), 'image/jpeg', 0.85);
        };
        img.onerror = () => {
            URL.revokeObjectURL(objectUrl);
            reject(new Error(i18n.t('team.images.readFailed')));
        };
        img.src = objectUrl;
    });
}

/** One image in the composer strip: previewed at once, uploaded in the background. */
export interface TeamAttachment {
    id: string;
    file: File;
    /** Object URL for the thumbnail; revoke it when the row goes. */
    preview: string;
    uploaded: TeamSubmitFile | null;
    error: string | null;
}

let nextId = 0;
export function newTeamAttachment(file: File): TeamAttachment {
    return { id: `att-${Date.now()}-${nextId++}`, file, preview: URL.createObjectURL(file), uploaded: null, error: null };
}

/** Image files in a paste or drop, in order. */
export function imageFilesOf(dt: DataTransfer | null | undefined): File[] {
    if (!dt) return [];
    const out: File[] = [];
    for (const item of Array.from(dt.items || [])) {
        if (item.kind !== 'file') continue;
        const f = item.getAsFile();
        if (isImageFile(f)) out.push(f);
    }
    if (out.length === 0) for (const f of Array.from(dt.files || [])) if (isImageFile(f)) out.push(f);
    return out;
}

export async function uploadTeamImage(file: File): Promise<TeamSubmitFile> {
    // Small PNGs (screenshots of text) stay lossless; anything bigger becomes a JPEG.
    const blob = file.size <= KEEP_AS_IS_BYTES && file.type !== 'image/heic' ? file : await shrink(file);
    const r = await apiClient.uploadAttachmentImage(blob);
    return { url: r.url, mediaType: r.mediaType || blob.type || 'image/jpeg', filename: file.name || undefined };
}
