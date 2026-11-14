import { EventEmitter } from 'node:events';
import { describe, expect, it } from 'vitest';
import { WebSocket } from 'ws';
import { iabNativeHost } from './iab-native-host';

class FakeSocket extends EventEmitter {
    readyState: number = WebSocket.OPEN;
    sent: unknown[] = [];
    send(data: string) {
        this.sent.push(JSON.parse(data));
    }
    close() {
        this.readyState = WebSocket.CLOSED;
        this.emit('close');
    }
}

describe('iabNativeHost', () => {
    it('drives the host through the Go server bridge (B66)', async () => {
        const ws = new FakeSocket();
        iabNativeHost.attach(ws as unknown as WebSocket, { bridged: true });
        // Go has sent the welcome; ids stay clear of Go's own r<n>.
        expect(ws.sent).toEqual([]);
        expect(iabNativeHost.isConnected()).toBe(true);
        ws.emit('message', Buffer.from(JSON.stringify({ type: 'hello', targets: [{ workspaceId: 'w', url: 'u' }, { x: 1 }] })));
        expect(iabNativeHost.listTargets()).toEqual([{ workspaceId: 'w', url: 'u' }]);
        const pending = iabNativeHost.request('herdr-computers', {});
        const req = ws.sent[0] as { id: string; op: string };
        expect(req).toMatchObject({ type: 'request', op: 'herdr-computers', body: {} });
        expect(req.id).toMatch(/^n\d+$/);
        ws.emit('message', Buffer.from(JSON.stringify({ type: 'response', id: req.id, status: 200, body: { computers: [] } })));
        await expect(pending).resolves.toEqual({ status: 200, body: { computers: [] } });

        // A direct host after it: the welcome again, and r<n> ids.
        const direct = new FakeSocket();
        iabNativeHost.attach(direct as unknown as WebSocket);
        expect(direct.sent[0]).toMatchObject({ type: 'welcome', version: 1 });
        void iabNativeHost.request('status', {});
        expect((direct.sent[1] as { id: string }).id).toMatch(/^r\d+$/);
        direct.close();
        expect(iabNativeHost.isConnected()).toBe(false);
    });
});
