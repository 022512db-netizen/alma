import { describe, it, expect } from 'vitest';
import {
    collectToolStates,
    filterSubagentsByParentMessage,
    isInActivePath,
    isTurnCompletionTransition,
    shouldApplyStreamingMessageUpdate,
} from './threadEventGates';
import type { ChatMessage } from '@/types/chat';

type MessageParts = NonNullable<ChatMessage['message']['parts']>;

const textPart = (text: string) => ({ type: 'text', text }) as MessageParts[number];
const toolPart = (toolCallId: string, state: string) => ({ type: 'tool-Bash', toolCallId, state, input: {} }) as unknown as MessageParts[number];

describe('isTurnCompletionTransition (PM-012: broadcasts must not overload semantics)', () => {
    it('a bare thread_generating:false is a genuine turn completion', () => {
        expect(isTurnCompletionTransition({ isGenerating: false })).toBe(true);
        expect(isTurnCompletionTransition({ isGenerating: false, reason: undefined })).toBe(true);
    });

    it("reason:'reset' (unstick sync) must NOT run completion side effects — the three-stage-blink bug", () => {
        // Regenerate defensively calls stopGeneration on an idle thread; the server
        // answers with a reset broadcast. Treating it as a completion cleared
        // retryingMessageId ~50ms after retry start and flashed the hidden message back.
        expect(isTurnCompletionTransition({ isGenerating: false, reason: 'reset' })).toBe(false);
    });

    it('a generation START is never a completion, whatever the reason field says', () => {
        expect(isTurnCompletionTransition({ isGenerating: true })).toBe(false);
        expect(isTurnCompletionTransition({ isGenerating: true, reason: 'reset' })).toBe(false);
    });

    it('unknown future reason values behave like a genuine completion (only reset is special)', () => {
        expect(isTurnCompletionTransition({ isGenerating: false, reason: 'steer' })).toBe(true);
    });
});

describe('isInActivePath (PM-013 / PM-025 #6: filter strictly, but never against an unestablished path)', () => {
    it('an EMPTY path means "not established yet" and allows everything', () => {
        // Filtering against a not-yet-loaded path silently dropped every streaming
        // update (findIndex === -1 forever — message never rendered).
        expect(isInActivePath(new Set(), 'any-id')).toBe(true);
    });

    it('a non-empty path admits members and rejects non-members (version-switch background stream)', () => {
        const path = new Set(['m1', 'm2']);
        expect(isInActivePath(path, 'm1')).toBe(true);
        // The old branch keeps streaming server-side after a version switch; its
        // updates must not touch the UI showing the new branch.
        expect(isInActivePath(path, 'old-branch-msg')).toBe(false);
    });
});

describe('filterSubagentsByParentMessage (PM-029 #5: no proof of invalidity before messages load)', () => {
    const subagents = [
        { taskId: 'task-1', parentMessageId: 'msg-a' },
        { taskId: 'task-2', parentMessageId: 'msg-b' },
    ];

    it('keeps ALL subagents while the thread messages have not loaded (null or empty set)', () => {
        // The historical bug: validation ran before messages loaded, the id set was
        // empty, and every legitimate subagent vanished on thread switch.
        expect(filterSubagentsByParentMessage(subagents, null)).toEqual(subagents);
        expect(filterSubagentsByParentMessage(subagents, new Set())).toEqual(subagents);
    });

    it('filters against a loaded, non-empty id set', () => {
        const loaded = new Set(['msg-a', 'msg-other']);
        expect(filterSubagentsByParentMessage(subagents, loaded)).toEqual([{ taskId: 'task-1', parentMessageId: 'msg-a' }]);
    });

    it('keeps everything when all parents are present', () => {
        expect(filterSubagentsByParentMessage(subagents, new Set(['msg-a', 'msg-b']))).toEqual(subagents);
    });
});

describe('shouldApplyStreamingMessageUpdate (PM-034 #1: a parts-growth update must never be skipped)', () => {
    const base = {
        metadata: undefined,
        updatedParts: [textPart('hello')] as MessageParts,
        previousParts: [textPart('hello')] as MessageParts,
        previousSnapshotId: undefined,
    };

    it('skips a truly meaningless mid-stream update (stale DB row must not clobber accumulated text)', () => {
        expect(shouldApplyStreamingMessageUpdate(base)).toBe(false);
    });

    it('applies a reaction added or removed on a still-streaming message, and only when it changed', () => {
        const thumbs = [{ emoji: '👍', reactedAt: 't' }];
        expect(shouldApplyStreamingMessageUpdate({ ...base, metadata: { reactions: thumbs } })).toBe(true);
        expect(shouldApplyStreamingMessageUpdate({ ...base, metadata: { reactions: [] }, previousReactions: thumbs })).toBe(true);
        expect(shouldApplyStreamingMessageUpdate({ ...base, metadata: { reactions: thumbs }, previousReactions: thumbs })).toBe(false);
        expect(shouldApplyStreamingMessageUpdate({ ...base, metadata: { reactions: [] } })).toBe(false);
    });

    it('applies the stop mark so a stopped turn is not rendered from unmarked accumulated state', () => {
        expect(shouldApplyStreamingMessageUpdate({ ...base, metadata: { stopped: true } })).toBe(true);
    });

    it('applies when the part COUNT grows — the detached-permission-card bug', () => {
        // A permission_request arriving before its tool_call adds a NEW tool part
        // with no metadata change. Skipping this update left the permission card
        // detached at the bottom of the thread, out of context.
        expect(
            shouldApplyStreamingMessageUpdate({
                ...base,
                updatedParts: [textPart('hello'), toolPart('call-1', 'input-available')],
            })
        ).toBe(true);
    });

    it('applies when the part count shrinks, too (count change in either direction is structural)', () => {
        expect(shouldApplyStreamingMessageUpdate({ ...base, updatedParts: [] })).toBe(true);
    });

    it('applies on a tool state transition at equal part count', () => {
        expect(
            shouldApplyStreamingMessageUpdate({
                ...base,
                previousParts: [toolPart('call-1', 'input-available')],
                updatedParts: [toolPart('call-1', 'output-available')],
            })
        ).toBe(true);
    });

    it('does not treat an unchanged tool state as a change', () => {
        expect(
            shouldApplyStreamingMessageUpdate({
                ...base,
                previousParts: [toolPart('call-1', 'output-available')],
                updatedParts: [toolPart('call-1', 'output-available')],
            })
        ).toBe(false);
    });

    it.each([
        ['usage', { usage: { totalTokens: 10 } }],
        ['turnEndReason', { turnEndReason: 'stop' }],
        ['_stuckStateFixed', { _stuckStateFixed: true }],
        ['usedMemories', { usedMemories: [{ id: 'm1' }] }],
        ['autoSelectedTools', { autoSelectedTools: ['Bash'] }],
        ['autoSelectedSkills', { autoSelectedSkills: ['commit'] }],
        ['createdMemories', { createdMemories: [{ id: 'm2' }] }],
        ['deletedMemories', { deletedMemories: ['m3'] }],
    ])('applies on important metadata: %s', (_name, metadata) => {
        expect(
            shouldApplyStreamingMessageUpdate({
                ...base,
                metadata: metadata as Parameters<typeof shouldApplyStreamingMessageUpdate>[0]['metadata'],
            })
        ).toBe(true);
    });

    it('applies on a snapshotId CHANGE but not on a snapshotId re-send', () => {
        expect(
            shouldApplyStreamingMessageUpdate({
                ...base,
                metadata: { snapshotId: 'snap-2' } as Parameters<typeof shouldApplyStreamingMessageUpdate>[0]['metadata'],
                previousSnapshotId: 'snap-1',
            })
        ).toBe(true);
        expect(
            shouldApplyStreamingMessageUpdate({
                ...base,
                metadata: { snapshotId: 'snap-1' } as Parameters<typeof shouldApplyStreamingMessageUpdate>[0]['metadata'],
                previousSnapshotId: 'snap-1',
            })
        ).toBe(false);
    });

    it('empty metadata arrays do not count as important', () => {
        expect(
            shouldApplyStreamingMessageUpdate({
                ...base,
                metadata: { usedMemories: [], autoSelectedTools: [] } as unknown as Parameters<typeof shouldApplyStreamingMessageUpdate>[0]['metadata'],
            })
        ).toBe(false);
    });
});

describe('collectToolStates', () => {
    it('maps toolCallId → state, defaulting missing state to empty string, ignoring non-tool parts', () => {
        const parts = [textPart('x'), toolPart('call-1', 'output-available'), { type: 'tool-Read', toolCallId: 'call-2' } as unknown as MessageParts[number]];
        const states = collectToolStates(parts as MessageParts);
        expect(states.get('call-1')).toBe('output-available');
        expect(states.get('call-2')).toBe('');
        expect(states.size).toBe(2);
    });
});
