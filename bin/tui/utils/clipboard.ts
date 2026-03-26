/**
 * Clipboard utilities — read images and text from system clipboard.
 *
 * macOS: Uses `osascript` for image detection/extraction, `sips` for JPEG conversion.
 * Linux: Uses `xclip` + `convert` (ImageMagick).
 *
 * Images are always converted to JPEG (~80% quality, max 1536px) to keep
 * base64 payloads small enough for WebSocket JSON transmission.
 */
import { execSync } from 'child_process';
import { readFileSync, writeFileSync, unlinkSync, existsSync } from 'fs';
import { tmpdir } from 'os';
import { join } from 'path';

const TEMP_PNG = join(tmpdir(), 'alma-clipboard-img.png');
const TEMP_JPG = join(tmpdir(), 'alma-clipboard-img.jpg');

/** Maximum pixel dimension (width or height). */
const MAX_IMAGE_DIM = 1536;

/** JPEG quality (0-100). 80 gives good quality at small file size. */
const JPEG_QUALITY = 80;

/** Hard limit: reject images larger than this after compression. */
const MAX_FINAL_BYTES = 4 * 1024 * 1024; // 4MB

export interface ClipboardImageResult {
    data: Buffer;
    mediaType: string;
}

/**
 * Read an image from the system clipboard, if present.
 * Returns a compressed JPEG buffer and mediaType, or null.
 */
export function getClipboardImage(): ClipboardImageResult | null {
    if (process.platform === 'darwin') return getClipboardImageMacOS();
    if (process.platform === 'linux') return getClipboardImageLinux();
    return null;
}

/** Read clipboard text (used as Ctrl+V fallback when no image is found). */
export function getClipboardText(): string | null {
    try {
        if (process.platform === 'darwin') {
            return execSync('pbpaste', { encoding: 'utf8', timeout: 3000 });
        }
        if (process.platform === 'linux') {
            return execSync('xclip -selection clipboard -o 2>/dev/null', {
                encoding: 'utf8',
                timeout: 3000,
            });
        }
    } catch {
        // clipboard empty or tool not available
    }
    return null;
}

function cleanup(...paths: string[]) {
    for (const p of paths) {
        try {
            if (existsSync(p)) unlinkSync(p);
        } catch {
            /* ignore */
        }
    }
}

function getClipboardImageMacOS(): ClipboardImageResult | null {
    try {
        // Check clipboard content types
        const info = execSync('osascript -e "clipboard info"', {
            encoding: 'utf8',
            timeout: 3000,
        });

        const hasImage = info.includes('«class PNGf»') || info.includes('«class TIFF»') || info.includes('public.png') || info.includes('public.tiff');

        if (!hasImage) return null;

        // Extract PNG data to temp file
        execSync(
            `osascript -e '
set pngData to the clipboard as «class PNGf»
set f to open for access POSIX file "${TEMP_PNG}" with write permission
set eof of f to 0
write pngData to f
close access f
'`,
            { timeout: 5000 }
        );

        // Convert to JPEG with resize using sips (macOS built-in)
        // This takes a 5MB retina PNG → ~150-300KB JPEG
        try {
            execSync(`sips -s format jpeg -s formatOptions ${JPEG_QUALITY} --resampleHeightWidthMax ${MAX_IMAGE_DIM} "${TEMP_PNG}" --out "${TEMP_JPG}"`, {
                timeout: 10000,
                stdio: 'ignore',
            });

            if (existsSync(TEMP_JPG)) {
                const data = readFileSync(TEMP_JPG);
                cleanup(TEMP_PNG, TEMP_JPG);
                if (data.length > 0 && data.length <= MAX_FINAL_BYTES) {
                    return { data, mediaType: 'image/jpeg' };
                }
                // Too large even as JPEG — fall through to PNG
            }
        } catch {
            // sips failed — try PNG as fallback
        }

        // Fallback: read original PNG (might be large)
        const data = readFileSync(TEMP_PNG);
        cleanup(TEMP_PNG, TEMP_JPG);
        if (data.length > 0 && data.length <= MAX_FINAL_BYTES) {
            return { data, mediaType: 'image/png' };
        }

        return null; // Image too large
    } catch {
        cleanup(TEMP_PNG, TEMP_JPG);
        return null;
    }
}

function getClipboardImageLinux(): ClipboardImageResult | null {
    try {
        const rawData = execSync('xclip -selection clipboard -t image/png -o 2>/dev/null', {
            timeout: 5000,
            maxBuffer: 50 * 1024 * 1024,
        });
        if (rawData.length === 0) return null;

        // Try to convert to JPEG with ImageMagick
        try {
            writeFileSync(TEMP_PNG, rawData);
            execSync(`convert "${TEMP_PNG}" -resize ${MAX_IMAGE_DIM}x${MAX_IMAGE_DIM}\\> -quality ${JPEG_QUALITY} "${TEMP_JPG}"`, {
                timeout: 10000,
                stdio: 'ignore',
            });
            if (existsSync(TEMP_JPG)) {
                const data = readFileSync(TEMP_JPG);
                cleanup(TEMP_PNG, TEMP_JPG);
                if (data.length > 0 && data.length <= MAX_FINAL_BYTES) {
                    return { data, mediaType: 'image/jpeg' };
                }
            }
        } catch {
            // ImageMagick not available
        }

        cleanup(TEMP_PNG, TEMP_JPG);
        // Fallback: return raw PNG if small enough
        if (rawData.length <= MAX_FINAL_BYTES) {
            return { data: rawData, mediaType: 'image/png' };
        }
        return null;
    } catch {
        cleanup(TEMP_PNG, TEMP_JPG);
        return null;
    }
}
