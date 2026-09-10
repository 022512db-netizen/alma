import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { slideSchema } from './schema';
import { createPresentationState, findPresentationStateByOutputPath, presentationStoreInternals } from './store';

const tempDirs: string[] = [];

afterEach(async () => {
    await Promise.all(tempDirs.splice(0).map(dir => fs.rm(dir, { recursive: true, force: true })));
});

describe('presentation asset store', () => {
    it('finds durable presentation metadata by output path after the generating turn', async () => {
        const workspaceRoot = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-presentation-find-'));
        tempDirs.push(workspaceRoot);
        const outputPath = path.join(workspaceRoot, 'outputs', 'deck.pptx');
        const created = await createPresentationState({
            workspaceRoot,
            outputPath,
            title: 'Deck',
            layout: 'wide',
            theme: {
                name: 'Test',
                headFontFace: 'Aptos Display',
                bodyFontFace: 'Aptos',
                background: 'FFFFFF',
                foreground: '111111',
                accent: '3366FF',
                muted: '777777',
            },
            story: { audience: 'Team', purpose: 'Review', coreMessage: 'Progress', narrative: ['Start'] },
            design: {
                visualDirection: 'Editorial',
                imageDirection: 'Minimal',
                density: 'airy',
                minimumBodyFontSize: 17,
                minimumTitleFontSize: 32,
            },
        });

        await expect(findPresentationStateByOutputPath(workspaceRoot, outputPath, created.id)).resolves.toMatchObject({ id: created.id });
        await expect(findPresentationStateByOutputPath(workspaceRoot, outputPath)).resolves.toMatchObject({ id: created.id });
        await expect(findPresentationStateByOutputPath(workspaceRoot, path.join(workspaceRoot, 'other.pptx'))).resolves.toBeNull();
    });

    it('chooses the newest durable deck when a restarted generation reused the same output path', async () => {
        const workspaceRoot = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-presentation-restarted-'));
        tempDirs.push(workspaceRoot);
        const outputPath = path.join(workspaceRoot, 'outputs', 'deck.pptx');
        const common = {
            workspaceRoot,
            outputPath,
            title: 'Deck',
            layout: 'wide' as const,
            theme: {
                name: 'Test',
                headFontFace: 'Aptos Display',
                bodyFontFace: 'Aptos',
                background: 'FFFFFF',
                foreground: '111111',
                accent: '3366FF',
                muted: '777777',
            },
            story: { audience: 'Team', purpose: 'Review', coreMessage: 'Progress', narrative: ['Start'] },
            design: {
                visualDirection: 'Editorial',
                imageDirection: 'Minimal',
                density: 'airy' as const,
                minimumBodyFontSize: 17,
                minimumTitleFontSize: 32,
            },
        };
        const partial = await createPresentationState(common);
        const complete = await createPresentationState(common);
        await fs.writeFile(
            path.join(workspaceRoot, '.alma', 'presentations', partial.id, 'presentation.json'),
            JSON.stringify({ ...partial, revision: 1, updatedAt: '2026-09-10T17:59:34.505Z' })
        );
        await fs.writeFile(
            path.join(workspaceRoot, '.alma', 'presentations', complete.id, 'presentation.json'),
            JSON.stringify({ ...complete, revision: 30, updatedAt: '2026-09-10T18:12:41.815Z' })
        );

        await expect(findPresentationStateByOutputPath(workspaceRoot, outputPath)).resolves.toMatchObject({ id: complete.id, revision: 30 });
    });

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
