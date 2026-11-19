/**
 * The phone's scrollbar in mouse mode (`/ws/screen`), the Mac's half.
 *
 * Scroll steps from the phone come faster than the helper posts them (one
 * per finger move, 60–120 a second): queued one by one behind the input
 * chain they arrived late and kept arriving after the finger stopped. A
 * step that finds another still waiting is folded into it instead, so the
 * chain holds at most one, carrying the sum.
 *
 * Where the pointer rests over a scroll area that says where its scrollbar
 * is (RemoteScroll.swift), the phone mirrors that scrollbar: the Mac reads
 * it after the pointer settles, while it scrolls, and now and then, and
 * tells the phone only when it changed:
 *   mac -> phone : {type:'scroll_info', value, visible?}  // value 0 top … 1 bottom; visible 0…1
 *                  {type:'scroll_info'}                   // none under the pointer: the trackpad strip
 */

export interface ScrollInfo {
    value: number;
    visible?: number;
}

/** A scroll step waiting to be posted; the next one adds to it. */
export interface PendingScroll {
    x: number;
    y: number;
    dx: number;
    dy: number;
}

/** `next` folded into `pending`: the deltas add up, the latest position wins. */
export function foldScroll(pending: PendingScroll, next: PendingScroll): PendingScroll {
    return { x: next.x, y: next.y, dx: pending.dx + next.dx, dy: pending.dy + next.dy };
}

const VALUE_EPS = 0.0005;
const VISIBLE_EPS = 0.002;

/** Whether the phone already shows `b` when it shows `a`. */
export function sameScrollInfo(a: ScrollInfo | null, b: ScrollInfo | null): boolean {
    if (!a || !b) return a === b;
    if (Math.abs(a.value - b.value) > VALUE_EPS) return false;
    if ((a.visible === undefined) !== (b.visible === undefined)) return false;
    return a.visible === undefined || Math.abs(a.visible - (b.visible as number)) <= VISIBLE_EPS;
}

/** A helper's answer, checked: null for none, or anything malformed. */
export function parseScrollInfo(raw: unknown): ScrollInfo | null {
    if (!raw || typeof raw !== 'object') return null;
    const r = raw as Record<string, unknown>;
    const value = r.value;
    if (typeof value !== 'number' || !Number.isFinite(value)) return null;
    const out: ScrollInfo = { value: Math.min(1, Math.max(0, value)) };
    const visible = r.visible;
    if (typeof visible === 'number' && Number.isFinite(visible) && visible > 0) {
        // All of it in view: nothing to scroll, no bar to mirror.
        if (visible >= 0.999) return null;
        out.visible = visible;
    }
    return out;
}

export function scrollInfoMessage(info: ScrollInfo | null): Record<string, unknown> {
    if (!info) return { type: 'scroll_info' };
    return { type: 'scroll_info', value: info.value, ...(info.visible !== undefined ? { visible: info.visible } : {}) };
}

export interface ScrollInfoWatchOptions {
    /** Read once the pointer has rested this long after a move. */
    settleMs?: number;
    /** While scrolling, read at most this often. */
    busyMs?: number;
    /** Otherwise read this often (the content changing under a still pointer). */
    idleMs?: number;
}

type Timer = ReturnType<typeof setTimeout>;

/**
 * Reads the scrollbar under the phone's pointer when it may have changed
 * and sends the phone what changed. One read at a time; a reason to read
 * while one is out runs another after it. An older helper that doesn't know
 * the request stops the watch: the phone keeps its strip.
 */
export class ScrollInfoWatch {
    private readonly settleMs: number;
    private readonly busyMs: number;
    private readonly idleMs: number;
    private running = false;
    private reading = false;
    private again = false;
    private dead = false;
    private shown: ScrollInfo | null = null;
    private timer: Timer | null = null;
    private due = Infinity;
    private idleTimer: ReturnType<typeof setInterval> | null = null;
    private lastReadAt = 0;

    constructor(
        private readonly read: () => Promise<ScrollInfo | null>,
        private readonly emit: (msg: Record<string, unknown>) => void,
        opts: ScrollInfoWatchOptions = {},
        private readonly now: () => number = Date.now
    ) {
        this.settleMs = opts.settleMs ?? 120;
        this.busyMs = opts.busyMs ?? 80;
        this.idleMs = opts.idleMs ?? 1000;
    }

    start() {
        if (this.running || this.dead) return;
        this.running = true;
        this.shown = null;
        this.idleTimer = setInterval(() => this.kick(), this.idleMs);
        this.at(0);
    }

    stop() {
        if (!this.running) return;
        this.running = false;
        if (this.timer) clearTimeout(this.timer);
        this.timer = null;
        this.due = Infinity;
        if (this.idleTimer) clearInterval(this.idleTimer);
        this.idleTimer = null;
        // The phone forgets it too: back on, it starts from nothing.
        if (this.shown) this.emit(scrollInfoMessage(null));
        this.shown = null;
    }

    /** The pointer moved: read once it rests. */
    moved() {
        if (!this.running) return;
        if (this.timer) clearTimeout(this.timer);
        this.timer = null;
        this.due = Infinity;
        this.at(this.settleMs);
    }

    /** It scrolled: read now and then while it goes on, and once after. */
    scrolled() {
        if (!this.running) return;
        const wait = Math.max(0, this.lastReadAt + this.busyMs - this.now());
        this.at(wait);
    }

    /** What a scroll_to left it at, straight from the helper. */
    note(raw: unknown) {
        if (!this.running) return;
        const info = parseScrollInfo(raw);
        if (info) this.show(info);
        this.scrolled();
    }

    private at(ms: number) {
        const due = this.now() + ms;
        if (this.timer && due >= this.due) return;
        if (this.timer) clearTimeout(this.timer);
        this.due = due;
        this.timer = setTimeout(() => {
            this.timer = null;
            this.due = Infinity;
            this.kick();
        }, ms);
    }

    private kick() {
        if (!this.running || this.dead) return;
        if (this.reading) {
            this.again = true;
            return;
        }
        this.reading = true;
        this.lastReadAt = this.now();
        this.read()
            .then(info => {
                if (this.running) this.show(info);
            })
            .catch(e => {
                // An older helper: it never will. Anything else (a reset
                // connection, a window that closed) is the next read's to see.
                if (/unknown cmd/.test(e instanceof Error ? e.message : String(e))) {
                    this.dead = true;
                    this.stop();
                }
            })
            .finally(() => {
                this.reading = false;
                if (this.again) {
                    this.again = false;
                    this.kick();
                }
            });
    }

    private show(info: ScrollInfo | null) {
        if (sameScrollInfo(this.shown, info)) return;
        this.shown = info;
        this.emit(scrollInfoMessage(info));
    }
}
