import { describe, expect, it } from 'vitest';
import { extractExternalTaskToolCallId, mergeInjectedParts, resolveExternalTaskToolCallId, settlePtcTaskCardParts } from './ptc-task-parts';

describe('ptc-task-parts helpers', () => {
    it('extracts trimmed external toolCallId only for Task and Agent calls', () => {
        expect(extractExternalTaskToolCallId('Task', { toolCallId: '  call_123  ' })).toBe('call_123');
        expect(extractExternalTaskToolCallId('Agent', { toolCallId: 'call_456' })).toBe('call_456');
        expect(extractExternalTaskToolCallId('Bash', { toolCallId: 'call_789' })).toBeUndefined();
        expect(extractExternalTaskToolCallId('Task', { toolCallId: '   ' })).toBeUndefined();
        expect(extractExternalTaskToolCallId('Task', null)).toBeUndefined();
    });

    it('inserts new injected parts before the first non-empty text part and updates matches in place', () => {
        const card = { type: 'tool-Task', toolCallId: 'ptc-Task-1', state: 'input-available' };
        const inserted = mergeInjectedParts([{ type: 'step-start' }, { type: 'text', text: 'Working on it...' }], [{ part: card }]);
        expect(inserted.map(p => p.type)).toEqual(['step-start', 'tool-Task', 'text']);

        const updatedCard = { ...card, state: 'output-available', output: { ok: true } };
        const updated = mergeInjectedParts(inserted, [{ part: updatedCard }]);
        expect(updated).toHaveLength(3);
        expect(updated[1]).toEqual(updatedCard);
        expect(updated[2]).toEqual({ type: 'text', text: 'Working on it...' });

        const appended = mergeInjectedParts([{ type: 'step-start' }, { type: 'text', text: '   ' }], [{ part: card }]);
        expect(appended.map(p => p.type)).toEqual(['step-start', 'text', 'tool-Task']);
    });

    it('waits for the task result, unwraps it and ignores stale running snapshots', () => {
        const id = 'ptc-Task-1';
        const card = { type: 'tool-Task', state: 'input-available', toolCallId: id };
        expect(settlePtcTaskCardParts([card], id, 't', { status: 'running' }).changed).toBe(false);
        const result = { success: true, result: 'done', completedAt: new Date().toISOString() };
        const ok = settlePtcTaskCardParts([card], id, 't', { status: 'completed', result });
        expect(ok.parts[0].output).toEqual({ status: 'completed', result: 'done', taskId: 't' });
        const fail = settlePtcTaskCardParts([card], id, 't', {
            status: 'failed', result: { ...result, result: '', success: false, error: 'boom' },
        });
        expect(fail.parts[0]).toMatchObject({ state: 'output-error', errorText: 'boom', output: { error: 'boom', result: '' } });
        expect(mergeInjectedParts(fail.parts, [{ part: card }])).toEqual(fail.parts);
    });

    it('settles matching in-flight ptc-Task parts on success and failure', () => {
        const parts = [
            { type: 'step-start' },
            { type: 'tool-Task', toolCallId: 'ptc-Task-42', state: 'input-available', executionStartedAt: 1000 },
        ];

        const ok = settlePtcTaskCardParts(parts, 'ptc-Task-42', 'task-1', { status: 'completed', result: 'done' }, 1650);
        expect(ok.changed).toBe(true);
        expect(ok.parts[1]).toMatchObject({
            state: 'output-available',
            executionDurationMs: 650,
            output: { taskId: 'task-1', status: 'completed', result: 'done' },
        });

        const fail = settlePtcTaskCardParts(parts, 'ptc-Task-42', 'task-1', { status: 'failed', error: 'boom' }, 1500);
        expect(fail.changed).toBe(true);
        expect(fail.parts[1]).toMatchObject({
            state: 'output-error',
            errorText: 'boom',
            executionDurationMs: 500,
            output: { taskId: 'task-1', status: 'failed', error: 'boom' },
        });

        const ignored = settlePtcTaskCardParts(parts, 'call-external', 'task-1', { status: 'completed', result: 'done' }, 1500);
        expect(ignored.changed).toBe(false);
    });

    it('falls back to context.toolCallId only for non-session acp-native-task Task/Agent calls', () => {
        const adHocCtx = { threadId: 'thread-1', source: 'acp-native-task' };
        expect(resolveExternalTaskToolCallId('Task', { toolCallId: ' args_1 ' }, { toolCallId: 'ctx_1' }, adHocCtx, false)).toBe('args_1');
        expect(resolveExternalTaskToolCallId('Task', {}, { toolCallId: '  ctx_task  ' }, adHocCtx, false)).toBe('ctx_task');
        expect(resolveExternalTaskToolCallId('Agent', { toolCallId: '   ' }, { toolCallId: 'ctx_agent' }, adHocCtx, false)).toBe('ctx_agent');

        // session/goPtc 下 args 仍按原规则复用，但不回退到 context.toolCallId
        expect(resolveExternalTaskToolCallId('Task', { toolCallId: 'args_sess' }, { toolCallId: 'ctx_1' }, adHocCtx, true)).toBe('args_sess');
        expect(resolveExternalTaskToolCallId('Task', {}, { toolCallId: 'ctx_1' }, adHocCtx, true)).toBeUndefined();

        // cli、非 acp-native-task 来源、非 Task/Agent 或空白 context.toolCallId 均不回退
        expect(resolveExternalTaskToolCallId('Task', {}, { toolCallId: 'ctx_1' }, { threadId: 'cli', source: 'acp-native-task' }, false)).toBeUndefined();
        expect(resolveExternalTaskToolCallId('Task', {}, { toolCallId: 'ctx_1' }, { threadId: '   ', source: 'acp-native-task' }, false)).toBeUndefined();
        expect(resolveExternalTaskToolCallId('Task', {}, { toolCallId: 'ctx_1' }, { threadId: 'thread-1', source: 'ptc-cli' }, false)).toBeUndefined();
        expect(resolveExternalTaskToolCallId('Task', {}, { toolCallId: 'ctx_1' }, { threadId: 'thread-1', source: undefined }, false)).toBeUndefined();
        expect(resolveExternalTaskToolCallId('Bash', {}, { toolCallId: 'ctx_1' }, adHocCtx, false)).toBeUndefined();
        expect(resolveExternalTaskToolCallId('Task', {}, { toolCallId: '   ' }, adHocCtx, false)).toBeUndefined();
        expect(resolveExternalTaskToolCallId('Task', {}, null, adHocCtx, false)).toBeUndefined();
    });
});
