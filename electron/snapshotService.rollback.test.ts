import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { SnapshotService } from './snapshotService';

// A rollback touches only what differs from the snapshot: a project's
// untouched files are neither copied to the backup nor written again
// (X: @LinChristi58144 — a real project's rollback ran past every timeout).
describe('SnapshotService rollback', () => {
    let root: string;

    beforeEach(async () => {
        root = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-snap-rb-'));
    });
    afterEach(async () => {
        await fs.rm(root, { recursive: true, force: true });
    });

    async function walk(base: string, dir = base): Promise<string[]> {
        const out: string[] = [];
        for (const e of await fs.readdir(dir, { withFileTypes: true })) {
            const p = path.join(dir, e.name);
            if (e.isDirectory()) out.push(...(await walk(base, p)));
            else out.push(path.relative(base, p).split(path.sep).join('/'));
        }
        return out;
    }

    it('backs up, writes and deletes only the files that differ', async () => {
        await fs.mkdir(path.join(root, 'src'), { recursive: true });
        await Promise.all(Array.from({ length: 50 }, (_, i) => fs.writeFile(path.join(root, 'src', `f${i}.txt`), `file ${i}`)));
        await fs.writeFile(path.join(root, 'a.txt'), 'original');
        await fs.writeFile(path.join(root, 'gone.txt'), 'deleted after the snapshot');
        const old = new Date(Math.floor(Date.now() / 1000) * 1000 - 3600_000);
        const untouched = path.join(root, 'src', 'f7.txt');
        await fs.utimes(untouched, old, old);

        const service = new SnapshotService(root);
        const snap = await service.createSnapshot('before');

        await fs.writeFile(path.join(root, 'a.txt'), 'changed');
        await fs.writeFile(path.join(root, 'b.txt'), 'new');
        await fs.rm(path.join(root, 'gone.txt'));

        // A fresh service, as after a restart: nothing cached in memory.
        const result = await new SnapshotService(root).rollbackToSnapshot(snap.id, true);
        expect(result.success).toBe(true);
        expect(result.restoredFiles.sort()).toEqual(Object.keys(snap.index).sort());

        expect(await fs.readFile(path.join(root, 'a.txt'), 'utf8')).toBe('original');
        expect(await fs.readFile(path.join(root, 'gone.txt'), 'utf8')).toBe('deleted after the snapshot');
        await expect(fs.access(path.join(root, 'b.txt'))).rejects.toThrow();
        expect((await fs.stat(untouched)).mtimeMs).toBe(old.getTime());

        const backup = result.backupPath!;
        expect((await walk(backup)).sort()).toEqual(['a.txt', 'b.txt']);
        expect(await fs.readFile(path.join(backup, 'a.txt'), 'utf8')).toBe('changed');
    });
});
