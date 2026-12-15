import { EventEmitter } from 'node:events';
import { describe, expect, it, vi } from 'vitest';
import { WebSocket } from 'ws';

vi.mock('../database-sqlite', () => ({ databaseService: {} }));

import { ChromeRelayManager, chromeRelayManager } from './chromeRelayManager';
import { chromeRelayCloseTabTool } from './chromeRelay';

/** Just enough of a ws socket: readyState, send, close (which emits close later, like ws). */
class FakeSocket extends EventEmitter {
    readyState: number = WebSocket.OPEN;
    sent: string[] = [];
    terminated = false;
    sendBehavior?: (data: string, cb?: (err?: Error) => void) => void;
    send(data: string, cb?: (err?: Error) => void) {
        if (this.sendBehavior) {
            this.sendBehavior(data, cb);
            return;
        }
        this.sent.push(data);
        cb?.();
    }
    close() {
        this.readyState = WebSocket.CLOSED;
    }
    terminate() {
        this.terminated = true;
        this.readyState = WebSocket.CLOSED;
    }
}

const asWs = (s: FakeSocket) => s as unknown as WebSocket;

describe('chromeRelayManager connection replacement', () => {
    it("a replaced socket's late close keeps the new connection", async () => {
        const first = new FakeSocket();
        const second = new FakeSocket();
        chromeRelayManager.handleConnection(asWs(first));
        expect(chromeRelayManager.isConnected()).toBe(true);

        // A request in flight on the first socket can never be answered once
        // it is replaced: it is rejected rather than left to time out.
        const inFlight = chromeRelayManager.sendRequest('ping').catch((e: Error) => e.message);

        chromeRelayManager.handleConnection(asWs(second));
        expect(first.readyState).toBe(WebSocket.CLOSED);
        expect(await inFlight).toBe('Chrome extension reconnected');

        // The server's close handler for the first socket runs afterwards.
        chromeRelayManager.handleDisconnect(asWs(first));
        expect(chromeRelayManager.isConnected()).toBe(true);

        // A late status message from the replaced socket is ignored too.
        chromeRelayManager.handleMessage({ type: 'status', attachedTabs: [7] }, asWs(first));
        expect(chromeRelayManager.getAttachedTabs()).toEqual([]);
        chromeRelayManager.handleMessage({ type: 'status', attachedTabs: [9] }, asWs(second));
        expect(chromeRelayManager.getAttachedTabs()).toEqual([9]);

        // Requests go out on the new socket.
        const req = chromeRelayManager.sendRequest('ping');
        expect(second.sent).toHaveLength(1);
        const { id } = JSON.parse(second.sent[0]);
        chromeRelayManager.handleMessage({ id, result: 'pong' }, asWs(second));
        await expect(req).resolves.toBe('pong');

        // The current socket closing does disconnect.
        chromeRelayManager.handleDisconnect(asWs(second));
        expect(chromeRelayManager.isConnected()).toBe(false);
    });
});

describe('ChromeRelayManager liveness, write failures, and attachedTabs pruning', () => {
    it('evicts stale/unresponsive socket when heartbeat pings go unanswered and rejects pending immediately', async () => {
        const mgr = new ChromeRelayManager({
            requestTimeoutMs: 5_000,
            heartbeatIntervalMs: 25,
            pongTimeoutMs: 40,
            livenessTimeoutMs: 200,
            probeTimeoutMs: 30,
        });
        const ws = new FakeSocket();
        mgr.handleConnection(asWs(ws));
        expect(mgr.isConnected()).toBe(true);

        const pending = mgr.sendRequest('tabs.list').catch((e: Error) => e.message);
        const errMsg = await pending;
        expect(errMsg).toContain('unresponsive');
        expect(mgr.isConnected()).toBe(false);
        expect(ws.terminated).toBe(true);
        expect(ws.sent.some(m => JSON.parse(m).type === 'ping')).toBe(true);

        // Next request fails immediately without waiting for timeout
        await expect(mgr.sendRequest('tabs.list')).rejects.toThrow('Chrome extension is not connected');
        mgr.dispose();
    });

    it('keeps connection alive when extension answers server ping with pong', async () => {
        const mgr = new ChromeRelayManager({
            requestTimeoutMs: 5_000,
            heartbeatIntervalMs: 25,
            pongTimeoutMs: 60,
            livenessTimeoutMs: 180,
            probeTimeoutMs: 40,
        });
        const ws = new FakeSocket();
        let pongs = 0;
        ws.sendBehavior = (data, cb) => {
            ws.sent.push(data);
            cb?.();
            const parsed = JSON.parse(data);
            if (parsed.type === 'ping') {
                pongs++;
                mgr.handleMessage({ type: 'pong' }, asWs(ws));
            }
        };
        mgr.handleConnection(asWs(ws));
        await new Promise(r => setTimeout(r, 110));
        expect(pongs).toBeGreaterThanOrEqual(1);
        expect(mgr.isConnected()).toBe(true);
        mgr.dispose();
    });

    it('detects stale socket immediately on isConnected() and sendRequest() via clock ceiling', async () => {
        let now = 1_000_000;
        const mgr = new ChromeRelayManager({
            heartbeatIntervalMs: -1,
            pongTimeoutMs: -1,
            livenessTimeoutMs: 45_000,
            probeTimeoutMs: -1,
            now: () => now,
        });
        const ws = new FakeSocket();
        mgr.handleConnection(asWs(ws));
        expect(mgr.isConnected()).toBe(true);

        now += 46_000;
        expect(mgr.isConnected()).toBe(false);
        expect(ws.terminated).toBe(true);
        await expect(mgr.sendRequest('tabs.list')).rejects.toThrow('Chrome extension is not connected');
        mgr.dispose();
    });

    it('immediately rejects sendRequest on synchronous throw or async send callback error without waiting for timeout', async () => {
        const mgr = new ChromeRelayManager({ requestTimeoutMs: 5_000, heartbeatIntervalMs: -1, livenessTimeoutMs: -1 });

        // Synchronous throw
        const wsThrow = new FakeSocket();
        wsThrow.sendBehavior = () => {
            throw new Error('EPIPE');
        };
        mgr.handleConnection(asWs(wsThrow));
        await expect(mgr.sendRequest('tabs.list')).rejects.toThrow('Chrome extension is not connected');
        expect(mgr.isConnected()).toBe(false);

        // Asynchronous send error callback
        const wsAsync = new FakeSocket();
        wsAsync.sendBehavior = (_data, cb) => {
            queueMicrotask(() => cb?.(new Error('socket write failed')));
        };
        mgr.handleConnection(asWs(wsAsync));
        await expect(mgr.sendRequest('tabs.list')).rejects.toThrow('Chrome extension is not connected');
        expect(mgr.isConnected()).toBe(false);
        mgr.dispose();
    });

    it('probes liveness on request timeout and evicts unresponsive socket so subsequent requests fail fast', async () => {
        const mgr = new ChromeRelayManager({
            requestTimeoutMs: 30,
            heartbeatIntervalMs: 10_000,
            pongTimeoutMs: 10_000,
            livenessTimeoutMs: 30_000,
            probeTimeoutMs: 35,
        });
        const ws = new FakeSocket();
        mgr.handleConnection(asWs(ws));

        await expect(mgr.sendRequest('tabs.list')).rejects.toThrow('Request timed out after 30ms: tabs.list');
        expect(ws.sent.some(m => JSON.parse(m).type === 'ping')).toBe(true);

        // Wait past probeTimeoutMs so dead socket is evicted
        await new Promise(r => setTimeout(r, 80));
        expect(mgr.isConnected()).toBe(false);
        await expect(mgr.sendRequest('tabs.list')).rejects.toThrow('Chrome extension is not connected');
        mgr.dispose();
    });

    it('defensively prunes closed tabId from attachedTabs immediately on tabs.close success', async () => {
        const mgr = new ChromeRelayManager({ heartbeatIntervalMs: -1, livenessTimeoutMs: -1 });
        const ws = new FakeSocket();
        mgr.handleConnection(asWs(ws));
        mgr.handleMessage({ type: 'status', attachedTabs: [757718892, 100] }, asWs(ws));
        expect(mgr.getAttachedTabs()).toEqual([757718892, 100]);

        // Extension answers tabs.close WITHOUT sending an async status update.
        const closePromise = mgr.closeTab(757718892);
        const { id } = JSON.parse(ws.sent[0]);
        mgr.handleMessage({ id, result: { success: true, tabId: 757718892 } }, asWs(ws));
        await expect(closePromise).resolves.toEqual({ success: true, tabId: 757718892 });
        expect(mgr.getAttachedTabs()).toEqual([100]);
        mgr.dispose();
    });

    it('prunes closed tabId from goState mirror on tabs.close success in go mode', async () => {
        const mgr = new ChromeRelayManager();
        mgr.useGoServer(async body => {
            const b = body as Record<string, unknown>;
            if (b.op === 'state') return { seq: 1, connected: true, attachedTabs: [757718892, 42] };
            if (b.op === 'request' && b.method === 'tabs.close') return { result: { success: true, tabId: 757718892 } };
            return {};
        });
        mgr.applyGoState({ seq: 2, connected: true, attachedTabs: [757718892, 42] });
        expect(mgr.getAttachedTabs()).toEqual([757718892, 42]);

        await mgr.closeTab(757718892);
        expect(mgr.getAttachedTabs()).toEqual([42]);
    });

    it('ChromeRelayCloseTab propagates extension errors (e.g. already-closed tab) instead of swallowing them', async () => {
        const ws = new FakeSocket();
        chromeRelayManager.handleConnection(asWs(ws));
        chromeRelayManager.handleMessage({ type: 'status', attachedTabs: [757718888] }, asWs(ws));
        try {
            // 1. Closing an existing attached tab resolves and prunes attachedTabs
            const okPromise = chromeRelayCloseTabTool.execute!({ tabId: 757718888 }, { toolCallId: 'c1', messages: [], context: {} });
            const req1 = JSON.parse(ws.sent[0]);
            chromeRelayManager.handleMessage({ id: req1.id, result: { success: true, tabId: 757718888 } }, asWs(ws));
            await expect(okPromise).resolves.toEqual({ success: true, tabId: 757718888 });
            expect(chromeRelayManager.getAttachedTabs()).toEqual([]);

            // 2. Closing a non-existent tab rejects with the extension error so /api/tools/invoke returns HTTP 500 + isError: true
            const errPromise = chromeRelayCloseTabTool.execute!({ tabId: 757718888 }, { toolCallId: 'c2', messages: [], context: {} });
            const req2 = JSON.parse(ws.sent[1]);
            chromeRelayManager.handleMessage({ id: req2.id, error: { message: 'No tab with id: 757718888.' } }, asWs(ws));
            await expect(errPromise).rejects.toThrow('No tab with id: 757718888.');
        } finally {
            chromeRelayManager.handleDisconnect(asWs(ws));
        }
    });
});
