/**
 * The display at the phone's shape ("Fit to phone screen", remote desktop).
 *
 * The Mac's own screen is 16:10 or so; a phone shows it with black bars,
 * worst on a folding phone half open with its keyboard up. With the
 * setting on, the native app's bridge makes a virtual display at the
 * phone's shape (desktop-native app/sl_vdisplay.go, herdr/sl_vdisplay_darwin.go)
 * and the phone's video shows that instead: it fills the phone, nothing
 * cropped. It is an extra display to the left of the Mac's main one (the
 * Mac's own displays are never moved: a display of ours on the right is one
 * macOS 26 keeps making main).
 *
 * There is one at a time (the bridge keeps a fixed serial: macOS writes a
 * colour profile per display identity). A second phone asking for it takes
 * it over: the first goes back to what it showed before. It goes the moment
 * its phone turns the setting off or leaves (or goes silent), a few seconds
 * after its socket drops; the Mac's windows on it come back to where they
 * were (the bridge does that).
 */

import type { VirtualDisplayInfo } from './iab-rtc-bridge';

/** The name the bridge gives it (desktop-native herdr/sl_vdisplay_darwin.go). */
export const PHONE_DISPLAY_NAME = 'Alma Phone';

export interface PhoneDisplayBridge {
    /** The bridge can make one (the native app on macOS). */
    readonly virtualDisplays: boolean;
    /** Makes, or reshapes, the display for a phone of w×h points; 0×0 takes it away (null). */
    virtualDisplay(key: string, width: number, height: number): Promise<VirtualDisplayInfo | null>;
    /** Moves a window onto `key`'s display (one the phone's dock chose, maybe on another display). */
    moveWindowOnto?(key: string, windowId: number): void | Promise<boolean>;
    /** `gone`: the native app closed and its displays with it; `back`: it can make them again. */
    onVirtualDisplays?(gone: () => void, back: () => void): () => void;
}

/** The one showing it. */
export interface PhoneDisplayHolder {
    /** The display is no longer this one's (another phone took it, or the Mac's app that made it closed): show what was shown before, saying `why`. */
    lost(why?: string): Promise<void> | void;
    /** The Mac's app is back after taking the display away with it: ask for it again. */
    regain?(): void;
}

/** What the phone is told when the native app went and took its display along. */
export const PHONE_DISPLAY_GONE = "The Mac's Alma app closed and took the phone's display with it";

/** A phone's size in points from {w, h}, or null (absent, or not a size a phone has). */
export function parsePhoneSize(v: unknown): { w: number; h: number } | null {
    if (!v || typeof v !== 'object') return null;
    const { w, h } = v as { w?: unknown; h?: unknown };
    if (typeof w !== 'number' || typeof h !== 'number' || !Number.isFinite(w) || !Number.isFinite(h)) return null;
    if (w < 100 || h < 100 || w > 4000 || h > 4000) return null;
    return { w: Math.round(w), h: Math.round(h) };
}

/** `?fit=WxH` on the screen socket (the phone's points), or undefined. */
export function parseFitParam(v: string | null): { w: number; h: number } | undefined {
    const m = v ? /^(\d+(?:\.\d+)?)x(\d+(?:\.\d+)?)$/.exec(v) : null;
    return (m && parsePhoneSize({ w: Number(m[1]), h: Number(m[2]) })) || undefined;
}

/** How long a disconnected phone's virtual display stays warm so a quick
 *  reconnect (the socket rebuilt, a brief network drop) reuses it without
 *  tearing down and rebuilding a brand-new CGVirtualDisplay (~3–4s).
 *  Explicit turn-off or "Disconnect" (`leave`) removes it immediately via
 *  `hide()`. Seconds, never minutes: while it stands, the Mac's windows the
 *  phone used (and the Dock, if the phone's pointer took it there) are on a
 *  display no screen shows. Five minutes of it (0.4.1886) left a Mac whose
 *  phone app was killed with no Dock and a browser that would not come
 *  forward until Alma was quit (X: @WeekitAlex, 2026-12-09). */
export const PHONE_DISPLAY_RELEASE_MS = 8_000;

/** The message a phone gets when another phone took its display. */
export const PHONE_DISPLAY_TAKEN = 'Another phone is showing its own display';

/** How long a phone asking for its display back waits before it may ask again, its input held meanwhile. */
export const PHONE_RECLAIM_GAP_MS = 3_000;

/**
 * A phone whose display another phone took asks for it back as soon as it
 * is used again: a tap, a scroll, a key. There is one display at a time,
 * and on a Mac with no screen of its own it is the only display there is,
 * so the phone that lost it went on showing it at the other phone's
 * shape: an iPhone's narrow strip of wallpaper on a Duo, the windows off
 * its edges, until that phone reconnected (Discord: EC, 2026-12-10). The
 * input that asks is dropped, and so is what follows it for a moment: it
 * would land on a picture about to change shape.
 */
export class PhoneDisplayReclaim {
    private taken = false;
    private askedAt = Number.NEGATIVE_INFINITY;

    /** The display went: taken by another phone (asked back on input), or gone with the Mac's app (not). */
    lost(why?: string): void {
        this.taken = why !== PHONE_DISPLAY_GONE;
    }

    /** This phone asked for its display (or for none): nothing to ask back. */
    reset(): void {
        this.taken = false;
    }

    /**
     * Input from this phone; `use` for a tap, a scroll, a key (not a mere
     * pointer move). 'ask': ask for the display back now and drop it;
     * 'hold': drop it (an ask is on its way); 'pass': deliver it.
     */
    onInput(use: boolean, now: number): 'ask' | 'hold' | 'pass' {
        if (now - this.askedAt < PHONE_RECLAIM_GAP_MS) return this.taken ? 'hold' : 'pass';
        if (!this.taken || !use) return 'pass';
        this.askedAt = now;
        return 'ask';
    }
}

export class PhoneDisplays {
    private chain: Promise<unknown> = Promise.resolve();
    private owner: { key: string; holder: PhoneDisplayHolder; released?: boolean } | null = null;
    private info: VirtualDisplayInfo | null = null;
    private releaseTimer: ReturnType<typeof setTimeout> | null = null;
    // Every id it has had: the Mac's list may still show one just taken away.
    private ids = new Set<number>();

    // The one whose display went with the native app: asked again once it is back.
    private orphan: { key: string; holder: PhoneDisplayHolder } | null = null;
    // A bridge virtualDisplay(w,h) was started since the last confirmed removal or disconnect.
    private dirty = false;
    private lastAttempt: string | null = null;
    constructor(private readonly bridge: PhoneDisplayBridge) {
        bridge.onVirtualDisplays?.(
            () => void this.op(() => this.gone()),
            () => {
                const o = this.orphan;
                this.orphan = null;
                if (o) o.holder.regain?.();
            }
        );
    }

    /**
     * The native app closed (quit, crashed): the display is gone. Its
     * holder goes back to what showed before, at once: a picture of the
     * Mac's own display laid out (and aimed at) as the phone's gone one was
     * the 2026-11-30 Duo bug: 1200×1268 on the status, a 16:9 desktop in
     * its top, clicks landing elsewhere.
     */
    private clearReleaseTimer(): void {
        if (this.releaseTimer) {
            clearTimeout(this.releaseTimer);
            this.releaseTimer = null;
        }
    }

    private async gone(): Promise<void> {
        this.clearReleaseTimer();
        const prev = this.owner;
        this.owner = null;
        this.info = null;
        this.dirty = false;
        this.lastAttempt = null;
        if (!prev || prev.released) return;
        this.orphan = prev;
        try {
            await prev.holder.lost(PHONE_DISPLAY_GONE);
        } catch (e) {
            console.warn('[screen-live] phone display gone:', e instanceof Error ? e.message : e);
        }
    }

    get available(): boolean {
        return this.bridge.virtualDisplays;
    }

    /** The display while it lives. */
    get current(): VirtualDisplayInfo | null {
        return this.info;
    }

    isPhoneDisplay(id: number | undefined): boolean {
        return id !== undefined && this.info !== null && this.info.id === id;
    }

    /** One of the Mac's displays is (or just was) the phone's: not one for a picker. */
    wasPhoneDisplay(d: { id: number; label?: string }): boolean {
        return this.ids.has(d.id) || d.label === PHONE_DISPLAY_NAME;
    }

    /** Makes (or reshapes) the display for `key`'s phone of w×h points. */
    show(key: string, holder: PhoneDisplayHolder, w: number, h: number): Promise<VirtualDisplayInfo> {
        return this.op(async () => {
            if (!this.bridge.virtualDisplays) {
                // Asked while the Mac's app is away (restarting): asked
                // again once it is back.
                this.orphan = { key, holder };
                throw new Error("unsupported: this Mac can't make a virtual display");
            }
            this.orphan = null;
            this.clearReleaseTimer();
            const prev = this.owner;
            if (prev && prev.key !== key) {
                // Its video leaves the display before the display goes (unless
                // the previous session already disconnected and left it warm).
                this.owner = null;
                if (!prev.released) {
                    try {
                        await prev.holder.lost(PHONE_DISPLAY_TAKEN);
                    } catch (e) {
                        console.warn('[screen-live] phone display handover:', e instanceof Error ? e.message : e);
                    }
                }
            }
            this.dirty = true;
            this.lastAttempt = key;
            let info: VirtualDisplayInfo | null;
            try {
                info = await this.bridge.virtualDisplay(key, w, h);
            } catch (e) {
                // A failed reshape keeps the old one (the bridge says so by
                // answering it); a failed first try leaves none. On timeout,
                // send a compensating 0×0 teardown so a late spawn never leaks.
                const msg = e instanceof Error ? e.message : String(e);
                const timedOut = msg.includes('did not come up in time');
                if (!this.owner) {
                    this.info = null;
                    if (!timedOut && !prev) {
                        this.dirty = false;
                        this.lastAttempt = null;
                    } else if (timedOut) {
                        await this.bridge
                            .virtualDisplay(key, 0, 0)
                            .then(() => {
                                if (!this.owner && this.lastAttempt === key) {
                                    this.dirty = false;
                                    this.lastAttempt = null;
                                }
                            })
                            .catch(err => {
                                console.warn('[screen-live] phone display timeout cleanup:', err instanceof Error ? err.message : err);
                            });
                    }
                }
                throw e;
            }
            if (!info) throw new Error('the virtual display was not made');
            this.owner = { key, holder };
            this.info = info;
            this.ids.add(info.id);
            return info;
        });
    }

    /**
     * Brings window `windowId` onto `key`'s display, while it is `key`'s:
     * an app chosen in the phone's dock came forward wherever its window
     * lay, and one on the Mac's own display stayed out of the phone's
     * picture, the tap seeming to do nothing (photo, 2026-12-03 02:44).
     */
    async bringWindow(key: string, windowId: number): Promise<boolean> {
        if (this.owner?.key !== key || !this.info || !this.bridge.moveWindowOnto) return false;
        return Boolean(await this.bridge.moveWindowOnto(key, windowId));
    }

    /** Takes `key`'s display away immediately (and waits until the Mac has let it go). */
    hide(key: string): Promise<void> {
        return this.op(async () => {
            if (this.orphan?.key === key) this.orphan = null;
            if (!this.owner) {
                if (this.dirty && this.lastAttempt === key) {
                    this.clearReleaseTimer();
                    this.dirty = false;
                    this.lastAttempt = null;
                    await this.bridge.virtualDisplay(key, 0, 0).catch(e => {
                        console.warn('[screen-live] phone display removal:', e instanceof Error ? e.message : e);
                        return null;
                    });
                }
                return;
            }
            if (this.owner.key !== key) return;
            this.clearReleaseTimer();
            this.owner = null;
            this.info = null;
            this.dirty = false;
            this.lastAttempt = null;
            await this.bridge.virtualDisplay(key, 0, 0).catch(e => {
                console.warn('[screen-live] phone display removal:', e instanceof Error ? e.message : e);
                return null;
            });
        });
    }

    /**
     * Keeps `key`'s display warm for `delayMs` after an unplanned disconnect so
     * the reconnecting phone reuses it instantly without rebuilding or moving
     * windows around. If nothing reclaims it before the timer fires, removes it.
     */
    release(key: string, delayMs = PHONE_DISPLAY_RELEASE_MS): Promise<void> {
        if (delayMs <= 0) return this.hide(key);
        return this.op(async () => {
            if (this.orphan?.key === key) this.orphan = null;
            if (!this.owner) {
                if (!this.dirty) return;
                this.clearReleaseTimer();
                this.releaseTimer = setTimeout(() => {
                    this.releaseTimer = null;
                    void this.hideAll();
                }, delayMs);
                this.releaseTimer.unref?.();
                return;
            }
            if (this.owner.key !== key) return;
            this.owner.released = true;
            this.clearReleaseTimer();
            this.releaseTimer = setTimeout(() => {
                this.releaseTimer = null;
                void this.hide(key);
            }, delayMs);
            this.releaseTimer.unref?.();
        });
    }

    /** Removes whichever display is currently held (used by tests and shutdown). */
    hideAll(): Promise<void> {
        return this.op(async () => {
            this.orphan = null;
            this.clearReleaseTimer();
            const prev = this.owner;
            const dirty = this.dirty;
            this.owner = null;
            this.info = null;
            this.dirty = false;
            this.lastAttempt = null;
            if (prev) {
                await this.bridge.virtualDisplay(prev.key, 0, 0).catch(e => {
                    console.warn('[screen-live] phone display removal:', e instanceof Error ? e.message : e);
                    return null;
                });
            } else if (dirty) {
                await this.bridge.virtualDisplay('*', 0, 0).catch(e => {
                    console.warn('[screen-live] phone display removal:', e instanceof Error ? e.message : e);
                    return null;
                });
            }
        });
    }

    /** One change at a time, in the order asked. */
    private op<T>(fn: () => Promise<T>): Promise<T> {
        const next = this.chain.then(fn, fn);
        this.chain = next.catch(() => undefined);
        return next;
    }
}
