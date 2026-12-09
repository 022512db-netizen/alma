/**
 * A speaking style derived from what is read aloud, for the read-aloud
 * models that take a style instruction (MiMo-V2.5-TTS, Qwen3-TTS-Instruct,
 * Qwen-Audio-3.1-TTS-Next). Off unless the provider's
 * speechProviders.<id>.ttsAutoInstructions is on; the small model is the
 * one the server's other clerks use (the tool model), registered at start.
 * A message read sentence by sentence asks once: the answer is kept per
 * text, and lookahead sentences share the call in flight.
 */

export type SpeechStyleSmallText = (system: string, prompt: string) => Promise<string | null>;

let registered: SpeechStyleSmallText | null = null;

/** Registers the small-model call (server start). */
export function initSpeechStyleClerk(fn: SpeechStyleSmallText | null): void {
    registered = fn;
}

export const SPEECH_STYLE_SYSTEM = `You direct a text-to-speech voice that will read the user's text aloud.
Write one short voice direction for it: the tone, emotion and pace that suit the text (e.g. "Warm and calm, unhurried, a gentle smile in the voice").
Write it in the same language as the text, at most 30 words. Answer with the direction only, no quotes, no preamble.`;

/** The text a style is asked for: its start is enough to hear its tone. */
const CONTEXT_CHARS = 2000;
const CACHE = 32;
const TIMEOUT_MS = 8000;
const cache = new Map<string, Promise<string | null>>();

/** Clears the kept styles (tests). */
export function resetSpeechStyleCache(): void {
    cache.clear();
}

/**
 * The style for reading context aloud, or null when there is no small model
 * or it gave none in time (the configured instruction is used instead).
 */
export function deriveSpeechStyle(context: string, smallText: SpeechStyleSmallText | null = registered, timeoutMs = TIMEOUT_MS): Promise<string | null> {
    const text = context.trim().slice(0, CONTEXT_CHARS);
    if (!text || !smallText) return Promise.resolve(null);
    const kept = cache.get(text);
    if (kept) {
        cache.delete(text);
        cache.set(text, kept);
        return kept;
    }
    const call = smallText(SPEECH_STYLE_SYSTEM, text)
        .then(out => cleanStyle(out))
        .catch(() => null);
    const timed = Promise.race([call, new Promise<null>(r => setTimeout(() => r(null), timeoutMs).unref?.())]);
    cache.set(text, timed);
    // A failure is not kept: the next read asks again.
    void timed.then(v => {
        if (v === null && cache.get(text) === timed) cache.delete(text);
    });
    while (cache.size > CACHE) cache.delete(cache.keys().next().value as string);
    return timed;
}

/** One line, no wrapping quotes, at most 200 characters. */
export function cleanStyle(out: string | null | undefined): string | null {
    if (typeof out !== 'string') return null;
    let s = out.trim().split(/\n+/)[0].trim();
    s = s.replace(/^["'“”「『]+|["'“”」』]+$/g, '').trim();
    if (!s) return null;
    return Array.from(s).slice(0, 200).join('');
}
