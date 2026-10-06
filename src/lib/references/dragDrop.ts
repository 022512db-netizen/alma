import {
    type ComposerReferenceToken,
    type ReferenceKind,
    REFERENCE_KINDS,
    formatInlineReference,
    formatReferenceUri,
    isReferenceUri,
    parseReferenceUri,
    sanitizeReferenceLabel,
} from './core';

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
/**
 * The token's kind, mirrored as an empty entry under its own type. During
 * dragover the payload is sealed but the type list is readable, and a pane
 * offering to split for a thread must know before the drop that it IS a
 * thread being dragged — a file or a message gets no split zones.
 */
const REFERENCE_DRAG_KIND_PREFIX = `${REFERENCE_DRAG_MIME}-kind-`;
/**
 * The token's URI, mirrored the same way so a pane can tell during dragover
 * WHICH thread is coming — one already in its split group is a move, not a
 * new pane, and must stay droppable when the group is full. Types are
 * lowercased by the browser, so the URI rides as hex, which survives that.
 */
const REFERENCE_DRAG_URI_PREFIX = `${REFERENCE_DRAG_MIME}-uri-`;

function toHex(text: string): string {
    return Array.from(new TextEncoder().encode(text), byte => byte.toString(16).padStart(2, '0')).join('');
}

function fromHex(hex: string): string | null {
    if (hex.length === 0 || hex.length % 2 !== 0 || !/^[0-9a-f]+$/i.test(hex)) return null;
    const bytes = new Uint8Array(hex.length / 2);
    for (let i = 0; i < bytes.length; i++) bytes[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
    try {
        return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    } catch {
        return null;
    }
}

export function setReferenceDragData(dataTransfer: DataTransfer, token: ComposerReferenceToken): void {
    const label = sanitizeReferenceLabel(token.label);
    dataTransfer.effectAllowed = 'copyLink';
    dataTransfer.setData(REFERENCE_DRAG_MIME, JSON.stringify({ ...token, label }));
    dataTransfer.setData(`${REFERENCE_DRAG_KIND_PREFIX}${token.kind}`, '1');
    dataTransfer.setData(`${REFERENCE_DRAG_URI_PREFIX}${toHex(token.uri)}`, '1');
    dataTransfer.setData('text/plain', formatInlineReference(label, token.uri));
}

/** The dragged reference's kind, readable during dragover; null when not ours or unmarked. */
export function referenceDragKind(dataTransfer: DataTransfer | null | undefined): ReferenceKind | null {
    if (!dataTransfer) return null;
    for (const type of Array.from(dataTransfer.types)) {
        if (!type.startsWith(REFERENCE_DRAG_KIND_PREFIX)) continue;
        const kind = type.slice(REFERENCE_DRAG_KIND_PREFIX.length);
        if ((REFERENCE_KINDS as readonly string[]).includes(kind)) return kind as ReferenceKind;
    }
    return null;
}

/** The dragged reference's URI, readable during dragover; null when not ours or unmarked. */
export function referenceDragUri(dataTransfer: DataTransfer | null | undefined): string | null {
    if (!dataTransfer) return null;
    for (const type of Array.from(dataTransfer.types)) {
        if (!type.startsWith(REFERENCE_DRAG_URI_PREFIX)) continue;
        const uri = fromHex(type.slice(REFERENCE_DRAG_URI_PREFIX.length));
        if (uri && isReferenceUri(uri)) return uri;
    }
    return null;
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

/**
 * A conversation that does not exist yet: the project header's "+" dragged
 * out instead of clicked. It only ever lands on a pane's edge, where the new
 * conversation opens as a split on that side; it is not a reference, so the
 * composer never turns it into an `@` mention. The project rides in the type
 * list (hex, like the reference URI) so the pane can tell during dragover.
 */
export const NEW_THREAD_DRAG_MIME = 'application/x-alma-new-thread';
const NEW_THREAD_DRAG_PROJECT_PREFIX = `${NEW_THREAD_DRAG_MIME}-project-`;

export function newThreadDragProps(workspaceId: string | null): {
    draggable: true;
    onDragStart: (e: { dataTransfer: DataTransfer; currentTarget: EventTarget; stopPropagation: () => void }) => void;
    onDragEnd: (e: { stopPropagation: () => void }) => void;
} {
    return {
        draggable: true,
        onDragStart: e => {
            // The header around the button is draggable too (project reordering).
            e.stopPropagation();
            setProjectDragImage(e.dataTransfer, e.currentTarget);
            e.dataTransfer.effectAllowed = 'copy';
            e.dataTransfer.setData(NEW_THREAD_DRAG_MIME, JSON.stringify({ workspaceId }));
            e.dataTransfer.setData(`${NEW_THREAD_DRAG_PROJECT_PREFIX}${toHex(workspaceId ?? '')}`, '1');
        },
        onDragEnd: e => e.stopPropagation(),
    };
}

/**
 * The browser's default ghost for the "+" is the "+" itself, which says
 * nothing about where the new conversation will live. Drag a chip with the
 * project's own glyph and name instead (the header marks both), so the pointer
 * carries the project it is about to open a conversation in.
 */
function setProjectDragImage(dataTransfer: DataTransfer, source: EventTarget): void {
    if (!(source instanceof Element) || typeof dataTransfer.setDragImage !== 'function') return;
    const header = source.closest('[data-project-header]');
    const glyph = header?.querySelector('[data-project-glyph]');
    const name = header?.querySelector('[data-project-name]')?.textContent?.trim();
    if (!glyph || !name) return;
    const chip = document.createElement('div');
    chip.className =
        'fixed left-0 -top-[200px] z-[9999] flex max-w-[220px] items-center gap-1.5 rounded-lg border border-border/60 bg-background py-1 pr-2.5 pl-1.5 text-[12px] font-medium text-foreground/85 shadow-sm';
    const icon = glyph.cloneNode(true) as Element;
    icon.removeAttribute('data-project-glyph');
    const label = document.createElement('span');
    label.className = 'truncate';
    label.textContent = name;
    chip.append(icon, label);
    document.body.appendChild(chip);
    dataTransfer.setDragImage(chip, 12, chip.offsetHeight / 2);
    // The browser snapshots the image synchronously; the node is not needed after this task.
    setTimeout(() => chip.remove(), 0);
}

export function isNewThreadDrag(dataTransfer: DataTransfer | null | undefined): boolean {
    return !!dataTransfer && Array.from(dataTransfer.types).includes(NEW_THREAD_DRAG_MIME);
}

/** The project the new conversation belongs to (null = none); undefined when this is not a new-thread drop. */
export function readNewThreadDragData(dataTransfer: DataTransfer | null | undefined): { workspaceId: string | null } | undefined {
    if (!dataTransfer) return undefined;
    const raw = dataTransfer.getData(NEW_THREAD_DRAG_MIME);
    if (!raw) return undefined;
    try {
        const parsed = JSON.parse(raw) as { workspaceId?: unknown };
        return { workspaceId: typeof parsed.workspaceId === 'string' && parsed.workspaceId ? parsed.workspaceId : null };
    } catch {
        // Not our payload after all.
        return undefined;
    }
}

/** A drag that only a conversation pane's edges take: a thread row, a chip, or a new conversation. */
export function isPaneDrag(dataTransfer: DataTransfer | null | undefined): boolean {
    return isReferenceDrag(dataTransfer) || isNewThreadDrag(dataTransfer);
}
