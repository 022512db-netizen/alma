import type { ChatMessage } from '@/types/chat';

/**
 * Thread event gates — pure predicates for the live WebSocket event handlers
 * (Chat.tsx / ChatLayout.tsx).
 *
 * Companion to threadStateLedger.ts (the message-list reconciliation
 * rulebook): these gate WHETHER an event handler acts at all, and each one
 * encodes a documented historical incident. They used to live inline in the
 * handlers, where no unit test could reach them — which is exactly how the
 * bugs below shipped, got fixed, and later regressed. Keep them pure and keep
 * every change covered by threadEventGates.test.ts.
 */

/**
 * Does this `thread_generating` broadcast mean "a turn just finished"?
 *
 * PM-012 / CLAUDE.md rule 7: a broadcast must not overload semantics. The
 * server also emits `thread_generating:{isGenerating:false, reason:'reset'}`
 * as a pure STATE SYNC (e.g. Stop pressed on an idle thread to unstick a
 * stale button). Completion-type side effects — clearing retry state, phase
 * indicators, releasing one-shot skill pins, image placeholders — must run
 * only on a genuine turn transition. Hanging them on a bare
 * `isGenerating:false` once cleared the regenerate UI ~50ms after retry
 * start (the "three-stage blink").
 */
export function isTurnCompletionTransition(data: { isGenerating: boolean; reason?: string }): boolean {
    return !data.isGenerating && data.reason !== 'reset';
}

/**
 * Is a message part of the currently displayed path?
 *
 * An EMPTY active path means "not established yet" and must allow everything
 * (PM-013: filtering against a not-yet-loaded path silently dropped every
 * subagent/streaming update — `findIndex() === -1` forever, message never
 * rendered). A non-empty path filters strictly: after a version switch the
 * old branch keeps streaming in the background and must not touch the UI
 * (PM-025 #6: streaming content rendered on the wrong message version).
 */
export function isInActivePath(activePath: ReadonlySet<string>, messageId: string): boolean {
    return activePath.size === 0 || activePath.has(messageId);
}

/**
 * Validate restored subagents against the thread's loaded messages.
 *
 * PM-029 #5: this validation once ran BEFORE the thread's messages had
 * loaded, so `loadedMessageIds` was empty and every legitimate subagent was
 * filtered out (vanished on thread switch). Rule: no messages loaded yet →
 * no proof of invalidity → keep everything; they are validated again once
 * messages load. Only filter against a non-empty id set.
 */
export function filterSubagentsByParentMessage<T extends { parentMessageId: string }>(subagents: T[], loadedMessageIds: ReadonlySet<string> | null): T[] {
    if (!loadedMessageIds || loadedMessageIds.size === 0) return subagents;
    return subagents.filter(s => loadedMessageIds.has(s.parentMessageId));
}

type MessageParts = NonNullable<ChatMessage['message']['parts']>;

/** Metadata fields that make a mid-stream `message_updated` worth applying. */
type StreamingUpdateMetadata =
    | (ChatMessage['metadata'] & {
          _stuckStateFixed?: unknown;
      })
    | undefined;

/** Extract toolCallId → state for every tool part in a parts array. */
export function collectToolStates(parts: MessageParts): Map<string, string> {
    const states = new Map<string, string>();
    for (const part of parts) {
        const toolCallId = (part as { toolCallId?: string }).toolCallId;
        if (toolCallId) {
            states.set(toolCallId, (part as { state?: string }).state ?? '');
        }
    }
    return states;
}

/**
 * Should a `message_updated` arriving DURING active delta streaming update
 * React state?
 *
 * Context: while deltas stream, the DB row is throttled (~1s behind), so a
 * naive apply would overwrite accumulated text with a stale snapshot (text
 * vanishes until generation completes). So mid-stream updates are skipped —
 * UNLESS they carry something the deltas don't:
 *
 *  - important metadata (usage, turnEndReason, memories, auto-selections,
 *    a snapshotId change, a stuck-state repair), or
 *  - a structural parts change: the part COUNT changed (PM-034 #1: a
 *    permission_request arriving before its tool_call adds a new tool part;
 *    skipping that update left the permission card detached at the bottom of
 *    the thread — this exact omission was the bug), or
 *  - a tool part's state transitioned (pending → output-available etc.).
 *
 * `previousSnapshotId` / `previousParts` must be captured BEFORE the
 * accumulator merges the incoming metadata, or the comparison is self-equal.
 */
export function shouldApplyStreamingMessageUpdate(input: {
    metadata: StreamingUpdateMetadata;
    updatedParts: MessageParts;
    previousParts: MessageParts;
    previousSnapshotId: unknown;
    /** The accumulated message's reactions, captured like previousSnapshotId. */
    previousReactions?: unknown;
}): boolean {
    const { metadata, updatedParts, previousParts, previousSnapshotId, previousReactions } = input;

    const hasImportantMetadata = Boolean(
        metadata?.usage ||
            metadata?.turnEndReason ||
            metadata?.stopped ||
            metadata?._stuckStateFixed ||
            (metadata?.snapshotId !== undefined && metadata.snapshotId !== previousSnapshotId) ||
            metadata?.usedMemories?.length ||
            metadata?.autoSelectedTools?.length ||
            metadata?.autoSelectedSkills?.length ||
            metadata?.createdMemories?.length ||
            metadata?.deletedMemories?.length ||
            // A reaction added/removed on a still-streaming message.
            (metadata?.reactions !== undefined && JSON.stringify(metadata.reactions) !== JSON.stringify(previousReactions ?? []))
    );
    if (hasImportantMetadata) return true;

    if (updatedParts.length !== previousParts.length) return true;

    const previousToolStates = collectToolStates(previousParts);
    return updatedParts.some(part => {
        const toolCallId = (part as { toolCallId?: string }).toolCallId;
        if (!toolCallId) return false;
        const previousState = previousToolStates.get(toolCallId);
        return previousState !== undefined && previousState !== ((part as { state?: string }).state ?? '');
    });
}
