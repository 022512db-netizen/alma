import { createDeepSeek } from '@ai-sdk/deepseek';
import { createOpenAI } from '@ai-sdk/openai';
import type { LanguageModelV4, LanguageModelV4CallOptions } from '@ai-sdk/provider';
import type { Provider } from './database-sqlite';
import { withResponsesMessageType } from './responses-message-type';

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

// DeepSeek's thinking effort scale (https://api-docs.deepseek.com/guides/thinking_mode).
// The API accepts the OpenAI-style names too, but folds them server-side:
// minimal/low → low, medium/high/xhigh → high, max/ultra → max. Alma folds
// the same way before the request so the composer can list the levels that
// actually differ, and `off` becomes `none` (Responses) / thinking disabled
// (Chat Completions) instead of silently thinking at the default `high`.
export type DeepSeekReasoningEffort = 'none' | 'low' | 'high' | 'max';
export const DEEPSEEK_REASONING_LEVELS: ReadonlyArray<Exclude<DeepSeekReasoningEffort, 'none'>> = ['low', 'high', 'max'];

export function mapDeepSeekReasoningEffort(effort: string | undefined): DeepSeekReasoningEffort | undefined {
    switch (effort) {
        case 'off':
        case 'none':
            return 'none';
        case 'minimal':
        case 'low':
            return 'low';
        case 'medium':
        case 'high':
        case 'xhigh':
            return 'high';
        case 'max':
        case 'ultra':
        case 'persistent':
            return 'max';
        default:
            return undefined;
    }
}

/** DeepSeek models served by OpenCode Go take the same `thinking` switch on Chat Completions (Discord: Bmj0yp). */
export function isOpenCodeGoDeepSeek(modelId: string | null | undefined): boolean {
    return /^deepseek-/i.test((modelId || '').trim());
}

// Provider options for a DeepSeek call, keyed the way each transport reads
// them. Chat Completions (@ai-sdk/deepseek) reads `providerOptions.deepseek`
// directly; the Responses wrapper below translates the same object into
// @ai-sdk/openai's `reasoning.effort`.
export function buildDeepSeekProviderOptions(
    effort: string | undefined
): { thinking: { type: 'enabled' | 'disabled' }; reasoningEffort?: 'low' | 'high' | 'max' } | undefined {
    const mapped = mapDeepSeekReasoningEffort(effort);
    if (!mapped) return undefined;
    if (mapped === 'none') return { thinking: { type: 'disabled' } };
    return { thinking: { type: 'enabled' }, reasoningEffort: mapped };
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function withDeepSeekResponsesOptions(options: LanguageModelV4CallOptions): LanguageModelV4CallOptions {
    const openaiOptions = options.providerOptions?.openai;
    const deepseekOptions = options.providerOptions?.deepseek;
    // Translate the transport-neutral DeepSeek options into what
    // @ai-sdk/openai's Responses model sends as `reasoning.effort`.
    let reasoning: Record<string, unknown> = {};
    if (isRecord(deepseekOptions)) {
        const thinking = isRecord(deepseekOptions.thinking) ? deepseekOptions.thinking : undefined;
        const effort =
            thinking?.type === 'disabled'
                ? 'none'
                : mapDeepSeekReasoningEffort(typeof deepseekOptions.reasoningEffort === 'string' ? deepseekOptions.reasoningEffort : undefined);
        if (effort) {
            reasoning = {
                reasoningEffort: effort,
                // The adapter only emits `reasoning` for model ids it knows as
                // reasoning models (o-series, gpt-5*). DeepSeek ids are not on
                // that list, so opt in explicitly …
                forceReasoning: true,
                // … without inheriting the other reasoning-model defaults: the
                // system prompt stays role `system` (not `developer`), and no
                // `reasoning.summary` request — DeepSeek returns the full chain
                // as reasoning_text, which the fetch translator already maps.
                systemMessageMode: 'system',
                reasoningSummary: null,
            };
        }
    }
    return {
        ...options,
        providerOptions: {
            ...options.providerOptions,
            openai: {
                ...reasoning,
                ...(isRecord(openaiOptions) ? openaiOptions : {}),
                // DeepSeek Responses never persists responses. Force full local
                // replay even for call sites that do not assemble provider
                // options themselves (channels, summaries, auxiliary tools).
                store: false,
            },
        },
    };
}

// DeepSeek's /responses streams chain-of-thought as
// `response.reasoning_text.delta` / `.done` and returns it non-streaming as
// `reasoning.content[{type:"reasoning_text"}]` with an empty `summary`.
// @ai-sdk/openai only understands OpenAI's `response.reasoning_summary_text.*`
// events and `reasoning.summary[]`, so without translation every thinking
// token is dropped as an unknown chunk and the UI shows an empty reasoning
// block. Rewrite the wire format to the OpenAI shape the adapter parses.
// DeepSeek accepts the `summary_text` replay shape on the next turn (verified
// live against api.deepseek.com), so the round trip stays consistent.
const DEEPSEEK_REASONING_SUMMARY_INDEX = 0;

type JsonRecord = Record<string, unknown>;

function isJsonRecord(value: unknown): value is JsonRecord {
    return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function normalizeDeepSeekReasoningItem(item: unknown): unknown {
    if (!isJsonRecord(item) || item.type !== 'reasoning' || !Array.isArray(item.content)) {
        return item;
    }
    const existingSummary = Array.isArray(item.summary) ? item.summary : [];
    if (existingSummary.length > 0) {
        return item;
    }
    const summary = item.content
        .filter((part): part is JsonRecord => isJsonRecord(part) && part.type === 'reasoning_text' && typeof part.text === 'string')
        .map(part => ({ type: 'summary_text', text: part.text }));
    return { ...item, summary };
}

export function translateDeepSeekResponsesChunk(chunk: unknown): unknown {
    if (!isJsonRecord(chunk) || typeof chunk.type !== 'string') {
        return chunk;
    }
    switch (chunk.type) {
        case 'response.reasoning_text.delta':
            return {
                ...chunk,
                type: 'response.reasoning_summary_text.delta',
                summary_index: DEEPSEEK_REASONING_SUMMARY_INDEX,
            };
        case 'response.reasoning_text.done':
            return {
                ...chunk,
                type: 'response.reasoning_summary_part.done',
                summary_index: DEEPSEEK_REASONING_SUMMARY_INDEX,
            };
        case 'response.output_item.done':
            return { ...chunk, item: normalizeDeepSeekReasoningItem(chunk.item) };
        default:
            return chunk;
    }
}

export function translateDeepSeekResponsesBody(body: unknown): unknown {
    if (!isJsonRecord(body) || !Array.isArray(body.output)) {
        return body;
    }
    return { ...body, output: body.output.map(normalizeDeepSeekReasoningItem) };
}

function translateDeepSeekSseLine(line: string): string {
    if (line.startsWith('event: response.reasoning_text.delta')) {
        return 'event: response.reasoning_summary_text.delta';
    }
    if (line.startsWith('event: response.reasoning_text.done')) {
        return 'event: response.reasoning_summary_part.done';
    }
    if (!line.startsWith('data: ')) {
        return line;
    }
    const payload = line.slice('data: '.length);
    if (!payload.startsWith('{')) {
        return line;
    }
    try {
        const parsed: unknown = JSON.parse(payload);
        const translated = translateDeepSeekResponsesChunk(parsed);
        return translated === parsed ? line : `data: ${JSON.stringify(translated)}`;
    } catch {
        return line;
    }
}

function createDeepSeekSseTranslator(): TransformStream<Uint8Array, Uint8Array> {
    const decoder = new TextDecoder();
    const encoder = new TextEncoder();
    let buffer = '';
    return new TransformStream<Uint8Array, Uint8Array>({
        transform(chunk, controller) {
            buffer += decoder.decode(chunk, { stream: true });
            const lines = buffer.split('\n');
            buffer = lines.pop() ?? '';
            for (const line of lines) {
                controller.enqueue(encoder.encode(`${translateDeepSeekSseLine(line.replace(/\r$/, ''))}\n`));
            }
        },
        flush(controller) {
            buffer += decoder.decode();
            if (buffer.length > 0) {
                controller.enqueue(encoder.encode(translateDeepSeekSseLine(buffer)));
            }
        },
    });
}

function withTranslatedBody(response: Response, body: BodyInit | null): Response {
    const headers = new Headers(response.headers);
    // Length no longer matches the rewritten payload.
    headers.delete('content-length');
    return new Response(body, { status: response.status, statusText: response.statusText, headers });
}

// DeepSeek's /responses requires every function_call's output to follow the
// call batch directly: any message item in between (assistant text the model
// wrote after its tool calls in the same step, which Alma replays in stream
// order) fails the whole request with "No tool output found for tool call …"
// (verified live against api.deepseek.com; reported on X with deepseek-flash).
// Move such items to just before the call batch they interrupted.
export function reorderDeepSeekResponsesInput(input: unknown[]): unknown[] {
    const out: unknown[] = [];
    const pending = new Set<string>();
    let batchStart = -1;
    let moved = false;
    for (const item of input) {
        const record = isJsonRecord(item) ? item : undefined;
        if (record?.type === 'function_call' && typeof record.call_id === 'string') {
            if (pending.size === 0) batchStart = out.length;
            pending.add(record.call_id);
            out.push(item);
        } else if (record?.type === 'function_call_output' && typeof record.call_id === 'string') {
            pending.delete(record.call_id);
            out.push(item);
        } else if (pending.size > 0 && record && (record.type === 'message' || record.type === 'reasoning' || typeof record.role === 'string')) {
            out.splice(batchStart, 0, item);
            batchStart++;
            moved = true;
        } else {
            out.push(item);
        }
    }
    return moved ? out : input;
}

function withReorderedRequestBody(init: RequestInit | undefined): RequestInit | undefined {
    if (typeof init?.body !== 'string') return init;
    try {
        const body: unknown = JSON.parse(init.body);
        if (!isJsonRecord(body) || !Array.isArray(body.input)) return init;
        const input = reorderDeepSeekResponsesInput(body.input);
        return input === body.input ? init : { ...init, body: JSON.stringify({ ...body, input }) };
    } catch {
        return init;
    }
}

export function createDeepSeekResponsesFetch(baseFetch: typeof fetch): typeof fetch {
    return async (input, init) => {
        const response = await baseFetch(input, withReorderedRequestBody(init));
        if (!response.ok || !response.body) {
            return response;
        }
        const contentType = response.headers.get('content-type') ?? '';
        if (contentType.includes('text/event-stream')) {
            return withTranslatedBody(response, response.body.pipeThrough(createDeepSeekSseTranslator()));
        }
        if (contentType.includes('application/json')) {
            const text = await response.text();
            try {
                const translated = translateDeepSeekResponsesBody(JSON.parse(text));
                return withTranslatedBody(response, JSON.stringify(translated));
            } catch {
                return withTranslatedBody(response, text);
            }
        }
        return response;
    };
}

function makeDeepSeekResponsesStateless(model: LanguageModelV4): LanguageModelV4 {
    return {
        specificationVersion: model.specificationVersion,
        provider: model.provider,
        modelId: model.modelId,
        supportedUrls: model.supportedUrls,
        doGenerate: options => model.doGenerate(withDeepSeekResponsesOptions(options)),
        doStream: options => model.doStream(withDeepSeekResponsesOptions(options)),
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
            fetch: withResponsesMessageType(createDeepSeekResponsesFetch(fetch)),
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
