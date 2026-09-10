export const MAX_PPTX_FALLBACK_BYTES = 4 * 1024 * 1024;
export const MAX_PPTX_FALLBACK_SLIDES = 200;
export const MAX_PPTX_FALLBACK_XML_CHARS = 2 * 1024 * 1024;
export const MAX_PPTX_FALLBACK_MEDIA_BYTES = 32 * 1024 * 1024;
export const PPTX_FALLBACK_TIMEOUT_MS = 15_000;
export const PPTX_FALLBACK_FETCH_TIMEOUT_MS = 30_000;

export function assertSafePptxFallbackArchive(byteLength: number): void {
    if (!Number.isFinite(byteLength) || byteLength < 0 || byteLength > MAX_PPTX_FALLBACK_BYTES) {
        throw new Error(
            `Presentation is too large for the lightweight preview (${Math.ceil(byteLength / 1024 / 1024)} MB; limit ${MAX_PPTX_FALLBACK_BYTES / 1024 / 1024} MB)`
        );
    }
}

export function assertSafePptxXml(xml: string, label: string): void {
    if (xml.length > MAX_PPTX_FALLBACK_XML_CHARS) {
        throw new Error(`${label} is too complex for the lightweight preview`);
    }
}

export function assertPptxFallbackActive(startedAt: number, cancelled: boolean, now = Date.now()): void {
    if (cancelled) throw new Error('Presentation preview was cancelled');
    if (now - startedAt > PPTX_FALLBACK_TIMEOUT_MS) {
        throw new Error(`Presentation lightweight preview timed out after ${PPTX_FALLBACK_TIMEOUT_MS / 1000}s`);
    }
}
