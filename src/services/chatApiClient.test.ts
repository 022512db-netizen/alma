import { afterEach, describe, expect, it, vi } from 'vitest';
import { ChatAPIClient } from './chatApiClient';

class MockWebSocket {
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static readonly CLOSED = 3;
    static instances: MockWebSocket[] = [];

    readyState = MockWebSocket.CONNECTING;
    onopen: (() => void) | null = null;
    onmessage: ((event: { data: string }) => void) | null = null;
    onclose: (() => void) | null = null;
    onerror: ((error: unknown) => void) | null = null;

    constructor(readonly url: string) {
        MockWebSocket.instances.push(this);
    }

    send(): void {}

    close(): void {
        this.readyState = MockWebSocket.CLOSED;
        this.onclose?.();
    }
}

function installBrowser(getInfo: () => Promise<{ baseURL: string }>, requestIdleCallback = vi.fn()) {
    MockWebSocket.instances = [];
    vi.stubGlobal('WebSocket', MockWebSocket);
    vi.stubGlobal('window', {
        apiServer: { getInfo },
        requestIdleCallback,
    });
}

afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

describe('ChatAPIClient lifecycle', () => {
    it('delivers schedule invalidation immediately even when background messages fill the idle queue', async () => {
        const idle = vi.fn();
        installBrowser(async () => ({ baseURL: 'http://127.0.0.1:1234' }), idle);
        const client = new ChatAPIClient();
        const listener = vi.fn();
        client.addThreadListener(listener);
        await client.initialize();
        const socket = MockWebSocket.instances[0];
        for (let i = 0; i < 100; i++) {
            socket.onmessage?.({ data: JSON.stringify({ type: 'context_usage_update', data: { i } }) });
        }
        expect((client as unknown as { lowPriorityMessages: string[] }).lowPriorityMessages).toHaveLength(32);
        listener.mockClear();
        socket.onmessage?.({ data: JSON.stringify({ type: 'cron_state_changed', data: {} }) });
        expect(listener).toHaveBeenCalledTimes(1);
        expect(listener).toHaveBeenCalledWith({ type: 'cron_state_changed', data: {} });
        client.disconnect();
    });
    it('announces current socket connection and reconnection without accepting a stale socket', async () => {
        vi.useFakeTimers();
        installBrowser(async () => ({ baseURL: 'http://127.0.0.1:1234' }));
        const client = new ChatAPIClient();
        const listener = vi.fn();
        const unsubscribe = client.addThreadListener(listener);
        await client.initialize();
        const first = MockWebSocket.instances[0];
        first.onopen?.();
        expect(listener).toHaveBeenCalledWith(expect.objectContaining({ type: 'sync_connected', data: {} }));
        first.close();
        await vi.advanceTimersByTimeAsync(10_000);
        expect(MockWebSocket.instances).toHaveLength(2);
        first.onopen?.();
        expect(listener).toHaveBeenCalledTimes(1);
        MockWebSocket.instances[1].onopen?.();
        expect(listener).toHaveBeenCalledTimes(2);
        unsubscribe();
        client.disconnect();
    });
    it('deduplicates concurrent initialization into one websocket', async () => {
        const getInfo = vi.fn(async () => ({ baseURL: 'http://127.0.0.1:1234' }));
        installBrowser(getInfo);
        const client = new ChatAPIClient();

        await Promise.all([client.initialize(), client.initialize(), client.initialize()]);

        expect(getInfo).toHaveBeenCalledTimes(1);
        expect(MockWebSocket.instances).toHaveLength(1);
    });

    it('does not reconnect after an intentional disconnect', async () => {
        vi.useFakeTimers();
        installBrowser(async () => ({ baseURL: 'http://127.0.0.1:1234' }));
        const client = new ChatAPIClient();
        await client.initialize();

        client.disconnect();
        await vi.advanceTimersByTimeAsync(10_000);

        expect(MockWebSocket.instances).toHaveLength(1);
    });

    it('bounds low-priority payload retention to one queue and 32 messages', async () => {
        const idleCallbacks: Array<(deadline: { didTimeout: boolean; timeRemaining: () => number }) => void> = [];
        installBrowser(
            async () => ({ baseURL: 'http://127.0.0.1:1234' }),
            vi.fn(callback => {
                idleCallbacks.push(callback);
                return 1;
            })
        );
        const client = new ChatAPIClient();
        await client.initialize();
        const socket = MockWebSocket.instances[0];

        for (let i = 0; i < 100; i++) {
            socket.onmessage?.({ data: JSON.stringify({ type: 'context_usage_update', data: { i } }) });
        }

        const internals = client as unknown as { lowPriorityMessages: string[] };
        expect(internals.lowPriorityMessages).toHaveLength(32);
        expect(idleCallbacks).toHaveLength(1);
    });
});
