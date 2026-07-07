import { useSyncExternalStore } from 'react';
import { cn } from '@/lib/utils';

// Canonical CLI "dots" spinner frames — the dot-matrix wheel used by terminal
// tooling. Reads as a crafted developer-tool affordance rather than a generic
// loading ring or an AI-slop breathing orb.
const FRAMES = ['⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'];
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
            aria-label="Working"
            className={cn(
                'inline-flex h-3 w-3 items-center justify-center font-mono text-[12px] leading-none text-muted-foreground/60 select-none',
                className,
            )}
        >
            {glyph}
        </span>
    );
}
