/**
 * Which of a viewer's scrolls a Remote Browser frame already shows.
 *
 * A phone moves the page under the finger at once, on its own, and lets
 * the computer's frames catch up: it shifts the last frame by the scrolls
 * the page has not shown yet. For that it has to know, per frame, how far
 * the page had got. The viewer numbers its scrolls (`scroll{id}`); every
 * frame goes out with `scrolled`, the last id the frame shows, and `sy`,
 * where the page was scrolled to (DIP, the frame's own pixels).
 *
 * Chrome applies a CDP wheel event at once (no smooth-scroll animation),
 * and a screencast frame carries the page's scroll offset: a frame whose
 * offset moved by what the next scrolls add up to shows them. A scroll
 * that moves no document (an inner scroller, the page's end) is taken as
 * shown a moment after Chrome has taken it; when no frame comes then (a
 * page at its end paints nothing), `idle` says so and the caller tells the
 * viewer with a frameless `scrolled`.
 */

/** A scroll Chrome has taken without moving the document is shown after this long. */
export const SCROLL_GRACE_MS = 60;

interface Entry {
    id: number;
    dy: number;
    sent: boolean;
    doneAt: number | null;
}

export class ScrollLedger {
    private entries: Entry[] = [];
    /** The last scroll id the page shows. */
    applied = 0;
    private lastY: number | null = null;
    private lastScale = 0;

    /** A viewer's scroll, queued (not yet sent to Chrome). */
    add(id: number, dy: number): Entry {
        const e = { id, dy, sent: false, doneAt: null };
        this.entries.push(e);
        return e;
    }

    /** A scroll added to one still waiting its turn: one wheel event for both. */
    merge(e: Entry, id: number, dy: number): void {
        e.id = Math.max(e.id, id);
        e.dy += dy;
    }

    sent(e: Entry): void {
        e.sent = true;
    }

    /** Chrome has taken it (or it was given up on). */
    done(e: Entry, now: number): void {
        e.doneAt = now;
    }

    /** A frame with the page's scroll offset (CSS px) at its page scale, when it has them. */
    onFrame(scrollY: number | undefined, scale: number | undefined, now: number): number {
        if (typeof scrollY === 'number' && Number.isFinite(scrollY) && typeof scale === 'number' && scale > 0) {
            const y = scrollY * scale;
            if (this.lastY !== null && Math.abs(scale - this.lastScale) < 1e-3) {
                const moved = y - this.lastY;
                let sum = 0;
                // The scrolls that add up to how far the page moved (closer with each one).
                while (this.entries.length && this.entries[0].sent) {
                    const e = this.entries[0];
                    if (Math.abs(sum + e.dy - moved) >= Math.abs(sum - moved) - 0.5) break;
                    sum += e.dy;
                    this.take();
                }
            }
            this.lastY = y;
            this.lastScale = scale;
        }
        this.idle(now);
        return this.applied;
    }

    /** Takes the scrolls Chrome has had for a while without the document
     *  moving; true when that changed what the page shows. */
    idle(now: number): boolean {
        let changed = false;
        while (this.entries.length) {
            const e = this.entries[0];
            if (e.doneAt === null || now - e.doneAt < SCROLL_GRACE_MS) break;
            this.take();
            changed = true;
        }
        return changed;
    }

    /** When the oldest scroll waiting to be shown will be taken by `idle`. */
    nextIdleAt(): number | null {
        const e = this.entries[0];
        return e && e.doneAt !== null ? e.doneAt + SCROLL_GRACE_MS : null;
    }

    /** Another tab, or another page size: whatever was waiting is let go. */
    reset(): void {
        while (this.entries.length) this.take();
        this.lastY = null;
        this.lastScale = 0;
    }

    /** The page's scroll offset in DIP, as of the last frame that had it. */
    get y(): number | null {
        return this.lastY;
    }

    private take(): void {
        const e = this.entries.shift()!;
        this.applied = Math.max(this.applied, e.id);
    }
}
