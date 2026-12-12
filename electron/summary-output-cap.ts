import { wrapLanguageModel } from 'ai';

/** The most a compaction summary call may write, its analysis pass included. */
export const SUMMARY_OUTPUT_CAP = 16_384;

/**
 * The summary call's maxOutputTokens: SUMMARY_OUTPUT_CAP, or the summary
 * model's own output limit when that is lower (some providers reject a value
 * above the model's limit). Unknown limit: none, as before.
 */
export function summaryOutputLimit(modelMax: number | null | undefined): number | undefined {
    if (typeof modelMax !== 'number' || !Number.isFinite(modelMax) || modelMax <= 0) return undefined;
    return Math.min(SUMMARY_OUTPUT_CAP, Math.floor(modelMax));
}

/**
 * The summary model with its output capped: without a cap a slow reasoning
 * model could write until the 5-minute summary timeout ended the call, and
 * the compaction was lost (Discord: Wakkana). A call that sets its own
 * maxOutputTokens keeps it.
 */
export function withSummaryOutputCap<T>(model: T, modelMax: number | null | undefined): T {
    const limit = summaryOutputLimit(modelMax);
    if (!limit || !model || typeof model !== 'object') return model;
    const { specificationVersion } = model as { specificationVersion?: string };
    if (specificationVersion !== 'v3' && specificationVersion !== 'v4') return model;
    const transformParams = async ({ params }: { params: { maxOutputTokens?: number } }) =>
        params.maxOutputTokens === undefined ? { ...params, maxOutputTokens: limit } : params;
    return wrapLanguageModel({ model: model as never, middleware: { specificationVersion, transformParams } as never }) as unknown as T;
}
