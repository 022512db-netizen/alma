/**
 * Policy for the app's looping "busy" decorations — the `.shimmer-text-active`
 * labels ("Thinking…", running tools), the working dot grids, the herdr busy
 * sprite, the breathing activity avatar — and for the shared animation clock
 * (src/lib/animationClock.ts) that drives the orbs and sidebar spinners.
 *
 * 1. Shimmer phase. Each shimmer is a plain linear CSS animation (smooth, no
 *    per-frame JS). A CSS animation's clock starts when its element gets the
 *    class, so labels that appear at different moments would sweep out of
 *    step; when one starts its start time is pinned to the document timeline
 *    origin, which puts every sweep at `now % period` — the same phase.
 *
 * 2. Background windows. Every frame an infinite animation produces is a full
 *    window recomposite (on macOS through WindowServer, at the display's rate:
 *    144×/s on a 144 Hz 5K panel). While the window is visible but not focused
 *    `alma-window-inactive` is set on <html>, and src/index.css stops those
 *    decorations; the clock drops to a slower rate.
 *
 * Window focus comes from the main process (BrowserWindow focus), not DOM
 * blur: focusing an embedded webview or iframe blurs the page's own window
 * while Alma is still the app in front.
 */

export const SHIMMER_ANIMATION_NAME = 'shimmerTextSweep';
export const WINDOW_INACTIVE_CLASS = 'alma-window-inactive';

type AnimationLike = { animationName?: string; startTime: CSSNumberish | null };

/** Pin the shimmer sweep among `animations` to the timeline origin. Returns whether one was found. */
export function alignShimmerAnimations(animations: readonly AnimationLike[]): boolean {
    let found = false;
    for (const animation of animations) {
        if (animation.animationName !== SHIMMER_ANIMATION_NAME) continue;
        found = true;
        if (animation.startTime !== 0) animation.startTime = 0;
    }
    return found;
}

let windowActive = true;
const activityListeners = new Set<(active: boolean) => void>();

/** Whether the window is focused (true until the main process says otherwise). */
export function isWindowActive(): boolean {
    return windowActive;
}

export function subscribeWindowActivity(listener: (active: boolean) => void): () => void {
    activityListeners.add(listener);
    return () => activityListeners.delete(listener);
}

function setWindowActive(active: boolean) {
    if (active === windowActive) return;
    windowActive = active;
    if (typeof document !== 'undefined') document.documentElement.classList.toggle(WINDOW_INACTIVE_CLASS, !active);
    for (const listener of activityListeners) listener(active);
}

let installed = false;

export function installAmbientMotion(): void {
    if (installed || typeof document === 'undefined') return;
    installed = true;

    document.addEventListener(
        'animationstart',
        event => {
            if (event.animationName !== SHIMMER_ANIMATION_NAME) return;
            const target = event.target;
            if (!(target instanceof Element) || typeof target.getAnimations !== 'function') return;
            try {
                alignShimmerAnimations(target.getAnimations() as unknown as AnimationLike[]);
            } catch {
                // Purely cosmetic: an unsynced sweep is still a smooth sweep.
            }
        },
        true
    );

    const controls = typeof window !== 'undefined' ? window.windowControls : undefined;
    if (controls?.onFocusChange) {
        controls.onFocusChange(setWindowActive);
        controls
            .isFocused?.()
            .then(focused => setWindowActive(Boolean(focused)))
            .catch(() => {});
    }
}
