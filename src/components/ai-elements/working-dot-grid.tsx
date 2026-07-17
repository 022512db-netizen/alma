import { cn } from '@/lib/utils';

// A 2×4 grid of small square dots with a "traveling gap": every dot sits at
// near-full opacity except one that blinks off, and the dark cell runs through
// the grid in sequence. Our Codex-style "working" indicator for live agent
// activity. Colour is inherited via `currentColor`; the blink freezes under
// reduced-motion (see `.working-dot-grid` in index.css).
const COLS = 2;
const ROWS = 4;
const COUNT = COLS * ROWS;
const STEP_SECONDS = 0.25; // per-cell delay; full loop = COUNT * STEP = 2s

export function WorkingDotGrid({ className }: { className?: string }) {
    return (
        <span className={cn('working-dot-grid', className)} aria-hidden="true">
            {Array.from({ length: COUNT }, (_, i) => {
                const row = Math.floor(i / COLS);
                const col = i % COLS;
                // Travel column-major: the gap runs top→bottom of the left column, then the right.
                const travelIndex = col * ROWS + row;
                return <span key={i} style={{ animationDelay: `${travelIndex * STEP_SECONDS}s` }} />;
            })}
        </span>
    );
}
