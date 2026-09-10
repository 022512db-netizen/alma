import { describe, expect, it } from 'vitest';
import {
    assertPptxFallbackActive,
    assertSafePptxFallbackArchive,
    assertSafePptxXml,
    MAX_PPTX_FALLBACK_BYTES,
    MAX_PPTX_FALLBACK_XML_CHARS,
    PPTX_FALLBACK_TIMEOUT_MS,
} from './pptxPreviewSafety';

describe('PPTX lightweight preview safety', () => {
    it('accepts bounded decks and rejects oversized compressed input', () => {
        expect(() => assertSafePptxFallbackArchive(MAX_PPTX_FALLBACK_BYTES)).not.toThrow();
        expect(() => assertSafePptxFallbackArchive(MAX_PPTX_FALLBACK_BYTES + 1)).toThrow(/too large/);
    });

    it('rejects pathological per-slide XML before DOM parsing', () => {
        expect(() => assertSafePptxXml('x'.repeat(MAX_PPTX_FALLBACK_XML_CHARS), 'Slide')).not.toThrow();
        expect(() => assertSafePptxXml('x'.repeat(MAX_PPTX_FALLBACK_XML_CHARS + 1), 'Slide')).toThrow(/too complex/);
    });

    it('stops cancelled or expired fallback work', () => {
        expect(() => assertPptxFallbackActive(1_000, false, 1_000 + PPTX_FALLBACK_TIMEOUT_MS)).not.toThrow();
        expect(() => assertPptxFallbackActive(1_000, false, 1_001 + PPTX_FALLBACK_TIMEOUT_MS)).toThrow(/timed out/);
        expect(() => assertPptxFallbackActive(1_000, true, 1_001)).toThrow(/cancelled/);
    });
});
