import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { CHUNK, type LineScan, READ_AT_ONCE, scanLines, scanSettled } from './line-scan';

let dir: string;
beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'line-scan-'));
});
afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

type Seen = { lines: [string, number][] };
const fresh = (): Seen => ({ lines: [] });
const onLine = (s: Seen, line: Buffer, at: number) => s.lines.push([line.toString('utf8'), at]);

describe('scanLines', () => {
    it('gives each whole line with where it starts, as the file grows', () => {
        const file = path.join(dir, 'f');
        const cache = new Map<string, LineScan<Seen>>();
        fs.writeFileSync(file, 'ab\ncdé\npart');
        expect(scanLines(cache, file, fresh, onLine)!.state.lines).toEqual([
            ['ab', 0],
            ['cdé', 3],
        ]);
        fs.appendFileSync(file, 'ial\n\nz\n');
        expect(scanLines(cache, file, fresh, onLine)!.state.lines.slice(2)).toEqual([
            ['partial', 8], // é is two bytes
            ['z', 17],
        ]);
    });

    it('reads a long file in the background, keeping lines cut between chunks whole', async () => {
        const file = path.join(dir, 'f');
        const cache = new Map<string, LineScan<Seen>>();
        const long = 'x'.repeat(CHUNK + 100);
        const lines = ['first', long, ...Array.from({ length: Math.ceil(READ_AT_ONCE / 1000) }, (_, i) => `${i}`.padEnd(999, '.')), 'last'];
        fs.writeFileSync(file, lines.join('\n') + '\n');
        expect(scanLines(cache, file, fresh, onLine)).toBeNull();
        await scanSettled(cache, file);
        const seen = scanLines(cache, file, fresh, onLine)!.state.lines;
        expect(seen.map(l => l[0])).toEqual(lines);
        expect(seen[2][1]).toBe('first\n'.length + long.length + 1);
        expect(seen.at(-1)![1]).toBe(fs.statSync(file).size - 'last\n'.length);
    });

    it('starts where it is told, skipping the line it lands in; a file written anew is read again', () => {
        const file = path.join(dir, 'f');
        const cache = new Map<string, LineScan<Seen>>();
        fs.writeFileSync(file, 'old line\nnew\n');
        expect(scanLines(cache, file, fresh, onLine, { startAt: () => 2 })!.state.lines).toEqual([['new', 9]]);
        fs.writeFileSync(file, 'a\n');
        expect(scanLines(cache, file, fresh, onLine)!.state.lines).toEqual([['a', 0]]);
    });
});
