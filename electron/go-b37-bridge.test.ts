import type { AddressInfo } from 'node:net';
import express from 'express';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

vi.mock('./database-sqlite', () => ({ databaseService: {} }));
vi.mock('./headless/electron-shim', () => ({ app: { isPackaged: false, getAppPath: () => process.cwd() } }));

import { registerB37GoBridge } from './go-b37-bridge';
import { runInLlmSession } from './llm-session';
import { chromeRelayClickTool, chromeRelayListTabsTool } from './tools/chromeRelay';
import { chromeRelayManager } from './tools/chromeRelayManager';

describe('Chrome Relay in go mode (B37)', () => {
    let base = '';
    let server: import('node:http').Server;
    const posts: Array<Record<string, unknown>> = [];
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    let answer: (body: Record<string, unknown>) => any = () => ({});

    beforeAll(async () => {
        const app = express();
        app.use(express.json());
        registerB37GoBridge(app, req => req.headers['x-alma-go-secret'] === 's3cret');
        server = await new Promise(resolve => {
            const s = app.listen(0, '127.0.0.1', () => resolve(s));
        });
        base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
        answer = body => (body.op === 'state' ? { seq: 0, connected: false, attachedTabs: [] } : {});
        chromeRelayManager.useGoServer(async body => {
            posts.push(body as Record<string, unknown>);
            return answer(body as Record<string, unknown>);
        });
    });
    afterAll(() => server.close());

    const post = (body: unknown, secret = 's3cret') =>
        fetch(`${base}/__alma_go/chrome-relay`, {
            method: 'POST',
            headers: { 'content-type': 'application/json', 'x-alma-go-secret': secret },
            body: JSON.stringify(body),
        });

    it('refuses a caller without the secret, and an unknown op', async () => {
        expect((await post({ op: 'state' }, 'nope')).status).toBe(403);
        expect((await post({ op: 'nope' })).status).toBe(400);
    });

    it("mirrors Go's connection state, dropping an older push", async () => {
        expect(posts[0]).toEqual({ op: 'state' });
        expect((await post({ op: 'state', seq: 3, connected: true, attachedTabs: [7] })).status).toBe(200);
        expect(chromeRelayManager.isConnected()).toBe(true);
        expect(chromeRelayManager.getAttachedTabs()).toEqual([7]);
        await post({ op: 'state', seq: 2, connected: false, attachedTabs: [] });
        expect(chromeRelayManager.isConnected()).toBe(true);
        await post({ op: 'state', seq: 4, connected: false, attachedTabs: [] });
        expect(chromeRelayManager.isConnected()).toBe(false);
    });

    it('answers where the bundled extension is', async () => {
        const body = (await (await post({ op: 'extension-source' })).json()) as { path: string };
        expect(typeof body.path).toBe('string');
        expect(body.path.endsWith('chrome-extension')).toBe(true);
    });

    it('sends requests through Go', async () => {
        answer = body => (body.method === 'tabs.list' ? { result: [{ id: 1, url: 'https://a.test', title: 'A' }] } : { error: 'Chrome extension is not connected' });
        expect(await chromeRelayManager.listTabs()).toEqual([{ id: 1, url: 'https://a.test', title: 'A' }]);
        expect(posts.at(-1)).toEqual({ op: 'request', method: 'tabs.list', params: {} });
        await expect(chromeRelayManager.sendRequest('debugger.detach', { tabId: 1 })).rejects.toThrow('Chrome extension is not connected');
        expect(posts.at(-1)).toEqual({ op: 'request', method: 'debugger.detach', params: { tabId: 1 } });
    });

    it("says whose an agent's call is, and leaves a person's unnamed", async () => {
        answer = body => (body.op === 'element' ? { result: { success: true } } : { result: [] });
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const opts = { toolCallId: 'c', messages: [], context: {} } as any;
        await runInLlmSession('chat-1', () => chromeRelayListTabsTool.execute!({}, opts));
        expect(posts.at(-1)).toMatchObject({ op: 'request', method: 'tabs.list', session: 'chat-1' });
        await runInLlmSession('chat-1', () => chromeRelayClickTool.execute!({ tabId: 1, selector: '#a' }, opts));
        expect(posts.at(-1)).toMatchObject({ op: 'element', name: 'click', session: 'chat-1' });
        await chromeRelayListTabsTool.execute!({}, opts);
        expect(posts.at(-1)).toMatchObject({ session: 'alma' });
        await runInLlmSession('chat-1', () => chromeRelayManager.listTabs());
        expect(posts.at(-1)!.session).toBeUndefined();
    });

    it('leaves the token and the extension folder to Go', async () => {
        expect(chromeRelayManager.validateToken('anything')).toBe(false);
        expect(() => chromeRelayManager.getToken()).toThrow(/Go server/);
        expect(() => chromeRelayManager.generateToken()).toThrow(/Go server/);
        expect(() => chromeRelayManager.getExtensionPath()).toThrow(/Go server/);
        answer = body => (body.op === 'token' ? { token: 'gotok' } : { status: 500, body: { error: 'x', code: 'CHROME_NOT_FOUND' } });
        expect(await chromeRelayManager.getTokenAsync()).toBe('gotok');
        expect(await chromeRelayManager.goRoute('launch')).toEqual({ status: 500, body: { error: 'x', code: 'CHROME_NOT_FOUND' } });
        expect(posts.at(-1)).toEqual({ op: 'route', name: 'launch' });
    });
});
