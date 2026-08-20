/**
 * Auto-detected region-redaction suggestions for Window Capture.
 *
 * Scans the live DOM for content blocks a user might want to pixelate —
 * message paragraphs, list items, code blocks, headings, table cells, images,
 * and text inputs — and returns their viewport rects. Runs at capture time
 * (inside captureWindowRaw, after the redaction classes have painted) so the
 * rects match the captured frame exactly.
 *
 * Deliberately generic: it keys off semantic content tags rather than chat
 * component internals, so it keeps working across ChatMessageCard refactors
 * and also covers settings pages, tool cards, and the composer.
 */

import type { CandidateRegion } from './windowCapture';

const CANDIDATE_SELECTOR = ['p', 'li', 'pre', 'blockquote', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'td', 'img', 'textarea', '[contenteditable="true"]'].join(', ');

/** Enough for any realistic screenful; a hard cap keeps the overlay sane. */
const MAX_CANDIDATES = 150;

const MIN_WIDTH = 24;
const MIN_HEIGHT = 12;

export function collectRedactionCandidates(viewportWidth: number, viewportHeight: number): CandidateRegion[] {
    const accepted: { el: Element; region: CandidateRegion }[] = [];
    for (const el of document.querySelectorAll(CANDIDATE_SELECTOR)) {
        if (accepted.length >= MAX_CANDIDATES) break;
        const rect = el.getBoundingClientRect();
        if (rect.width < MIN_WIDTH || rect.height < MIN_HEIGHT) continue;
        if (rect.bottom <= 0 || rect.right <= 0 || rect.top >= viewportHeight || rect.left >= viewportWidth) continue;
        // Capture-time UI (this dialog, toasts) never shows in the frame.
        if (el.closest('[data-capture-hide]')) continue;
        const tag = el.tagName;
        if (tag === 'TEXTAREA') {
            if (!(el as HTMLTextAreaElement).value.trim()) continue;
        } else if (tag !== 'IMG') {
            if (((el as HTMLElement).textContent || '').trim().length < 3) continue;
        }
        // visibility:hidden elements (e.g. DOM-redacted spans) keep their
        // layout box — getBoundingClientRect alone would accept them.
        const host = el as HTMLElement;
        if (typeof host.checkVisibility === 'function' && !host.checkVisibility()) continue;
        // Keep only the outermost block: a blockquote swallows its paragraphs,
        // a list item its nested lists. Document order guarantees ancestors
        // are visited before descendants.
        if (accepted.some(a => a.el.contains(el))) continue;
        const x = Math.max(0, rect.left);
        const y = Math.max(0, rect.top);
        const width = Math.min(viewportWidth, rect.right) - x;
        const height = Math.min(viewportHeight, rect.bottom) - y;
        if (width < MIN_WIDTH || height < MIN_HEIGHT) continue;
        accepted.push({
            el,
            region: {
                x,
                y,
                width,
                height,
                key: `r:${Math.round(x)}:${Math.round(y)}:${Math.round(width)}:${Math.round(height)}`,
            },
        });
    }
    return accepted.map(a => a.region);
}
