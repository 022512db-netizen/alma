import { createDeepSeek } from '@ai-sdk/deepseek';
import { createOpenAI } from '@ai-sdk/openai';
import type { LanguageModelV4, LanguageModelV4CallOptions } from '@ai-sdk/provider';
import type { Provider } from './database-sqlite';

export interface DeepSeekLanguageModelOptions {
    provider: Provider;
    modelId: string;
    fetch: typeof fetch;
}

// DeepSeek's current /responses schema accepts the two public model IDs below.
// The retired Flash IDs remain documented compatibility aliases served by the
// current Flash model. Keep unknown and older Chat-only IDs on the native
// DeepSeek adapter instead of assuming every future or third-party model has a
// Responses endpoint.
const DEEPSEEK_RESPONSES_MODEL_IDS = new Set(['deepseek-flash', 'deepseek-v4-pro', 'deepseek-v4-flash', 'deepseek-v4-flash-vision-exp']);

export function supportsDeepSeekResponsesApi(modelId: string): boolean {
    return DEEPSEEK_RESPONSES_MODEL_IDS.has(modelId.trim().toLowerCase());
}

function withDeepSeekStatelessOptions(options: LanguageModelV4CallOptions): LanguageModelV4CallOptions {
    const openaiOptions = options.providerOptions?.openai;
    return {
        ...options,
        providerOptions: {
            ...options.providerOptions,
            openai: {
                ...(openaiOptions && typeof openaiOptions === 'object' && !Array.isArray(openaiOptions) ? openaiOptions : {}),
                // DeepSeek Responses never persists responses. Force full local
                // replay even for call sites that do not assemble provider
                // options themselves (channels, summaries, auxiliary tools).
                store: false,
            },
        },
    };
}

function makeDeepSeekResponsesStateless(model: LanguageModelV4): LanguageModelV4 {
    return {
        specificationVersion: model.specificationVersion,
        provider: model.provider,
        modelId: model.modelId,
        supportedUrls: model.supportedUrls,
        doGenerate: options => model.doGenerate(withDeepSeekStatelessOptions(options)),
        doStream: options => model.doStream(withDeepSeekStatelessOptions(options)),
    };
}

/**
 * Prefer the Responses transport for every officially supported DeepSeek
 * model, while retaining Chat Completions for legacy and unknown IDs.
 *
 * The DeepSeek Chat adapter serializes structured tool outputs as JSON text,
 * so an image returned by Read never reaches a vision model as image input.
 * DeepSeek's Responses endpoint supports input_image parts inside
 * function_call_output; @ai-sdk/openai preserves that exact structure.
 */
export function createDeepSeekLanguageModel({ provider, modelId, fetch }: DeepSeekLanguageModelOptions) {
    if (supportsDeepSeekResponsesApi(modelId)) {
        const responses = createOpenAI({
            apiKey: provider.apiKey,
            baseURL: provider.baseURL || 'https://api.deepseek.com',
            fetch,
        });
        return makeDeepSeekResponsesStateless(responses.responses(modelId));
    }

    const deepseek = createDeepSeek({
        apiKey: provider.apiKey,
        baseURL: provider.baseURL || undefined,
        fetch,
    });
    return deepseek(modelId);
}
