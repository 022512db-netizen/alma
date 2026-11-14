import { readFileSync } from 'node:fs';
import type { AddressInfo } from 'node:net';
import path from 'node:path';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerB84GoBridge } from './go-b84-bridge';


describe('reference search runtime in go mode (B84)', () => {
    let base = '';
    let server: import('node:http').Server;

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB84GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', {
            skills: async () => [
                { name: 'pdf', description: 'Read PDFs', source: 'bundled', enabled: true },
                { name: 'off', description: 'Disabled', source: 'user', enabled: false },
            ],
            mcpServers: () => [{ id: 'm1', name: 'files', status: 'connected', enabled: true }],
            mcpTools: name => (name === 'files' ? [{ name: 'read_file', description: 'Read a file' }, { name: 'bare' }] : []),
            memoryReady: () => false,
            timeZone: () => 'Asia/Shanghai',
        });
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/refs-search-runtime`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret and a bad body', async () => {
        expect((await post({ want: ['skills'] }, 'nope')).status).toBe(403);
        expect((await post({})).status).toBe(400);
        expect((await post({ want: [1] })).status).toBe(400);
    });

    it('answers only what was asked for', async () => {
        expect(await (await post({ want: ['timeZone', 'memory'] })).json()).toEqual({ memory: false, timeZone: 'Asia/Shanghai' });
        expect(await (await post({ want: ['skills', 'mcp'] })).json()).toEqual({
            skills: [{ name: 'pdf', description: 'Read PDFs', source: 'bundled' }],
            mcp: [
                {
                    id: 'm1',
                    name: 'files',
                    status: 'connected',
                    enabled: true,
                    description: null,
                    tools: [
                        { name: 'read_file', description: 'Read a file' },
                        { name: 'bare', description: null },
                    ],
                },
            ],
        });
    });

    it('keeps the Go module catalog in step with MODULE_CATALOG', () => {
        const src = readFileSync(path.join(__dirname, 'references/providers.ts'), 'utf8');
        const start = src.indexOf('export const MODULE_CATALOG');
        const body = src.slice(src.indexOf('[', start), src.indexOf('\n];\n', start) + 2);
        // eslint-disable-next-line no-new-func
        const catalog = new Function(`return ${body}`)() as Array<{ id: string; title: string; keywords: string; description: string; actions: string[] }>;
        const goCatalog = JSON.parse(readFileSync(path.join(__dirname, '../server-go/internal/refs/modules.json'), 'utf8'));
        expect(goCatalog).toEqual(catalog.map(m => ({ id: m.id, title: m.title, keywords: m.keywords, description: m.description, subtitle: m.actions[0] })));
    });
});
