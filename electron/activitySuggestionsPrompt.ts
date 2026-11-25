/**
 * The new-chat hero's suggested prompts (GET /api/activity-recorder/suggestions).
 *
 * They come out in the app's language: the client's UI language (`?lang=`),
 * else the stored `general.language`. Only when neither names a language
 * we know do they follow the activity log's language — which is mostly
 * English (window titles, file names, code), so a Chinese UI used to get
 * English suggestions (Discord: chasezhang.).
 */

/** The model-facing name of a UI language tag; '' when unknown. */
export function suggestionLanguageName(tag: unknown): string {
    if (typeof tag !== 'string') return '';
    const l = tag.trim().toLowerCase().replace(/_/g, '-');
    if (!l) return '';
    if (l === 'zh' || l.startsWith('zh-')) {
        return /^zh-(hant|tw|hk|mo)/.test(l) ? 'Traditional Chinese' : 'Simplified Chinese';
    }
    if (l === 'ja' || l.startsWith('ja-')) return 'Japanese';
    if (l === 'ko' || l.startsWith('ko-')) return 'Korean';
    if (l === 'en' || l.startsWith('en-')) return 'English';
    return '';
}

/** The language suggestions are written in: the request's, else the settings'. */
export function resolveSuggestionLanguage(requested: unknown, settingsJson: string | null | undefined): string {
    const fromRequest = suggestionLanguageName(requested);
    if (fromRequest) return fromRequest;
    if (!settingsJson) return '';
    try {
        return suggestionLanguageName((JSON.parse(settingsJson) as { general?: { language?: unknown } } | null)?.general?.language);
    } catch {
        return '';
    }
}

const MATCH_ACTIVITY_RULE = '- Match the dominant language of the activity content (e.g. if the activity is in Chinese, output Chinese suggestions).';

export function buildSuggestionsSystemPrompt(languageName: string): string {
    const languageRule = languageName
        ? `- Write every suggestion in ${languageName}, whatever language the activity log is in. Keep project names, file names, identifiers and code verbatim.`
        : MATCH_ACTIVITY_RULE;
    return `You generate short, actionable chat-prompt suggestions for a desktop AI assistant's new-chat screen.
Each suggestion is a single thing the user might want the assistant to do RIGHT NOW, inferred from their recent on-screen activity.

Rules:
- Output ONLY a JSON array of 4 to 5 strings. No prose, no markdown fence.
- Each string is the prompt the user would send — written from the user's first-person perspective, imperative voice ("Continue …", "Help me …", "Summarize …", "Draft …"). Do NOT describe the suggestion in third person.
- Keep each under ~60 characters. Concrete and specific — reference the actual project, file, PR, topic, or task from the activity log when possible.
${languageRule}
- Suggestions must be diverse: avoid 4 variations of the same task. Mix continuation, summarization, follow-up, and writing tasks where appropriate.
- Never invent a PR number, person, version, or URL that isn't in the activity log.
- If the activity is too sparse or ambiguous to ground a suggestion, return [].`;
}

/** The suggestions cache key: a language change regenerates them. */
export function suggestionsCacheKey(model: string, languageName: string): string {
    return languageName ? `${model}\n${languageName}` : model;
}
