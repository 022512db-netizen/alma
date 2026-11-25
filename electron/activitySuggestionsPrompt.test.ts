import { describe, expect, it } from 'vitest';
import { buildSuggestionsSystemPrompt, resolveSuggestionLanguage, suggestionLanguageName, suggestionsCacheKey } from './activitySuggestionsPrompt';

describe('activity suggestions language', () => {
    it('names the UI languages', () => {
        expect(suggestionLanguageName('zh')).toBe('Simplified Chinese');
        expect(suggestionLanguageName('zh-CN')).toBe('Simplified Chinese');
        expect(suggestionLanguageName('zh-TW')).toBe('Traditional Chinese');
        expect(suggestionLanguageName('zh_Hant_HK')).toBe('Traditional Chinese');
        expect(suggestionLanguageName('ja')).toBe('Japanese');
        expect(suggestionLanguageName('en-US')).toBe('English');
        expect(suggestionLanguageName('auto')).toBe('');
        expect(suggestionLanguageName(5)).toBe('');
    });

    it('takes the request language, then general.language', () => {
        const zh = JSON.stringify({ general: { language: 'zh' } });
        expect(resolveSuggestionLanguage('ja', zh)).toBe('Japanese');
        expect(resolveSuggestionLanguage(undefined, zh)).toBe('Simplified Chinese');
        expect(resolveSuggestionLanguage('', JSON.stringify({ git: { commitMessageLanguage: 'ja' } }))).toBe('');
        expect(resolveSuggestionLanguage(undefined, 'not json')).toBe('');
    });

    it('asks for the language instead of the activity one', () => {
        const zh = buildSuggestionsSystemPrompt('Simplified Chinese');
        expect(zh).toContain('Write every suggestion in Simplified Chinese');
        expect(zh).not.toContain('dominant language');
        expect(buildSuggestionsSystemPrompt('')).toContain('Match the dominant language of the activity content');
    });

    it('keys the cache by language', () => {
        expect(suggestionsCacheKey('p:m', '')).toBe('p:m');
        expect(suggestionsCacheKey('p:m', 'Japanese')).not.toBe(suggestionsCacheKey('p:m', 'English'));
    });
});
