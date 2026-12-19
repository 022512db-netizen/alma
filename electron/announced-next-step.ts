/**
 * A turn whose last step announced what the model would do next and stopped
 * there with no tool call: the step it announced never ran, and the person had
 * to type 继续 again and again. Two shapes:
 *   - it ended on a colon ("同时我先排查 19 的 .bashrc 有没有拖慢启动的东西："),
 *     Discord: signalhill, DeepSeek V4.1 Flash;
 *   - its last clause says it is about to act ("好的，我来看一下。",
 *     "OK, let me check the logs."), Discord: fan — 它会说好的，然后就没有下文了.
 * A conditional offer ("如果需要，我来改", "If you want, I'll update the docs")
 * or a sign-off ("我先到这", "我继续盯着") is an answer, not an announcement.
 * Go's runner has the same rule (server-go/internal/turns/runner.go).
 */
export const MAX_ANNOUNCED_CONTINUES = 4;

export const ANNOUNCED_NUDGE =
    'Your message ended by announcing your next step, but you made no tool call, so that step never ran. Carry it out now with your tools; if there is nothing left to do, say so in one sentence.';

const CN_ACT = /^(?:我|让我)(?:这就|马上|立刻|立即|现在|先|来|去|开始|接着|继续)|^让我|^(?:这就|马上|立刻|立即)(?:去|来|开始|动手|处理)|^正在|^稍等/;
const EN_ACT =
    /^(?:let me|let's|i'll|i will|i'm going to|i am going to|going to)(?: now| first| go| quickly)? (?:check|look|run|start|begin|investigate|fix|update|read|search|open|try|take|dig|inspect|review|test|write|create|add|implement|find|see|explore|examine|debug|verify|edit|modify|change|install|build|make|go|do|get|pull|fetch|analy[sz]e)\b/;
const SIGN_OFF = ['先到这', '先这样', '先停', '盯着', '关注', '留意', '等你', '等您', '让我知道'];
const CONDITIONAL = /如果|要是|的话|是否|要不要|if |whether|would you|should i|want me/;

/** The last sentence of the text, lower-cased, and that sentence's last clause. */
function lastClause(text: string): { sentence: string; clause: string } {
    const body = text.replace(/[\s。．.!！…~～]+$/, '');
    const cut = Math.max(...['\n', '。', '！', '!', '？', '?', '. '].map(s => {
        const i = body.lastIndexOf(s);
        return i < 0 ? -1 : i + s.length - 1;
    }));
    const sentence = body.slice(cut + 1).trim().toLowerCase();
    const comma = Math.max(...['，', ',', '；', ';'].map(s => sentence.lastIndexOf(s)));
    return { sentence, clause: sentence.slice(comma + 1).replace(/^[\s*_`>#-]+/, '') };
}

export function announcedNextStep(step: { finishReason?: string; toolCalls?: unknown[]; text?: string } | undefined): boolean {
    if (!step || step.finishReason !== 'stop' || (step.toolCalls?.length ?? 0) > 0) return false;
    const text = (step.text ?? '').replace(/[\s*_`]+$/, '');
    if (text.endsWith(':') || text.endsWith('：')) return true;
    if (text.endsWith('?') || text.endsWith('？')) return false;
    const { sentence, clause } = lastClause(text);
    if (!clause || CONDITIONAL.test(sentence) || SIGN_OFF.some(s => sentence.includes(s))) return false;
    // Any clause of the last sentence: "好嘞，我这就去核对 V89 的切断点，同时读取画布节点"
    // announces in its second clause and lists the rest (Discord: fan, Gemini).
    return sentence
        .split(/[，,；;]/)
        .map(c => c.replace(/^[\s*_`>#-]+/, ''))
        .some(c => CN_ACT.test(c) || EN_ACT.test(c));
}
