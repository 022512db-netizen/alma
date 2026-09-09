import { describe, expect, it } from 'vitest';
import { presentationRendererInternals } from './renderer';

describe('presentation renderer', () => {
    it('builds an Impress PNG export filter for one exact slide', () => {
        const filter = presentationRendererInternals.pngExportFilter(2, 1600, 900);
        expect(filter).toContain('png:impress_png_Export:');
        expect(filter).toContain('"PageNumber":{"type":"long","value":"2"}');
        expect(filter).toContain('"PixelWidth":{"type":"long","value":"1600"}');
    });

    it('only searches inside the packaged resources directory by default', () => {
        const candidates = presentationRendererInternals.rendererCandidates('/Applications/Alma.app/Contents/Resources');
        expect(candidates.length).toBeGreaterThan(0);
        expect(candidates.every(candidate => candidate.startsWith('/Applications/Alma.app/Contents/Resources'))).toBe(true);
    });
});
