/**
 * Synchronous image dimension sniffing from the first bytes of a base64
 * payload (PNG / JPEG / GIF / WebP).
 *
 * Why: an <img> whose size is only known once the bitmap has decoded first
 * lays out as a placeholder and then grows — on a chat thread that is a layout
 * shift that pushes whatever the user is reading out of the viewport. Knowing
 * the natural size up front lets us reserve the exact box before the first
 * paint, so the row's height never changes when the image arrives.
 */
import type { CSSProperties } from 'react';

export interface ImageDimensions {
    width: number;
    height: number;
}

const cache = new Map<string, ImageDimensions | null>();
const cacheKey = (base64: string) => `${base64.length}_${base64.slice(0, 48)}_${base64.slice(-32)}`;

function decodePrefix(base64: string, maxBytes: number): Uint8Array | null {
    // Only decode as much as the format headers need; keep it a multiple of 4
    // base64 chars so atob doesn't choke on a truncated quantum.
    const chars = Math.min(base64.length, Math.ceil((maxBytes * 4) / 3 / 4) * 4);
    try {
        const bin = atob(base64.slice(0, chars));
        const bytes = new Uint8Array(bin.length);
        for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
        return bytes;
    } catch {
        return null;
    }
}

const u32be = (b: Uint8Array, o: number) => ((b[o] << 24) | (b[o + 1] << 16) | (b[o + 2] << 8) | b[o + 3]) >>> 0;
const u16be = (b: Uint8Array, o: number) => (b[o] << 8) | b[o + 1];
const u16le = (b: Uint8Array, o: number) => b[o] | (b[o + 1] << 8);
const u24le = (b: Uint8Array, o: number) => b[o] | (b[o + 1] << 8) | (b[o + 2] << 16);

function sniff(b: Uint8Array): ImageDimensions | null {
    if (b.length < 16) return null;
    // PNG: 8-byte signature, then IHDR chunk with width/height at 16..24
    if (b[0] === 0x89 && b[1] === 0x50 && b[2] === 0x4e && b[3] === 0x47 && b.length >= 24) {
        return { width: u32be(b, 16), height: u32be(b, 20) };
    }
    // GIF: "GIF8?a" then logical screen width/height (LE)
    if (b[0] === 0x47 && b[1] === 0x49 && b[2] === 0x46 && b.length >= 10) {
        return { width: u16le(b, 6), height: u16le(b, 8) };
    }
    // WebP: "RIFF....WEBPVP8 " / "VP8L" / "VP8X"
    if (
        b[0] === 0x52 &&
        b[1] === 0x49 &&
        b[2] === 0x46 &&
        b[3] === 0x46 &&
        b[8] === 0x57 &&
        b[9] === 0x45 &&
        b[10] === 0x42 &&
        b[11] === 0x50 &&
        b.length >= 30
    ) {
        const fourcc = String.fromCharCode(b[12], b[13], b[14], b[15]);
        if (fourcc === 'VP8 ') return { width: u16le(b, 26) & 0x3fff, height: u16le(b, 28) & 0x3fff };
        if (fourcc === 'VP8L') {
            const bits = b[21] | (b[22] << 8) | (b[23] << 16) | (b[24] << 24);
            return { width: (bits & 0x3fff) + 1, height: ((bits >> 14) & 0x3fff) + 1 };
        }
        if (fourcc === 'VP8X') return { width: u24le(b, 24) + 1, height: u24le(b, 27) + 1 };
        return null;
    }
    // JPEG: walk markers to the first SOFn (C0..CF except C4/C8/CC)
    if (b[0] === 0xff && b[1] === 0xd8) {
        let o = 2;
        while (o + 9 < b.length) {
            if (b[o] !== 0xff) {
                o++;
                continue;
            }
            const marker = b[o + 1];
            if (marker === 0xff) {
                o++;
                continue;
            }
            if (marker === 0xd8 || (marker >= 0xd0 && marker <= 0xd7) || marker === 0x01) {
                o += 2;
                continue;
            }
            const len = u16be(b, o + 2);
            if (marker >= 0xc0 && marker <= 0xcf && marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc) {
                return { height: u16be(b, o + 5), width: u16be(b, o + 7) };
            }
            if (len < 2) return null;
            o += 2 + len;
        }
        return null;
    }
    return null;
}

/** Natural size of a base64-encoded image, or null when the format isn't recognised. Cached. */
export function readImageDimensionsFromBase64(base64: string): ImageDimensions | null {
    if (!base64 || base64.length < 32) return null;
    const key = cacheKey(base64);
    const hit = cache.get(key);
    if (hit !== undefined) return hit;
    // 64 KB covers JPEGs with large EXIF/ICC blocks ahead of SOF; PNG/GIF/WebP need < 64 bytes.
    const bytes = decodePrefix(base64, 65536);
    const dims = bytes ? sniff(bytes) : null;
    const result = dims && dims.width > 0 && dims.height > 0 ? dims : null;
    cache.set(key, result);
    return result;
}

/** Same for a `data:<mime>;base64,<payload>` URL. Non-base64 data URLs return null. */
export function readImageDimensionsFromDataUrl(dataUrl: string): ImageDimensions | null {
    const comma = dataUrl.indexOf(',');
    if (comma < 0 || !dataUrl.slice(0, comma).includes(';base64')) return null;
    return readImageDimensionsFromBase64(dataUrl.slice(comma + 1));
}

// Natural sizes learned from images that have loaded (remote / file URLs we
// can't sniff), so a remount — the virtual list scrolling a row back into
// view — reserves the right box before the bitmap is back.
const learned = new Map<string, ImageDimensions>();
const LEARNED_CAP = 512;

export function rememberImageDimensions(key: string, dims: ImageDimensions): void {
    if (!dims.width || !dims.height) return;
    if (learned.size >= LEARNED_CAP) {
        const first = learned.keys().next().value;
        if (first !== undefined) learned.delete(first);
    }
    learned.set(key, dims);
}

export function recallImageDimensions(key: string): ImageDimensions | null {
    return learned.get(key) ?? null;
}

/**
 * Inline style that reserves exactly the box the loaded image will occupy for
 * an `object-contain` image constrained by `max-width: 100%` and `maxHeight`:
 * width = min(container, natural width, maxHeight × aspect); height follows
 * from the aspect ratio, so nothing moves when the bitmap arrives.
 */
export function reservedImageBox(dims: ImageDimensions, maxHeight: string): CSSProperties {
    const ratio = dims.width / dims.height;
    return {
        aspectRatio: `${dims.width} / ${dims.height}`,
        width: `min(100%, ${dims.width}px, calc(${maxHeight} * ${ratio.toFixed(5)}))`,
    };
}
