/**
 * The rule that stops a stalled WebSocket reader from ending the process.
 *
 * Reported on 0.0.958 as a fatal minidump: partition_alloc OnNoMemoryInternal
 * under node::StreamBase::Writev — an allocation for a socket write that could
 * not be served. ws.send() on a client that is not draining neither blocks nor
 * throws; it queues, and every writev allocates a new backing store. With the
 * Feishu, Discord, WeChat and heartbeat bridges all subscribed alongside the
 * UI, and snapshots broadcast throughout a generation, one stalled reader grows
 * that buffer until the allocation fails. That is not catchable — the allocator
 * terminates the process.
 *
 * Duplicated from server.ts rather than imported, because importing it starts
 * the API server. This pins the decision.
 */

import { describe, expect, it } from 'vitest';

const SOFT = 1 * 1024 * 1024;
const HARD = 16 * 1024 * 1024;

const DROPPABLE = new Set(['message_streaming', 'thread_messages_sync', 'file_tree_sync', 'terminal_output']);

type Decision = 'send' | 'drop' | 'close';

const decide = (buffered: number, type: string): Decision => {
    if (buffered <= SOFT) return 'send';
    if (buffered > HARD) return 'close';
    return DROPPABLE.has(type) ? 'drop' : 'send';
};

describe('thread WebSocket backpressure', () => {
    it('sends normally when the client is keeping up', () => {
        expect(decide(0, 'message_streaming')).toBe('send');
        expect(decide(SOFT, 'message_created')).toBe('send');
    });

    it('drops re-derivable state for a client that is behind', () => {
        // The next snapshot restates all of it, so the client loses nothing.
        for (const type of DROPPABLE) {
            expect(decide(SOFT + 1, type), type).toBe('drop');
        }
    });

    it('still delivers what a later message will not restate', () => {
        // The important negative: silently dropping these would lose real
        // events, which is a different bug from the one being fixed.
        // 'thread_generating'/'generating_snapshot' are the load-bearing pair:
        // no later message restates a generation flag, and a dropped
        // isGenerating:true leaves the renderer stuck 'idle' mid-turn until the
        // user reloads the page.
        for (const type of ['message_created', 'thread_created', 'thread_deleted', 'permission_request', 'thread_generating', 'generating_snapshot']) {
            expect(decide(SOFT + 1, type), type).toBe('send');
        }
    });

    it('closes a client that is hopelessly behind, whatever the type', () => {
        // Past the hard limit the client is not reading at all. Closing it lets
        // it reconnect; continuing to queue ends the process for everyone.
        expect(decide(HARD + 1, 'message_streaming')).toBe('close');
        expect(decide(HARD + 1, 'message_created')).toBe('close');
    });

    it('treats the limits as inclusive boundaries the way the code does', () => {
        expect(decide(SOFT, 'message_streaming')).toBe('send');
        expect(decide(HARD, 'message_streaming')).toBe('drop');
    });
});
