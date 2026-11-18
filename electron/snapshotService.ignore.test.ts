import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { SnapshotService } from './snapshotService';

// config.json's ignorePatterns keep files out of snapshots, on top of the
// built-in defaults, and an edit applies to the next snapshot. (Discord: Asty)
describe('SnapshotService ignorePatterns', () => {
    let root: string;

    beforeEach(async () => {
        root = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-snap-ignore-'));
        for (const file of ['src/main.ts', 'src/app.log', 'datasets/a/b.csv', 'notes/secret/key.txt', 'node_modules/x/index.js']) {
            await fs.mkdir(path.dirname(path.join(root, file)), { recursive: true });
            await fs.writeFile(path.join(root, file), file);
        }
    });
    afterEach(async () => {
        await fs.rm(root, { recursive: true, force: true });
    });

    async function writeConfig(ignorePatterns: unknown) {
        await fs.mkdir(path.join(root, '.alma-snapshots'), { recursive: true });
        await fs.writeFile(path.join(root, '.alma-snapshots', 'config.json'), JSON.stringify({ version: 1, ignorePatterns }));
    }

    it('applies the configured globs with the defaults', async () => {
        await writeConfig(['datasets/**', 'secret', '*.log']);
        const service = new SnapshotService(root);
        const snap = await service.createSnapshot('first');
        expect(Object.keys(snap.index).sort()).toEqual([path.join('src', 'main.ts')]);
    });

    it('reads an edited config at the next snapshot', async () => {
        await writeConfig([]);
        const service = new SnapshotService(root);
        expect(Object.keys((await service.createSnapshot('one')).index)).toContain(path.join('datasets', 'a', 'b.csv'));
        await writeConfig(['datasets']);
        await fs.writeFile(path.join(root, 'src', 'main.ts'), 'changed');
        expect(Object.keys((await service.createSnapshot('two')).index)).not.toContain(path.join('datasets', 'a', 'b.csv'));
    });

    it('keeps the defaults when the config is broken', async () => {
        await fs.mkdir(path.join(root, '.alma-snapshots'), { recursive: true });
        await fs.writeFile(path.join(root, '.alma-snapshots', 'config.json'), '{ not json');
        const snap = await new SnapshotService(root).createSnapshot('broken');
        const files = Object.keys(snap.index);
        expect(files).toContain(path.join('datasets', 'a', 'b.csv'));
        expect(files.some(f => f.startsWith('node_modules'))).toBe(false);
    });
});
