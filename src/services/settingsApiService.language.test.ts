import { describe, expect, it } from 'vitest';
import { systemDefaultLanguage } from '@/services/settingsApiService';

describe('systemDefaultLanguage — a fresh install opens in the system language', () => {
    it('takes Chinese and Japanese systems at their word', () => {
        expect(systemDefaultLanguage(['zh-CN', 'en-US'])).toBe('zh');
        expect(systemDefaultLanguage(['zh-Hant-TW'])).toBe('zh');
        expect(systemDefaultLanguage(['ja-JP'])).toBe('ja');
    });
    it('keeps the first language Alma has', () => {
        expect(systemDefaultLanguage(['en-US', 'zh-CN'])).toBe('en');
        expect(systemDefaultLanguage(['fr-FR', 'zh-CN'])).toBe('zh');
    });
    it('falls back to English', () => {
        expect(systemDefaultLanguage(['de-DE'])).toBe('en');
        expect(systemDefaultLanguage([])).toBe('en');
    });
});
