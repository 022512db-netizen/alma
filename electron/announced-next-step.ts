/**
 * A turn whose last step ended on a colon, announcing what the model would do
 * next ("同时我先排查 19 的 .bashrc 有没有拖慢启动的东西："), and stopped there
 * with no tool call: the step it announced never ran, and the person had to
 * type 继续 again and again (Discord: signalhill, DeepSeek V4.1 Flash).
 * Go's runner has the same rule (server-go/internal/turns/runner.go).
 */
export const MAX_ANNOUNCED_CONTINUES = 2;

export const ANNOUNCED_NUDGE =
    'Your message ended by announcing your next step, but you made no tool call, so that step never ran. Carry it out now with your tools; if there is nothing left to do, say so in one sentence.';

export function announcedNextStep(step: { finishReason?: string; toolCalls?: unknown[]; text?: string } | undefined): boolean {
    if (!step || step.finishReason !== 'stop' || (step.toolCalls?.length ?? 0) > 0) return false;
    const text = (step.text ?? '').replace(/[\s*_`]+$/, '');
    return text.endsWith(':') || text.endsWith('：');
}
