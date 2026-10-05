import { useCallback, useRef, useState, type DragEvent } from 'react';
import { parseReferenceUri } from '@/lib/references/core';
import { isNewThreadDrag, isPaneDrag, readNewThreadDragData, readReferenceDragData, referenceDragKind, referenceDragUri } from '@/lib/references/dragDrop';
import { CHAT_SPLIT_SIDES, splitZoneAt, type ChatSplitSide } from '@/lib/chatSplit';

export interface ThreadSplitDropZoneOptions {
    /** A thread was dropped on one of the pane's edges. */
    onDropThread: (threadId: string, side: ChatSplitSide) => void;
    /** A project's "+" was dropped on one of the pane's edges: start a conversation there. */
    onDropNewThread?: (workspaceId: string | null, side: ChatSplitSide) => void;
    /**
     * Whether this thread may open on `side` right now; a side it may not
     * (no room for another pane that way) offers nothing, and when none may,
     * only the frame shows. Absent means always.
     */
    canOpen?: (threadId: string, side: ChatSplitSide) => boolean;
}

/**
 * Makes a conversation pane take a dragged THREAD on its edges and open it as
 * another conversation there: the left and right bands split side by side,
 * the top and bottom bands stack. The middle offers nothing, and neither
 * do other kinds of reference — the composer nested in the pane is where a
 * drop becomes an `@` mention, and it stops its own events before they reach
 * here. `zone` is the side the pointer is asking for right now, for the
 * half-pane highlight.
 */
export function useThreadSplitDropZone({ onDropThread, onDropNewThread, canOpen }: ThreadSplitDropZoneOptions): {
    /** A reference is being dragged over the pane. */
    active: boolean;
    /** The split the pointer's position asks for, null in the neutral middle or for non-thread drags. */
    zone: ChatSplitSide | null;
    dropZoneProps: {
        onDragEnter: (e: DragEvent) => void;
        onDragOver: (e: DragEvent) => void;
        onDragLeave: (e: DragEvent) => void;
        onDrop: (e: DragEvent) => void;
    };
} {
    const [active, setActive] = useState(false);
    const [zone, setZone] = useState<ChatSplitSide | null>(null);
    const zoneRef = useRef<ChatSplitSide | null>(null);
    const depthRef = useRef(0);

    const updateZone = (next: ChatSplitSide | null) => {
        if (zoneRef.current === next) return;
        zoneRef.current = next;
        setZone(next);
    };

    const onDragEnter = useCallback((e: DragEvent) => {
        if (!isPaneDrag(e.dataTransfer)) return;
        e.preventDefault();
        depthRef.current += 1;
        setActive(true);
    }, []);

    const onDragOver = useCallback(
        (e: DragEvent) => {
            if (!isPaneDrag(e.dataTransfer)) return;
            e.preventDefault();
            let next: ChatSplitSide | null = null;
            const newThread = isNewThreadDrag(e.dataTransfer);
            if ((newThread && onDropNewThread) || referenceDragKind(e.dataTransfer) === 'thread') {
                // A conversation that does not exist yet is never already in the group.
                const dragged = newThread ? '' : draggedThreadId(e.dataTransfer);
                const allowed = canOpen ? CHAT_SPLIT_SIDES.filter(side => canOpen(dragged, side)) : CHAT_SPLIT_SIDES;
                const rect = e.currentTarget.getBoundingClientRect();
                next = splitZoneAt(e.clientX - rect.left, e.clientY - rect.top, rect.width, rect.height, allowed);
            }
            updateZone(next);
            e.dataTransfer.dropEffect = next ? 'copy' : 'none';
        },
        [canOpen, onDropNewThread]
    );

    const onDragLeave = useCallback((e: DragEvent) => {
        if (!isPaneDrag(e.dataTransfer)) return;
        depthRef.current = Math.max(0, depthRef.current - 1);
        if (depthRef.current === 0) {
            setActive(false);
            updateZone(null);
        }
    }, []);

    const onDrop = useCallback(
        (e: DragEvent) => {
            if (!isPaneDrag(e.dataTransfer)) return;
            e.preventDefault();
            depthRef.current = 0;
            setActive(false);
            const side = zoneRef.current;
            updateZone(null);
            if (!side) return;
            const newThread = readNewThreadDragData(e.dataTransfer);
            if (newThread) {
                onDropNewThread?.(newThread.workspaceId, side);
                return;
            }
            const token = readReferenceDragData(e.dataTransfer);
            if (!token || token.kind !== 'thread') return;
            const parsed = parseReferenceUri(token.uri);
            if (!parsed || parsed.kind !== 'thread' || !parsed.id) return;
            onDropThread(parsed.id, side);
        },
        [onDropThread, onDropNewThread]
    );

    return { active, zone, dropZoneProps: { onDragEnter, onDragOver, onDragLeave, onDrop } };
}

/** The thread id mirrored on the drag's type list, or '' when it is not readable. */
function draggedThreadId(dataTransfer: DataTransfer | null): string {
    const parsed = parseReferenceUri(referenceDragUri(dataTransfer) ?? '');
    return parsed?.kind === 'thread' ? parsed.id : '';
}
