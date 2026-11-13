import { describe, expect, it } from 'vitest';
import { buildCommitMessageInstructions, commitMessageLanguageFromSettingsJson, commitMessageLanguageName } from './commitMessagePrompt';

describe('commit message language', () => {
    it('is its own setting, not the app language', () => {
        expect(commitMessageLanguageFromSettingsJson(JSON.stringify({ general: { language: 'zh' } }))).toBeUndefined();
        expect(commitMessageLanguageFromSettingsJson(JSON.stringify({ general: { language: 'en' }, git: { commitMessageLanguage: 'ja' } }))).toBe('ja');
        expect(commitMessageLanguageFromSettingsJson('not json')).toBeUndefined();
    });

    it('names the chosen language, English otherwise', () => {
        expect(commitMessageLanguageName('zh')).toBe('Simplified Chinese');
        expect(commitMessageLanguageName('zh-TW')).toBe('Traditional Chinese');
        expect(commitMessageLanguageName('ko')).toBe('Korean');
        expect(commitMessageLanguageName(undefined)).toBe('English');
        expect(commitMessageLanguageName('xx')).toBe('English');
    });

    it('asks for the description in that language, type/scope in English', () => {
        const zh = buildCommitMessageInstructions('zh');
        expect(zh).toContain('Write the description in Simplified Chinese');
        expect(zh).toContain('keep the type and scope as the English keywords');
        expect(buildCommitMessageInstructions(undefined)).toContain('Write the description in English');
    });
});
