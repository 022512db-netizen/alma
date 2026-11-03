/**
 * One shared, low-rate clock for the app's always-on "busy" animations: the
 * thinking orbs and the sidebar working spinner.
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
 * The `.shimmer-text-active` labels used to be driven from here too, but a
 * band half the label wide moving on 25 fps ticks visibly jumped; they are a
 * continuous linear CSS animation now, kept in phase by src/lib/ambientMotion.ts.
 *
 * Scheduling: a timer waits out the interval and then asks for ONE animation
 * frame, so ticks still land on vsync but the renderer only wakes ~25×/s. It
 * used to be a requestAnimationFrame loop that skipped frames until a tick was
 * due, which still woke the main thread for a BeginMainFrame on every vsync
 * (144×/s on a 144 Hz display) for as long as any spinner was on screen.
 * While the window is visible but not focused (src/lib/ambientMotion.ts) the
 * clock slows to ANIMATION_CLOCK_INACTIVE_FPS; it stops when nothing is
 * subscribed, and the frame request itself never fires while the window is
 * hidden or occluded.
 */

import { isWindowActive } from './ambientMotion';

export const ANIMATION_CLOCK_FPS = 25;
/** Rate while the window is visible but not focused (Alma in the background). */
export const ANIMATION_CLOCK_INACTIVE_FPS = 10;
/**
 * The timer fires a little early and the frame request rounds up to the next
 * vsync, so the tick lands near the interval rather than a whole frame late.
 */
const SLACK_MS = 4;

export type AnimationClockListener = (now: number) => void;

const listeners = new Set<AnimationClockListener>();
let raf = 0;
let timer: ReturnType<typeof setTimeout> | null = null;
let running = false;

/** Milliseconds the timer waits before asking for the next tick's frame. */
export function nextTickDelay(active: boolean): number {
    return 1000 / (active ? ANIMATION_CLOCK_FPS : ANIMATION_CLOCK_INACTIVE_FPS) - SLACK_MS;
}

function schedule() {
    timer = setTimeout(() => {
        timer = null;
        if (running) raf = requestAnimationFrame(frame);
    }, nextTickDelay(isWindowActive()));
}

function frame(now: number) {
    raf = 0;
    if (!running) return;
    for (const listener of listeners) listener(now);
    schedule();
}

function start() {
    running = true;
    raf = requestAnimationFrame(frame);
}

function stop() {
    running = false;
    if (raf) cancelAnimationFrame(raf);
    raf = 0;
    if (timer !== null) clearTimeout(timer);
    timer = null;
}

/**
 * Call `listener` on every clock tick (≤ ANIMATION_CLOCK_FPS per second, in
 * phase with every other subscriber) with the frame's timestamp. Returns the
 * unsubscribe function.
 */
export function subscribeAnimationClock(listener: AnimationClockListener): () => void {
    listeners.add(listener);
    if (!running) start();
    return () => {
        if (!listeners.delete(listener)) return;
        if (listeners.size === 0) stop();
    };
}
