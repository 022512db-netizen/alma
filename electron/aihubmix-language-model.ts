import { createOpenAI } from '@ai-sdk/openai';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';
import type { LanguageModelV4 } from '@ai-sdk/provider';
import { resolveAihubmixOpenAIBaseURL } from '../shared/lib/aihubmix';
import { withResponsesMessageType } from './responses-message-type';

function removeOrphanedToolChoice(body: Record<string, unknown>): Record<string, unknown> {
    if (Array.isArray(body.tools) && body.tools.length === 0 && body.tool_choice) {
        const { tool_choice: _toolChoice, ...rest } = body;
        return rest;
    }
    return body;
}

/**
 * AIHubMix documents OpenAI Chat Completions as its universal interface. Use
 * the current V4 adapter for every chat model so all providers receive the same
 * valid image_url schema; do not dispatch by guessed model names.
 */
export function createAihubmixChatLanguageModel(options: { apiKey: string; baseURL?: string | null; modelId: string; fetch: typeof fetch }): LanguageModelV4 {
    const compatible = createOpenAICompatible({
        name: 'aihubmix',
        apiKey: options.apiKey,
        baseURL: resolveAihubmixOpenAIBaseURL(options.baseURL),
        headers: { 'APP-Code': 'OJQA1051' },
        fetch: options.fetch,
        includeUsage: true,
        supportsStructuredOutputs: true,
        supportedUrls: () => ({ 'image/*': [/^https?:\/\/.*$/] }),
        transformRequestBody: removeOrphanedToolChoice,
    });
    return compatible.chatModel(options.modelId);
}

/** Create a V4 Responses model without the incompatible AIHubMix 2.x adapter. */
export function createAihubmixResponsesLanguageModel(options: {
    apiKey: string;
    baseURL?: string | null;
    modelId: string;
    fetch: typeof fetch;
}): LanguageModelV4 {
    const openai = createOpenAI({
        name: 'aihubmix',
        apiKey: options.apiKey,
        baseURL: resolveAihubmixOpenAIBaseURL(options.baseURL),
        headers: { 'APP-Code': 'OJQA1051' },
        fetch: withResponsesMessageType(options.fetch),
    });
    return openai.responses(options.modelId);
}
