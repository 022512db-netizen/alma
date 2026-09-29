import { useLayoutEffect, type RefObject } from 'react';

/**
 * Holds a live-streaming block at (close to) its high-water-mark height.
 *
 * The thread is bottom-anchored, so while the newest assistant message streams,
 * every height DECREASE of that message shoves everything above it downwards and
 * the next growth shoves it back up. The big shrinks are designed out at the
 * source (ActivitySegment keeps the whole run laid out until the turn ends);
 * this is the net under everything else that can still get shorter mid-turn —
 * a tool row collapsing its output, a card swapping a tall state for a short
 * one, a streaming block re-wrapping.
 *
 * While `live`, a ResizeObserver on the content raises the box's
 * `min-height` to the tallest content seen so far. The box can then only grow
 * (the one direction a bottom-anchored list handles without pushing content
 * around) and small shrinks are absorbed as a little slack under the content.
 *
 * The slack is capped (`SLACK_OF_VIEWPORT` of the scroller's height). A floor
 * held at ANY height turned a long thought into a blank screen: the thought
 * had scrolled the segment header above the viewport, the next tool call swapped
 * the rail down to one row at the top of a viewport-tall box, and the visible
 * part of that box was all slack. When the content drops by more than the cap
 * the floor comes down to `content + cap` — a bounded slide instead of a
 * blank screen — and the header stays on screen.
 *
 * The floor never exceeds the box's own `max-height`.
 *
 * When `live` ends the floor is released so a turn settles at most once, at
 * its end: eased by default (per-delta height animation while streaming would
 * fight virtua's follow loop; a single ease at the end runs after the follow
 * loop has gone quiet), or instantly for a box whose parent animates for it.
 *
 * The floor is written straight to `box.style`, never through React state:
 * observers fire per delta and a re-render per delta is exactly the cost the
 * memoised message cards exist to avoid.
 */
const RELEASE_MS = 240;
const SLACK_OF_VIEWPORT = 0.4;

/** Nearest scrolling ancestor (the thread scroller for a message) — the height the slack is measured against. */
function findScroller(el: HTMLElement): HTMLElement | null {
    for (let node = el.parentElement; node; node = node.parentElement) {
        const overflowY = getComputedStyle(node).overflowY;
        if ((overflowY === 'auto' || overflowY === 'scroll') && node.clientHeight > 0) return node;
    }
    return null;
}

export function useLiveHeightFloor(
    boxRef: RefObject<HTMLElement | null>,
    contentRef: RefObject<HTMLElement | null>,
    live: boolean,
    options: { release?: 'ease' | 'instant' } = {}
): void {
    const release = options.release ?? 'ease';
    useLayoutEffect(() => {
        const box = boxRef.current;
        const content = contentRef.current;
        if (!box || !content || !live) return;
        // The box's padding is part of its border box; the floor is set on the
        // box, so it must carry the padding on top of the content height.
        const boxStyle = getComputedStyle(box);
        const padding =
            parseFloat(boxStyle.paddingTop) + parseFloat(boxStyle.paddingBottom) + parseFloat(boxStyle.borderTopWidth) + parseFloat(boxStyle.borderBottomWidth);
        let scroller: HTMLElement | null | undefined;
        let floor = 0;
        // Content height at the last observation — what the turn-end release
        // compares against to spot a shrink that landed in the same commit.
        let seen = content.getBoundingClientRect().height;
        const observer = new ResizeObserver(entries => {
            const entry = entries[entries.length - 1];
            if (!entry) return;
            seen = entry.borderBoxSize?.[0]?.blockSize ?? content.getBoundingClientRect().height;
            // min-height beats max-height, so an uncapped floor grew a
            // capped scroll box (a subagent card) past its cap for the whole
            // run, then snapped it back — scrolled to the top — when it ended.
            const cap = parseFloat(getComputedStyle(box).maxHeight);
            const size = Math.min(
                (entry.borderBoxSize?.[0]?.blockSize ?? content.getBoundingClientRect().height) + padding,
                Number.isFinite(cap) ? cap : Infinity
            );
            if (size > floor) {
                floor = size;
                box.style.minHeight = `${floor}px`;
                return;
            }
            if (scroller === undefined) scroller = findScroller(box);
            const slack = SLACK_OF_VIEWPORT * (scroller?.clientHeight || window.innerHeight);
            if (floor - size > slack) {
                floor = size + slack;
                box.style.minHeight = `${floor}px`;
            }
        });
        observer.observe(content);
        return () => {
            observer.disconnect();
            if (release === 'instant' || floor === 0 || !box.isConnected || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
                box.style.minHeight = '';
                return;
            }
            // Ease the floor down to 0: the box shrinks smoothly until its content
            // holds it up, then stops. Both properties are set before the next
            // style recalc, so the transition applies to this change.
            box.style.transition = `min-height ${RELEASE_MS}ms ease-out`;
            box.style.minHeight = '0px';
            // The ease is only for slack the floor was ALREADY holding. The
            // turn's own end-of-run shrinks (the activity segment folding back
            // to one row) land right after this, while the eased floor is still
            // near its high-water mark: that turned the fold into a fresh gap
            // under the reply — the reply shot up by the height of the fold and
            // then slid back down (the taller the run, the bigger the jump). So
            // any content shrink inside the release window — including one in
            // the very commit that ended the turn — drops the floor at once, in
            // the same frame, and the bottom-anchored list keeps the reply where
            // it was.
            let last = seen;
            const dropFloor = () => {
                box.style.transition = '';
                box.style.minHeight = '';
            };
            if (content.getBoundingClientRect().height < last - 0.5) {
                dropFloor();
                return;
            }
            const shrinkWatch = new ResizeObserver(entries => {
                const entry = entries[entries.length - 1];
                if (!entry) return;
                const size = entry.borderBoxSize?.[0]?.blockSize ?? content.getBoundingClientRect().height;
                if (size < last - 0.5) {
                    shrinkWatch.disconnect();
                    dropFloor();
                }
                last = size;
            });
            shrinkWatch.observe(content);
            window.setTimeout(() => {
                shrinkWatch.disconnect();
                dropFloor();
            }, RELEASE_MS + 50);
        };
    }, [boxRef, contentRef, live, release]);
}
