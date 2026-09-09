import type {
    LanguageModelV3CallOptions,
    LanguageModelV3Content,
    LanguageModelV3Middleware,
    LanguageModelV3StreamPart,
    LanguageModelV3ToolCall,
    LanguageModelV3ToolResult,
} from '@ai-sdk/provider';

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
            const content = result.content.map((part): LanguageModelV3Content => {
                if (part.type === 'tool-call') return normalizeToolCall(part, declared);
                if (part.type === 'tool-result') return normalizeToolResult(part, declared, persistImage);
                return part;
            });
            return { ...result, content };
        },

        wrapStream: async ({ doStream, params }) => {
            const declared = declaredToolNames(params);
            const { stream, ...rest } = await doStream();

            return {
                ...rest,
                stream: stream.pipeThrough(
                    new TransformStream<LanguageModelV3StreamPart, LanguageModelV3StreamPart>({
                        transform(chunk, controller) {
                            // Hot path: text/reasoning deltas fall straight through.
                            if (chunk.type === 'tool-call') {
                                controller.enqueue(normalizeToolCall(chunk, declared));
                                return;
                            }
                            if (chunk.type === 'tool-result') {
                                controller.enqueue(normalizeToolResult(chunk, declared, persistImage));
                                return;
                            }
                            controller.enqueue(chunk);
                        },
                    })
                ),
            };
        },
    };
}
