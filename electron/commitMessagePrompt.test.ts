import { describe, expect, it } from 'vitest';
import { buildCommitMessageInstructions, commitMessageLanguageName } from './commitMessagePrompt';

describe('commit message language', () => {
    it('follows the app language', () => {
        expect(commitMessageLanguageName('zh')).toBe('Simplified Chinese');
        expect(commitMessageLanguageName('ja')).toBe('Japanese');
        expect(commitMessageLanguageName('zh-TW')).toBe('Traditional Chinese');
        expect(commitMessageLanguageName('en-US')).toBe('English');
    });

    it('falls back to English', () => {
        expect(commitMessageLanguageName(undefined)).toBe('English');
        expect(commitMessageLanguageName('auto')).toBe('English');
    });

    it('asks for the description in that language, type/scope in English', () => {
        const zh = buildCommitMessageInstructions('zh');
        expect(zh).toContain('Write the description in Simplified Chinese');
        expect(zh).toContain('keep the type and scope as the English keywords');
        expect(buildCommitMessageInstructions('en')).toContain('Write the description in English');
    });
});
