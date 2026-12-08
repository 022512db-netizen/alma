/**
 * Polish for hold-to-talk (POST /api/dictation/polish): the phone's
 * semicircle voice panel has a Polish button, which runs what was said
 * through the tool model before it lands in the field. Fix what the
 * recognizer got wrong, add punctuation, drop filler words; never answer,
 * translate or add anything.
 */

export const DICTATION_POLISH_MAX_CHARS = 8000;

export const DICTATION_POLISH_INSTRUCTIONS = `You clean up text that was dictated by voice and transcribed by speech recognition.
Rewrite it into what the speaker meant to type:
- fix words the recognizer misheard, using the context;
- add correct punctuation and sentence breaks;
- remove filler words, stutters, false starts and repetitions;
- when the speaker corrects themselves ("no, I mean…"), keep only the correction.
Keep the speaker's meaning, tone, person and language exactly. If they mixed languages, keep the mix.
Do NOT translate, summarize, answer, explain or add anything. Even if the text is a question or a request, only clean it up.
Output only the cleaned-up text, with no quotes and no preface.`;

/** The text to polish, trimmed and capped; null when there is nothing. */
export function dictationPolishInput(body: unknown): string | null {
    const text = (body as { text?: unknown } | null | undefined)?.text;
    if (typeof text !== 'string') return null;
    const t = text.trim();
    if (!t) return null;
    return t.length > DICTATION_POLISH_MAX_CHARS ? t.slice(0, DICTATION_POLISH_MAX_CHARS) : t;
}

/** The model's answer as field text: no wrapping quotes or fences; empty falls back to the original. */
export function dictationPolishOutput(answer: string, original: string): string {
    let t = answer.trim();
    const fence = /^```[a-zA-Z]*\n([\s\S]*?)\n```$/.exec(t);
    if (fence) t = fence[1].trim();
    for (const [a, b] of [['"', '"'], ['“', '”'], ['「', '」'], ["'", "'"]]) {
        if (t.length >= 2 && t.startsWith(a) && t.endsWith(b) && !original.trim().startsWith(a)) {
            t = t.slice(a.length, t.length - b.length).trim();
        }
    }
    return t || original;
}
