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

function parseProviderError(value: unknown): { message?: string; type?: string; code?: string } {
    const root = asRecord(value);
    const error = asRecord(root?.error) ?? root;
    return {
        message: optionalString(error?.message),
        type: optionalString(error?.type),
        code: optionalString(error?.code),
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
