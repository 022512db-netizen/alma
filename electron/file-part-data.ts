/**
 * Unwrap a prompt file part's `data` into the raw shape these V3-era
 * converters were written against (`URL | string | Uint8Array`).
 *
 * AI SDK 7 hands V3 models the V4 prompt unchanged (asLanguageModelV4 is
 * only a Proxy), and V4 file parts carry TAGGED data:
 * `{ type: 'data', data }` / `{ type: 'url', url }` / `{ type: 'reference', ... }`.
 * Feeding the tagged object to `convertToBase64` yields an empty string, so
 * every Copilot image went out as `data:image/png;base64,` and was rejected
 * ("Expected a base64-encoded data URL ... got an invalid base64-encoded value").
 */
export function unwrapFilePartData(data: unknown): URL | string | Uint8Array {
    if (data instanceof URL || typeof data === 'string' || data instanceof Uint8Array) {
        return data;
    }
    if (data && typeof data === 'object' && 'type' in data) {
        const tagged = data as { type: string; data?: unknown; url?: unknown; reference?: unknown; id?: unknown };
        if (tagged.type === 'url' && tagged.url != null) {
            return tagged.url instanceof URL ? tagged.url : new URL(String(tagged.url));
        }
        if (tagged.type === 'data' || tagged.type === 'text') {
            return unwrapFilePartData(tagged.data);
        }
        if (tagged.type === 'reference') {
            const ref = tagged.reference ?? tagged.id;
            if (typeof ref === 'string') return ref;
            if (ref && typeof ref === 'object') {
                const rec = ref as Record<string, unknown>;
                const first = [rec.openai, rec.copilot, ...Object.values(rec)].find(v => typeof v === 'string');
                if (typeof first === 'string') return first;
            }
        }
    }
    if (data instanceof ArrayBuffer) return new Uint8Array(data);
    throw new Error(`Unsupported file part data shape: ${data === null ? 'null' : typeof data}`);
}

/**
 * Normalize a string payload to bare base64. A string may already be a full
 * data URL; re-prefixing it would produce `data:x;base64,data:x;base64,...`.
 */
export function toBareBase64(data: string | Uint8Array, convert: (d: string | Uint8Array) => string): string {
    if (typeof data === 'string' && data.startsWith('data:')) {
        const comma = data.indexOf(',');
        return comma >= 0 ? data.slice(comma + 1) : '';
    }
    return convert(data);
}
