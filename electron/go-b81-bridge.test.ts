import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerB81GoBridge } from './go-b81-bridge';

describe('local embeddings in go mode (B81)', () => {
    let base = '';
    let server: import('node:http').Server;
    const calls: string[] = [];
    const sent: unknown[] = [];

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB81GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', p => sent.push(p), {
            releaseForDelete: id => calls.push(`unload ${id}`),
            startDownload: (id, broadcast) => {
                calls.push(`download ${id}`);
                broadcast({ status: 'ready', modelId: id, progress: 100 });
            },
        });
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/local-embeddings`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret and a bad op', async () => {
        expect((await post({ op: 'unload', id: 'x' }, 'nope')).status).toBe(403);
        expect((await post({ op: 'nope', id: 'x' })).status).toBe(400);
        expect((await post({ op: 'unload' })).status).toBe(400);
        expect((await post({ op: 'download', id: 5 })).status).toBe(400);
        expect(calls).toEqual([]);
    });

    it('unloads and starts downloads, broadcasting progress', async () => {
        expect(await (await post({ op: 'unload', id: 'Xenova/all-MiniLM-L6-v2' })).json()).toEqual({ ok: true });
        expect(await (await post({ op: 'download', id: 'bge-small-en-v1.5' })).json()).toEqual({ ok: true });
        expect(calls).toEqual(['unload Xenova/all-MiniLM-L6-v2', 'download bge-small-en-v1.5']);
        expect(sent).toEqual([{ status: 'ready', modelId: 'bge-small-en-v1.5', progress: 100 }]);
    });
});
