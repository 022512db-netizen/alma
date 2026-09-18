import { afterEach, describe, expect, it, vi } from 'vitest';
import {
    clearBashStreamingContextForThread,
    getBashStreamingInfo,
    setBashStreamingContextForThread,
    setSubagentBashStreamingContext,
} from './bashStreamingContext';
import { toolHooksContext } from './toolHooks';

describe('bashStreamingContext', () => {
    afterEach(() => {
        clearBashStreamingContextForThread('thread-1');
        setSubagentBashStreamingContext(null);
        toolHooksContext.clearContext();
    });

    it('routes bash stream updates to the current async context message id', () => {
        const broadcastBashStream = vi.fn();
        const broadcastBashPartUpdate = vi.fn();

        setBashStreamingContextForThread('thread-1', {
            threadId: 'thread-1',
            messageId: 'top-level-message',
            broadcastBashStream,
            broadcastBashPartUpdate,
        });

        toolHooksContext.runWithContext(
            {
                threadId: 'thread-1',
                messageId: 'subagent-message',
                sessionId: 'subagent:task-1',
            },
            () => {
                const streamingInfo = getBashStreamingInfo();
                streamingInfo?.onStream('tool-1', -1, { stdout: 'hello' });
                streamingInfo?.onPartUpdate('tool-1', -1, { state: 'approval-requested' });
            }
        );

        expect(broadcastBashStream).toHaveBeenCalledWith('subagent-message', 'tool-1', -1, { stdout: 'hello' });
        expect(broadcastBashPartUpdate).toHaveBeenCalledWith('subagent-message', 'tool-1', -1, { state: 'approval-requested' });
    });

    it('a subagent bash call takes the subagent route, even after the parent turn cleared its thread context', () => {
        const parentStream = vi.fn();
        const subagentStream = vi.fn();
        const subagentPartUpdate = vi.fn();
        setSubagentBashStreamingContext({ broadcastBashStream: subagentStream, broadcastBashPartUpdate: subagentPartUpdate });

        const run = () =>
            toolHooksContext.runWithContext({ threadId: 'thread-1', messageId: 'subagent-task-1-100', sessionId: 'subagent:task-1' }, () => {
                const streamingInfo = getBashStreamingInfo();
                streamingInfo?.onStream('tool-1', -1, { stdout: 'step2' });
                streamingInfo?.onPartUpdate('tool-1', -1, { state: 'running' });
                return streamingInfo;
            });

        // Parent turn still streaming: the subagent still does not borrow its context.
        setBashStreamingContextForThread('thread-1', {
            threadId: 'thread-1',
            messageId: 'top-level-message',
            broadcastBashStream: parentStream,
            broadcastBashPartUpdate: vi.fn(),
        });
        expect(run()?.messageId).toBe('subagent-task-1-100');
        // Parent turn ended (background agent keeps running): still routed.
        clearBashStreamingContextForThread('thread-1');
        expect(run()?.messageId).toBe('subagent-task-1-100');

        expect(parentStream).not.toHaveBeenCalled();
        expect(subagentStream).toHaveBeenCalledTimes(2);
        expect(subagentStream).toHaveBeenLastCalledWith('subagent-task-1-100', 'tool-1', -1, { stdout: 'step2' });
        expect(subagentPartUpdate).toHaveBeenLastCalledWith('subagent-task-1-100', 'tool-1', -1, { state: 'running' });
    });

    it('a top-level bash call keeps the thread route', () => {
        const parentStream = vi.fn();
        setSubagentBashStreamingContext({ broadcastBashStream: vi.fn(), broadcastBashPartUpdate: vi.fn() });
        setBashStreamingContextForThread('thread-1', {
            threadId: 'thread-1',
            messageId: 'top-level-message',
            broadcastBashStream: parentStream,
            broadcastBashPartUpdate: vi.fn(),
        });

        toolHooksContext.runWithContext({ threadId: 'thread-1', messageId: 'top-level-message', sessionId: 'thread-1' }, () => {
            getBashStreamingInfo()?.onStream('tool-1', -1, { stdout: 'hi' });
        });

        expect(parentStream).toHaveBeenCalledWith('top-level-message', 'tool-1', -1, { stdout: 'hi' });
    });
});
