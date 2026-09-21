/**
 * Preload for the in-app browser's <webview> guests (attached in main.ts via
 * `will-attach-webview`, so every tab gets it — the CDP binding covers only
 * the one tab the agent drives).
 *
 * The guest cannot draw Alma's UI, and its pointer events never reach the
 * host; this is the one thing the host needs from a page on its own: where
 * the text selection is. It reports `alma:selection` with the selected text
 * and the selection's viewport rect (or null once it collapses), and the
 * host draws the same strip a selection in a message gets over it.
 *
 * Sandboxed: only `electron`'s ipcRenderer and the DOM. Nothing is added to
 * the page's world.
 */
import { ipcRenderer } from 'electron';

interface SelectionReport {
    text: string;
    rect: { x: number; y: number; width: number; height: number };
    viewport: { width: number; height: number };
}

const MAX_TEXT = 20_000;
let last: string | null = null;
let raf = 0;

function currentSelection(): SelectionReport | null {
    const sel = document.getSelection();
    if (!sel || sel.rangeCount === 0 || sel.isCollapsed) return null;
    const text = sel.toString().trim();
    if (!text) return null;
    // A selection inside an editable field is the person typing, not reading.
    const anchor = sel.anchorNode instanceof Element ? sel.anchorNode : sel.anchorNode?.parentElement;
    if (anchor?.closest('input, textarea, [contenteditable=""], [contenteditable="true"]')) return null;
    const range = sel.getRangeAt(0);
    const rects = range.getClientRects();
    // Anchor the strip on the first line of the selection: a page-long
    // selection's bounding box is the page, its first line is where the
    // person is looking.
    const first = rects.length > 0 ? rects[0] : range.getBoundingClientRect();
    const bounding = range.getBoundingClientRect();
    if (first.width === 0 && first.height === 0) return null;
    const rect =
        rects.length > 1
            ? { x: first.left, y: first.top, width: first.width, height: bounding.bottom - first.top }
            : { x: first.left, y: first.top, width: first.width, height: first.height };
    return {
        text: text.slice(0, MAX_TEXT),
        rect,
        viewport: { width: window.innerWidth, height: window.innerHeight },
    };
}

function report(force = false) {
    const next = currentSelection();
    const key = next ? JSON.stringify(next) : null;
    if (!force && key === last) return;
    last = key;
    ipcRenderer.sendToHost('alma:selection', next);
}

function scheduleReport() {
    if (raf) return;
    raf = requestAnimationFrame(() => {
        raf = 0;
        report();
    });
}

// The strip shows once the gesture ends, not while the highlight is still
// growing under the pointer (a strip chasing the cursor is the thing that
// gets in the way of selecting).
let selecting = false;
document.addEventListener(
    'mousedown',
    () => {
        selecting = true;
        if (last !== null) {
            last = null;
            ipcRenderer.sendToHost('alma:selection', null);
        }
    },
    true
);
document.addEventListener(
    'mouseup',
    () => {
        selecting = false;
        // The selection settles after mouseup's default action.
        setTimeout(() => report(), 0);
    },
    true
);
document.addEventListener(
    'keyup',
    e => {
        if (e.shiftKey || e.key === 'Shift' || (e.key === 'a' && (e.metaKey || e.ctrlKey))) scheduleReport();
    },
    true
);
document.addEventListener('selectionchange', () => {
    // Only collapses are worth reporting mid-gesture; the new rect waits for mouseup.
    if (selecting) return;
    const sel = document.getSelection();
    if (!sel || sel.isCollapsed || sel.rangeCount === 0) scheduleReport();
});
// Scrolling moves the selection under a fixed strip: follow it.
document.addEventListener('scroll', () => scheduleReport(), true);
window.addEventListener('resize', () => scheduleReport());
window.addEventListener('pagehide', () => {
    last = null;
    ipcRenderer.sendToHost('alma:selection', null);
});
