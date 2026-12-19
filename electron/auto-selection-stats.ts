/**
 * How a turn's tool and skill picks went, kept on the reply as
 * metadata.autoSelection so the message's Context popover can say which
 * model picked, how long the reply waited for it, and whether the pick was
 * back in time — a pick that timed out started the reply without it, which
 * was invisible before (Discord: jujuxia).
 *
 *   { tools?: AutoSelectionPick, skills?: AutoSelectionPick }
 *
 * A section is there only when the turn ran that pick.
 */

export type AutoSelectionOutcome = 'picked' | 'timeout' | 'failed';

export interface AutoSelectionPick {
    /** The model asked, "providerId:modelId" (absent: none was resolved). */
    model?: string;
    /** How long the reply waited for this pick, in ms. */
    ms: number;
    /** How long the reply would wait for it (chat.autoSelectWaitSeconds). */
    waitMs: number;
    outcome: AutoSelectionOutcome;
}

export type AutoSelectionSection = 'tools' | 'skills';
export type AutoSelectionStats = Partial<Record<AutoSelectionSection, AutoSelectionPick>>;

/** The skill analysis answers its own failures as an empty pick with one of these reasons (skill-analysis.ts). */
const SKILL_FAILURE_REASONS = new Set(['Analysis failed', 'Failed to parse response', 'Tool model provider not available', 'Invalid tool model format']);

export function skillPickFailed(result: { reasoning?: string } | null | undefined): boolean {
    return !!result && typeof result.reasoning === 'string' && SKILL_FAILURE_REASONS.has(result.reasoning);
}

/**
 * Times the picks of one turn: `track` wraps a section's promise and notes
 * when it settled; `timedOut` / `failed` mark how it ended; `stats()` is the
 * metadata, in the order the sections were tracked.
 */
export function autoSelectionTimer(now: () => number = Date.now) {
    const started = now();
    const picks: AutoSelectionStats = {};
    const outcome: Partial<Record<AutoSelectionSection, AutoSelectionOutcome>> = {};
    return {
        track<T>(section: AutoSelectionSection, model: () => string | undefined, waitMs: number, p: Promise<T>, failed?: (v: T) => boolean): Promise<T> {
            return p.then(v => {
                const m = model();
                let o = outcome[section] ?? 'picked';
                if (o === 'picked' && failed?.(v)) o = 'failed';
                picks[section] = { ...(m ? { model: m } : {}), ms: Math.max(0, Math.round(now() - started)), waitMs, outcome: o };
                return v;
            });
        },
        timedOut(section: AutoSelectionSection) {
            outcome[section] ??= 'timeout';
        },
        failed(section: AutoSelectionSection) {
            outcome[section] ??= 'failed';
        },
        stats(): AutoSelectionStats | undefined {
            return picks.tools || picks.skills ? { ...picks } : undefined;
        },
    };
}
