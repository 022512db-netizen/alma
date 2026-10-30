// The herdr side's motion, in one place so it all moves alike: springs
// without bounce for things that move or resize, a strong ease-out for
// things that come and go, nothing over ~350ms. Under Reduce Motion
// (MotionConfig reducedMotion="user" at each root) the moves drop away and
// the fades stay.

import type { ReactNode } from 'react';
import { AnimatePresence, motion, type Transition } from 'framer-motion';

export const EASE_OUT = [0.23, 1, 0.32, 1] as const;

/** Moving or resizing on screen: a list closing ranks, a pill sliding to the chosen segment. */
export const SPRING: Transition = { type: 'spring', duration: 0.35, bounce: 0 };

/** Coming into view. */
export const ENTER: Transition = { duration: 0.22, ease: EASE_OUT };

/** Going away: quicker than coming, so what replaces it is never kept waiting. */
export const LEAVE: Transition = { duration: 0.14, ease: EASE_OUT };

/** A row or card arriving or leaving among others, which make room for it. */
export const ITEM = {
    initial: { opacity: 0, scale: 0.97 },
    animate: { opacity: 1, scale: 1, transition: ENTER },
    exit: { opacity: 0, scale: 0.97, transition: LEAVE },
    transition: { layout: SPRING },
} as const;

/** A bar rising into place above the composer, as iOS slides in its accessory views. */
export const RISE = {
    initial: { opacity: 0, y: 8 },
    animate: { opacity: 1, y: 0, transition: ENTER },
    exit: { opacity: 0, y: 4, transition: LEAVE },
} as const;

/** A disclosure's body, opening by its height the way an iOS list row expands. */
export function Reveal({ open, className, children }: { open: boolean; className?: string; children: ReactNode }) {
    return (
        <AnimatePresence initial={false}>
            {open && (
                <motion.div
                    key="reveal"
                    initial={{ height: 0, opacity: 0 }}
                    animate={{ height: 'auto', opacity: 1, transition: { height: SPRING, opacity: ENTER } }}
                    exit={{ height: 0, opacity: 0, transition: { height: SPRING, opacity: LEAVE } }}
                    className="overflow-hidden"
                >
                    <div className={className}>{children}</div>
                </motion.div>
            )}
        </AnimatePresence>
    );
}
