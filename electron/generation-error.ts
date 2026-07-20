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
