import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { slideSchema } from './schema';
import { presentationStoreInternals } from './store';

const tempDirs: string[] = [];

afterEach(async () => {
    await Promise.all(tempDirs.splice(0).map(dir => fs.rm(dir, { recursive: true, force: true })));
});

describe('presentation asset store', () => {
    it('copies image inputs into a content-addressed durable presentation directory', async () => {
        const workspaceRoot = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-presentation-assets-'));
        tempDirs.push(workspaceRoot);
        const source = path.join(os.tmpdir(), `alma-source-${Date.now()}.png`);
        await fs.writeFile(source, Buffer.from('89504e470d0a1a0a', 'hex'));
        try {
            const slide = slideSchema.parse({
                id: 'visual',
                layoutKey: 'full-bleed',
                elements: [{ id: 'hero', type: 'image', path: source, altText: 'A durable visual', x: 0, y: 0, w: 13.33, h: 7.5 }],
            });
            const imported = await presentationStoreInternals.importSlideAssets(workspaceRoot, 'deck-1', slide);
            const importedPath = imported.elements[0].type === 'image' ? imported.elements[0].path : '';
            expect(importedPath).toMatch(/^\.alma[\\/]presentations[\\/]deck-1[\\/]assets[\\/][a-f0-9]{64}\.png$/);
            await expect(fs.readFile(path.resolve(workspaceRoot, importedPath))).resolves.toEqual(await fs.readFile(source));

            await fs.rm(source);
            await expect(fs.readFile(path.resolve(workspaceRoot, importedPath))).resolves.toBeInstanceOf(Buffer);
        } finally {
            await fs.rm(source, { force: true });
        }
    });

    it('rejects image formats that cannot be embedded reliably', async () => {
        const workspaceRoot = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-presentation-assets-'));
        tempDirs.push(workspaceRoot);
        const source = path.join(workspaceRoot, 'visual.bin');
        await fs.writeFile(source, 'not an image');
        const slide = slideSchema.parse({
            id: 'visual',
            layoutKey: 'full-bleed',
            elements: [{ id: 'hero', type: 'image', path: source, altText: 'Unsupported', x: 0, y: 0, w: 13.33, h: 7.5 }],
        });
        await expect(presentationStoreInternals.importSlideAssets(workspaceRoot, 'deck-1', slide)).rejects.toThrow('Unsupported presentation image format');
    });
});
