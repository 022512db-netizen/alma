import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerB83GoBridge } from './go-b83-bridge';

describe('herdr chat transcripts in go mode (B83)', () => {
    let base = '';
    let server: import('node:http').Server;
    let registered = true;

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB83GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', pane => {
            if (!registered) return null;
            if (pane === 'p1') return { path: '/h/.claude/projects/-r/abc.jsonl', format: 'claude', sessionId: 'abc' };
            if (pane === 'p2') return { error: 'no_agent_session' };
            return { error: 'pane_not_found' };
        });
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/herdr/transcript`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret and a bad body', async () => {
        expect((await post({ pane: 'p1' }, 'nope')).status).toBe(403);
        const bad = await post({ pane: 3 });
        expect(bad.status).toBe(400);
        expect(await bad.json()).toEqual({ error: 'bad bridge request' });
    });

    it('answers the file, the lookup error, or found:false', async () => {
        expect(await (await post({ pane: 'p1' })).json()).toEqual({ path: '/h/.claude/projects/-r/abc.jsonl', format: 'claude', sessionId: 'abc' });
        expect(await (await post({ pane: 'p2' })).json()).toEqual({ error: 'no_agent_session' });
        expect(await (await post({ pane: 'zz' })).json()).toEqual({ error: 'pane_not_found' });
        registered = false;
        expect(await (await post({ pane: 'p1' })).json()).toEqual({ found: false });
        registered = true;
    });
});
