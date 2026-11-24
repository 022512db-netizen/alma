import type { LanguageModelV3, LanguageModelV3Middleware, LanguageModelV3Usage, LanguageModelV4, LanguageModelV4Middleware } from '@ai-sdk/provider';
import { wrapLanguageModel } from 'ai';
import { databaseService } from './database-sqlite';
import { currentLlmSession, withSessionHeader } from './llm-session';

/**
 * Token usage for calls that have no chat message of their own.
 *
 * The usage page used to be built solely from `usage_records`, which is keyed
 * by assistant message. Everything the app spends on the *tool model* (titles,
 * summaries, tool search, memory, suggestions…) and on subagents running a
 * different model never produced a message row and so never showed up —
 * a user running GLM as tool model and Grok for a planner subagent saw
 * neither brand on the page. This middleware taps the provider result and
 * writes an `aux_usage_records` row per call; the stats readers fold those in.
 */

export type UsagePurpose = 'tool' | 'subagent' | 'vision' | 'channel';

export interface UsageTrackingOptions {
    purpose: UsagePurpose;
    /** `providerId:modelId` as shown on the usage page. */
    modelString: string;
    threadId?: string | null;
}

export interface FlatUsage {
    inputTokens: number;
    outputTokens: number;
    cachedInputTokens: number;
    cacheWriteInputTokens: number;
    reasoningTokens: number;
    totalTokens: number;
}

/** Flatten the provider-spec usage shape (same in v3 and v4) into the columns we store. */
export function flattenProviderUsage(usage: LanguageModelV3Usage | undefined | null): FlatUsage | null {
    if (!usage || typeof usage !== 'object') return null;
    const inputTokens = usage.inputTokens?.total ?? 0;
    const outputTokens = usage.outputTokens?.total ?? 0;
    if (!inputTokens && !outputTokens) return null;
    return {
        inputTokens,
        outputTokens,
        cachedInputTokens: usage.inputTokens?.cacheRead ?? 0,
        cacheWriteInputTokens: usage.inputTokens?.cacheWrite ?? 0,
        reasoningTokens: usage.outputTokens?.reasoning ?? 0,
        totalTokens: inputTokens + outputTokens,
    };
}

export function recordAuxUsage(options: UsageTrackingOptions, usage: FlatUsage | null, timestamp: string = new Date().toISOString()): void {
    if (!usage) return;
    try {
        databaseService.saveAuxUsageRecord({
            purpose: options.purpose,
            model: options.modelString,
            threadId: options.threadId ?? null,
            usage,
            timestamp,
        });
    } catch (err) {
        console.error('[UsageTracking] Failed to save aux usage record:', err);
    }
}

type GenerateLike = { usage?: LanguageModelV3Usage };
type StreamPart = { type: string; usage?: LanguageModelV3Usage };
type StreamLike = { stream: ReadableStream<StreamPart> };

function makeWrapGenerate(options: UsageTrackingOptions) {
    return async ({ doGenerate }: { doGenerate: () => PromiseLike<GenerateLike> }) => {
        const result = await doGenerate();
        recordAuxUsage(options, flattenProviderUsage(result.usage));
        return result;
    };
}

function makeWrapStream(options: UsageTrackingOptions) {
    return async ({ doStream }: { doStream: () => PromiseLike<StreamLike> }) => {
        const result = await doStream();
        const stream = result.stream.pipeThrough(
            new TransformStream<StreamPart, StreamPart>({
                transform(part, controller) {
                    if (part.type === 'finish') {
                        recordAuxUsage(options, flattenProviderUsage(part.usage));
                    }
                    controller.enqueue(part);
                },
            })
        );
        return { ...result, stream };
    };
}

/**
 * The call's headers with the chat it belongs to as x-session-id: the
 * caller's threadId, else the turn's (llm-session).
 */
function makeTransformParams(options: UsageTrackingOptions) {
    return async ({ params }: { params: { headers?: Record<string, string | undefined> } }) => {
        const session = options.threadId || currentLlmSession();
        const headers = withSessionHeader(params.headers, session);
        return headers === params.headers ? params : { ...params, headers };
    };
}

/** Wrap a model so every call it serves lands in `aux_usage_records`. */
export function withUsageTracking<T>(model: T, options: UsageTrackingOptions): T {
    if (!model || typeof model !== 'object') return model;
    const { specificationVersion } = model as { specificationVersion?: string };
    if (specificationVersion === 'v3') {
        const middleware: LanguageModelV3Middleware = {
            specificationVersion: 'v3',
            transformParams: makeTransformParams(options) as unknown as NonNullable<LanguageModelV3Middleware['transformParams']>,
            wrapGenerate: makeWrapGenerate(options) as unknown as NonNullable<LanguageModelV3Middleware['wrapGenerate']>,
            wrapStream: makeWrapStream(options) as unknown as NonNullable<LanguageModelV3Middleware['wrapStream']>,
        };
        return wrapLanguageModel({ model: model as unknown as LanguageModelV3 as never, middleware: middleware as never }) as unknown as T;
    }
    if (specificationVersion !== 'v4') return model;
    const middleware: LanguageModelV4Middleware = {
        specificationVersion: 'v4',
        transformParams: makeTransformParams(options) as unknown as NonNullable<LanguageModelV4Middleware['transformParams']>,
        wrapGenerate: makeWrapGenerate(options) as unknown as NonNullable<LanguageModelV4Middleware['wrapGenerate']>,
        wrapStream: makeWrapStream(options) as unknown as NonNullable<LanguageModelV4Middleware['wrapStream']>,
    };
    return wrapLanguageModel({ model: model as unknown as LanguageModelV4, middleware }) as unknown as T;
}

/**
 * A model whose every call names the current llm-session's chat as
 * x-session-id (no usage row): for models handed out without usage tracking
 * (main chat, subagents, direct getAIModel callers), so a side call made
 * inside a turn's session is never anonymous to a session-grouping gateway.
 */
export function withLlmSession<T>(model: T): T {
    if (!model || typeof model !== 'object') return model;
    const { specificationVersion } = model as { specificationVersion?: string };
    if (specificationVersion !== 'v3' && specificationVersion !== 'v4') return model;
    const transformParams = makeTransformParams({} as UsageTrackingOptions);
    const middleware = { specificationVersion, transformParams } as never;
    return wrapLanguageModel({ model: model as never, middleware }) as unknown as T;
}
