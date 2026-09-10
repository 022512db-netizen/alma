import { describe, expect, it, vi } from 'vitest';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { extractAsyncImageResult, generateImageAsynchronously } from './async-image-generation';

const json = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), {
        status,
        headers: { 'content-type': 'application/json' },
    });

describe('generateImageAsynchronously', () => {
    it('submits and polls a ModelScope task with the required headers', async () => {
        const fetch = vi
            .fn()
            .mockResolvedValueOnce(json({ task_id: 'ms-task' }))
            .mockResolvedValueOnce(json({ task_status: 'RUNNING' }))
            .mockResolvedValueOnce(json({ task_status: 'SUCCEED', output_images: ['https://cdn.example/ms.png'] }));
        const sleep = vi.fn(async () => {});

        await expect(
            generateImageAsynchronously({
                baseURL: 'https://api-inference.modelscope.cn/v1',
                apiKey: 'secret',
                body: { model: 'org/model', prompt: 'cat' },
                fetch,
                sleep,
            })
        ).resolves.toEqual({ url: 'https://cdn.example/ms.png' });

        expect(fetch).toHaveBeenNthCalledWith(
            1,
            'https://api-inference.modelscope.cn/v1/images/generations',
            expect.objectContaining({
                method: 'POST',
                headers: expect.objectContaining({
                    'X-ModelScope-Async-Mode': 'true',
                    'X-ModelScope-Task-Type': 'image_generation',
                }),
            })
        );
        expect(fetch).toHaveBeenNthCalledWith(2, 'https://api-inference.modelscope.cn/v1/tasks/ms-task', expect.objectContaining({ method: 'GET' }));
    });

    it('polls a ToAPIs-style task and extracts result.data', async () => {
        const fetch = vi
            .fn()
            .mockResolvedValueOnce(json({ id: 'task_123', object: 'generation.task', status: 'queued' }))
            .mockResolvedValueOnce(json({ status: 'completed', result: { type: 'image', data: [{ url: 'https://cdn.example/toapis.jpg' }] } }));

        await expect(
            generateImageAsynchronously({
                baseURL: 'https://toapis.com/v1/',
                apiKey: 'secret',
                body: { model: 'gpt-image-2', prompt: 'cat' },
                fetch,
                sleep: async () => {},
            })
        ).resolves.toEqual({ url: 'https://cdn.example/toapis.jpg' });

        expect(fetch).toHaveBeenLastCalledWith('https://toapis.com/v1/images/generations/task_123', expect.objectContaining({ method: 'GET' }));
    });

    it('completes a real HTTP submit-and-poll round trip', async () => {
        const requests: Array<{ method?: string; url?: string; authorization?: string }> = [];
        const server = createServer((request, response) => {
            requests.push({ method: request.method, url: request.url, authorization: request.headers.authorization });
            response.setHeader('content-type', 'application/json');
            if (request.method === 'POST' && request.url === '/v1/images/generations') {
                response.end(JSON.stringify({ id: 'live-task', status: 'queued' }));
                return;
            }
            if (request.method === 'GET' && request.url === '/v1/images/generations/live-task') {
                response.end(JSON.stringify({ status: 'completed', result: { data: [{ b64_json: 'aW1hZ2U=' }] } }));
                return;
            }
            response.statusCode = 404;
            response.end(JSON.stringify({ error: 'not found' }));
        });
        await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));

        try {
            const { port } = server.address() as AddressInfo;
            await expect(
                generateImageAsynchronously({
                    baseURL: `http://127.0.0.1:${port}/v1`,
                    apiKey: 'live-secret',
                    body: { model: 'image-model', prompt: 'cat' },
                    fetch,
                    initialDelayMs: 0,
                    pollIntervalMs: 0,
                })
            ).resolves.toEqual({ b64Json: 'aW1hZ2U=', mimeType: 'image/png' });
        } finally {
            await new Promise<void>((resolve, reject) => server.close(error => (error ? reject(error) : resolve())));
        }

        expect(requests).toEqual([
            { method: 'POST', url: '/v1/images/generations', authorization: 'Bearer live-secret' },
            { method: 'GET', url: '/v1/images/generations/live-task', authorization: 'Bearer live-secret' },
        ]);
    });

    it('surfaces a terminal provider failure instead of polling forever', async () => {
        const fetch = vi
            .fn()
            .mockResolvedValueOnce(json({ id: 'task_123', status: 'queued' }))
            .mockResolvedValueOnce(json({ status: 'failed', error: { message: 'content rejected' } }));

        await expect(
            generateImageAsynchronously({
                baseURL: 'https://toapis.com/v1',
                apiKey: 'secret',
                body: { model: 'image-model', prompt: 'cat' },
                fetch,
                sleep: async () => {},
            })
        ).rejects.toThrow('content rejected');
    });

    it('surfaces a failed submission without polling', async () => {
        const fetch = vi.fn().mockResolvedValue(json({ id: 'task-failed', status: 'failed', error: { message: 'quota exceeded' } }));

        await expect(
            generateImageAsynchronously({
                baseURL: 'https://toapis.com/v1',
                apiKey: 'secret',
                body: { model: 'image-model', prompt: 'cat' },
                fetch,
                sleep: async () => {},
            })
        ).rejects.toThrow('quota exceeded');

        expect(fetch).toHaveBeenCalledTimes(1);
    });

    it('accepts immediate image responses when an async-compatible proxy completes inline', async () => {
        const fetch = vi.fn().mockResolvedValueOnce(json({ data: [{ b64_json: 'YWJj', mime_type: 'image/webp' }] }));

        await expect(
            generateImageAsynchronously({
                baseURL: 'https://proxy.example/v1',
                apiKey: 'secret',
                body: { model: 'image-model', prompt: 'cat' },
                fetch,
            })
        ).resolves.toEqual({ b64Json: 'YWJj', mimeType: 'image/webp' });
    });
});

describe('extractAsyncImageResult', () => {
    it('supports URL objects returned in ModelScope output_images', () => {
        expect(extractAsyncImageResult({ output_images: [{ url: 'https://cdn.example/image.png' }] })).toEqual({
            url: 'https://cdn.example/image.png',
        });
    });
});
