import fs from 'node:fs';
import type { AddressInfo } from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

// go-bridge(rearview ledger): while the Go server owns the ledger, Node
// forwards its chain marks in call order and asks Go before it reads.
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-rearview-go-'));
const notified: string[] = [];
vi.mock('./headless/electron-shim', () => ({
    app: { getPath: () => dir },
    Notification: class {
        static isSupported() {
            return true;
        }
        constructor(private o: { body: string }) {}
        show() {
            notified.push(this.o.body);
        }
    },
}));

import express from 'express';
import { rearview, registerRearviewGoBridge } from './rearview';

afterAll(() => fs.rmSync(dir, { recursive: true, force: true }));

describe('rearview.useGoServer', () => {
    const goDir = path.join(dir, 'go-rearview');
    const sent: Record<string, unknown>[] = [];
    let release: () => void = () => {};
    const gate = new Promise<void>(r => (release = r));

    beforeAll(() => {
        fs.mkdirSync(goDir, { recursive: true });
        fs.writeFileSync(path.join(goDir, 'ledger.jsonl'), JSON.stringify({ i: 'rv_a', t: '2026-11-19T00:00Z', c: 'turn>bash', m: '✓' }) + '\n');
        rearview.useGoServer(async body => {
            // The first mark is slow: the later ones must still land after it.
            if (sent.length === 0) await gate;
            sent.push(body);
            if (body.op === 'sync') return { enabled: true, dir: goDir, count: 1, lastMilestone: 0 };
            return { ok: true };
        });
    });

    it('forwards begin, visit and end in call order, waypoints checked first', async () => {
        rearview.begin('k', 'turn', 'thread-1');
        rearview.visit('k', 'bash', '!');
        rearview.visit('k', 'not-a-waypoint' as never, '✓');
        rearview.end('k', '✓');
        const reading = rearview.syncFromGo();
        release();
        await reading;
        expect(sent).toEqual([
            { op: 'begin', key: 'k', root: 'turn', threadId: 'thread-1' },
            { op: 'visit', key: 'k', waypoint: 'bash', mark: '!' },
            { op: 'end', key: 'k', mark: '✓' },
            { op: 'sync' },
        ]);
        // Nothing is written on this side.
        expect(fs.existsSync(path.join(dir, 'rearview', 'ledger.jsonl'))).toBe(false);
    });

    it('reads the folder and count Go answered', async () => {
        await rearview.syncFromGo();
        expect(rearview.readEntries(10).map(e => e.i)).toEqual(['rv_a']);
        expect(rearview.status()).toMatchObject({ count: 1, lastMilestone: 0 });
    });

    it('forwards the milestone ack', async () => {
        sent.length = 0;
        rearview.ackMilestone();
        await rearview.syncFromGo();
        expect(sent).toEqual([{ op: 'ack' }, { op: 'sync' }]);
    });
});

describe('POST /__alma_go/rearview/milestone', () => {
    let base = '';
    let server: import('node:http').Server;
    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerRearviewGoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret');
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/rearview/milestone`, {
            method: 'POST',
            headers: { 'x-alma-go-secret': secret, 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });

    it('shows the notification for the ledger Go owns', async () => {
        expect((await post({ hit: 100 }, 'wrong')).status).toBe(403);
        expect((await post({})).status).toBe(400);
        expect(notified).toEqual([]);
        const res = await post({ hit: 100 });
        expect(await res.json()).toEqual({ ok: true });
        expect(notified).toHaveLength(1);
        expect(notified[0]).toContain('100');
    });
});
