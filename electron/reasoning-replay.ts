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
