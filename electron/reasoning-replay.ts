/**
 * Earlier turns' thinking must not reach Claude as plain text.
 *
 * @ai-sdk/openai-compatible replays every prior assistant reasoning part as
 * `reasoning_content` on that assistant message. DeepSeek, Kimi and friends
 * want that back, but a Claude model behind a Chat Completions gateway
 * (OpenCode Zen's /chat/completions, new-api, one-api …) can only take
 * thinking as a signed `thinking` block, which this protocol cannot carry:
 * the gateway either drops the text or folds it into the visible reply, and
 * a request whose history carries Claude's raw chain of thought as text is
 * what OpenCode's anti-distillation check blocks (Discord: 琪露诺 — "claude
 * opus 5.5 keeps getting blocked, reason: distillation").
 *
 * Claude's native routes (@ai-sdk/anthropic, Bedrock, Vertex) replay only
 * signed thinking and are not touched here.
 */
import { OpenAICompatibleChatLanguageModel } from '@ai-sdk/openai-compatible';

const CLAUDE_MODEL = /claude/i;

/** True for a Claude model on @ai-sdk/openai-compatible's Chat Completions model. */
export function replaysReasoningAsText(model: unknown): boolean {
    if (!(model instanceof OpenAICompatibleChatLanguageModel)) return false;
    return CLAUDE_MODEL.test(model.modelId);
}

type PromptMessage = { role: string; content: unknown };

/**
 * The prompt without assistant reasoning parts. An assistant message left
 * with nothing (it only thought) is dropped rather than sent empty.
 */
export function stripAssistantReasoning<P extends readonly PromptMessage[]>(prompt: P): P {
    let changed = false;
    const out: PromptMessage[] = [];
    for (const message of prompt) {
        if (message.role !== 'assistant' || !Array.isArray(message.content)) {
            out.push(message);
            continue;
        }
        const content = (message.content as Array<{ type?: string }>).filter(part => part?.type !== 'reasoning');
        if (content.length === message.content.length) {
            out.push(message);
            continue;
        }
        changed = true;
        if (content.length > 0) out.push({ ...message, content });
    }
    return (changed ? out : prompt) as P;
}

/**
 * DeepSeek's thinking mode (and Kimi's) refuses a history in which an
 * assistant message carries no `reasoning_content`: "The 'reasoning_content'
 * in the thinking mode must be passed back to the API". A reply that thought
 * nothing (0 reasoning tokens, so no reasoning part was saved) went out with
 * the field left off, because @ai-sdk/openai-compatible only writes it for
 * non-empty reasoning. A bot room hit it at once: one bot answered with
 * thinking, the next without, and every later turn failed (DeepSeek through a
 * Magpie routing group, magpie:auto/deepseek-flash). Mirrors
 * server-go/internal/turns/reasoningreplay.go.
 */
const DEEPSEEK_MODEL = /deepseek/i;

type ReplayPart = { type?: string; text?: string };
type ReplayMessage = PromptMessage & { providerOptions?: Record<string, Record<string, unknown> | undefined> };

function assistantReasoning(message: PromptMessage): string {
    if (!Array.isArray(message.content)) return '';
    return (message.content as ReplayPart[])
        .filter(part => part?.type === 'reasoning')
        .map(part => part.text ?? '')
        .join('');
}

/**
 * True for a DeepSeek model on the OpenAI-compatible chat model, or one whose
 * history already replays reasoning there: every assistant message then has to
 * carry reasoning_content, empty if it thought nothing.
 */
export function passesBackEmptyReasoning(model: unknown, prompt: readonly PromptMessage[]): boolean {
    if (!(model instanceof OpenAICompatibleChatLanguageModel)) return false;
    if (CLAUDE_MODEL.test(model.modelId)) return false;
    if (DEEPSEEK_MODEL.test(model.modelId)) return true;
    return prompt.some(message => message.role === 'assistant' && assistantReasoning(message) !== '');
}

/**
 * Every assistant message without reasoning gets an explicit
 * `reasoning_content: ""` through providerOptions.openaiCompatible, which the
 * converter spreads onto the message.
 */
export function withEmptyReasoningContent<P extends readonly PromptMessage[]>(prompt: P): P {
    let changed = false;
    const out = prompt.map(message => {
        if (message.role !== 'assistant' || assistantReasoning(message) !== '') return message;
        const options = (message as ReplayMessage).providerOptions;
        const compat = options?.openaiCompatible;
        if (compat && 'reasoning_content' in compat) return message;
        changed = true;
        return { ...message, providerOptions: { ...options, openaiCompatible: { ...compat, reasoning_content: '' } } };
    });
    return (changed ? out : prompt) as P;
}
