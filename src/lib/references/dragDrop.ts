import { type ComposerReferenceToken, formatInlineReference, formatReferenceUri, isReferenceUri, parseReferenceUri, sanitizeReferenceLabel } from './core';

/**
 * A reference in flight on the native drag clipboard.
 *
 * Any list that shows an object (the sidebar's thread rows today) can hand it
 * over by drag; the conversation pane takes the drop and turns it into an `@`
 * mention in the composer — the same token the picker would have inserted, so
 * nothing downstream knows the difference. The payload rides under its own
 * MIME type so file drops, message reordering and project reordering (all
 * plain `text/plain` or `Files`) never mistake it for theirs, and it also
 * carries the materialised `@[label](uri)` as text so a drop into any other
 * text field still lands something readable.
 */
export const REFERENCE_DRAG_MIME = 'application/x-alma-reference';

export function setReferenceDragData(dataTransfer: DataTransfer, token: ComposerReferenceToken): void {
    const label = sanitizeReferenceLabel(token.label);
    dataTransfer.effectAllowed = 'copyLink';
    dataTransfer.setData(REFERENCE_DRAG_MIME, JSON.stringify({ ...token, label }));
    dataTransfer.setData('text/plain', formatInlineReference(label, token.uri));
}

/** Cheap check usable during dragover, when the data itself is not readable yet. */
export function isReferenceDrag(dataTransfer: DataTransfer | null | undefined): boolean {
    return !!dataTransfer && Array.from(dataTransfer.types).includes(REFERENCE_DRAG_MIME);
}

/** The token on a drop, or null when the payload is missing or not ours. */
export function readReferenceDragData(dataTransfer: DataTransfer | null | undefined): ComposerReferenceToken | null {
    if (!dataTransfer) return null;
    const raw = dataTransfer.getData(REFERENCE_DRAG_MIME);
    if (!raw) return null;
    try {
        const parsed = JSON.parse(raw) as Partial<ComposerReferenceToken>;
        if (typeof parsed.uri !== 'string' || !isReferenceUri(parsed.uri)) return null;
        const kind = parseReferenceUri(parsed.uri)?.kind;
        if (!kind) return null;
        const label = sanitizeReferenceLabel(typeof parsed.label === 'string' ? parsed.label : '');
        return { uri: parsed.uri, kind, label };
    } catch {
        return null;
    }
}

/**
 * Spread onto a row that shows a referenceable object to make it draggable
 * into a conversation pane. The row keeps its click / double-click; only a
 * real drag arms the payload.
 */
export function referenceDragProps(token: ComposerReferenceToken): { draggable: true; onDragStart: (e: { dataTransfer: DataTransfer }) => void } {
    return {
        draggable: true,
        onDragStart: e => setReferenceDragData(e.dataTransfer, token),
    };
}

export function threadDragProps(threadId: string, title: string): ReturnType<typeof referenceDragProps> {
    return referenceDragProps({ uri: formatReferenceUri('thread', threadId), kind: 'thread', label: title });
}
