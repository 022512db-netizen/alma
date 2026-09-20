import { describe, expect, it } from 'vitest';
import { translateSegments } from './translate';

describe('translateSegments', () => {
    it('parses a JSON array back in register, tolerating fences', async () => {
        const out = await translateSegments(['Hello', 'World'], 'Simplified Chinese', async () => '```json\n["你好", "世界"]\n```');
        expect(out).toEqual(['你好', '世界']);
    });

    it('falls back to the original for a segment the model blanked, and rejects a count mismatch', async () => {
        expect(await translateSegments(['a', 'b'], 'English', async () => '["A", ""]')).toEqual(['A', 'b']);
        expect(await translateSegments(['a', 'b'], 'English', async () => '["A"]')).toBeNull();
        expect(await translateSegments(['a'], 'English', async () => null)).toBeNull();
    });

    it('accepts prose around the array, or bare text for a single segment', async () => {
        expect(await translateSegments(['x', 'y'], 'English', async () => 'Sure: ["X", "Y"] done')).toEqual(['X', 'Y']);
        expect(await translateSegments(['x'], 'English', async () => 'Just X')).toEqual(['Just X']);
    });
});
