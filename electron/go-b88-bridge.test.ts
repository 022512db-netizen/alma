import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';

import { registerB88GoBridge } from './go-b88-bridge';
import type { HerdrB88Ops } from './herdr';
import { HerdrRpcError } from './herdr/client';

describe('herdr service state for the Go herdr routes (B88)', () => {
    let base = '';
    let server: import('node:http').Server;
    let registered = true;
    const log: unknown[][] = [];
    let attachments: HerdrB88Ops['turnAttachments'] = null;
    let setup: HerdrB88Ops['setup'] = null;
    let rows: Awaited<ReturnType<HerdrB88Ops['windows']>> | Error = null;
    let chrome: { tabId: unknown } | null | Error = null;

    const ops: HerdrB88Ops = {
        online: () => false,
        whyOffline: () => 'herdr is not installed',
        host: () => 'Test Mac',
        snapshot: () => ({ panes: [{ pane_id: 'p1', label: '\ud800' }] }),
        followed: () => ['p1'],
        call: async (method, params, timeoutMs) => {
            log.push(['call', method, params, timeoutMs]);
            if (method === 'ping') return { version: '1' };
            if (method === 'none') return undefined;
            if (method === 'boom') throw new HerdrRpcError('busy', 'in a turn');
            throw new Error('socket closed');
        },
        kick: () => log.push(['kick']),
        restarting: (pane: string, on: boolean) => log.push(['restarting', pane, on]),
        watch: w => log.push(['watch', w]),
        unwatch: p => log.push(['unwatch', p]),
        follows: () => true,
        followerOf: t => (t === 'main' ? 'main' : null),
        get turnAttachments() {
            return attachments;
        },
        registerActivity: (t, e) => log.push(['activity', t, e]),
        unregisterActivity: t => log.push(['activity-off', t]),
        get setup() {
            return setup;
        },
        windows: async () => {
            if (rows instanceof Error) throw rows;
            return rows;
        },
        chromeOpen: async url => {
            log.push(['chrome', url]);
            if (chrome instanceof Error) throw chrome;
            return chrome;
        },
        localPanes: () => [{ pane: 'p1', cwd: '/w/a' }],
        localCwdOf: pane => (pane === 'p1' ? '/w/a' : null),
    };

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB88GoBridge(
            app,
            req => req.headers['x-alma-go-secret'] === 's3cret',
            () => (registered ? ops : null)
        );
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/herdr/b88`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });
    const json = async (body: unknown) => (await post(body)).json();

    it('refuses a caller without the secret, and bad ops', async () => {
        expect((await post({ op: 'state' }, 'nope')).status).toBe(403);
        for (const body of [{ op: 'nope' }, { op: 'call' }, { op: 'unwatch', pane: 1 }, { op: 'watch', watch: { paneId: 'p' } }, { op: 'activity', token: 'x', environment: 'x' }]) {
            const r = await post(body);
            expect(r.status).toBe(400);
            expect(await r.json()).toEqual({ error: 'bad bridge request' });
        }
    });

    it('answers found:false before the herdr routes are registered', async () => {
        registered = false;
        expect(await json({ op: 'state' })).toEqual({ found: false });
        registered = true;
    });

    it('reads the state, the snapshot as JSON text', async () => {
        expect(await json({ op: 'state' })).toEqual({ found: true, online: false, why: 'herdr is not installed' });
        const all = await (await post({ op: 'state', snapshot: true, followed: true, host: true })).text();
        expect(all).toBe(
            '{"found":true,"online":false,"why":"herdr is not installed","snapshot":"{\\"panes\\":[{\\"pane_id\\":\\"p1\\",\\"label\\":\\"\\\\ud800\\"}]}","followed":["p1"],"host":"Test Mac"}'
        );
        expect((await json({ op: 'snapshot' })).snapshot).toBe('{"panes":[{"pane_id":"p1","label":"\\ud800"}]}');
    });

    it('makes a hub call and says how it failed', async () => {
        log.length = 0;
        expect(await json({ op: 'call', method: 'ping', params: {}, timeoutMs: 3000 })).toEqual({ found: true, result: '{"version":"1"}' });
        expect(await json({ op: 'call', method: 'none', params: { a: 1 } })).toEqual({ found: true });
        expect(await json({ op: 'call', method: 'boom' })).toEqual({ found: true, error: { rpc: true, code: 'busy', message: 'in a turn', text: 'Error: in a turn' } });
        expect(await json({ op: 'call', method: 'x' })).toEqual({ found: true, error: { rpc: false, code: null, message: 'socket closed', text: 'Error: socket closed' } });
        expect(log[0]).toEqual(['call', 'ping', {}, 3000]);
        expect(log[1]).toEqual(['call', 'none', { a: 1 }, undefined]);
    });

    it('changes the followed chats, the kick and the Live Activity', async () => {
        log.length = 0;
        const watch = { paneId: 'p1', threadId: 'main', task: 't', workspace: 'w', workspaceId: 'w1', agent: 'claude' };
        expect(await json({ op: 'watch', watch })).toEqual({ found: true });
        expect(await json({ op: 'unwatch', pane: 'p1' })).toEqual({ found: true });
        expect(await json({ op: 'kick' })).toEqual({ found: true });
        expect(await json({ op: 'restarting', pane: 'p1', on: true })).toEqual({ found: true });
        expect(await json({ op: 'restarting', pane: 'p1', on: false })).toEqual({ found: true });
        expect(await json({ op: 'activity', token: 'ab', environment: 'development' })).toEqual({ found: true });
        expect(await json({ op: 'activity-off' })).toEqual({ found: true });
        expect(await json({ op: 'activity-off', token: 'ab' })).toEqual({ found: true });
        expect(log).toEqual([['watch', watch], ['unwatch', 'p1'], ['kick'], ['restarting', 'p1', true], ['restarting', 'p1', false], ['activity', 'ab', 'development'], ['activity-off', undefined], ['activity-off', 'ab']]);
    });

    it('names the follower and the turn attachments', async () => {
        expect(await json({ op: 'follower', thread: 'main' })).toEqual({ found: true, stops: true, follower: 'main' });
        expect(await json({ op: 'follower', thread: 'other' })).toEqual({ found: true, stops: true, follower: null });
        expect(await json({ op: 'follower', thread: '' })).toEqual({ found: true, stops: true, follower: null });
        expect(await json({ op: 'attachments', thread: 't' })).toEqual({ found: true, has: false });
        attachments = async (t, m) => {
            if (m === 'bad') throw new Error('no such message');
            return [{ path: `/a/${t}`, mediaType: 'image/png', size: 3 }];
        };
        expect(await json({ op: 'attachments', thread: 't', message: 'm' })).toEqual({ found: true, has: true, attachments: [{ path: '/a/t', mediaType: 'image/png', size: 3 }] });
        expect(await json({ op: 'attachments', thread: 't', message: 'bad' })).toEqual({ found: true, has: true, error: 'no such message' });
        attachments = null;
    });

    it('reads and drives Herdr Core setup (B100)', async () => {
        expect((await post({ op: 'setup', action: 'nope' })).status).toBe(400);
        expect(await json({ op: 'setup', action: 'state' })).toEqual({ found: true, has: false });
        let phase = 'missing';
        setup = {
            state: () => ({ phase, version: null }) as never,
            install: async () => {
                phase = 'installed';
                return true;
            },
            start: async () => false,
        };
        expect(await json({ op: 'setup', action: 'state' })).toEqual({ found: true, has: true, online: false, state: '{"phase":"missing","version":null}' });
        expect(await json({ op: 'setup', action: 'install' })).toEqual({ found: true, has: true, ok: true, online: false, state: '{"phase":"installed","version":null}' });
        expect(await json({ op: 'setup', action: 'start' })).toEqual({ found: true, has: true, ok: false, online: false, state: '{"phase":"installed","version":null}' });
        setup = null;
    });

    it('lists the windows and opens a Chrome tab for open-url (B100)', async () => {
        expect(await json({ op: 'windows' })).toEqual({ found: true, rows: null });
        rows = [{ id: 7, app: 'Safari', title: 'x', focused: true } as never];
        expect(await json({ op: 'windows' })).toEqual({ found: true, rows: [{ id: 7, app: 'Safari', title: 'x', focused: true }] });
        rows = new Error('helper died');
        expect(await json({ op: 'windows' })).toEqual({ found: true, rows: null });
        rows = null;
        log.length = 0;
        expect((await post({ op: 'chrome-open' })).status).toBe(400);
        expect(await json({ op: 'chrome-open', url: 'https://a.test/' })).toEqual({ found: true, connected: false });
        chrome = { tabId: 12 };
        expect(await json({ op: 'chrome-open', url: 'https://a.test/' })).toEqual({ found: true, connected: true, tabId: 12 });
        chrome = new Error('relay gone');
        expect(await json({ op: 'chrome-open', url: 'https://a.test/' })).toEqual({ found: true, error: 'relay gone' });
        chrome = null;
        expect(log).toEqual([['chrome', 'https://a.test/'], ['chrome', 'https://a.test/'], ['chrome', 'https://a.test/']]);
    });

    it("lists this computer's panes and a pane's folder for the PR routes", async () => {
        expect(await json({ op: 'local-panes' })).toEqual({ found: true, panes: [{ pane: 'p1', cwd: '/w/a' }] });
        expect(await json({ op: 'local-cwd', pane: 'p1' })).toEqual({ found: true, cwd: '/w/a' });
        expect(await json({ op: 'local-cwd', pane: 'remote' })).toEqual({ found: true, cwd: null });
        expect((await post({ op: 'local-cwd' })).status).toBe(400);
    });
});
