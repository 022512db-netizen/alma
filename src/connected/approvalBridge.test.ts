import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createConnectedApprovalBridge } from './approvalBridge';
import type { HandoffApprovalRequest } from '@/lib/handoffApprovals';
class Socket {
    onopen: WebSocket['onopen'] = null;
    onmessage: WebSocket['onmessage'] = null;
    onclose: WebSocket['onclose'] = null;
    onerror: WebSocket['onerror'] = null;
    open() {
        this.onopen?.call(this as unknown as WebSocket, {} as Event);
    }
    message(data: unknown) {
        this.onmessage?.call(this as unknown as WebSocket, { data: JSON.stringify(data) } as MessageEvent);
    }
    close() {
        this.onclose?.call(this as unknown as WebSocket, {} as CloseEvent);
    }
}
const approval: HandoffApprovalRequest = { requestId: 'one', source: 'bash', title: 'Fixture', message: 'printf fixture', threadId: 'thread-one' };
const settled = { type: 'resolved', decision: { requestId: 'one', approved: true, reason: 'approved', action: 'allow_once' } };
let close: () => void;
beforeEach(() => {
    vi.useFakeTimers();
    close = () => {};
});
afterEach(() => {
    close();
    vi.useRealTimers();
});
describe('sandbox handoff approval bridge', () => {
    const setup = () => {
        const sockets: Socket[] = [];
        const client = {
            getHandoffToolApprovals: vi.fn<() => Promise<HandoffApprovalRequest[]>>().mockResolvedValue([]),
            respondToHandoffToolApproval: vi.fn().mockResolvedValue({ ok: true }),
        };
        const instance = createConnectedApprovalBridge(client, () => {
            const socket = new Socket();
            sockets.push(socket);
            return socket;
        });
        close = instance.close;
        return { ...instance, client, sockets };
    };
    it('deduplicates startup pulls and retains original thread/tool metadata', async () => {
        const { bridge, client, sockets } = setup();
        let resolve: ((requests: HandoffApprovalRequest[]) => void) | undefined;
        client.getHandoffToolApprovals.mockImplementation(
            () =>
                new Promise(done => {
                    resolve = done;
                })
        );
        const show = vi.fn();
        bridge.onShow(show);
        const first = bridge.getPending?.();
        const second = bridge.getPending?.();
        sockets[0].open();
        expect(client.getHandoffToolApprovals).toHaveBeenCalledTimes(1);
        sockets[0].message({ type: 'show', request: approval });
        resolve?.([]);
        expect(await first).toEqual([approval]);
        expect(await second).toEqual([approval]);
        expect(show).toHaveBeenCalledWith(approval);
        expect(client.respondToHandoffToolApproval).not.toHaveBeenCalled();
    });
    it('does not resurrect an approval from a stale pull after a live decision', async () => {
        const { bridge, client, sockets } = setup();
        let resolve: ((requests: HandoffApprovalRequest[]) => void) | undefined;
        client.getHandoffToolApprovals.mockImplementation(
            () =>
                new Promise(done => {
                    resolve = done;
                })
        );
        const snapshot = vi.fn();
        bridge.onPending?.(snapshot);
        const pull = bridge.getPending?.();
        sockets[0].message(settled);
        resolve?.([approval]);
        expect(await pull).toEqual([]);
        expect(snapshot).toHaveBeenLastCalledWith([]);
    });
    it('reconnects to the host and removes cards resolved while offline without fabricated decisions', async () => {
        const { bridge, client, sockets } = setup();
        const snapshots = vi.fn();
        const resolved = vi.fn();
        bridge.onPending?.(snapshots);
        bridge.onResolved(resolved);
        client.getHandoffToolApprovals.mockResolvedValue([approval]);
        sockets[0].open();
        await bridge.getPending?.();
        expect(snapshots).toHaveBeenLastCalledWith([approval]);
        sockets[0].close();
        client.getHandoffToolApprovals.mockResolvedValue([]);
        await vi.advanceTimersByTimeAsync(1000);
        sockets[1].open();
        await bridge.getPending?.();
        expect(snapshots).toHaveBeenLastCalledWith([]);
        expect(resolved).not.toHaveBeenCalled();
        expect(client.respondToHandoffToolApproval).not.toHaveBeenCalled();
    });
    it('ignores a disconnected session snapshot that completes after reconnection', async () => {
        const { bridge, client, sockets } = setup();
        let resolve: ((requests: HandoffApprovalRequest[]) => void) | undefined;
        client.getHandoffToolApprovals
            .mockImplementationOnce(
                () =>
                    new Promise(done => {
                        resolve = done;
                    })
            )
            .mockResolvedValue([]);
        const snapshots = vi.fn();
        bridge.onPending?.(snapshots);
        const oldPull = bridge.getPending?.();
        sockets[0].close();
        await vi.advanceTimersByTimeAsync(1000);
        sockets[1].open();
        await bridge.getPending?.();
        resolve?.([approval]);
        await oldPull;
        expect(snapshots).toHaveBeenCalledTimes(1);
        expect(snapshots).toHaveBeenLastCalledWith([]);
    });
    it('only sends an explicit choice and leaves host work alone on window close', async () => {
        const { bridge, client, sockets } = setup();
        bridge.onShow(vi.fn());
        await bridge.respond('one', { action: 'deny_with_reason', reason: 'Not now' });
        expect(client.respondToHandoffToolApproval).toHaveBeenCalledWith('one', { action: 'deny_with_reason', reason: 'Not now' });
        close();
        sockets[0].open();
        await vi.advanceTimersByTimeAsync(5000);
        expect(sockets).toHaveLength(1);
        expect(client.getHandoffToolApprovals).not.toHaveBeenCalled();
        expect(client.respondToHandoffToolApproval).toHaveBeenCalledTimes(1);
    });
});
