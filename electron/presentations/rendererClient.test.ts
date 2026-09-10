import { EventEmitter } from 'node:events';
import { afterEach, describe, expect, it, vi } from 'vitest';

const workerState = vi.hoisted(() => ({
    instance: null as (EventEmitter & { posted: unknown[] }) | null,
}));

vi.mock('node:worker_threads', () => ({
    Worker: class MockWorker extends EventEmitter {
        posted: unknown[] = [];

        constructor() {
            super();
            workerState.instance = this;
        }

        postMessage(message: unknown) {
            this.posted.push(message);
            if ((message as { type?: string }).type === 'shutdown') queueMicrotask(() => this.emit('message', { type: 'shutdown-complete' }));
        }

        async terminate() {
            return 0;
        }
    },
}));

import { renderPresentationOffMainThread, shutdownPresentationRenderer } from './rendererClient';

afterEach(() => {
    shutdownPresentationRenderer();
    workerState.instance = null;
});

describe('presentation renderer request scheduling', () => {
    it('drops superseded work from one preview surface and forwards only the newest result', async () => {
        const input = {
            rendererPath: '/renderer',
            presentationPath: '/deck.pptx',
            outputDir: '/preview',
            slideIds: ['one'],
            supersedeKey: 'surface-1',
        };
        const firstResult = renderPresentationOffMainThread(input).catch(error => error as Error);
        const secondResult = renderPresentationOffMainThread({ ...input, outputDir: '/preview-next' });

        await expect(firstResult).resolves.toMatchObject({ name: 'AbortError' });
        expect(workerState.instance?.posted).toEqual([
            expect.objectContaining({ id: 1, input: expect.not.objectContaining({ supersedeKey: expect.anything() }) }),
            { type: 'cancel', id: 1 },
            expect.objectContaining({ id: 2 }),
        ]);

        workerState.instance?.emit('message', { id: 2, ok: true, images: ['/preview-next/one.png'] });
        await expect(secondResult).resolves.toEqual(['/preview-next/one.png']);
    });
});
