import { useContext, useEffect, useRef, useSyncExternalStore, type CSSProperties } from 'react';
import { MODE_DRAWS, resolvePreset, type OrbState } from 'thinking-orbs';
import { ThemeContext } from '@/contexts/theme-context';
import { subscribeAnimationClock } from '@/lib/animationClock';
import { cn } from '@/lib/utils';

/**
 * What Alma is doing while the user waits. One kind per distinct meaning —
 * these are the states that actually change what is happening, not every
 * place a spinner appears.
 */
export type LoadingKind =
    /** Generating: the default "the model is working on it". */
    | 'thinking'
    /** Searching the memory store before the turn starts. */
    | 'searchingMemory'
    /** Deciding which skills this turn needs. */
    | 'choosingSkills'
    /** Deciding which tools this turn needs. */
    | 'choosingTools'
    /** Folding earlier turns down to fit the context window. */
    | 'compacting'
    /** Between phases, with the turn still live. */
    | 'followingThread';

/**
 * A different animation per kind, so the motion carries information rather
 * than just proving the app has not frozen. The pairings are literal: a scan
 * sweeping a globe for a memory lookup, a constellation wiring itself for tool
 * selection, strands plaiting for compaction.
 *
 * Keep this the only place a loading state picks an animation. Chosen at the
 * call site instead, the same wait would end up with two different orbs in two
 * different corners of the UI.
 */
const ORB_BY_KIND: Record<LoadingKind, OrbState> = {
    thinking: 'solving',
    searchingMemory: 'searching',
    choosingSkills: 'shaping',
    choosingTools: 'connecting',
    compacting: 'weaving',
    followingThread: 'working',
};

// Tool rows are deliberately absent: each already carries its own tool icon,
// which says more than a generic "busy" animation would, and the activity
// rail's rule is one header per line.

export interface LoadingOrbProps {
    kind: LoadingKind;
    /** Announced to screen readers — pass the same words shown beside it. */
    label?: string;
    /**
     * 20 for inline text, 64 for avatar scale. These are separate designs in
     * the underlying library (dot count, dot size and speed are each tuned per
     * size), not one artwork scaled.
     */
    size?: 20 | 64;
    /**
     * Displayed width/height in CSS px, when the preset's own size sits wrong
     * against neighbouring text. The canvas still renders at `size`, so going
     * smaller only adds pixels — it sharpens rather than blurs. Going larger
     * would blur, so don't.
     */
    cssSize?: number;
    className?: string;
}

const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const subscribeReducedMotion = (onChange: () => void) => {
    if (typeof matchMedia === 'undefined') return () => {};
    const query = matchMedia(REDUCED_MOTION_QUERY);
    query.addEventListener('change', onChange);
    return () => query.removeEventListener('change', onChange);
};
const getReducedMotion = () => typeof matchMedia !== 'undefined' && matchMedia(REDUCED_MOTION_QUERY).matches;

/**
 * thinking-orbs' artwork, drawn on Alma's shared animation clock.
 *
 * The library's own <ThinkingOrb> redraws its canvas on every animation
 * frame, which kept the whole window drawing at the display's full rate for
 * as long as an orb was on screen — the whole "Thinking…" wait, measured at
 * 60 frames/s and ~11% GPU-process CPU, and on macOS every one of those
 * frames is a WindowServer re-composite. The painters and tuned presets are
 * the library's (MODE_DRAWS / resolvePreset); only the scheduling is ours:
 * ≤25 fps, in phase with the shimmer labels and the sidebar spinner, so all
 * of them together cost one frame per tick (see lib/animationClock).
 *
 * Like the library it pauses while scrolled out of view, and holds a single
 * still frame under reduced motion.
 */
function ClockedOrb({ state, size, className, style, label }: { state: OrbState; size: 20 | 64; className?: string; style?: CSSProperties; label?: string }) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    // ThemeContext already stamps the root class the library would have
    // watched for with a document-wide MutationObserver per orb.
    const effectiveTheme = useContext(ThemeContext)?.effectiveTheme;
    const dark = effectiveTheme ? effectiveTheme === 'dark' : typeof document !== 'undefined' && document.documentElement.classList.contains('dark');
    const reducedMotion = useSyncExternalStore(subscribeReducedMotion, getReducedMotion, () => false);

    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;
        const dpr = Math.min(2, (typeof devicePixelRatio !== 'undefined' && devicePixelRatio) || 1);
        canvas.width = Math.round(size * dpr);
        canvas.height = Math.round(size * dpr);
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        const { mode, speed, opts } = resolvePreset(state, size);
        const paint = MODE_DRAWS[mode];
        const draw = (t: number) => {
            ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
            ctx.clearRect(0, 0, size, size);
            paint(ctx, size, t, dark, opts);
        };
        if (reducedMotion) {
            draw(0.6);
            return;
        }
        draw((performance.now() / 1000) * speed);

        let unsubscribe: (() => void) | null = null;
        const run = () => {
            unsubscribe ??= subscribeAnimationClock(now => draw((now / 1000) * speed));
        };
        const pause = () => {
            unsubscribe?.();
            unsubscribe = null;
        };
        if (typeof IntersectionObserver === 'undefined') {
            run();
            return pause;
        }
        const observer = new IntersectionObserver(([entry]) => (entry?.isIntersecting ? run() : pause()));
        observer.observe(canvas);
        return () => {
            pause();
            observer.disconnect();
        };
    }, [state, size, dark, reducedMotion]);

    return <canvas ref={canvasRef} role="img" aria-label={label} className={className} style={{ width: size, height: size, display: 'block', ...style }} />;
}

/**
 * The orb reads its ink from ThemeContext's effective theme; the opacity here
 * is what settles it to the muted weight of the label it sits next to.
 */
export const LoadingOrb = ({ kind, label, size = 20, cssSize, className }: LoadingOrbProps) => (
    <ClockedOrb
        state={ORB_BY_KIND[kind]}
        size={size}
        className={cn('shrink-0 opacity-80', className)}
        label={label}
        style={cssSize ? { width: cssSize, height: cssSize } : undefined}
    />
);

/*
 * NOT CURRENTLY USED — kept on purpose.
 *
 * `followingThread` briefly rendered as the WebGPU liquid-glass orb
 * (components/ui/liquid-orb.tsx + lib/orb/). It was reverted because the
 * material did not sit with the rest of Alma, not because anything about it
 * was broken: it works, it falls back to the particle orb without WebGPU and
 * under reduced motion, and it stays around for a future use.
 *
 * To put it back on a kind, wrap that kind's particle orb as its fallback:
 *
 *   if (kind === 'followingThread') {
 *       return <LiquidOrb size={cssSize ?? size} className={className} label={label} fallback={particleOrb} />;
 *   }
 *
 * Whatever it is used for, make the choice HERE — that is this file's whole
 * job, so two corners of the UI can never disagree about one wait state.
 */
