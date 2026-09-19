import { describe, expect, it } from 'vitest';
import { documentLangFor } from './i18n';

describe('documentLangFor', () => {
    it('names the region for Chinese so Han glyphs resolve to one face', () => {
        expect(documentLangFor('zh')).toBe('zh-CN');
        expect(documentLangFor('zh-CN')).toBe('zh-CN');
        expect(documentLangFor('zh-Hans-CN')).toBe('zh-CN');
        expect(documentLangFor('zh-TW')).toBe('zh-TW');
        expect(documentLangFor('zh-Hant')).toBe('zh-TW');
    });

    it('keeps other languages as they are and falls back to English', () => {
        expect(documentLangFor('ja')).toBe('ja');
        expect(documentLangFor('ja-JP')).toBe('ja');
        expect(documentLangFor('en')).toBe('en');
        expect(documentLangFor('en-US')).toBe('en-US');
        expect(documentLangFor(undefined)).toBe('en');
        expect(documentLangFor('')).toBe('en');
    });
});
