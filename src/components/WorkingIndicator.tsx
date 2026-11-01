import { useSyncExternalStore } from 'react';
import { subscribeAnimationClock } from '@/lib/animationClock';
import i18n from '@/lib/i18n';
import { cn } from '@/lib/utils';

// The canonical ora/npm "dots" spinner. Every frame lights 7 of 8 braille dots
// and only the *missing* dot rotates around the cell — so the ink fills the full
// cell height every frame and its vertical center never moves. That keeps the
// spinner from bobbing vertically and makes any two instances line up perfectly,
// unlike the sparse ⠋⠙⠹… variant whose few lit dots drift up and down per frame.
const FRAMES = ['⣾', '⣽', '⣻', '⢿', '⡿', '⣟', '⣯', '⣷'];

// Every indicator reads the frame from the time on Alma's shared animation
// clock, so they stay in phase with each other and with the orbs and shimmer
// labels: a sidebar full of working threads plus a "Thinking…" turn draws one
// frame per clock tick, not one per independent timer (lib/animationClock).
// The glyph advances on every other tick: ~80-100 ms a frame, at an even
// cadence whatever the display's refresh rate.
let frame = 0;
let ticks = 0;
const listeners = new Set<() => void>();
let unsubscribeClock: (() => void) | null = null;

function subscribe(onChange: () => void) {
    listeners.add(onChange);
    unsubscribeClock ??= subscribeAnimationClock(() => {
        ticks += 1;
        if (ticks % 2 !== 0) return;
        frame = (frame + 1) % FRAMES.length;
        listeners.forEach(l => l());
    });
    return () => {
        listeners.delete(onChange);
        if (listeners.size === 0 && unsubscribeClock) {
            unsubscribeClock();
            unsubscribeClock = null;
            frame = 0;
            ticks = 0;
        }
    };
}

const getSnapshot = () => FRAMES[frame];

export function WorkingIndicator({ className }: { className?: string }) {
    const glyph = useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
    return (
        <span
            aria-label={i18n.t('common.working')}
            className={cn('inline-flex h-3 w-3 items-center justify-center font-mono text-[12px] leading-none text-muted-foreground/60 select-none', className)}
        >
            {glyph}
        </span>
    );
}
