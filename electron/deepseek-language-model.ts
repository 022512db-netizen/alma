import { createDeepSeek } from '@ai-sdk/deepseek';
import { createOpenAI } from '@ai-sdk/openai';
import type { Provider } from './database-sqlite';

export interface DeepSeekLanguageModelOptions {
    provider: Provider;
    modelId: string;
    vision: boolean;
    fetch: typeof fetch;
}

/**
 * Build the transport that matches the enabled DeepSeek capabilities.
 *
 * The DeepSeek Chat adapter serializes structured tool outputs as JSON text,
 * so an image returned by Read never reaches a vision model as image input.
 * DeepSeek's Responses endpoint supports input_image parts inside
 * function_call_output; @ai-sdk/openai preserves that exact structure.
 */
export function createDeepSeekLanguageModel({ provider, modelId, vision, fetch }: DeepSeekLanguageModelOptions) {
    if (vision) {
        const responses = createOpenAI({
            apiKey: provider.apiKey,
            baseURL: provider.baseURL || 'https://api.deepseek.com',
            fetch,
        });
        return responses.responses(modelId);
    }

    const deepseek = createDeepSeek({
        apiKey: provider.apiKey,
        baseURL: provider.baseURL || undefined,
        fetch,
    });
    return deepseek(modelId);
}
