import fs from 'node:fs';
import type { AddressInfo } from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-rearview-'));
vi.mock('./headless/electron-shim', () => ({ app: { getPath: () => dir }, Notification: { isSupported: () => false } }));

import express from 'express';
import { rearview, registerRearviewGoBridge } from './rearview';

const ledger = path.join(dir, 'rearview', 'ledger.jsonl');

afterAll(() => fs.rmSync(dir, { recursive: true, force: true }));

describe('rearview.syncForReader', () => {
    it('writes the queued lines out and answers the in-memory count', () => {
        const first = rearview.syncForReader();
        expect(first).toEqual({ enabled: true, dir: path.join(dir, 'rearview'), count: 0, lastMilestone: 0 });
        rearview.begin('k', 'turn', 'thread-1');
        rearview.visit('k', 'bash', '!');
        rearview.end('k', '✓');
        // Queued for the 500 ms flush timer: not in the file yet.
        expect(fs.existsSync(ledger)).toBe(false);
        expect(rearview.syncForReader()).toMatchObject({ count: 1, lastMilestone: 0 });
        const lines = fs.readFileSync(ledger, 'utf8').split('\n').filter(Boolean);
        expect(lines).toHaveLength(1);
        expect(JSON.parse(lines[0])).toMatchObject({ c: 'turn>bash!', m: '✓', x: { threadId: 'thread-1' } });
        expect(JSON.parse(fs.readFileSync(path.join(dir, 'rearview', 'meta.json'), 'utf8'))).toEqual({ count: 1, lastMilestone: 0 });
    });
});

describe('rearview meta.json', () => {
    it('keeps the acked milestone when the next lines are flushed', () => {
        rearview.ackMilestone();
        const meta = path.join(dir, 'rearview', 'meta.json');
        expect(JSON.parse(fs.readFileSync(meta, 'utf8'))).toMatchObject({ ackedMilestone: 0 });
        fs.writeFileSync(meta, JSON.stringify({ count: 1, lastMilestone: 0, ackedMilestone: 100 }));
        rearview.begin('k2', 'turn');
        rearview.end('k2', '✓');
        rearview.syncForReader();
        expect(JSON.parse(fs.readFileSync(meta, 'utf8'))).toEqual({ count: 2, lastMilestone: 0, ackedMilestone: 100 });
        expect(rearview.status().pendingMilestoneAck).toBe(false);
    });
});

describe('POST /__alma_go/rearview', () => {
    let base = '';
    let server: import('node:http').Server;
    const fake = {
        syncForReader: vi.fn(() => ({ enabled: true, dir: '/d', count: 7, lastMilestone: 0 })),
        begin: vi.fn(),
        visit: vi.fn(),
        end: vi.fn(),
    };
    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerRearviewGoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', fake);
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    it('refuses a caller without the secret', async () => {
        const res = await fetch(`${base}/__alma_go/rearview`, { method: 'POST' });
        expect(res.status).toBe(403);
        expect(fake.syncForReader).not.toHaveBeenCalled();
    });

    it('answers the ledger state', async () => {
        const res = await fetch(`${base}/__alma_go/rearview`, { method: 'POST', headers: { 'x-alma-go-secret': 's3cret' } });
        expect(res.status).toBe(200);
        expect(await res.json()).toEqual({ enabled: true, dir: '/d', count: 7, lastMilestone: 0 });
    });

    const chain = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/rearview/chain`, {
            method: 'POST',
            headers: { 'x-alma-go-secret': secret, 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });

    it('marks a chain for a run Go owns', async () => {
        expect((await chain({ op: 'begin', key: 'support:s1', root: 'support' })).status).toBe(200);
        expect((await chain({ op: 'visit', key: 'support:s1', waypoint: 'provider', mark: '✓' })).status).toBe(200);
        const res = await chain({ op: 'end', key: 'support:s1', mark: '!' });
        expect(await res.json()).toEqual({ ok: true });
        expect(fake.begin).toHaveBeenCalledWith('support:s1', 'support');
        expect(fake.visit).toHaveBeenCalledWith('support:s1', 'provider', '✓');
        expect(fake.end).toHaveBeenCalledWith('support:s1', '!');
    });

    it('refuses a bad chain op or a caller without the secret', async () => {
        expect((await chain({ op: 'begin', key: 'k', root: 'nope' })).status).toBe(400);
        expect((await chain({ op: 'end', key: 'k', mark: 'x' })).status).toBe(400);
        expect((await chain({ op: 'visit', mark: '✓', waypoint: 'provider' })).status).toBe(400);
        expect((await chain({ op: 'begin', key: 'k', root: 'support' }, 'wrong')).status).toBe(403);
        expect(fake.begin).toHaveBeenCalledTimes(1);
    });
});
