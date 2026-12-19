/**
 * How long a reply waits for the pre-turn analyses that ask the tool model.
 *
 * Every send ran up to three tool-model calls before the chat model was even
 * asked: the tool selection, the skill selection and the memory query
 * rewrite, and the reply waited for the slowest of them (capped only at
 * 30s). With a tool model that takes a few seconds, every reply started a
 * few seconds late (X: @Xezn_w — "每一次请求回复开始的时候，都会调用一次工具模型。
 * 这很慢").
 *
 * The tool and skill picks are a head start, not a requirement: a turn whose
 * analysis is not back in time still gets the everyday tools and ToolSearch,
 * and the other enabled skills by name (<other_skills>, loadable through the
 * Skill tool). So the reply waits for them only ANALYSIS_HEAD_START_MS. The
 * one exception is a user who hides the unpicked skills
 * (chat.listUnpickedSkills === false): there the picks are the only way a
 * skill reaches the turn, so the skill analysis keeps the full cap.
 *
 * The memory retrieval is needed by the turn (its memories go in the
 * prompt), so it keeps the full cap; its query rewrite, though, gets
 * MEMORY_REWRITE_BUDGET_MS and then searches with the user's own words, and a
 * store with no memories at all is not rewritten or embedded.
 *
 * go-bridge: server-go/internal/threads/analyses.go applies the same waits
 * to the sections it runs (Node names them in the turn_analyses frame's
 * waitMs), and server-go/internal/memories/retrieve.go the rewrite budget.
 */

export const PRE_TURN_ANALYSIS_TIMEOUT_MS = 30_000;
export const ANALYSIS_HEAD_START_MS = 2_000;
export const MEMORY_REWRITE_BUDGET_MS = 1_500;

export type PreTurnSection = 'tools' | 'memory' | 'skills';

/**
 * The head start the user set: settings.chat.autoSelectWaitSeconds, a
 * number of seconds, clamped to 1..30; anything else is the default. 2 s
 * was too short for a slow tool model or provider, whose pick came back
 * after the reply had started without it (Discord: jujuxia).
 */
export function headStartMs(seconds: unknown): number {
    if (typeof seconds !== 'number' || !Number.isFinite(seconds) || seconds <= 0) return ANALYSIS_HEAD_START_MS;
    return Math.round(Math.min(Math.max(seconds, 1), PRE_TURN_ANALYSIS_TIMEOUT_MS / 1000) * 1000);
}

/** How long the reply waits for one pre-turn analysis. */
export function analysisWaitMs(section: PreTurnSection, opts: { hideOtherSkills?: boolean; headStartMs?: number } = {}): number {
    if (section === 'memory') return PRE_TURN_ANALYSIS_TIMEOUT_MS;
    if (section === 'skills' && opts.hideOtherSkills) return PRE_TURN_ANALYSIS_TIMEOUT_MS;
    return opts.headStartMs ?? ANALYSIS_HEAD_START_MS;
}

/**
 * Runs one analysis and answers its result, or onTimeout()'s once waitMs
 * passes first; a thrown error answers onError(). `live()` turns false once
 * the wait is over, so a late analysis stops broadcasting its progress
 * ("Selecting skills…" under a reply that has already started).
 */
export function capAnalysis<T>(
    run: (live: () => boolean) => Promise<T>,
    waitMs: number,
    onTimeout: () => T,
    onError: (error: unknown) => T
): Promise<T> {
    let settled = false;
    const live = () => !settled;
    return new Promise<T>(resolve => {
        const timer = setTimeout(() => {
            if (settled) return;
            settled = true;
            resolve(onTimeout());
        }, waitMs);
        const finish = (value: () => T) => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            resolve(value());
        };
        let started: Promise<T>;
        try {
            started = run(live);
        } catch (error) {
            finish(() => onError(error));
            return;
        }
        started.then(
            value => finish(() => value),
            error => finish(() => onError(error))
        );
    });
}
