import { useCallback, useRef, useState, type DragEvent } from 'react';
import { parseReferenceUri } from '@/lib/references/core';
import { isReferenceDrag, readReferenceDragData, referenceDragKind, referenceDragUri } from '@/lib/references/dragDrop';
import { splitZoneAt, type ChatSplitAxis, type ChatSplitSide } from '@/lib/chatSplit';

export interface ThreadSplitDropZoneOptions {
    /** A thread was dropped on one of the pane's edges. */
    onDropThread: (threadId: string, side: ChatSplitSide) => void;
    /** The axis the pane's group already lines up along; null for a pane on its own. */
    axis?: ChatSplitAxis | null;
    /**
     * Whether this thread may open on an edge right now; when it may not
     * (no room for another pane), the edges offer nothing and only the frame
     * shows. Absent means always.
     */
    canOpen?: (threadId: string) => boolean;
}

/**
 * Makes a conversation pane take a dragged THREAD on its edges and open it as
 * another conversation there: left and right bands split side by side, the
 * lower middle stacks it underneath (a pane already in a group only offers
 * the ends along its axis). The middle offers nothing, and neither
 * do other kinds of reference — the composer nested in the pane is where a
 * drop becomes an `@` mention, and it stops its own events before they reach
 * here. `zone` is the side the pointer is asking for right now, for the
 * half-pane highlight.
 */
export function useThreadSplitDropZone({ onDropThread, axis = null, canOpen }: ThreadSplitDropZoneOptions): {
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
        if (!isReferenceDrag(e.dataTransfer)) return;
        e.preventDefault();
        depthRef.current += 1;
        setActive(true);
    }, []);

    const onDragOver = useCallback(
        (e: DragEvent) => {
            if (!isReferenceDrag(e.dataTransfer)) return;
            e.preventDefault();
            let next: ChatSplitSide | null = null;
            if (referenceDragKind(e.dataTransfer) === 'thread' && (!canOpen || canOpen(draggedThreadId(e.dataTransfer)))) {
                const rect = e.currentTarget.getBoundingClientRect();
                next = splitZoneAt(e.clientX - rect.left, e.clientY - rect.top, rect.width, rect.height, axis);
            }
            updateZone(next);
            e.dataTransfer.dropEffect = next ? 'copy' : 'none';
        },
        [axis, canOpen]
    );

    const onDragLeave = useCallback((e: DragEvent) => {
        if (!isReferenceDrag(e.dataTransfer)) return;
        depthRef.current = Math.max(0, depthRef.current - 1);
        if (depthRef.current === 0) {
            setActive(false);
            updateZone(null);
        }
    }, []);

    const onDrop = useCallback(
        (e: DragEvent) => {
            if (!isReferenceDrag(e.dataTransfer)) return;
            e.preventDefault();
            depthRef.current = 0;
            setActive(false);
            const side = zoneRef.current;
            updateZone(null);
            if (!side) return;
            const token = readReferenceDragData(e.dataTransfer);
            if (!token || token.kind !== 'thread') return;
            const parsed = parseReferenceUri(token.uri);
            if (!parsed || parsed.kind !== 'thread' || !parsed.id) return;
            onDropThread(parsed.id, side);
        },
        [onDropThread]
    );

    return { active, zone, dropZoneProps: { onDragEnter, onDragOver, onDragLeave, onDrop } };
}

/** The thread id mirrored on the drag's type list, or '' when it is not readable. */
function draggedThreadId(dataTransfer: DataTransfer | null): string {
    const parsed = parseReferenceUri(referenceDragUri(dataTransfer) ?? '');
    return parsed?.kind === 'thread' ? parsed.id : '';
}
