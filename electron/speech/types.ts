/**
 * Shared shapes of the cloud speech providers (electron/speech/*): one
 * request in, one answer out, over a fetch the caller passes (the proxy-aware
 * networkFetch in the app, a mock in the tests).
 */

export type FetchFn = (url: string, init: RequestInit) => Promise<Response>;

/** One transcription: the audio as it came (ogg/opus, wav, mp3…). */
export interface SttRequest {
    audio: Buffer;
    mimeType: string;
    fileName: string;
    /** An ISO 639-1 code, or undefined to let the provider detect it. */
    language?: string;
}

export interface SttResult {
    text: string;
    /** The spoken language as an ISO 639-1 code, when the provider says. */
    language: string | null;
}

export class SpeechProviderError extends Error {
    constructor(
        readonly provider: string,
        readonly status: number,
        message: string
    ) {
        super(`${provider}: ${message}`);
        this.name = 'SpeechProviderError';
    }
}

/** A failed response as an error: its status and the start of its body. */
export async function responseError(provider: string, res: Response): Promise<SpeechProviderError> {
    let body = '';
    try {
        body = (await res.text()).trim();
    } catch {
        // no body
    }
    if (body.length > 300) body = body.slice(0, 300) + '…';
    return new SpeechProviderError(provider, res.status, `HTTP ${res.status}${body ? ` ${body}` : ''}`);
}

/** The primary subtag of a language tag, lower-cased: 'zh-CN' → 'zh'. */
export function primaryLanguage(tag: unknown): string | null {
    if (typeof tag !== 'string' || tag.trim() === '') return null;
    return tag.trim().split(/[-_]/)[0].toLowerCase();
}
