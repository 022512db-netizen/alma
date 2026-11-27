import type { HerdrCoreHold } from './core-client';

/**
 * The holds of terminal views that closed, kept by pane. herdr-core sizes a
 * terminal no viewer holds to its headless 200×120, so a desktop view that
 * closed sent its pane back to 200 columns: Ghostty joined the rows Claude
 * Code had drawn at the view's width, and on the phone each wrapped row ran
 * on into the next, a box's edge after the text (tangcuyu, a Linux computer
 * with no Herdr.app attached to keep the size). A parked hold keeps the pane
 * at the size it was last shown at, as a terminal window left open does,
 * until a view takes it again or the terminal ends. Another viewer (Herdr.app)
 * still takes the size back as soon as it is focused or typed in.
 */
export class ParkedHolds {
    private held = new Map<string, HerdrCoreHold>();

    constructor(private readonly max = 32) {}

    /** The pane's parked hold, for a view opening on it; null when none is still held. */
    take(pane: string): HerdrCoreHold | null {
        const hold = this.held.get(pane);
        this.held.delete(pane);
        return hold && !hold.ended ? hold : null;
    }

    /** Keeps a closed view's hold; the pane's older one, and the oldest past `max`, let go. */
    park(pane: string, hold: HerdrCoreHold): void {
        const old = this.held.get(pane);
        this.held.delete(pane);
        if (old && old !== hold) old.close();
        if (hold.ended) return;
        this.held.set(pane, hold);
        for (const [p, h] of this.held) if (h.ended) this.held.delete(p);
        for (const [p, h] of this.held) {
            if (this.held.size <= this.max) break;
            h.close();
            this.held.delete(p);
        }
    }

    get size(): number {
        return this.held.size;
    }
}
