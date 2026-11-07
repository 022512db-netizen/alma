import type {
    LanguageModelV3CallOptions,
    LanguageModelV3Content,
    LanguageModelV3Middleware,
    LanguageModelV3StreamPart,
    LanguageModelV3ToolCall,
    LanguageModelV3ToolResult,
} from '@ai-sdk/provider';
import { wrapLanguageModel } from 'ai';

/**
 * Hosted (provider-executed) tool normalization.
 *
 * Backends that speak the OpenAI Responses API can run tools on their own side
 * — `image_generation_call`, `web_search_call`, `code_interpreter_call`, … The
 * provider adapter turns each into a `tool-call` + `tool-result` pair named
 * after the hosted tool (`image_generation`). Alma never declares those tools
 * in its own tool set (the upstream enables them server-side), so the AI SDK's
 * tool-call parser threw
 *
 *     AI_NoSuchToolError: Model tried to call unavailable tool 'image_generation'
 *
 * and failed the turn — while the *result* chunk, which the SDK does not
 * validate against the tool set, still landed in the message as a multi-MB
 * base64 blob that the UI could only render as "⚠ Large output".
 *
 * This middleware fixes both halves at the one choke point every provider
 * flows through:
 *
 *  1. an undeclared provider-executed tool call is marked `dynamic`, the SDK's
 *     own escape hatch for runtime-defined hosted tools (see
 *     `parseProviderExecutedDynamicToolCall` in `ai`). No error, and the call
 *     renders as a normal `dynamic-tool` part.
 *  2. a hosted image result's base64 payload is written to the gallery cache
 *     and replaced by its URL, so the picture renders inline and neither
 *     SQLite nor the WebSocket broadcast ever carries megabytes (see
 *     postmortem/196).
 */

/** Writes decoded image bytes to the gallery cache; returns the URL Alma serves them from. */
export type HostedImagePersist = (base64: string, mediaType: string) => string | undefined;

/** Base64 prefixes of the image formats hosted image tools return. */
const BASE64_IMAGE_MAGIC: ReadonlyArray<readonly [string, string]> = [
    ['iVBORw0KGgo', 'image/png'],
    ['/9j/', 'image/jpeg'],
    ['R0lGODdh', 'image/gif'],
    ['R0lGODlh', 'image/gif'],
    ['UklGR', 'image/webp'],
];

/** Fields hosted image tools carry their base64 payload in. */
const IMAGE_RESULT_KEYS = ['result', 'b64_json', 'image_base64', 'image', 'data'] as const;

/** Below this a "base64 image" is far more likely to be an id or a short string. */
const MIN_IMAGE_BASE64_LENGTH = 512;

/**
 * Identify the image format from the payload's own header. Sniffing (rather
 * than trusting the tool name) is what keeps this from mangling a non-image
 * hosted tool that happens to use one of the same field names.
 */
export function sniffBase64ImageMediaType(base64: string): string | undefined {
    if (base64.length < MIN_IMAGE_BASE64_LENGTH) return undefined;
    for (const [prefix, mediaType] of BASE64_IMAGE_MAGIC) {
        if (base64.startsWith(prefix)) return mediaType;
    }
    return undefined;
}

/**
 * Replace a hosted tool result's inline base64 image with a gallery-cache URL.
 * Returns undefined when the result carries no image (leave it untouched).
 */
export function rewriteHostedImageResult(result: unknown, persistImage: HostedImagePersist): Record<string, unknown> | undefined {
    if (!result || typeof result !== 'object' || Array.isArray(result)) return undefined;
    const record = result as Record<string, unknown>;

    for (const key of IMAGE_RESULT_KEYS) {
        const value = record[key];
        if (typeof value !== 'string') continue;
        // Data URLs arrive from some gateways; persist the payload either way.
        const base64 = value.startsWith('data:') ? value.slice(value.indexOf(',') + 1) : value;
        const mediaType = sniffBase64ImageMediaType(base64);
        if (!mediaType) continue;

        const url = persistImage(base64, mediaType);
        if (!url) return undefined;

        const rest = { ...record };
        delete rest[key];
        return {
            ...rest,
            image_url: url,
            mime_type: mediaType,
            // Byte count of the decoded image, for the tool card's metadata row.
            bytes: Math.floor((base64.length * 3) / 4),
        };
    }

    return undefined;
}

/** Tool names Alma itself passed to the provider on this call. */
function declaredToolNames(params: LanguageModelV3CallOptions): Set<string> {
    const names = new Set<string>();
    for (const tool of params.tools ?? []) {
        if (typeof (tool as { name?: unknown }).name === 'string') names.add((tool as { name: string }).name);
    }
    return names;
}

/**
 * Tools xAI's Grok runs on its own side (the Agent Tools API behind
 * `x_search` / `web_search` / `code_execution`). Only xAI uses these names, so
 * matching on the name alone cannot steal a call a model meant for one of
 * Alma's own tools (a generic `web_search` is left to toolCallRepair, which
 * maps it onto Alma's WebSearch).
 */
const XAI_SERVER_TOOL_NAMES = new Set([
    'x_search',
    'x_keyword_search',
    'x_semantic_search',
    'x_user_search',
    'x_thread_fetch',
    'view_x_video',
    'browse_page',
    'web_search_with_snippets',
    'code_execution',
]);

/**
 * True when the call's input is a JSON *string* literal — the shape the
 * Responses adapter gives a `custom_tool_call` (`JSON.stringify(item.input)`).
 * Alma declares function tools only, never freeform custom tools, so an
 * undeclared custom call can only be one the backend ran itself.
 */
function isFreeformInput(input: string): boolean {
    const text = input.trim();
    if (!text.startsWith('"')) return false;
    try {
        return typeof JSON.parse(text) === 'string';
    } catch {
        return false;
    }
}

/**
 * Grok's server-side tool calls (x_search's `x_keyword_search`, …) reach
 * Alma through a Responses passthrough (magpie) as `custom_tool_call` items
 * with no `providerExecuted` flag: the adapter only knows OpenAI's own hosted
 * item types. The SDK then treats them as calls for Alma to run, finds no
 * such local tool and answers "Model tried to call unavailable tool
 * 'x_keyword_search'" — while finishReason 'tool-calls' plus the unanswered
 * call make Alma auto-continue a turn the model had already answered.
 */
function isUnflaggedServerToolCall(part: LanguageModelV3ToolCall, declared: Set<string>): boolean {
    if (part.providerExecuted === true || declared.has(part.toolName)) return false;
    return XAI_SERVER_TOOL_NAMES.has(part.toolName) || isFreeformInput(part.input);
}

/** A custom call's input arrives as JSON inside a JSON string; unwrap it for the tool card. */
function unwrapFreeformInput(input: string): string {
    if (!isFreeformInput(input)) return input;
    const inner = JSON.parse(input.trim()) as string;
    try {
        const parsed = JSON.parse(inner);
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) return inner;
    } catch {
        // free text — wrapped below
    }
    return JSON.stringify({ input: inner });
}

function asServerToolCall(part: LanguageModelV3ToolCall): LanguageModelV3ToolCall {
    return { ...part, input: unwrapFreeformInput(part.input), providerExecuted: true, dynamic: true };
}

/**
 * The backend sends no result item for these calls (the results went into
 * the model's own context), so Alma closes the card itself: a call with no
 * result looks unfinished, and the turn would be auto-continued.
 */
function serverToolResult(call: LanguageModelV3ToolCall): LanguageModelV3ToolResult {
    return { type: 'tool-result', toolCallId: call.toolCallId, toolName: call.toolName, result: { status: 'completed' }, dynamic: true };
}

/** 'tool-calls' → 'stop' once every call of the step turned out to be server-side. */
function settledFinishReason<T>(finishReason: T): T {
    if (finishReason === ('tool-calls' as unknown as T)) return 'stop' as unknown as T;
    if (finishReason && typeof finishReason === 'object' && (finishReason as { unified?: unknown }).unified === 'tool-calls') {
        return { ...(finishReason as object), unified: 'stop' } as T;
    }
    return finishReason;
}

/** True when the SDK would reject this hosted call as an unavailable tool. */
function needsDynamicPassthrough(part: LanguageModelV3ToolCall, declared: Set<string>): boolean {
    return part.providerExecuted === true && part.dynamic !== true && !declared.has(part.toolName);
}

function normalizeToolCall(part: LanguageModelV3ToolCall, declared: Set<string>): LanguageModelV3ToolCall {
    return needsDynamicPassthrough(part, declared) ? { ...part, dynamic: true } : part;
}

function normalizeToolResult(part: LanguageModelV3ToolResult, declared: Set<string>, persistImage: HostedImagePersist): LanguageModelV3ToolResult {
    let next = part;
    // A `tool-result` the *provider* emits is provider-executed by definition
    // (the SDK stamps `providerExecuted: true` on it) and carries no flag of its
    // own — so an undeclared tool name is the whole test here.
    if (part.dynamic !== true && !declared.has(part.toolName)) next = { ...next, dynamic: true };
    if (!part.isError) {
        const rewritten = rewriteHostedImageResult(part.result, persistImage);
        if (rewritten) next = { ...next, result: rewritten as LanguageModelV3ToolResult['result'] };
    }
    return next;
}

/**
 * Create the middleware. `persistImage` is injected so this module stays free
 * of Electron/server state (and is unit-testable).
 */
export function createHostedProviderToolMiddleware(persistImage: HostedImagePersist): LanguageModelV3Middleware {
    return {
        specificationVersion: 'v3',

        wrapGenerate: async ({ doGenerate, params }) => {
            const result = await doGenerate();
            const declared = declaredToolNames(params);
            const serverCalls: LanguageModelV3ToolCall[] = [];
            let clientCalls = 0;
            const content = result.content.map((part): LanguageModelV3Content => {
                if (part.type === 'tool-call') {
                    if (isUnflaggedServerToolCall(part, declared)) {
                        const call = asServerToolCall(part);
                        serverCalls.push(call);
                        return call;
                    }
                    const call = normalizeToolCall(part, declared);
                    if (call.providerExecuted !== true) clientCalls++;
                    return call;
                }
                if (part.type === 'tool-result') return normalizeToolResult(part, declared, persistImage);
                return part;
            });
            if (serverCalls.length === 0) return { ...result, content };
            const answered = new Set(content.flatMap(p => (p.type === 'tool-result' ? [p.toolCallId] : [])));
            for (const call of serverCalls) if (!answered.has(call.toolCallId)) content.push(serverToolResult(call));
            return { ...result, content, finishReason: clientCalls === 0 ? settledFinishReason(result.finishReason) : result.finishReason };
        },

        wrapStream: async ({ doStream, params }) => {
            const declared = declaredToolNames(params);
            const { stream, ...rest } = await doStream();

            // Input chunks of an undeclared tool are held until its tool-call
            // says whether the backend ran it: a server-side call's input must
            // be flagged too, or the UI opens a static tool part that the
            // dynamic call never fills.
            const held = new Map<string, LanguageModelV3StreamPart[]>();
            // Server-side calls still without a result (closed at finish).
            const unanswered = new Map<string, LanguageModelV3ToolCall>();
            let serverCalls = 0;
            let clientCalls = 0;

            type Controller = TransformStreamDefaultController<LanguageModelV3StreamPart>;
            const release = (controller: Controller, id: string, serverSide: boolean) => {
                const chunks = held.get(id);
                if (!chunks) return;
                held.delete(id);
                for (const chunk of chunks) {
                    controller.enqueue(serverSide && chunk.type === 'tool-input-start' ? { ...chunk, providerExecuted: true, dynamic: true } : chunk);
                }
            };
            const settle = (controller: Controller) => {
                for (const id of [...held.keys()]) release(controller, id, false);
                for (const call of unanswered.values()) controller.enqueue(serverToolResult(call));
                unanswered.clear();
            };

            return {
                ...rest,
                stream: stream.pipeThrough(
                    new TransformStream<LanguageModelV3StreamPart, LanguageModelV3StreamPart>({
                        transform(chunk, controller) {
                            // Hot path: text/reasoning deltas fall straight through.
                            switch (chunk.type) {
                                case 'tool-input-start':
                                    if (chunk.providerExecuted !== true && !declared.has(chunk.toolName)) {
                                        held.set(chunk.id, [chunk]);
                                        return;
                                    }
                                    break;
                                case 'tool-input-delta':
                                case 'tool-input-end': {
                                    const chunks = held.get(chunk.id);
                                    if (chunks) {
                                        chunks.push(chunk);
                                        return;
                                    }
                                    break;
                                }
                                case 'tool-call': {
                                    if (isUnflaggedServerToolCall(chunk, declared)) {
                                        release(controller, chunk.toolCallId, true);
                                        const call = asServerToolCall(chunk);
                                        unanswered.set(call.toolCallId, call);
                                        serverCalls++;
                                        controller.enqueue(call);
                                        return;
                                    }
                                    release(controller, chunk.toolCallId, false);
                                    const call = normalizeToolCall(chunk, declared);
                                    if (call.providerExecuted !== true) clientCalls++;
                                    controller.enqueue(call);
                                    return;
                                }
                                case 'tool-result':
                                    unanswered.delete(chunk.toolCallId);
                                    controller.enqueue(normalizeToolResult(chunk, declared, persistImage));
                                    return;
                                case 'finish':
                                    settle(controller);
                                    controller.enqueue(
                                        serverCalls > 0 && clientCalls === 0 ? { ...chunk, finishReason: settledFinishReason(chunk.finishReason) } : chunk
                                    );
                                    return;
                            }
                            controller.enqueue(chunk);
                        },
                        flush(controller) {
                            settle(controller);
                        },
                    })
                ),
            };
        },
    };
}

/**
 * Wrap a model with the hosted-tool middleware. Accepts v3 and v4 — under AI
 * SDK 7 every model is v4 by the time it gets here (`@ai-sdk/openai` 4 builds
 * v4 models, and `withUniversalMultimodalInput` wraps v3 ones into v4), so a
 * v3-only gate silently skipped the middleware for every model.
 */
export function withHostedProviderTools<T>(model: T, middleware: LanguageModelV3Middleware): T {
    const version = (model as { specificationVersion?: string } | null | undefined)?.specificationVersion;
    if (version !== 'v3' && version !== 'v4') return model;
    return wrapLanguageModel({ model: model as never, middleware: middleware as never }) as unknown as T;
}
