import type { AddressInfo } from 'node:net';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

vi.mock('../database-sqlite', () => ({ databaseService: {} }));
vi.mock('./email-manager', () => ({
    emailChannelManager: { syncRunners: vi.fn() },
    parseInboxAttachments: vi.fn(),
    parseInboxDraft: vi.fn(),
    parseMailForGo: vi.fn(),
    notifyNewMail: vi.fn(),
}));

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import express from 'express';
import { registerEmailGoBridge } from './email-api';

const deps = { parse: vi.fn(async (source: Buffer) => ({ subject: source.toString() })), notify: vi.fn() };

describe('POST /__alma_go/email-sync', () => {
    let base = '';
    let server: import('node:http').Server;
    const manager = { syncRunners: vi.fn() };
    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerEmailGoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', manager, deps);
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    it('refuses a caller without the secret', async () => {
        const res = await fetch(`${base}/__alma_go/email-sync`, { method: 'POST' });
        expect(res.status).toBe(403);
        expect(manager.syncRunners).not.toHaveBeenCalled();
    });

    it('syncs the runners for the Go server', async () => {
        const res = await fetch(`${base}/__alma_go/email-sync`, { method: 'POST', headers: { 'x-alma-go-secret': 's3cret' } });
        expect(res.status).toBe(200);
        expect(await res.json()).toEqual({ ok: true });
        expect(manager.syncRunners).toHaveBeenCalledTimes(1);
    });

    it('reports a sync failure', async () => {
        manager.syncRunners.mockImplementationOnce(() => {
            throw new Error('Database not initialized');
        });
        const res = await fetch(`${base}/__alma_go/email-sync`, { method: 'POST', headers: { 'x-alma-go-secret': 's3cret' } });
        expect(res.status).toBe(500);
        expect(await res.json()).toEqual({ error: 'Database not initialized' });
    });
});

describe('POST /__alma_go/email (B15)', () => {
    let base = '';
    let server: import('node:http').Server;
    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerEmailGoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', { syncRunners: vi.fn() }, deps);
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());
    const call = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/email`, { method: 'POST', headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret }, body: JSON.stringify(body) });

    it('refuses a caller without the secret', async () => {
        const res = await call({ op: 'notify', accountName: 'a', mails: [] }, 'nope');
        expect(res.status).toBe(403);
        expect(deps.notify).not.toHaveBeenCalled();
    });

    it('parses the file Go wrote', async () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'alma-mail-')), 'm.eml');
        fs.writeFileSync(file, 'raw mail');
        const res = await call({ op: 'parse', path: file });
        expect(res.status).toBe(200);
        expect(await res.json()).toEqual({ subject: 'raw mail' });
        expect(deps.parse.mock.calls[0][0].toString()).toBe('raw mail');
    });

    it('a missing file is a 500, which Go retries later', async () => {
        const res = await call({ op: 'parse', path: path.join(os.tmpdir(), 'alma-mail-missing-xyz.eml') });
        expect(res.status).toBe(500);
    });

    it('notifies with the account name and the batch', async () => {
        const mails = [{ from: 'Ann <a@test>', subject: 'hi' }];
        const res = await call({ op: 'notify', accountName: 'Work', mails });
        expect(res.status).toBe(200);
        expect(deps.notify).toHaveBeenCalledWith({ name: 'Work' }, mails);
    });

    it('an unknown op is a 400', async () => {
        expect((await call({ op: 'compose' })).status).toBe(400);
    });
});
