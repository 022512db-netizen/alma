import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { AUDIO_CAPTURE_SCRIPT } from './chrome-live-audio';

/** The page script's encoder, run where there is no Web Audio (it installs nothing else). */
function encoder(): (L: number[], R: number[]) => string {
    const window: Record<string, unknown> = {};
    new Function('window', 'btoa', AUDIO_CAPTURE_SCRIPT)(window, (s: string) => Buffer.from(s, 'binary').toString('base64'));
    return (window.__almaAudio as { encode: (L: number[], R: number[]) => string }).encode;
}

describe('the page audio script', () => {
    it('encodes the chunk the desktop viewer decodes (its fixture)', () => {
        const L: number[] = [];
        const R: number[] = [];
        for (let k = 0; k < 2048; k++) {
            L.push(0.4 * Math.sin((2 * Math.PI * 440 * k) / 24000));
            R.push(-0.25 * Math.sin((2 * Math.PI * 1000 * k) / 24000));
        }
        const data = encoder()(L, R);
        const buf = Buffer.from(data, 'base64');
        expect(buf.length).toBe(8 + 2048);
        // desktop-native/internal/herdr/testdata/remote_audio.json is this chunk.
        const fixture = JSON.parse(readFileSync(join(__dirname, '../desktop-native/internal/herdr/testdata/remote_audio.json'), 'utf8'));
        expect(fixture.data).toBe(data);
    });
});
