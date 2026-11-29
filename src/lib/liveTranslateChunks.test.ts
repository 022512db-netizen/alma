import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import cases from './__fixtures__/live-translate-chunks.json';
import { liveBlocks } from './liveTranslateChunks';

// The same golden file runs against the desktop (Go), iOS and Android ports.
describe('liveBlocks golden cases', () => {
    for (const c of cases as { name: string; source: string; streaming: boolean; blocks: { text: string; done: boolean; translate: boolean }[] }[]) {
        it(c.name, () => {
            expect(liveBlocks(c.source, c.streaming).map(b => ({ text: b.text, done: b.done, translate: b.translate }))).toEqual(c.blocks);
        });
    }
});

// desktop-native embeds its own copy (go:embed and `go test` cannot reach
// outside the module); it must stay this file.
it('desktop-native testdata is a copy of the golden file', () => {
    const golden = readFileSync(join(__dirname, '__fixtures__/live-translate-chunks.json'), 'utf8');
    const copy = readFileSync(join(__dirname, '../../desktop-native/internal/livetr/testdata/live-translate-chunks.json'), 'utf8');
    expect(copy).toBe(golden);
});
