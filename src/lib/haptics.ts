// Trackpad haptic ratchet styles for the conversation timeline rail.
//
// A style is a template of pulses; the strength knob picks which actuator
// waveform the template's PRIMARY pulse uses, and secondary pulses sit one
// step below it. The composed sequence string is the HapticTool helper's
// wire format: comma-separated pulse names and integer delays in ms
// (e.g. "weak,30,strong" — a light catch, 30ms, then the snap).

export type HapticStyle = 'single' | 'double' | 'engage' | 'triple' | 'soft';
export type HapticStrength = 'weak' | 'medium' | 'strong';

export const HAPTIC_STYLES: readonly HapticStyle[] = ['single', 'double', 'engage', 'triple', 'soft'];
export const HAPTIC_STRENGTHS: readonly HapticStrength[] = ['weak', 'medium', 'strong'];

export const HAPTIC_DEFAULTS = { enabled: true, style: 'single' as HapticStyle, strength: 'strong' as HapticStrength };

const LADDER: readonly HapticStrength[] = ['weak', 'medium', 'strong'];

function stepDown(strength: HapticStrength): HapticStrength {
    return LADDER[Math.max(0, LADDER.indexOf(strength) - 1)];
}

export function composeHapticSequence(style: HapticStyle, strength: HapticStrength): string {
    switch (style) {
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
