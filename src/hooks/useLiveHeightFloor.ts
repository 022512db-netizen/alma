import { useLayoutEffect, type RefObject } from 'react';

/**
 * Holds a live-streaming block at its high-water-mark height.
 *
 * The thread is bottom-anchored, so while the newest assistant message streams,
 * every height DECREASE of that message shoves everything above it downwards and
 * the next growth shoves it back up. Live tool activity shrinks all the time —
 * the rail swaps from "8 files read" to a one-line "Thinking", a segment folds
 * back to its one-row header, a tool card collapses its output — and each of
 * those bounced the whole thread.
 *
 * Fix: while `live`, a ResizeObserver raises `min-height` to the tallest size
 * seen so far and never lowers it. The block can only grow (one direction, the
 * one a bottom-anchored list handles without pushing content around). When
 * `live` ends the floor eases out over one short transition, so a turn settles
 * at most once, at its end, instead of on every tool gap. (Per-delta height
 * animation while streaming would fight virtua's follow loop; a single ease at
 * the end runs after the follow loop has gone quiet.)
 *
 * The floor is written straight to `el.style`, never through React state:
 * observers fire per delta and a re-render per delta is exactly the cost the
 * memoised message cards exist to avoid.
 */
const RELEASE_MS = 240;

export function useLiveHeightFloor(ref: RefObject<HTMLElement | null>, live: boolean, options: { release?: 'ease' | 'instant' } = {}): void {
    const release = options.release ?? 'ease';
    useLayoutEffect(() => {
        const el = ref.current;
        if (!el || !live) return;
        let floor = 0;
        const observer = new ResizeObserver(entries => {
            const entry = entries[entries.length - 1];
            if (!entry) return;
            // border-box: the floor must include padding, or a padded block would
            // be clamped smaller than it already is and still shrink by the padding.
            const size = entry.borderBoxSize?.[0]?.blockSize ?? el.getBoundingClientRect().height;
            if (size <= floor) return;
            floor = size;
            el.style.minHeight = `${floor}px`;
        });
        observer.observe(el);
        return () => {
            observer.disconnect();
            if (release === 'instant' || floor === 0 || !el.isConnected || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
                el.style.minHeight = '';
                return;
            }
            // Ease the floor down to 0: the box shrinks smoothly until its content
            // holds it up, then stops. Both properties are set before the next
            // style recalc, so the transition applies to this change.
            el.style.transition = `min-height ${RELEASE_MS}ms ease-out`;
            el.style.minHeight = '0px';
            window.setTimeout(() => {
                el.style.transition = '';
                el.style.minHeight = '';
            }, RELEASE_MS + 50);
        };
    }, [ref, live, release]);
}
