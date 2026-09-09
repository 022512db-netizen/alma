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
        const render = vi.fn(async (input: { outputDir: string; slideIds: string[] }) => {
            const outputs = input.slideIds.map((id, index) => path.join(input.outputDir, `${String(index + 1).padStart(3, '0')}-${id}.png`));
            await Promise.all(outputs.map((output, index) => fs.writeFile(output, `page ${index + 1}`)));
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
});
