import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { afterEach, describe, expect, it } from 'vitest';
import { createFileStorage } from './fileStorage';

const dirs: string[] = [];
const tmpDir = () => {
    const d = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-plugin-storage-'));
    dirs.push(d);
    return d;
};
afterEach(() => {
    for (const d of dirs.splice(0)) fs.rmSync(d, { recursive: true, force: true });
});

describe('plugin file storage', () => {
    it('does not write on every set; a burst is saved once, later, with the last value', async () => {
        const dir = tmpDir();
        const s = createFileStorage(dir, 50);
        for (let i = 0; i < 20; i++) await s.set('stats', { n: i });
        expect(fs.existsSync(path.join(dir, 'storage.json'))).toBe(false);
        await new Promise((r) => setTimeout(r, 120));
        await s.flush();
        expect(JSON.parse(fs.readFileSync(path.join(dir, 'storage.json'), 'utf-8'))).toEqual({ stats: { n: 19 } });
    });

    it('reads back what an earlier instance saved, and flush writes pending changes', async () => {
        const dir = tmpDir();
        const a = createFileStorage(dir, 60_000);
        await a.set('k', [1, 2]);
        await a.delete('gone');
        await a.flush();
        const b = createFileStorage(dir);
        expect(await b.get('k')).toEqual([1, 2]);
        expect(await b.keys()).toEqual(['k']);
    });

    it('keeps a change made while a write is in flight', async () => {
        const dir = tmpDir();
        const s = createFileStorage(dir, 60_000);
        await s.set('a', 1);
        const first = s.flush();
        await s.set('a', 2);
        await first;
        await s.flush();
        expect(await createFileStorage(dir).get('a')).toBe(2);
    });
});
