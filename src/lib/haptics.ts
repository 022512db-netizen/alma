// Trackpad haptic ratchet styles for the conversation timeline rail.
//
// A style is a template of pulses; the strength knob picks which actuator
// waveform the template's PRIMARY pulse uses, and secondary pulses sit one
// step below it. The composed sequence string is the HapticTool helper's
// wire format: comma-separated pulse names and integer delays in ms
// (e.g. "weak,30,strong" — a light catch, 30ms, then the snap).

export type HapticStyle = 'edc' | 'single' | 'double' | 'engage' | 'triple' | 'soft';
export type HapticStrength = 'weak' | 'medium' | 'strong';

export const HAPTIC_STYLES: readonly HapticStyle[] = ['edc', 'single', 'double', 'engage', 'triple', 'soft'];
export const HAPTIC_STRENGTHS: readonly HapticStrength[] = ['weak', 'medium', 'strong'];

export const HAPTIC_DEFAULTS = { enabled: true, style: 'edc' as HapticStyle, strength: 'strong' as HapticStrength };

const LADDER: readonly HapticStrength[] = ['weak', 'medium', 'strong'];

function stepDown(strength: HapticStrength): HapticStrength {
    return LADDER[Math.max(0, LADDER.indexOf(strength) - 1)];
}

export function composeHapticSequence(style: HapticStyle, strength: HapticStrength): string {
    switch (style) {
        case 'edc':
            // Static preview / non-adaptive callers get the slow-tier detent;
            // the real EDC feel comes from composeEdcCrossing below.
            return `${stepDown(strength)},25,${strength}`;
        case 'double':
            // Socket wrench: the click, then a lighter rebound.
            return `${strength},45,${stepDown(strength)}`;
        case 'engage':
            // Detent engage: a light catch, then the snap.
            return `${stepDown(strength)},30,${strength}`;
        case 'triple':
            // Winding up: two light taps rolling into the click.
            return `${stepDown(strength)},35,${stepDown(strength)},35,${strength}`;
        case 'soft':
            // The system's own alignment pulse — subtlest, strength-agnostic.
            return 'alignment';
        default:
            return strength;
    }
}

export function fireHaptic(sequence: string): void {
    window.haptics?.tick(sequence);
}

// ---------------------------------------------------------------------------
// EDC mechanical ratchet — velocity-adaptive detents.
//
// Premium ratchet hardware (and Apple's digital crown) feels alive because
// the detent changes with turning speed: slow deliberate motion gives a deep
// two-stage engage, fast spinning collapses into fine light teeth, and the
// ends of travel hit a harder stop. Playing one fixed sequence at every
// crossing can't do that — worse, multi-pulse sequences smear into mush when
// crossings arrive faster than the sequence length, and the Taptic Engine
// itself saturates around ~30 pulses/s.
// ---------------------------------------------------------------------------

/** Below this inter-crossing gap the engine saturates — drop the detent. */
const EDC_DROP_MS = 22;
/** Faster than this = spinning: fine light teeth, no sequences. */
const EDC_FAST_MS = 45;
/** Slower than this = deliberate: full two-stage engage. */
const EDC_SLOW_MS = 150;

export interface EdcCrossing {
    /** ms since the previous marker crossing (Infinity for the first). */
    dtMs: number;
    /** Crossing onto the first or last marker — the end of travel. */
    isEndStop: boolean;
}

/** null = drop this detent (crossings arriving faster than the engine). */
export function composeEdcCrossing(strength: HapticStrength, crossing: EdcCrossing): string | null {
    if (crossing.isEndStop) {
        // Hard stop: a deep knock with a tiny rebound.
        return `${strength},40,${stepDown(strength)}`;
    }
    if (crossing.dtMs < EDC_DROP_MS) return null;
    if (crossing.dtMs < EDC_FAST_MS) return stepDown(strength);
    if (crossing.dtMs < EDC_SLOW_MS) return strength;
    return `${stepDown(strength)},25,${strength}`;
}
