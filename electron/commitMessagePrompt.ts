/**
 * The instructions for "generate commit message" (Changes panel ✨ button).
 * The description is written in the app's language (Settings → General →
 * Language); the Conventional Commits type/scope stay English keywords.
 */
const LANGUAGE_NAMES: Record<string, string> = {
    zh: 'Simplified Chinese',
    'zh-cn': 'Simplified Chinese',
    'zh-tw': 'Traditional Chinese',
    'zh-hk': 'Traditional Chinese',
    ja: 'Japanese',
    en: 'English',
};

/** The language a commit message is written in, from general.language; English when unset or unknown. */
export function commitMessageLanguageName(language: string | null | undefined): string {
    if (!language) return 'English';
    const code = language.toLowerCase();
    return LANGUAGE_NAMES[code] ?? LANGUAGE_NAMES[code.split('-')[0]] ?? 'English';
}

export function buildCommitMessageInstructions(language: string | null | undefined): string {
    const name = commitMessageLanguageName(language);
    const languageRule =
        name === 'English'
            ? '- Write the description in English'
            : `- Write the description in ${name}; keep the type and scope as the English keywords (e.g. "fix(auth): …" followed by ${name} text)`;
    return `You are a helpful assistant that generates concise git commit messages following the Conventional Commits specification.

Format: <type>(<optional scope>): <description>

Types: feat, fix, docs, style, refactor, perf, test, build, ci, chore, revert

Rules:
${languageRule}
- Use imperative mood ("add" not "added")
- Keep the first line under 72 characters
- Be specific but concise
- Do NOT include quotes around the message
- Do NOT include any explanation, just output the commit message directly
- If changes span multiple areas, focus on the most significant change`;
}
