import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerB98GoBridge } from './go-b98-bridge';

describe('window capture host in go mode (B98)', () => {
    let base = '';
    let server: import('node:http').Server;
    const calls: string[] = [];

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB98GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', {
            register: (url, token, session) => {
                calls.push(`set ${String(url)} ${String(token)}${session ? ` ${JSON.stringify(session)}` : ''}`);
                return url === 'http://bad' ? 'invalid url' : null;
            },
            drop: (url, token) => calls.push(`drop ${url} ${token}`),
        });
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/capture-host`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret and a bad op', async () => {
        expect((await post({ op: 'set', url: 'http://127.0.0.1:1', token: 'x' }, 'nope')).status).toBe(403);
        expect((await post({ op: 'nope' })).status).toBe(400);
        expect((await post({ op: 'drop', url: 5, token: 't' })).status).toBe(400);
        expect(calls).toEqual([]);
    });

    it('sets and drops the host', async () => {
        const tok = '0123456789abcdef';
        expect(await (await post({ op: 'set', url: 'http://127.0.0.1:9/', token: tok })).json()).toEqual({ ok: true, error: null });
        expect(await (await post({ op: 'set', url: 'http://bad', token: tok })).json()).toEqual({ ok: false, error: 'invalid url' });
        expect(await (await post({ op: 'drop', url: 'http://127.0.0.1:9', token: tok })).json()).toEqual({ ok: true });
        // The native app's graphical session (Linux) goes on with the host.
        expect(await (await post({ op: 'set', url: 'http://127.0.0.1:9', token: tok, session: { DISPLAY: ':1' } })).json()).toEqual({ ok: true, error: null });
        expect(calls).toEqual([
            `set http://127.0.0.1:9/ ${tok}`,
            `set http://bad ${tok}`,
            `drop http://127.0.0.1:9 ${tok}`,
            `set http://127.0.0.1:9 ${tok} {"DISPLAY":":1"}`,
        ]);
    });
});
