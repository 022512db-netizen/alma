import { afterEach, describe, expect, it, vi } from 'vitest';
import { createConnectedQuestionBridge } from './questionBridge';
import type { PendingSocket } from './pendingBridge';
import type { HandoffQuestionRequest } from '@/lib/handoffQuestions';
const question: HandoffQuestionRequest = {
    requestId: 'one',
    source: 'codex',
    threadId: 'thread-one',
    metadata: { toolCallId: 'call-one' },
    questions: [{ header: '验证', question: '选哪个？', multiSelect: true, allowCustomAnswer: true, options: [{ label: '甲' }, { label: '乙' }] }],
};
let close = () => {};
afterEach(() => close());
const setup = () => {
    const socket: PendingSocket = { onopen: null, onmessage: null, onclose: null, onerror: null, close: vi.fn() };
    const client = {
        getHandoffUserQuestions: vi.fn<() => Promise<HandoffQuestionRequest[]>>().mockResolvedValue([question]),
        respondToHandoffUserQuestion: vi.fn().mockResolvedValue({ ok: true }),
    };
    const instance = createConnectedQuestionBridge(client, () => socket);
    close = instance.close;
    const emit = (data: unknown) => socket.onmessage?.call(socket as WebSocket, { data: JSON.stringify(data) } as MessageEvent);
    return { ...instance, socket, client, emit };
};
describe('connected question transport reuses the approval lifecycle', () => {
    it('restores the complete original question/tool/thread metadata', async () => {
        const { bridge, client } = setup();
        expect(await bridge.getPending()).toEqual([question]);
        expect(client.respondToHandoffUserQuestion).not.toHaveBeenCalled();
    });
    it('does not resurrect an answered question when the original pull arrives late', async () => {
        const { bridge, client, emit } = setup();
        let resolve: ((data: HandoffQuestionRequest[]) => void) | undefined;
        client.getHandoffUserQuestions.mockImplementation(
            () =>
                new Promise(done => {
                    resolve = done;
                })
        );
        const snapshot = vi.fn();
        bridge.onPending(snapshot);
        const result = bridge.getPending();
        emit({ type: 'resolved', decision: { requestId: 'one', action: 'accept', reason: 'answered' } });
        resolve?.([question]);
        expect(await result).toEqual([]);
        expect(snapshot).toHaveBeenLastCalledWith([]);
    });
    it('preserves multiselect/custom answers exactly and propagates host rejection', async () => {
        const { bridge, client } = setup();
        const response = { action: 'accept' as const, answers: [{ selected: ['甲', '乙'], custom: '原始\n"中文"' }] };
        await bridge.respond('one', response);
        expect(client.respondToHandoffUserQuestion).toHaveBeenCalledWith('one', response);
        client.respondToHandoffUserQuestion.mockRejectedValue(new Error('offline'));
        await expect(bridge.respond('one', response)).rejects.toThrow('offline');
    });
});
