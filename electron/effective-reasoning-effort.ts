/**
 * The reasoning effort a turn actually sends.
 *
 * Automated turns (background-resume, steering follow-up, cron) carry no
 * effort of their own. They used to fall straight to the project default or
 * `medium`, ignoring the level the user picked for the thread, so a model
 * whose API rejects `medium` (GLM: "use low, high or max") failed every
 * resumed turn. The thread's own choice now comes before those defaults, and
 * a level the model does not list is snapped to the nearest one it does.
 */
import type { ReasoningEffort } from './database-schema';

const ORDER = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'];

export function resolveReasoningEffort(input: {
    supportsReasoning: boolean;
    requested?: ReasoningEffort | null;
    threadEffort?: ReasoningEffort | null;
    projectDefault?: ReasoningEffort | null;
    /** The levels the model declares, when known. */
    levels?: string[] | null;
}): ReasoningEffort {
    if (!input.supportsReasoning) return 'off';
    const effort = (input.requested ?? input.threadEffort ?? input.projectDefault ?? 'medium') as ReasoningEffort;
    const levels = (input.levels ?? []).filter(l => ORDER.includes(l));
    if (effort === 'off' || levels.length === 0 || levels.includes(effort)) return effort;
    const want = ORDER.indexOf(effort);
    if (want < 0) return effort;
    // Nearest listed level; on a tie the higher one, so a resumed turn never thinks less than asked.
    let best = levels[0];
    for (const l of levels) {
        const d = Math.abs(ORDER.indexOf(l) - want);
        const bd = Math.abs(ORDER.indexOf(best) - want);
        if (d < bd || (d === bd && ORDER.indexOf(l) > ORDER.indexOf(best))) best = l;
    }
    return best as ReasoningEffort;
}
