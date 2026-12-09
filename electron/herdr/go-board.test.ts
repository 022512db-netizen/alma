import { EventEmitter } from 'node:events';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { HerdrRpcError } from './client';
import { boardHerdrHost, setGoHerdrBoard, type GoHerdrSocket } from './index';

class FakeSocket extends EventEmitter implements GoHerdrSocket {
    closed = false;
    close(): void {
        this.closed = true;
    }
    send(message: unknown): void {
        this.emit('message', Buffer.from(JSON.stringify(message)));
    }
}

// G145: with herdr on the Go server, the boards, swarms and leads reach it
// through Go: their calls by the bridge, the hub's news on Go's /ws/herdr.
describe('setGoHerdrBoard', () => {
    afterEach(() => {
        setGoHerdrBoard(null);
        vi.useRealTimers();
    });

    it("is the board host, asking Go and hearing Go's hub", async () => {
        vi.useFakeTimers();
        expect(boardHerdrHost()).toBeNull();
        const sockets: FakeSocket[] = [];
        const asked: Record<string, unknown>[] = [];
        let answer: unknown = { value: null };
        setGoHerdrBoard({
            ask: async body => {
                asked.push(body);
                return answer;
            },
            connect: () => {
                const ws = new FakeSocket();
                sockets.push(ws);
                return ws;
            },
        });
        const host = boardHerdrHost();
        expect(host).not.toBeNull();
        expect(sockets).toHaveLength(1);
        expect(host!.online()).toBe(false);
        expect(host!.snapshot()).toBeNull();

        const heard: unknown[] = [];
        const leave = host!.join(m => heard.push(m));
        sockets[0].send({ type: 'herdr', online: true });
        sockets[0].send({ type: 'snapshot', snapshot: { panes: [] } });
        sockets[0].send({ type: 'status', change: { pane_id: 'w1:p1', from: 'working', to: 'idle' } });
        expect(host!.online()).toBe(true);
        expect(host!.snapshot()).toEqual({ panes: [] });
        expect(heard.map(m => (m as { type: string }).type)).toEqual(['herdr', 'snapshot', 'status']);
        leave();
        sockets[0].send({ type: 'herdr', online: false });
        expect(heard).toHaveLength(3);
        expect(host!.online()).toBe(false);

        answer = { value: { reused: false, pane_id: 'w1:p3' } };
        await expect(host!.start({ text: 'fix it', agent: 'codex', args: ['--yolo'] }, 'the task')).resolves.toEqual({ reused: false, pane_id: 'w1:p3' });
        expect(asked.at(-1)).toEqual({ op: 'start', body: { text: 'fix it', agent: 'codex', args: ['--yolo'] }, followTask: 'the task' });
        await host!.start({ text: 'x' });
        expect(asked.at(-1)).toEqual({ op: 'start', body: { text: 'x' } });

        answer = { error: { rpc: true, code: 'pane_not_found', message: 'no such pane' } };
        const err = (await host!.call('tab.close', { tab_id: 'w1:t3' }, 5_000).catch(e => e)) as HerdrRpcError;
        expect(err).toBeInstanceOf(HerdrRpcError);
        expect(err.code).toBe('pane_not_found');
        expect(err.message).toBe('no such pane');
        expect(asked.at(-1)).toEqual({ op: 'call', method: 'tab.close', params: { tab_id: 'w1:t3' }, timeoutMs: 5_000 });
        answer = { error: { rpc: false, code: null, message: 'boom' } };
        const plain = await host!.start({ text: 'x' }).catch(e => e);
        expect(plain).not.toBeInstanceOf(HerdrRpcError);
        expect(plain.message).toBe('boom');
        // The readers say null for an error, as Node's did.
        await expect(host!.lastReply('w1:p1')).resolves.toBeNull();
        await expect(host!.ensureOnline()).resolves.toBe(false);

        answer = { value: 'Done: fixed.' };
        await expect(host!.lastReply('w1:p1')).resolves.toBe('Done: fixed.');
        answer = { value: [{ role: 'user', text: 'hi' }] };
        await expect(host!.messages('w1:p1', 5)).resolves.toEqual([{ role: 'user', text: 'hi' }]);
        expect(asked.at(-1)).toEqual({ op: 'messages', pane: 'w1:p1', limit: 5 });
        answer = { value: '/s/session.jsonl' };
        await expect(host!.sessionFile('w1:p1')).resolves.toBe('/s/session.jsonl');
        answer = { value: true };
        await expect(host!.ensureOnline()).resolves.toBe(true);
        expect(host!.mainThread()).toBeNull();

        // Go's socket closes: offline, and a new one after a wait.
        sockets[0].send({ type: 'herdr', online: true });
        sockets[0].emit('close');
        expect(host!.online()).toBe(false);
        await vi.advanceTimersByTimeAsync(999);
        expect(sockets).toHaveLength(1);
        await vi.advanceTimersByTimeAsync(1);
        expect(sockets).toHaveLength(2);
        sockets[1].emit('close');
        await vi.advanceTimersByTimeAsync(1_999);
        expect(sockets).toHaveLength(2);
        await vi.advanceTimersByTimeAsync(1);
        expect(sockets).toHaveLength(3);
        // A message heard resets the wait.
        sockets[2].send({ type: 'herdr', online: true });
        sockets[2].emit('close');
        await vi.advanceTimersByTimeAsync(1_000);
        expect(sockets).toHaveLength(4);
        // News from a closed socket is not heard.
        sockets[0].send({ type: 'herdr', online: true });
        expect(host!.online()).toBe(false);

        // Stopped: the socket closes, no host, no more tries.
        setGoHerdrBoard(null);
        expect(sockets[3].closed).toBe(true);
        expect(boardHerdrHost()).toBeNull();
        sockets[3].emit('close');
        await vi.advanceTimersByTimeAsync(60_000);
        expect(sockets).toHaveLength(4);
    });
});
