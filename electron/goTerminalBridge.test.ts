import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { GoTerminalBridge, registerGoTerminalBridge, type GoTerminalHost } from './goTerminalBridge';

function makeHost(over: Partial<GoTerminalHost> = {}) {
    const broadcasts: Array<[string, unknown]> = [];
    const host: GoTerminalHost = {
        getWorkspaceById: id => (id === 'w1' ? { path: '/work/one' } : id === 'w2' ? { path: '/work/two', remoteHostId: 'h1' } : null),
        getThreadById: id => (id === 't1' ? { workspaceId: 'w1' } : id === 't0' ? { workspaceId: null } : null),
        buildRemoteTerminalArgs: (hostId, p) => ({ file: 'ssh', args: ['-t', hostId, `cd ${p}`] }),
        getInteractiveShell: () => '/bin/zsh',
        terminalEnv: () => ({ PATH: '/bin', TERM: 'xterm-256color', LANG: 'en_US.UTF-8' }),
        broadcastThreadSync: (event, data) => broadcasts.push([event, data]),
        platform: 'darwin',
        cwd: () => '/srv',
        home: () => '/Users/me',
        ...over,
    };
    return { host, broadcasts };
}

describe('GoTerminalBridge spec', () => {
    it('spawns the interactive shell in the workspace, with node-pty env additions', () => {
        const { host } = makeHost();
        const b = new GoTerminalBridge(host, vi.fn());
        expect(b.handle({ op: 'spec', for: 'create', workspaceId: 'w1', threadId: null })).toEqual({
            workspaceId: 'w1',
            remote: false,
            spec: { file: '/bin/zsh', args: [], cwd: '/work/one', env: ['PATH=/bin', 'TERM=xterm-256color', 'LANG=en_US.UTF-8', 'PWD=/work/one'] },
        });
        expect(b.handle({ op: 'spec', for: 'create', workspaceId: 'nope' })).toEqual({ notFound: true });
    });

    it('runs ssh from HOME for a remote workspace', () => {
        const { host } = makeHost();
        const b = new GoTerminalBridge(host, vi.fn());
        expect(b.handle({ op: 'spec', for: 'create', workspaceId: 'w2' })).toMatchObject({
            remote: true,
            spec: { file: 'ssh', args: ['-t', 'h1', 'cd /work/two'], cwd: '/Users/me' },
        });
    });

    it('leaves the env alone and resolves the cwd on Windows', () => {
        const { host } = makeHost({ platform: 'win32', getWorkspaceById: () => ({ path: 'C:\\w\\..\\x' }) });
        const b = new GoTerminalBridge(host, vi.fn());
        expect(b.handle({ op: 'spec', for: 'create', workspaceId: 'w' })).toMatchObject({
            spec: { cwd: 'C:\\x', env: ['PATH=/bin', 'TERM=xterm-256color', 'LANG=en_US.UTF-8'] },
        });
    });

    it("answers exec's resolution failures as the route did", () => {
        const { host } = makeHost();
        const b = new GoTerminalBridge(host, vi.fn());
        const none = { status: 400, body: { error: 'Provide sessionId, workspaceId, or a threadId whose thread has a workspace' } };
        expect(b.handle({ op: 'spec', for: 'exec', workspaceId: null, threadId: null })).toEqual(none);
        expect(b.handle({ op: 'spec', for: 'exec', workspaceId: null, threadId: 't0' })).toEqual(none);
        expect(b.handle({ op: 'spec', for: 'exec', workspaceId: 'zz', threadId: null })).toEqual({ status: 404, body: { error: 'Workspace zz not found' } });
        expect(b.handle({ op: 'spec', for: 'exec', workspaceId: null, threadId: 't1' })).toMatchObject({ workspaceId: 'w1', remote: false });
    });

    it('reports a throw as an error', () => {
        const { host } = makeHost({
            getInteractiveShell: () => {
                throw new Error('no shell');
            },
        });
        const b = new GoTerminalBridge(host, vi.fn());
        expect(b.handle({ op: 'spec', for: 'create', workspaceId: 'w1' })).toEqual({ error: 'no shell' });
    });
});

describe('GoTerminalBridge mirror', () => {
    it('broadcasts created and closed, and kills a thread’s sessions before returning', async () => {
        const { host, broadcasts } = makeHost();
        const post = vi.fn(async () => ({}));
        const b = new GoTerminalBridge(host, post);
        b.handle({ op: 'created', sessionId: 's1', workspaceId: 'w1', threadId: 't1', name: null, remote: false, broadcast: true });
        b.handle({ op: 'created', sessionId: 's2', workspaceId: 'w1', threadId: 't1', name: 'agent', remote: false, broadcast: false });
        b.handle({ op: 'created', sessionId: 's3', workspaceId: 'w1', threadId: null, name: null, remote: false, broadcast: false });
        expect(broadcasts).toEqual([['terminal_created', { threadId: 't1', workspaceId: 'w1', sessionId: 's1', name: null, remote: false }]]);
        broadcasts.length = 0;

        b.handle({ op: 'ended', sessionId: 's3' }); // no thread: no broadcast
        expect(b.killSessionsByThread('t1')).toBe(2);
        expect(broadcasts).toEqual([
            ['terminal_closed', { threadId: 't1', workspaceId: 'w1', sessionId: 's1' }],
            ['terminal_closed', { threadId: 't1', workspaceId: 'w1', sessionId: 's2' }],
        ]);
        expect(post).toHaveBeenCalledWith({ op: 'kill-thread', threadId: 't1' });
        // Go's own "ended" for the killed sessions arrives later: once only.
        b.handle({ op: 'ended', sessionId: 's1' });
        expect(broadcasts).toHaveLength(2);
        expect(b.sessions.size).toBe(0);
    });

    it('closes the phones’ terminal sockets through Go', () => {
        const post = vi.fn(async () => ({}));
        new GoTerminalBridge(makeHost().host, post).phoneShim().close(4001, 'phone removed');
        expect(post).toHaveBeenCalledWith({ op: 'close-phones', code: 4001, reason: 'phone removed' });
    });
});

describe('Node-side routes and POST /__alma_go/terminal', () => {
    let base = '';
    let server: import('node:http').Server;
    const post = vi.fn(async (body: any) => ({ status: 404, body: { error: 'Terminal session not found', echo: body } }));
    beforeAll(async () => {
        const bridge = new GoTerminalBridge(makeHost().host, post);
        const app = express();
        app.use(express.json());
        registerGoTerminalBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret', bridge);
        app.post('/api/terminal/:id/input', (req, res) => void bridge.forward('input', req, res));
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    });
    afterAll(() => server.close());

    it('refuses a caller without the secret', async () => {
        const res = await fetch(`${base}/__alma_go/terminal`, { method: 'POST' });
        expect(res.status).toBe(403);
    });

    it('answers an op', async () => {
        const res = await fetch(`${base}/__alma_go/terminal`, {
            method: 'POST',
            headers: { 'x-alma-go-secret': 's3cret', 'content-type': 'application/json' },
            body: JSON.stringify({ op: 'spec', for: 'create', workspaceId: 'nope' }),
        });
        expect(await res.json()).toEqual({ notFound: true });
    });

    it('forwards a route to Go and answers with its status and body', async () => {
        const res = await fetch(`${base}/api/terminal/abc/input?x=1`, {
            method: 'POST',
            headers: { 'content-type': 'application/json' },
            body: JSON.stringify({ data: 'ls\r' }),
        });
        expect(res.status).toBe(404);
        expect(await res.json()).toEqual({
            error: 'Terminal session not found',
            echo: { op: 'route', route: 'input', id: 'abc', query: { x: '1' }, body: { data: 'ls\r' } },
        });
    });
});
