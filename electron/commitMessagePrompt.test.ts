import { describe, expect, it } from 'vitest';
import {
    buildCommitMessageInstructions,
    commitMessageLanguageFromSettingsJson,
    commitMessageLanguageName,
    poweredByAlmaFromSettingsJson,
    withPoweredBy,
} from './commitMessagePrompt';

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

    it('adds the Powered-by trailer only while git.poweredByAlma is true, once (Discord: 周一凡)', () => {
        expect(poweredByAlmaFromSettingsJson(JSON.stringify({ git: { poweredByAlma: true } }))).toBe(true);
        expect(poweredByAlmaFromSettingsJson(JSON.stringify({ git: { poweredByAlma: 'true' } }))).toBe(false);
        expect(poweredByAlmaFromSettingsJson(JSON.stringify({ git: {} }))).toBe(false);
        expect(poweredByAlmaFromSettingsJson('not json')).toBe(false);
        const once = withPoweredBy('fix: x', true);
        expect(once).toBe('fix: x\n\nPowered-by: Alma <https://alma.now>');
        expect(withPoweredBy(once, true)).toBe(once);
        expect(withPoweredBy('fix: x', false)).toBe('fix: x');
    });
});
