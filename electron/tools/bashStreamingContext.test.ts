import { afterEach, describe, expect, it, vi } from 'vitest';
import { clearBashStreamingContextForThread, getBashStreamingInfo, setBashStreamingContextForThread } from './bashStreamingContext';
import { toolHooksContext } from './toolHooks';

describe('bashStreamingContext', () => {
    afterEach(() => {
        clearBashStreamingContextForThread('thread-1');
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
});
