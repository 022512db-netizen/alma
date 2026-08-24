import { ThinkingOrb, type OrbState } from 'thinking-orbs';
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

/**
 * The orb reads its ink from the `dark`/`light` root class ThemeContext
 * already sets, so it needs no colour wiring; the opacity here is what settles
 * it to the muted weight of the label it sits next to.
 */
export const LoadingOrb = ({ kind, label, size = 20, cssSize, className }: LoadingOrbProps) => (
    <ThinkingOrb
        state={ORB_BY_KIND[kind]}
        size={size}
        className={cn('shrink-0 opacity-80', className)}
        aria-label={label}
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
