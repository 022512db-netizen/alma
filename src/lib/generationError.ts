export interface GenerationErrorDetails {
    message?: string;
    statusCode?: number;
    type?: string;
    code?: string;
    retryable?: boolean;
    responseBody?: string;
}

export interface GenerationErrorData extends GenerationErrorDetails {
    threadId?: string;
    model?: string;
    providerId?: string;
    error?: string;
    details?: GenerationErrorDetails;
}

function extractResponseBodyError(responseBodyJson: string): GenerationErrorDetails | null {
    const fixedJson = responseBodyJson.replace(/\\([^"\\/bfnrtu])/g, '$1');

    try {
        const parsed = JSON.parse(fixedJson);
        const error = parsed?.error;
        if (error && typeof error === 'object') {
            return {
                message: typeof error.message === 'string' ? error.message : undefined,
                type: typeof error.type === 'string' ? error.type : undefined,
                code: typeof error.code === 'string' || typeof error.code === 'number' ? String(error.code) : undefined,
            };
        }
        if (typeof error === 'string') return { message: error };
        if (typeof parsed?.message === 'string') return { message: parsed.message };
    } catch {
        // Raw non-JSON response bodies are still exposed below.
    }
    return null;
}

/** A message that is itself a provider's error object, `{message, type, code}`
 * or the same under `error`. */
function unwrapJsonErrorMessage(message: string | undefined): GenerationErrorDetails | null {
    if (!message?.startsWith('{')) return null;
    try {
        let parsed = JSON.parse(message);
        if (parsed?.error && typeof parsed.error === 'object') parsed = parsed.error;
        const inner = typeof parsed?.message === 'string' ? parsed.message.trim() : '';
        if (!inner) return null;
        return {
            message: inner,
            type: typeof parsed.type === 'string' ? parsed.type : undefined,
            code: typeof parsed.code === 'string' || typeof parsed.code === 'number' ? String(parsed.code) : undefined,
        };
    } catch {
        return null;
    }
}

function sanitizeLegacyError(rawError: string, fallback: string): string {
    if (!rawError) return fallback;

    const responseBodyMatch = rawError.match(/responseBody:\s*'([^']+)'/) ?? rawError.match(/responseBody:\s*"([^"]+)"/);
    if (responseBodyMatch) {
        const extracted = extractResponseBodyError(responseBodyMatch[1].replace(/\\"/g, '"'));
        if (extracted?.message) return extracted.message;
    }

    const lines = rawError.split('\n');
    const sanitized: string[] = [];
    const seen = new Set<string>();

    for (const line of lines) {
        const compact = line.trim();
        if (/^(at\s|file:\/\/|node:|requestBody:|url:)/.test(compact)) break;
        if (!compact || seen.has(compact.toLowerCase())) continue;
        seen.add(compact.toLowerCase());
        sanitized.push(compact);
    }

    return sanitized.join('\n').trim() || fallback;
}

/**
 * Anthropic refuses a replayed thinking block whose context changed since it
 * was produced. The server drops such blocks and retries on its own
 * (electron/thinkingBinding.ts); if it still surfaces, say what happened in
 * words a user can act on instead of the provider's beta-header advice.
 */
const THINKING_BINDING_PATTERN = /invalid signature in thinking block|bound to a different conversation/i;
export const THINKING_BINDING_DISPLAY_MESSAGE =
    "The model's earlier reasoning no longer matches this conversation (the context was compacted or the system prompt changed). Press Retry to continue without it.";

function mentionsThinkingBinding(data: GenerationErrorData | string): boolean {
    if (typeof data === 'string') return THINKING_BINDING_PATTERN.test(data);
    const details = data.details ?? data;
    return [data.error, details.message, details.responseBody, data.message, data.responseBody].some(
        text => typeof text === 'string' && THINKING_BINDING_PATTERN.test(text)
    );
}

export function formatGenerationErrorForDisplay(data: GenerationErrorData | string | null | undefined, fallback: string): string {
    if (!data) return fallback;
    if (mentionsThinkingBinding(data)) return THINKING_BINDING_DISPLAY_MESSAGE;
    if (typeof data === 'string') return sanitizeLegacyError(data, fallback);

    let details = data.details ?? data;
    // A provider's error object handed over as the message (Discord: Zikki):
    // its words as the message, its type and code on the meta line.
    const unwrapped = unwrapJsonErrorMessage(details.message?.trim());
    if (unwrapped) {
        details = { ...details, message: unwrapped.message, type: details.type || unwrapped.type, code: details.code || unwrapped.code };
    }
    const message = details.message?.trim() || sanitizeLegacyError(data.error ?? '', fallback);
    const provider = data.providerId?.trim();
    const model = data.model?.includes(':') ? data.model.slice(data.model.indexOf(':') + 1) : data.model?.trim();
    const metadata = [
        provider ? `Provider ${provider}` : undefined,
        model ? `Model ${model}` : undefined,
        details.statusCode !== undefined ? `HTTP ${details.statusCode}` : undefined,
        details.type,
        details.code,
    ]
        .filter(Boolean)
        .join(' · ');

    const lines = [message];
    if (metadata && !message.includes(metadata)) lines.push(metadata);

    if (data.details && details.statusCode === undefined && !details.type && !details.code) {
        lines.push('The upstream stream did not provide an HTTP status, error type, or error code.');
    }

    if (details.responseBody) {
        const parsed = extractResponseBodyError(details.responseBody);
        const responseText = parsed?.message ?? details.responseBody.trim();
        if (responseText && responseText !== message && !message.includes(responseText)) lines.push(responseText);
    }

    return lines.join('\n');
}
