'use client';

import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { useReducedMotion } from 'framer-motion';
import { cn } from '@/lib/utils';

/**
 * A region that opens and closes on a measured height, instead of appearing and
 * vanishing between frames.
 *
 * Written for the activity rail, where the content is a list of tool rows whose
 * height is not known ahead of time. `height: auto` cannot be transitioned, so
 * the height is measured and animated to that pixel value, then released back
 * to `auto` once the transition settles — otherwise a row that grows later
 * (a detail opening, streamed text arriving) would be clipped by a stale height.
 *
 * Restraint on purpose: height plus a short fade, one easing curve shared with
 * the rest of the app. No spring, no scale, nothing that draws attention to the
 * animation itself. Content is nudged 2px so the rail reads as unfolding
 * downward rather than materialising in place.
 *
 * EVERY animated property is driven from the effect, never from a React style
 * prop. Binding opacity to `open` in JSX looks equivalent and is not: React
 * commits it the instant the prop flips, so the content blanks before the
 * height has moved and the close reads as an instant cut with no animation at
 * all. Only the effect knows when a transition is starting versus finishing.
 *
 * Two things it must not break:
 *  - `prefers-reduced-motion` skips straight to the final state.
 *  - The rail lives inside a virtualized list whose scroll position is
 *    corrected during expansion. The animation only changes content BELOW the
 *    segment's top edge, which is the anchor that correction holds, so the two
 *    do not fight.
 */
export function CollapseRegion({ open, children, className }: { open: boolean; children: ReactNode; className?: string }) {
    const prefersReducedMotion = useReducedMotion();
    const wrapperRef = useRef<HTMLDivElement | null>(null);
    const contentRef = useRef<HTMLDivElement | null>(null);
    // Children stay mounted through the closing animation; they are dropped
    // only once it has finished, or there would be nothing left to animate.
    const [mounted, setMounted] = useState(open);
    const firstRender = useRef(true);

    // The LAST non-empty children, kept for the closing animation.
    //
    // Keeping this component mounted is not enough: the caller collapses by
    // clearing the state that produces the content, so on the very next render
    // `children` is already null and there is nothing left to shrink — the
    // close looked instant while the open animated fine. Holding the previous
    // subtree here lets the height animate out of something real.
    const lastChildren = useRef<ReactNode>(children);
    if (open) lastChildren.current = children;

    useEffect(() => {
        if (open) setMounted(true);
    }, [open]);

    useLayoutEffect(() => {
        const wrapper = wrapperRef.current;
        const content = contentRef.current;
        if (!wrapper) return;

        const settle = (isOpen: boolean) => {
            wrapper.style.transition = '';
            wrapper.style.height = isOpen ? 'auto' : '0px';
            wrapper.style.opacity = isOpen ? '1' : '0';
            if (content) content.style.transform = 'none';
            if (!isOpen) setMounted(false);
        };

        // First paint adopts the final state silently, so a segment that is
        // already expanded when it mounts — or remounts as the virtualized list
        // scrolls it back into view — does not replay the opening.
        if (firstRender.current) {
            firstRender.current = false;
            settle(open);
            return;
        }

        if (prefersReducedMotion) {
            settle(open);
            return;
        }

        // Closing needs its children present for one more frame; they are still
        // mounted here because `mounted` only clears on transitionend.
        if (open && !mounted) return;

        const from = wrapper.getBoundingClientRect().height;
        const target = open ? (content?.getBoundingClientRect().height ?? 0) : 0;

        wrapper.style.transition = 'none';
        wrapper.style.height = `${from}px`;
        wrapper.style.opacity = open ? '0' : '1';
        if (content) content.style.transform = open ? 'translateY(-2px)' : 'none';
        wrapper.getBoundingClientRect(); // commit the start state before animating

        const raf = requestAnimationFrame(() => {
            wrapper.style.transition = 'height 240ms cubic-bezier(0.22, 1, 0.36, 1), opacity 180ms ease';
            if (content) content.style.transition = 'transform 240ms cubic-bezier(0.22, 1, 0.36, 1)';
            wrapper.style.height = `${target}px`;
            wrapper.style.opacity = open ? '1' : '0';
            if (content) content.style.transform = open ? 'none' : 'translateY(-2px)';
        });

        const onEnd = (e: TransitionEvent) => {
            if (e.target !== wrapper || e.propertyName !== 'height') return;
            wrapper.style.transition = '';
            if (content) content.style.transition = '';
            if (open) {
                // Back to auto: a fixed height would clip anything that grows
                // afterwards (an opened detail, more streamed rows).
                wrapper.style.height = 'auto';
            } else {
                setMounted(false);
            }
        };
        wrapper.addEventListener('transitionend', onEnd);

        return () => {
            cancelAnimationFrame(raf);
            wrapper.removeEventListener('transitionend', onEnd);
        };
    }, [open, prefersReducedMotion, mounted]);

    return (
        <div ref={wrapperRef} className="overflow-hidden" aria-hidden={!open}>
            <div ref={contentRef} className={cn(className)}>
                {mounted ? (open ? children : lastChildren.current) : null}
            </div>
        </div>
    );
}
