export interface PublicGenerationError {
    message: string;
    statusCode?: number;
    type?: string;
    code?: string;
    retryable?: boolean;
    responseBody?: string;
}

type UnknownRecord = Record<string, unknown>;

function asRecord(value: unknown): UnknownRecord | undefined {
    return value !== null && typeof value === 'object' && !Array.isArray(value) ? (value as UnknownRecord) : undefined;
}

function optionalString(value: unknown): string | undefined {
    if (typeof value === 'string' && value.trim()) return value.trim();
    if (typeof value === 'number') return String(value);
    return undefined;
}

function redactSecrets(value: string): string {
    return value
        .replace(/(authorization\s*[:=]\s*["']?bearer\s+)[^\s,"'}]+/gi, '$1[REDACTED]')
        .replace(/(["']?(?:api[_-]?key|token|secret)["']?\s*[:=]\s*["'])[^"']+(["'])/gi, '$1[REDACTED]$2')
        .slice(0, 2000);
}

function parseProviderError(value: unknown, depth = 0): { message?: string; type?: string; code?: string } {
    const root = asRecord(value);
    const error = asRecord(root?.error) ?? root;
    const metadata = asRecord(error?.metadata);
    let nested: { message?: string; type?: string; code?: string } = {};
    if (depth < 2 && typeof metadata?.raw === 'string') {
        try {
            nested = parseProviderError(JSON.parse(metadata.raw), depth + 1);
        } catch {
            // Keep the outer provider fields when metadata.raw is not JSON.
        }
    }
    return {
        message: nested.message ?? optionalString(error?.message),
        type: nested.type ?? optionalString(error?.type),
        code: nested.code ?? optionalString(error?.code),
    };
}

function parseResponseBody(value: unknown): { raw?: string; message?: string; type?: string; code?: string } {
    if (typeof value !== 'string' || !value.trim()) return {};
    const raw = redactSecrets(value.trim());
    try {
        return { raw, ...parseProviderError(JSON.parse(value)) };
    } catch {
        return { raw };
    }
}

/**
 * Convert an arbitrary AI SDK/provider error into fields that are safe and
 * useful to expose in the renderer. Request bodies, headers, URLs and API keys
 * are deliberately excluded.
 */
export function toPublicGenerationError(error: unknown, fallback = 'Generation failed'): PublicGenerationError {
    const queue: unknown[] = [error];
    const seen = new Set<unknown>();
    let message: string | undefined;
    let providerMessage: string | undefined;
    let statusCode: number | undefined;
    let type: string | undefined;
    let code: string | undefined;
    let retryable: boolean | undefined;
    let responseBody: string | undefined;

    while (queue.length > 0 && seen.size < 12) {
        const current = queue.shift();
        if (current == null || seen.has(current)) continue;
        seen.add(current);

        if (typeof current === 'string') {
            message ??= optionalString(current);
            continue;
        }

        const record = asRecord(current);
        if (!record) continue;

        message ??= optionalString(record.message);
        if (statusCode === undefined && typeof record.statusCode === 'number') statusCode = record.statusCode;
        if (retryable === undefined && typeof record.isRetryable === 'boolean') retryable = record.isRetryable;

        const dataError = parseProviderError(record.data);
        providerMessage ??= dataError.message;
        type ??= dataError.type;
        code ??= dataError.code;

        const bodyError = parseResponseBody(record.responseBody);
        responseBody ??= bodyError.raw;
        providerMessage ??= bodyError.message;
        type ??= bodyError.type;
        code ??= bodyError.code;

        // SSE failures arrive as the error object itself instead of `data` or
        // `responseBody`. Read the root last so a parsed HTTP body wins when it
        // contains a more specific upstream diagnostic.
        const hasDirectProviderPayload = 'error' in record || 'type' in record || 'code' in record || 'metadata' in record;
        if (hasDirectProviderPayload) {
            const directError = parseProviderError(record);
            providerMessage ??= directError.message;
            type ??= directError.type;
            code ??= directError.code;
        }

        if (record.lastError) queue.push(record.lastError);
        if (record.originalError) queue.push(record.originalError);
        if (record.cause) queue.push(record.cause);
        if (Array.isArray(record.errors)) queue.push(...record.errors);
    }

    return {
        message: providerMessage ?? message ?? fallback,
        ...(statusCode !== undefined ? { statusCode } : {}),
        ...(type ? { type } : {}),
        ...(code ? { code } : {}),
        ...(retryable !== undefined ? { retryable } : {}),
        ...(responseBody ? { responseBody } : {}),
    };
}

/**
 * True when an error indicates the INPUT/context was too long — the only
 * failure compaction can fix.
 *
 * Matches ONLY against the error's own narrow fields (message, provider
 * responseBody/data, and the cause/lastError chain). It must NEVER see the
 * outgoing REQUEST body: the prompt itself routinely contains phrases like
 * "context window" or "token limit" (system prompt, tool docs), so matching
 * a formatter that embeds requestBodyValues classified EVERY provider error
 * as a token-limit error — e.g. Copilot's 400 model_not_supported — and sent
 * threads into a compact→retry→fail loop ("每周 cron 只 compact 不干活").
 */
export function isTokenLimitError(error: unknown): boolean {
    const parts: string[] = [];
    const collect = (value: unknown, depth: number): void => {
        if (value === null || value === undefined || depth > 4) return;
        if (typeof value === 'string') {
            parts.push(value);
            return;
        }
        if (value instanceof Error) {
            parts.push(value.message);
            const enriched = value as Error & {
                responseBody?: unknown;
                data?: unknown;
                cause?: unknown;
                lastError?: unknown;
                errors?: unknown[];
            };
            if (typeof enriched.responseBody === 'string') parts.push(enriched.responseBody);
            if (enriched.data !== undefined) {
                try {
                    parts.push(JSON.stringify(enriched.data));
                } catch {
                    /* unserializable data adds nothing */
                }
            }
            collect(enriched.cause, depth + 1);
            collect(enriched.lastError, depth + 1);
            if (Array.isArray(enriched.errors)) {
                for (const inner of enriched.errors) collect(inner, depth + 1);
            }
            return;
        }
        try {
            parts.push(JSON.stringify(value));
        } catch {
            parts.push(String(value));
        }
    };
    collect(error, 0);
    const errorString = parts.join('\n').toLowerCase();

    const tokenLimitPatterns = [
        'context length exceeded',
        'context_length_exceeded',
        'maximum context length',
        'max_context_length',
        'exceeds the context window',
        'context window',
        'token limit',
        'tokens exceed',
        'too many tokens',
        'input is too long',
        'input_too_long',
        'prompt is too long',
        'exceeds the model',
        'reduce the length',
        'reduce your prompt',
        'request too large',
        'request_too_large',
        'content_too_large',
    ];

    return tokenLimitPatterns.some(pattern => errorString.includes(pattern));
}

/**
 * Condense an HTTP error body for DISPLAY (alma-releases#62): upstreams that
 * reject a request (403 from a WAF, a proxy error page) often return a full
 * HTML document — dumping it raw into the chat error bubble buries the actual
 * status. HTML bodies collapse to "[HTML error page] <title> — first text";
 * very long non-HTML bodies are truncated. Classification (isTokenLimitError)
 * keeps reading the RAW body — this is presentation only.
 */
export function condenseErrorResponseBody(body: string, maxLen = 400): string {
    const trimmed = body.trim();
    const looksHtml = /^\s*(<!doctype\s+html|<html[\s>])/i.test(trimmed) || (/<html[\s>]/i.test(trimmed) && /<\/html>/i.test(trimmed));
    if (looksHtml) {
        const title = /<title[^>]*>([^<]*)<\/title>/i.exec(trimmed)?.[1]?.trim();
        const text = trimmed
            .replace(/<script[\s\S]*?<\/script>/gi, ' ')
            .replace(/<style[\s\S]*?<\/style>/gi, ' ')
            .replace(/<[^>]+>/g, ' ')
            .replace(/\s+/g, ' ')
            .trim();
        const excerpt = text.slice(0, maxLen);
        const parts = [`[HTML error page, ${trimmed.length} bytes]`];
        if (title) parts.push(title);
        if (excerpt && excerpt !== title) parts.push(excerpt);
        return parts.join(' — ');
    }
    if (trimmed.length > maxLen * 5) {
        return `${trimmed.slice(0, maxLen * 5)}… [truncated, ${trimmed.length} bytes total]`;
    }
    return trimmed;
}

/**
 * The error shown when the input is too large for the model and automatic
 * compaction could not bring it under the context window. The raw provider
 * error ("prompt is too long", "maximum context length is …") is accurate but
 * does not tell the user what to do, and a huge paste is the usual cause —
 * so lead with a plain explanation and keep the technical detail below it.
 */
export function describeContextOverflowError(
    technicalDetail: string,
    opts: { model?: string; rejectedTokens?: number | null; autoCompactEnabled?: boolean } = {}
): string {
    const modelName = opts.model ? (opts.model.includes(':') ? opts.model.slice(opts.model.indexOf(':') + 1) : opts.model) : '';
    const target = modelName ? `${modelName}'s context window` : "the model's context window";
    const size = typeof opts.rejectedTokens === 'number' && opts.rejectedTokens > 0 ? ` (about ${opts.rejectedTokens.toLocaleString('en-US')} tokens)` : '';
    const compaction = opts.autoCompactEnabled === false ? ' Automatic context compaction is turned off.' : ' Automatic compaction could not shrink it enough.';
    const lead =
        `Your message is too large for ${target}${size}.${compaction} ` +
        'Shorten or split the pasted content, start a new thread, or switch to a model with a larger context window.';
    const detail = technicalDetail.trim();
    return detail ? `${lead}\n\nDetails: ${detail}` : lead;
}
