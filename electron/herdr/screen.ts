// One pane's screen, pushed to the phone as it changes. The phone used to
// ask for it every second over the relay; here the Mac reads herdr's local
// socket a few times a second and sends only what is new.

import type { HerdrClient } from './client';

export const SCREEN_POLL_MS = 280;
/** The pane's size changes rarely; it is read once every this many ticks. */
const LAYOUT_EVERY = 8;

export interface HerdrScreenMessage {
    type: 'screen';
    /** Counts pushes from 1, so the phone can tell a fresh screen from a replay. */
    seq: number;
    /** What `pane.read` returns under `result`: `{ read: { text, revision, … } }`. */
    read: unknown;
    /** The pane's terminal size in cells, when herdr reports its layout. */
    cols?: number;
    rows?: number;
}

export type HerdrScreenEnd = { type: 'closed'; reason: string };

interface PaneRect {
    width?: number;
    height?: number;
}

/**
 * Reads one pane every `intervalMs` and calls `send` when its text or size
 * changed (or the last frame was dropped). Reads never overlap: a slow herdr just makes the ticks further
 * apart. `onEnd` runs once when the pane is gone.
 */
export class HerdrScreenStream {
    private seq = 0;
    private lastText: string | null = null;
    private cols: number | undefined;
    private rows: number | undefined;
    private tick = 0;
    private busy = false;
    private stopped = false;
    private timer: ReturnType<typeof setInterval> | null = null;

    constructor(
        private readonly client: Pick<HerdrClient, 'call'>,
        private readonly paneId: string,
        /** Returns false when the frame was dropped (a slow phone). */
        private readonly send: (message: HerdrScreenMessage) => boolean | void,
        private readonly onEnd: (end: HerdrScreenEnd) => void,
        private readonly intervalMs = SCREEN_POLL_MS
    ) {}

    start(): void {
        if (this.timer) return;
        void this.poll();
        this.timer = setInterval(() => void this.poll(), this.intervalMs);
    }

    stop(): void {
        this.stopped = true;
        if (this.timer) clearInterval(this.timer);
        this.timer = null;
    }

    /** One read; exposed for tests. */
    async poll(): Promise<void> {
        if (this.busy || this.stopped) return;
        this.busy = true;
        try {
            let sizeChanged = false;
            if (this.tick++ % LAYOUT_EVERY === 0) sizeChanged = await this.readSize();
            const result = (await this.client.call('pane.read', { pane_id: this.paneId, source: 'visible', format: 'ansi' }, 5_000)) as {
                read?: { text?: unknown };
            } | null;
            if (this.stopped) return;
            const text = typeof result?.read?.text === 'string' ? result.read.text : '';
            if (text === this.lastText && !sizeChanged) return;
            const sent = this.send({ type: 'screen', seq: this.seq + 1, read: result?.read ?? null, cols: this.cols, rows: this.rows });
            // A frame the socket could not take is sent again next tick.
            if (sent === false) return;
            this.seq += 1;
            this.lastText = text;
        } catch (err) {
            const code = (err as { code?: unknown })?.code;
            if (code === 'pane_not_found' || code === 'not_found') {
                this.stop();
                this.onEnd({ type: 'closed', reason: String(code) });
            }
            // Anything else (herdr restarting, a timeout) is retried next tick.
        } finally {
            this.busy = false;
        }
    }

    private async readSize(): Promise<boolean> {
        try {
            const res = (await this.client.call('pane.layout', { pane_id: this.paneId }, 3_000)) as {
                layout?: { panes?: { pane_id?: string; rect?: PaneRect }[] };
            } | null;
            const rect = res?.layout?.panes?.find(p => p.pane_id === this.paneId)?.rect;
            if (!rect?.width || !rect.height) return false;
            const changed = rect.width !== this.cols || rect.height !== this.rows;
            this.cols = rect.width;
            this.rows = rect.height;
            return changed;
        } catch {
            return false;
        }
    }
}
