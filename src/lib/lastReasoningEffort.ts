import type { ReasoningEffort } from '@/components/ReasoningEffortAction';

// New chats start from the effort the user last picked by hand, not a fixed
// 'medium'. Only explicit choices are recorded — the composer clamping an
// effort to a model's supported levels is not a preference.
const KEY = 'alma.lastReasoningEffort';
const EFFORTS: readonly ReasoningEffort[] = ['off', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

export function getLastReasoningEffort(): ReasoningEffort {
    try {
        const value = window.localStorage.getItem(KEY);
        if (value && (EFFORTS as readonly string[]).includes(value)) return value as ReasoningEffort;
    } catch {
        // storage unavailable: fall back to the default
    }
    return 'medium';
}

export function rememberReasoningEffort(effort: ReasoningEffort): void {
    try {
        window.localStorage.setItem(KEY, effort);
    } catch {
        // storage unavailable: fall back to the default
    }
}
