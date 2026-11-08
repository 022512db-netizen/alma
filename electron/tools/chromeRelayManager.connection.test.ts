import { EventEmitter } from 'node:events';
import { describe, expect, it, vi } from 'vitest';
import { WebSocket } from 'ws';

vi.mock('../database-sqlite', () => ({ databaseService: {} }));

import { chromeRelayManager } from './chromeRelayManager';

/** Just enough of a ws socket: readyState, send, close (which emits close later, like ws). */
class FakeSocket extends EventEmitter {
    readyState: number = WebSocket.OPEN;
    sent: string[] = [];
    send(data: string) {
        this.sent.push(data);
    }
    close() {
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
