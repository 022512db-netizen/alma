/**
 * The stream watchdog's automatic idle tier (Settings → Network → "Stream
 * idle timeout" at 0): how long a turn's stream may go without a chunk
 * outside a tool call.
 *
 * - cron jobs: 5× (heavy unattended work);
 * - image models: 3× (large gaps between chunks);
 * - reasoning models and ACP agents: 4×. Both think in silence. An ACP
 *   agent sends nothing while its model thinks: Antigravity's Gemini 4
 *   sends its whole thought in one chunk when it is done. At 1× a turn
 *   died the moment a tool finished and the model thought past a minute
 *   about the result, every answer cut off half way (Discord: oneideals).
 *   Its model ids (gemini-4-hydrogen-high) are no catalog's, so the
 *   reasoning lookup never caught them;
 * - everything else: 1×.
 */
export function autoStreamIdleTimeoutMs(baseMs: number, turn: { cron: boolean; imageGen: boolean; reasoning: boolean; acp: boolean }): number {
    if (turn.cron) return baseMs * 5;
    if (turn.imageGen) return baseMs * 3;
    if (turn.reasoning || turn.acp) return baseMs * 4;
    return baseMs;
}
