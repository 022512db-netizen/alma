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
 * its phone turns the setting off or leaves; the Mac's windows on it come
 * back to where they were (the bridge does that).
 */

import type { VirtualDisplayInfo } from './iab-rtc-bridge';

/** The name the bridge gives it (desktop-native herdr/sl_vdisplay_darwin.go). */
export const PHONE_DISPLAY_NAME = 'Alma Phone';

export interface PhoneDisplayBridge {
    /** The bridge can make one (the native app on macOS). */
    readonly virtualDisplays: boolean;
    /** Makes, or reshapes, the display for a phone of w×h points; 0×0 takes it away (null). */
    virtualDisplay(key: string, width: number, height: number): Promise<VirtualDisplayInfo | null>;
}

/** The one showing it. */
export interface PhoneDisplayHolder {
    /** Another phone took the display: show what was shown before. */
    lost(): Promise<void> | void;
}

/** A phone's size in points from {w, h}, or null (absent, or not a size a phone has). */
export function parsePhoneSize(v: unknown): { w: number; h: number } | null {
    if (!v || typeof v !== 'object') return null;
    const { w, h } = v as { w?: unknown; h?: unknown };
    if (typeof w !== 'number' || typeof h !== 'number' || !Number.isFinite(w) || !Number.isFinite(h)) return null;
    if (w < 100 || h < 100 || w > 4000 || h > 4000) return null;
    return { w: Math.round(w), h: Math.round(h) };
}

export class PhoneDisplays {
    private chain: Promise<unknown> = Promise.resolve();
    private owner: { key: string; holder: PhoneDisplayHolder } | null = null;
    private info: VirtualDisplayInfo | null = null;
    // Every id it has had: the Mac's list may still show one just taken away.
    private ids = new Set<number>();

    constructor(private readonly bridge: PhoneDisplayBridge) {}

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
            if (!this.bridge.virtualDisplays) throw new Error("unsupported: this Mac can't make a virtual display");
            const prev = this.owner;
            if (prev && prev.key !== key) {
                // Its video leaves the display before the display goes.
                this.owner = null;
                try {
                    await prev.holder.lost();
                } catch (e) {
                    console.warn('[screen-live] phone display handover:', e instanceof Error ? e.message : e);
                }
            }
            let info: VirtualDisplayInfo | null;
            try {
                info = await this.bridge.virtualDisplay(key, w, h);
            } catch (e) {
                // A failed reshape keeps the old one (the bridge says so by
                // answering it); a failed first try leaves none.
                if (!this.owner) this.info = null;
                throw e;
            }
            if (!info) throw new Error('the virtual display was not made');
            this.owner = { key, holder };
            this.info = info;
            this.ids.add(info.id);
            return info;
        });
    }

    /** Takes `key`'s display away (and waits until the Mac has let it go). */
    hide(key: string): Promise<void> {
        return this.op(async () => {
            if (this.owner?.key !== key) return;
            this.owner = null;
            this.info = null;
            await this.bridge.virtualDisplay(key, 0, 0).catch(e => {
                console.warn('[screen-live] phone display removal:', e instanceof Error ? e.message : e);
                return null;
            });
        });
    }

    /** One change at a time, in the order asked. */
    private op<T>(fn: () => Promise<T>): Promise<T> {
        const next = this.chain.then(fn, fn);
        this.chain = next.catch(() => undefined);
        return next;
    }
}
