/**
 * A window shown alone on the phone, at the phone's shape ("Fit to phone
 * screen" on): the Mac's window is resized to the phone's picture, so it
 * fills the phone as an app of the phone's own would, its text at the
 * size the phone's display would show it (X: @sunbelife's Sill, a Mac app
 * as its own window on the Duo's inner screen).
 *
 * The window goes back where it was once the phone leaves it: another
 * window or the whole desktop chosen, the fit turned off, the phone gone.
 * Not at once: the phone reconnects to choose (a new socket per window),
 * and a window that went back and was fitted again would jump on the Mac
 * each time. Nor when someone at the Mac moved or resized it since: theirs
 * stays.
 *
 * One registry for every connection, keyed by window: a reconnect finds
 * the window's first frame, not the fitted one.
 */

import type { WindowFrame } from './tools/computerUseManager';

export interface WindowFitOps {
    fit(windowId: number, width: number, height: number): Promise<{ before: WindowFrame; frame: WindowFrame }>;
    place(windowId: number, frame: WindowFrame, expect?: WindowFrame): Promise<{ placed: boolean }>;
}

interface Fitted {
    /** Where the window was before the first fit. */
    before: WindowFrame;
    /** Where the last fit put it. */
    frame: WindowFrame;
    /** The connections holding it. */
    holders: Set<string>;
    restore?: ReturnType<typeof setTimeout>;
}

/** How long a window let go waits before it goes back: a reconnect takes it again within this. */
export const WINDOW_FIT_RELEASE_MS = 4000;

export class WindowFits {
    private readonly fitted = new Map<number, Fitted>();
    /** Each window's ops in order, so a fit and its restore never cross. */
    private readonly chains = new Map<number, Promise<void>>();

    constructor(
        private readonly ops: WindowFitOps,
        private readonly releaseMs = WINDOW_FIT_RELEASE_MS,
        private readonly log: (msg: string) => void = m => console.log(m)
    ) {}

    /**
     * Window `windowId` at `width`×`height` points for `holder`; answers
     * where it is now (undefined when the Mac couldn't).
     */
    fit(holder: string, windowId: number, width: number, height: number): Promise<WindowFrame | undefined> {
        return this.run(windowId, async () => {
            const was = this.fitted.get(windowId);
            if (was?.restore) {
                clearTimeout(was.restore);
                was.restore = undefined;
            }
            const r = await this.ops.fit(windowId, Math.round(width), Math.round(height));
            const entry = was ?? { before: r.before, frame: r.frame, holders: new Set<string>() };
            entry.frame = r.frame;
            entry.holders.add(holder);
            this.fitted.set(windowId, entry);
            if (!was) {
                this.log(
                    `[screen-live] window ${windowId} fitted to the phone: ${fmt(r.before)} → ${fmt(r.frame)} (asked ${Math.round(width)}×${Math.round(height)})`
                );
            }
            return r.frame;
        }).catch(e => {
            this.log(`[screen-live] window ${windowId} not fitted: ${e instanceof Error ? e.message : String(e)}`);
            return undefined;
        });
    }

    /** `holder` lets window `windowId` go (or every window it holds); the last one out puts it back, a moment later. */
    release(holder: string, windowId?: number): void {
        for (const [wid, entry] of this.fitted) {
            if (windowId !== undefined && wid !== windowId) continue;
            if (!entry.holders.delete(holder) || entry.holders.size > 0 || entry.restore) continue;
            entry.restore = setTimeout(() => {
                entry.restore = undefined;
                if (entry.holders.size > 0 || this.fitted.get(wid) !== entry) return;
                this.fitted.delete(wid);
                void this.run(wid, async () => {
                    const r = await this.ops.place(wid, entry.before, entry.frame);
                    this.log(
                        r.placed
                            ? `[screen-live] window ${wid} back at ${fmt(entry.before)}`
                            : `[screen-live] window ${wid} left where it is: moved at the computer since`
                    );
                }).catch(e => this.log(`[screen-live] window ${wid} not put back: ${e instanceof Error ? e.message : String(e)}`));
            }, this.releaseMs);
        }
    }

    /** Whether `holder` has window `windowId` fitted. */
    holds(holder: string, windowId: number): boolean {
        return this.fitted.get(windowId)?.holders.has(holder) ?? false;
    }

    private run<T>(windowId: number, f: () => Promise<T>): Promise<T> {
        const prev = this.chains.get(windowId) ?? Promise.resolve();
        const next = prev.then(f, f);
        const tail = next.then(
            () => undefined,
            () => undefined
        );
        this.chains.set(windowId, tail);
        void tail.then(() => {
            if (this.chains.get(windowId) === tail) this.chains.delete(windowId);
        });
        return next;
    }
}

const fmt = (r: WindowFrame) => `${Math.round(r.width)}×${Math.round(r.height)} at ${Math.round(r.x)},${Math.round(r.y)}`;
