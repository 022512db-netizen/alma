import { describe, expect, it } from 'vitest';
import { detectScriptFamily, shouldOfferTranslation, targetLanguageName } from './language';

describe('script detection', () => {
    it('tells Chinese, Japanese and Latin apart', () => {
        expect(detectScriptFamily('这是一段中文文本。')).toBe('han');
        expect(detectScriptFamily('これは日本語の文章です。')).toBe('ja');
        expect(detectScriptFamily('Plain English sentence.')).toBe('latin');
        expect(detectScriptFamily('Привет, мир')).toBe('cyrillic');
        expect(detectScriptFamily('한국어 문장입니다')).toBe('ko');
    });

    it('gives up on numbers, symbols and single letters', () => {
        expect(detectScriptFamily('12345 --- !!!')).toBe('none');
        expect(detectScriptFamily('x')).toBe('none');
    });

    it('offers translation only across scripts', () => {
        expect(shouldOfferTranslation('这是一段中文文本。', 'zh-CN')).toBe(false);
        expect(shouldOfferTranslation('An English paragraph here.', 'zh-CN')).toBe(true);
        expect(shouldOfferTranslation('An English paragraph here.', 'en')).toBe(false);
        expect(shouldOfferTranslation('这是一段中文文本。', 'en')).toBe(true);
        expect(shouldOfferTranslation('これは日本語です', 'zh')).toBe(true);
        expect(shouldOfferTranslation('这是一段中文', 'ja')).toBe(true);
        // A Chinese sentence quoting an English identifier is still Chinese.
        expect(shouldOfferTranslation('运行 alma browser 命令即可', 'zh')).toBe(false);
        // …and an English sentence quoting a Chinese word is still English.
        expect(shouldOfferTranslation('Run the alma browser command to open 浏览器', 'zh')).toBe(true);
    });

    it('names the target from the UI language', () => {
        expect(targetLanguageName('zh-CN')).toBe('Simplified Chinese');
        expect(targetLanguageName('zh-TW')).toBe('Traditional Chinese');
        expect(targetLanguageName('ja')).toBe('Japanese');
        expect(targetLanguageName('en-US')).toBe('English');
        expect(targetLanguageName(undefined)).toBe('English');
    });
});
