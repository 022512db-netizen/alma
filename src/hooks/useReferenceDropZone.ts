import { useCallback, useRef, useState, type DragEvent } from 'react';
import { useSetAtom } from 'jotai';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import { isReferenceDrag, readReferenceDragData } from '@/lib/references/dragDrop';

/**
 * Makes a whole conversation pane accept a dragged reference (a sidebar
 * thread row, say): the drop lands in the pane's composer as an `@` mention
 * through the same handoff the "reference this" actions use, so the composer
 * allocates the label and focuses itself.
 *
 * Only reference drags count: file drops keep going to the composer's own
 * zone, and the message / project reorder drags never light this up. The
 * enter/leave counter is the usual fix for children firing leave before the
 * next child fires enter.
 */
export function useReferenceDropZone(): {
    /** A reference is being dragged over the pane right now. */
    active: boolean;
    dropZoneProps: {
        onDragEnter: (e: DragEvent) => void;
        onDragOver: (e: DragEvent) => void;
        onDragLeave: (e: DragEvent) => void;
        onDrop: (e: DragEvent) => void;
    };
} {
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
    const [active, setActive] = useState(false);
    const depthRef = useRef(0);

    const onDragEnter = useCallback((e: DragEvent) => {
        if (!isReferenceDrag(e.dataTransfer)) return;
        e.preventDefault();
        depthRef.current += 1;
        setActive(true);
    }, []);

    const onDragOver = useCallback((e: DragEvent) => {
        if (!isReferenceDrag(e.dataTransfer)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'copy';
    }, []);

    const onDragLeave = useCallback((e: DragEvent) => {
        if (!isReferenceDrag(e.dataTransfer)) return;
        depthRef.current = Math.max(0, depthRef.current - 1);
        if (depthRef.current === 0) setActive(false);
    }, []);

    const onDrop = useCallback(
        (e: DragEvent) => {
            if (!isReferenceDrag(e.dataTransfer)) return;
            e.preventDefault();
            depthRef.current = 0;
            setActive(false);
            const token = readReferenceDragData(e.dataTransfer);
            if (token) setPendingInsert(makeReferenceInsert(token));
        },
        [setPendingInsert]
    );

    return { active, dropZoneProps: { onDragEnter, onDragOver, onDragLeave, onDrop } };
}
