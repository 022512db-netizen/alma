import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { SnapshotService, SnapshotTooLargeError } from './snapshotService';

describe('SnapshotService size cap', () => {
    let root: string;
    const defaultMax = SnapshotService.MAX_SNAPSHOT_FILES;

    beforeEach(async () => {
        root = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-snap-cap-'));
    });
    afterEach(async () => {
        SnapshotService.MAX_SNAPSHOT_FILES = defaultMax;
        await fs.rm(root, { recursive: true, force: true });
    });

    async function writeFiles(n: number) {
        await fs.mkdir(path.join(root, 'src'), { recursive: true });
        await Promise.all(Array.from({ length: n }, (_, i) => fs.writeFile(path.join(root, 'src', `f${i}.txt`), `file ${i}`)));
    }

    it('snapshots a workspace under the cap', async () => {
        await writeFiles(20);
        const snap = await new SnapshotService(root).createSnapshot('ok');
        expect(Object.keys(snap.index)).toHaveLength(20);
    });

    it('refuses a workspace over the cap and does not rescan it right away', async () => {
        SnapshotService.MAX_SNAPSHOT_FILES = 10;
        await writeFiles(20);
        const service = new SnapshotService(root);
        await expect(service.createSnapshot('big')).rejects.toBeInstanceOf(SnapshotTooLargeError);
        // Shrinking the workspace doesn't matter inside the retry window: no walk happens.
        await fs.rm(path.join(root, 'src'), { recursive: true, force: true });
        await expect(service.createSnapshot('again')).rejects.toBeInstanceOf(SnapshotTooLargeError);
    });

    it('shares one scan between concurrent callers', async () => {
        await writeFiles(20);
        const service = new SnapshotService(root);
        const [a, b] = await Promise.all([service.createSnapshot('one'), service.createSnapshot('two')]);
        expect(a).toBe(b);
        expect((await service.listSnapshots()).length).toBe(1);
    });
});
