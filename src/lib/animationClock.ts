/**
 * One shared, low-rate clock for the app's always-on "busy" animations: the
 * thinking orbs, the `.shimmer-text-active` labels and the sidebar working
 * spinner.
 *
 * Why: on macOS every frame Chromium draws makes WindowServer re-composite
 * the (transparent, Liquid Glass) window. Each of these indicators used to run
 * on its own schedule — the orb's canvas redrew on every animation frame
 * (60/120 Hz), the shimmer stepped 24×/s from whenever its class was added,
 * the spinner ticked every 80 ms from a setInterval — and because none of
 * them were in phase, together they kept the window drawing at the full
 * display rate for the whole time a turn was "Thinking…" or a tool was
 * running (measured: 60 frames/s, GPU process ~11% CPU vs 0.5% idle; Discord
 * reports of 30–60% GPU while Alma waits on a model).
 *
 * Here they all advance on the same ticks, so the window draws at most
 * ANIMATION_CLOCK_FPS frames a second however many are on screen.
 *
 * The clock is a requestAnimationFrame loop that only does work every
 * ~40 ms; a frame callback that touches nothing does not make Chromium draw.
 * It stops when nothing is subscribed, and rAF itself stops while the window
 * is hidden or occluded.
 */

export const ANIMATION_CLOCK_FPS = 25;
const INTERVAL_MS = 1000 / ANIMATION_CLOCK_FPS;
/**
 * rAF timestamps land on vsync and jitter by a fraction of a millisecond.
 * Without slack a tick due at 40 ms on a 60 Hz display (frames every 16.7 ms)
 * would sometimes slip a whole extra frame.
 */
const SLACK_MS = 4;

export type AnimationClockListener = (now: number) => void;

const listeners = new Set<AnimationClockListener>();
let raf = 0;
let lastTick = Number.NEGATIVE_INFINITY;

/**
 * While the clock runs it also drives every `.shimmer-text-active` label, and
 * this root class switches their CSS keyframe animation off in favour of the
 * `--shimmer-x` position written here (src/index.css). With no clock running
 * the CSS animation is the fallback, so a shimmer never depends on an orb
 * being on screen.
 */
export const ANIMATION_CLOCK_ROOT_CLASS = 'alma-animation-clock';
const SHIMMER_CLASS = 'shimmer-text-active';
/** Must match shimmerTextSweep in src/index.css: -100% → 250% over 2 s. */
const SHIMMER_PERIOD_MS = 2000;
const SHIMMER_FROM = -100;
const SHIMMER_TO = 250;
let shimmers: HTMLCollectionOf<Element> | null = null;

export function shimmerPosition(now: number): string {
    const phase = (((now % SHIMMER_PERIOD_MS) + SHIMMER_PERIOD_MS) % SHIMMER_PERIOD_MS) / SHIMMER_PERIOD_MS;
    return `${(SHIMMER_FROM + (SHIMMER_TO - SHIMMER_FROM) * phase).toFixed(1)}%`;
}

function driveShimmers(now: number) {
    if (!shimmers) return;
    const x = shimmerPosition(now);
    for (let i = 0; i < shimmers.length; i += 1) {
        const el = shimmers[i] as HTMLElement;
        el.style?.setProperty('--shimmer-x', x);
    }
}

/** Whether a frame at `now` is due for a tick, given the last tick time. */
export function isTickDue(now: number, last: number): boolean {
    return now - last >= INTERVAL_MS - SLACK_MS;
}

function frame(now: number) {
    raf = requestAnimationFrame(frame);
    if (!isTickDue(now, lastTick)) return;
    lastTick = now;
    for (const listener of listeners) listener(now);
    driveShimmers(now);
}

function start() {
    if (typeof document !== 'undefined') {
        shimmers ??= document.getElementsByClassName(SHIMMER_CLASS);
        document.documentElement.classList.add(ANIMATION_CLOCK_ROOT_CLASS);
    }
    lastTick = Number.NEGATIVE_INFINITY;
    raf = requestAnimationFrame(frame);
}

function stop() {
    cancelAnimationFrame(raf);
    raf = 0;
    if (typeof document !== 'undefined') document.documentElement.classList.remove(ANIMATION_CLOCK_ROOT_CLASS);
}

/**
 * Call `listener` on every clock tick (≤ ANIMATION_CLOCK_FPS per second, in
 * phase with every other subscriber) with the frame's timestamp. Returns the
 * unsubscribe function.
 */
export function subscribeAnimationClock(listener: AnimationClockListener): () => void {
    listeners.add(listener);
    if (listeners.size === 1 && raf === 0) start();
    return () => {
        if (!listeners.delete(listener)) return;
        if (listeners.size === 0) stop();
    };
}
