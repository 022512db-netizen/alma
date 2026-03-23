import { afterEach, describe, expect, it, vi } from 'vitest';
import { getSubagentExecutionInfo, setSubagentContextForThread, clearSubagentContextForThread } from './subagentContext';
import { toolHooksContext } from './toolHooks';

describe('subagentContext', () => {
    afterEach(() => {
        clearSubagentContextForThread('thread-1');
        toolHooksContext.clearContext();
    });

    it('prefers the current async context message id for nested tasks', () => {
        const broadcastSubagentEvent = vi.fn();
        setSubagentContextForThread('thread-1', {
            threadId: 'thread-1',
            currentMessageId: 'top-level-message',
            abortSignal: undefined,
            broadcastSubagentEvent,
        });

        const executionInfo = toolHooksContext.runWithContext(
            {
                threadId: 'thread-1',
                messageId: 'subagent-message',
                sessionId: 'subagent:task-1',
            },
            () => getSubagentExecutionInfo()
        );

        expect(executionInfo?.threadId).toBe('thread-1');
        expect(executionInfo?.parentMessageId).toBe('subagent-message');
    });

    it('falls back to the thread default message id when no async context message is set', () => {
        const broadcastSubagentEvent = vi.fn();
        setSubagentContextForThread('thread-1', {
            threadId: 'thread-1',
            currentMessageId: 'top-level-message',
            abortSignal: undefined,
            broadcastSubagentEvent,
        });

        const executionInfo = toolHooksContext.runWithContext(
            {
                threadId: 'thread-1',
                messageId: '',
                sessionId: 'subagent:task-1',
            },
            () => getSubagentExecutionInfo()
        );

        expect(executionInfo?.parentMessageId).toBe('top-level-message');
    });
});
