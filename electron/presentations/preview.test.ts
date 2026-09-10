import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderPresentationPreview } from './preview';

const tempDirs: string[] = [];

afterEach(async () => {
    await Promise.all(tempDirs.splice(0).map(dir => fs.rm(dir, { recursive: true, force: true })));
});

describe('presentation preview cache', () => {
    it('renders once per immutable file revision and reuses complete cached pages', async () => {
        const root = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-pptx-preview-'));
        tempDirs.push(root);
        const presentationPath = path.join(root, 'deck.pptx');
        const rendererPath = path.join(root, 'soffice');
        const cacheRoot = path.join(root, 'cache');
        await fs.writeFile(presentationPath, 'revision one');
        await fs.writeFile(rendererPath, 'renderer');

        const inspect = vi.fn(async () => ({ slideCount: 2, colors: {}, layouts: [] }));
        const render = vi.fn(async (input: { outputDir: string; slideIds: string[]; pageIndexes?: number[] }) => {
            const indexes = input.pageIndexes ?? input.slideIds.map((_, index) => index);
            const outputs = indexes.map(index => path.join(input.outputDir, `${String(index + 1).padStart(3, '0')}-${input.slideIds[index]}.png`));
            await Promise.all(outputs.map((output, index) => fs.writeFile(output, `page ${indexes[index] + 1}`)));
            return outputs;
        });

        const first = await renderPresentationPreview({ presentationPath, rendererPath, cacheRoot }, { inspect, render });
        const second = await renderPresentationPreview({ presentationPath, rendererPath, cacheRoot }, { inspect, render });
        expect(first.cacheHit).toBe(false);
        expect(second.cacheHit).toBe(true);
        expect(second.images).toEqual(first.images);
        expect(render).toHaveBeenCalledTimes(1);

        await fs.writeFile(presentationPath, 'revision two is different');
        const third = await renderPresentationPreview({ presentationPath, rendererPath, cacheRoot }, { inspect, render });
        expect(third.cacheHit).toBe(false);
        expect(render).toHaveBeenCalledTimes(2);
        expect(third.images).not.toEqual(first.images);
    });

    it('caches a current-page refresh separately and retains the total slide count', async () => {
        const root = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-pptx-preview-page-'));
        tempDirs.push(root);
        const presentationPath = path.join(root, 'deck.pptx');
        const rendererPath = path.join(root, 'soffice');
        const cacheRoot = path.join(root, 'cache');
        await fs.writeFile(presentationPath, 'three slide revision');
        await fs.writeFile(rendererPath, 'renderer');

        const inspect = vi.fn(async () => ({ slideCount: 3, colors: {}, layouts: [] }));
        const render = vi.fn(async (input: { outputDir: string; slideIds: string[]; pageIndexes?: number[] }) => {
            const indexes = input.pageIndexes ?? input.slideIds.map((_, index) => index);
            const outputs = indexes.map(index => path.join(input.outputDir, `${String(index + 1).padStart(3, '0')}-${input.slideIds[index]}.png`));
            await Promise.all(outputs.map(output => fs.writeFile(output, 'page')));
            return outputs;
        });

        const controller = new AbortController();
        const first = await renderPresentationPreview(
            { presentationPath, rendererPath, cacheRoot, slideIndex: 1, supersedeKey: 'preview-surface-1', signal: controller.signal },
            { inspect, render }
        );
        const second = await renderPresentationPreview({ presentationPath, rendererPath, cacheRoot, slideIndex: 1 }, { inspect, render });

        expect(first.images.map(image => path.basename(image))).toEqual(['002-slide-2.png']);
        expect(first.slideCount).toBe(3);
        expect(second.cacheHit).toBe(true);
        expect(render).toHaveBeenCalledTimes(1);
        expect(render).toHaveBeenCalledWith(expect.objectContaining({ pageIndexes: [1], supersedeKey: 'preview-surface-1', signal: controller.signal }));
    });
});
