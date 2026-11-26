import fs from 'node:fs';
import type { AddressInfo } from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-toolcookies-'));
vi.mock('./headless/electron-shim', () => ({ app: { getPath: () => dir } }));

import express from 'express';
import { registerToolCookieGoBridge, toolCookieJar } from './toolCookieJar';

const file = path.join(dir, 'tool-cookies.json');

afterAll(() => fs.rmSync(dir, { recursive: true, force: true }));

describe('toolCookieJar.invalidate', () => {
    it('rereads tool-cookies.json after another writer replaced it', () => {
        toolCookieJar.set([{ name: 'a', value: '1', domain: 'example.com' }]);
        expect(toolCookieJar.headerFor('https://example.com/')).toBe('a=1');
        // Another process (the Go server) rewrites the file.
        fs.writeFileSync(file, JSON.stringify([{ name: 'b', value: '2', domain: 'example.com', path: '/', secure: false, httpOnly: false, hostOnly: true, sameSite: 'unspecified' }]));
        expect(toolCookieJar.headerFor('https://example.com/')).toBe('a=1');
        toolCookieJar.invalidate();
        expect(toolCookieJar.headerFor('https://example.com/')).toBe('b=2');
    });
});

describe('POST /__alma_go/tool-cookies', () => {
    let base = '';
    let server: import('node:http').Server;
    const jar = { invalidate: vi.fn() };
    beforeAll(async () => {
        const app = express();
        registerToolCookieGoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', jar);
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    it('refuses a caller without the secret', async () => {
        const res = await fetch(`${base}/__alma_go/tool-cookies`, { method: 'POST' });
        expect(res.status).toBe(403);
        expect(jar.invalidate).not.toHaveBeenCalled();
    });

    it('drops the jar for the Go server', async () => {
        const res = await fetch(`${base}/__alma_go/tool-cookies`, { method: 'POST', headers: { 'x-alma-go-secret': 's3cret' } });
        expect(res.status).toBe(200);
        expect(await res.json()).toEqual({ ok: true });
        expect(jar.invalidate).toHaveBeenCalledTimes(1);
    });
});
