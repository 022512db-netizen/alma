import { APICallError, type LanguageModelV3, type LanguageModelV3Middleware, type LanguageModelV4, type LanguageModelV4Middleware } from '@ai-sdk/provider';
import { wrapLanguageModel } from 'ai';

/**
 * Non-streaming calls (`generateText`) that come back as an SSE stream.
 *
 * Every background model task — tool analysis, thread titles, memory ops,
 * summaries — uses `generateText`, i.e. `stream: false`. Some relay proxies
 * ignore that flag and answer with `text/event-stream` whenever their upstream
 * channel is configured as streaming. The SDK's JSON response handler then
 * throws "Invalid JSON response" and the whole task fails — the tool-model
 * test reports "Selected tools: none" and titles never generate, even though
 * the proxy log shows a perfectly good answer.
 *
 * This middleware notices that exact failure (an APICallError whose body is
 * an event stream) and replays the same call through `doStream`, folding the
 * stream back into a generate result. Any other error is rethrown untouched,
 * so genuine auth/quota/validation failures keep their original message and
 * nothing is retried twice.
 */

type StreamPart = { type: string } & Record<string, unknown>;

interface GenerateLike {
    content: unknown[];
    finishReason: unknown;
    usage: unknown;
    providerMetadata?: unknown;
    request?: { body?: unknown };
    response?: Record<string, unknown>;
    warnings: unknown[];
}

interface StreamLike {
    stream: ReadableStream<StreamPart>;
    request?: { body?: unknown };
    response?: { headers?: unknown };
}

/** True when a non-streaming request was answered with an SSE body. */
export function isEventStreamResponseError(error: unknown): boolean {
    if (!APICallError.isInstance(error)) return false;
    const contentType = Object.entries(error.responseHeaders ?? {}).find(([k]) => k.toLowerCase() === 'content-type')?.[1];
    if (typeof contentType === 'string' && contentType.toLowerCase().includes('text/event-stream')) return true;
    const body = typeof error.responseBody === 'string' ? error.responseBody.trimStart() : '';
    return body.startsWith('data:') || body.startsWith('event:') || body.startsWith(': ');
}

/**
 * Fold a provider stream into the shape `doGenerate` would have returned.
 * Text and reasoning parts are re-assembled from their start/delta/end
 * triplets; tool calls, files and sources are complete parts already.
 */
export async function collectStreamAsGenerateResult(streamResult: StreamLike): Promise<GenerateLike> {
    const content: Array<Record<string, unknown>> = [];
    const openParts = new Map<string, { type: 'text' | 'reasoning'; text: string; providerMetadata?: unknown }>();
    let finishReason: unknown;
    let usage: unknown;
    let providerMetadata: unknown;
    let warnings: unknown[] = [];
    const response: Record<string, unknown> = { headers: streamResult.response?.headers };

    const reader = streamResult.stream.getReader();
    for (;;) {
        const { done, value: part } = await reader.read();
        if (done) break;
        switch (part.type) {
            case 'stream-start':
                warnings = (part.warnings as unknown[]) ?? [];
                break;
            case 'text-start':
            case 'reasoning-start': {
                const entry = {
                    type: part.type === 'text-start' ? ('text' as const) : ('reasoning' as const),
                    text: '',
                    providerMetadata: part.providerMetadata,
                };
                openParts.set(part.id as string, entry);
                content.push(entry);
                break;
            }
            case 'text-delta':
            case 'reasoning-delta': {
                const entry = openParts.get(part.id as string);
                if (entry) {
                    entry.text += part.delta as string;
                    if (part.providerMetadata) entry.providerMetadata = part.providerMetadata;
                } else {
                    // Delta without a start (lenient providers): open one implicitly.
                    const created = {
                        type: part.type === 'text-delta' ? ('text' as const) : ('reasoning' as const),
                        text: part.delta as string,
                        providerMetadata: part.providerMetadata,
                    };
                    openParts.set(part.id as string, created);
                    content.push(created);
                }
                break;
            }
            case 'text-end':
            case 'reasoning-end': {
                const entry = openParts.get(part.id as string);
                if (entry && part.providerMetadata) entry.providerMetadata = part.providerMetadata;
                break;
            }
            case 'tool-input-start':
            case 'tool-input-delta':
            case 'tool-input-end':
            case 'raw':
                break;
            case 'response-metadata': {
                const { type: _type, ...meta } = part;
                Object.assign(response, meta);
                break;
            }
            case 'finish':
                finishReason = part.finishReason;
                usage = part.usage;
                if (part.providerMetadata) providerMetadata = part.providerMetadata;
                break;
            case 'error':
                throw part.error;
            default:
                // tool-call, tool-result, tool-approval-request, file, source, custom…
                content.push(part);
        }
    }

    // Strip the transient metadata slot so parts match the generate shape.
    for (const part of content) {
        if ((part.type === 'text' || part.type === 'reasoning') && part.providerMetadata === undefined) delete part.providerMetadata;
    }

    return {
        content,
        finishReason: finishReason ?? { unified: 'other', raw: undefined },
        usage: usage ?? {
            inputTokens: { total: undefined, noCache: undefined, cacheRead: undefined, cacheWrite: undefined },
            outputTokens: { total: undefined, text: undefined, reasoning: undefined },
            raw: undefined,
        },
        providerMetadata,
        request: streamResult.request,
        response,
        warnings,
    };
}

const warnedModels = new Set<string>();

function makeWrapGenerate(modelLabel: string) {
    return async ({ doGenerate, doStream }: { doGenerate: () => PromiseLike<unknown>; doStream: () => PromiseLike<unknown> }) => {
        try {
            return await doGenerate();
        } catch (error) {
            if (!isEventStreamResponseError(error)) throw error;
            if (!warnedModels.has(modelLabel)) {
                warnedModels.add(modelLabel);
                console.warn(`[AIModel] ${modelLabel} answered a non-streaming request with an event stream; replaying it as a streaming call`);
            }
            return collectStreamAsGenerateResult((await doStream()) as StreamLike);
        }
    };
}

/**
 * Wrap a language model so `generateText` survives proxies that stream
 * regardless of `stream: false`. Streaming calls are untouched.
 */
export function withStreamingFallback<T>(model: T): T {
    if (!model || typeof model !== 'object') return model;
    const { specificationVersion, provider, modelId } = model as { specificationVersion?: string; provider?: string; modelId?: string };
    const label = `${provider ?? 'provider'}/${modelId ?? 'model'}`;
    if (specificationVersion === 'v3') {
        const middleware: LanguageModelV3Middleware = {
            specificationVersion: 'v3',
            wrapGenerate: makeWrapGenerate(label) as unknown as NonNullable<LanguageModelV3Middleware['wrapGenerate']>,
        };
        return wrapLanguageModel({ model: model as unknown as LanguageModelV3 as never, middleware: middleware as never }) as unknown as T;
    }
    if (specificationVersion !== 'v4') return model;
    const middleware: LanguageModelV4Middleware = {
        specificationVersion: 'v4',
        wrapGenerate: makeWrapGenerate(label) as unknown as NonNullable<LanguageModelV4Middleware['wrapGenerate']>,
    };
    return wrapLanguageModel({ model: model as unknown as LanguageModelV4, middleware }) as unknown as T;
}
