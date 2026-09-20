import { useCallback, useRef, useState, type DragEvent } from 'react';
import { useSetAtom } from 'jotai';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import type { ComposerReferenceToken } from '@/lib/references/core';
import { isReferenceDrag, readReferenceDragData } from '@/lib/references/dragDrop';

export interface ReferenceDropZoneOptions {
    /**
     * What the drop does. Default: the reference lands in the pane's composer
     * as an `@` mention through the same handoff the "reference this" actions
     * use, so the composer allocates the label and focuses itself.
     */
    onDrop?: (token: ComposerReferenceToken) => void;
    /**
     * This zone sits inside another one (the composer inside its pane). Its
     * events stop at it, so the outer zone neither counts them nor takes the
     * drop: the pointer over the inner zone reads as "outside" to the outer
     * one, and the two never light up together.
     */
    nested?: boolean;
}

/**
 * Makes an element accept a dragged reference (a sidebar thread row, a chip
 * in a sent message). A conversation pane has two of them: the composer, where
 * a drop becomes an `@` mention, and the pane around it, where a drop opens
 * the object beside the conversation instead.
 *
 * Only reference drags count: file drops keep going to the composer's own
 * zone, and the message / project reorder drags never light this up. The
 * enter/leave counter is the usual fix for children firing leave before the
 * next child fires enter.
 */
export function useReferenceDropZone(options: ReferenceDropZoneOptions = {}): {
    /** A reference is being dragged over the zone right now. */
    active: boolean;
    dropZoneProps: {
        onDragEnter: (e: DragEvent) => void;
        onDragOver: (e: DragEvent) => void;
        onDragLeave: (e: DragEvent) => void;
        onDrop: (e: DragEvent) => void;
    };
} {
    const { onDrop: onDropToken, nested = false } = options;
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
    const [active, setActive] = useState(false);
    const depthRef = useRef(0);

    const onDragEnter = useCallback(
        (e: DragEvent) => {
            if (!isReferenceDrag(e.dataTransfer)) return;
            e.preventDefault();
            if (nested) e.stopPropagation();
            depthRef.current += 1;
            setActive(true);
        },
        [nested]
    );

    const onDragOver = useCallback(
        (e: DragEvent) => {
            if (!isReferenceDrag(e.dataTransfer)) return;
            e.preventDefault();
            if (nested) e.stopPropagation();
            e.dataTransfer.dropEffect = 'copy';
        },
        [nested]
    );

    const onDragLeave = useCallback(
        (e: DragEvent) => {
            if (!isReferenceDrag(e.dataTransfer)) return;
            if (nested) e.stopPropagation();
            depthRef.current = Math.max(0, depthRef.current - 1);
            if (depthRef.current === 0) setActive(false);
        },
        [nested]
    );

    const onDrop = useCallback(
        (e: DragEvent) => {
            if (!isReferenceDrag(e.dataTransfer)) return;
            e.preventDefault();
            if (nested) e.stopPropagation();
            depthRef.current = 0;
            setActive(false);
            const token = readReferenceDragData(e.dataTransfer);
            if (!token) return;
            if (onDropToken) onDropToken(token);
            else setPendingInsert(makeReferenceInsert(token));
        },
        [nested, onDropToken, setPendingInsert]
    );

    return { active, dropZoneProps: { onDragEnter, onDragOver, onDragLeave, onDrop } };
}
