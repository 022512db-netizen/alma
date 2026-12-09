import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerHerdrChromeOpenGoBridge } from './go-b88-bridge';

// G147: open-url's chromeOpen for herdr on Go, where Node runs no herdr service.
describe('herdr open-url in Chrome for herdr on Go (G147)', () => {
    let server: import('node:http').Server;
    let base = '';
    let chrome: { tabId: unknown } | Error | null = null;
    const log: string[] = [];

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerHerdrChromeOpenGoBridge(
            app,
            req => req.headers['x-alma-go-secret'] === 's3cret',
            async url => {
                log.push(url);
                if (chrome instanceof Error) throw chrome;
                return chrome;
            }
        );
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/herdr-chrome-open`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret, and a body without a url', async () => {
        expect((await post({ url: 'https://a.test/' }, 'nope')).status).toBe(403);
        const r = await post({ url: 3 });
        expect(r.status).toBe(400);
        expect(await r.json()).toEqual({ error: 'bad bridge request' });
        expect(log).toEqual([]);
    });

    it('opens the tab, or says the relay is not connected, or the error', async () => {
        expect(await (await post({ url: 'https://a.test/' })).json()).toEqual({ connected: false });
        chrome = { tabId: 12 };
        expect(await (await post({ url: 'https://a.test/' })).json()).toEqual({ connected: true, tabId: 12 });
        chrome = new Error('Chrome did not open a tab');
        expect(await (await post({ url: 'https://a.test/' })).json()).toEqual({ error: 'Chrome did not open a tab' });
        expect(log).toEqual(['https://a.test/', 'https://a.test/', 'https://a.test/']);
    });
});
