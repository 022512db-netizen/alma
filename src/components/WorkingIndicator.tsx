import { useSyncExternalStore } from 'react';
import i18n from '@/lib/i18n';
import { cn } from '@/lib/utils';

// The canonical ora/npm "dots" spinner. Every frame lights 7 of 8 braille dots
// and only the *missing* dot rotates around the cell — so the ink fills the full
// cell height every frame and its vertical center never moves. That keeps the
// spinner from bobbing vertically and makes any two instances line up perfectly,
// unlike the sparse ⠋⠙⠹… variant whose few lit dots drift up and down per frame.
const FRAMES = ['⣾', '⣽', '⣻', '⢿', '⡿', '⣟', '⣯', '⣷'];
const FRAME_MS = 80;

// One shared ticker drives every visible indicator so they stay in phase and we
// never spin up a timer per thread row.
let frame = 0;
const listeners = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | null = null;

function subscribe(onChange: () => void) {
    listeners.add(onChange);
    if (!timer) {
        timer = setInterval(() => {
            frame = (frame + 1) % FRAMES.length;
            listeners.forEach(l => l());
        }, FRAME_MS);
    }
    return () => {
        listeners.delete(onChange);
        if (listeners.size === 0 && timer) {
            clearInterval(timer);
            timer = null;
            frame = 0;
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
