import { describe, expect, it } from 'vitest';
import { titleLanguage, titleLanguageHint } from './title-language';

describe('titleLanguage', () => {
    it('reads the language from the script of the user messages', () => {
        expect(titleLanguage(['帮我看看这个函数为什么返回空数组'])).toBe('Chinese');
        expect(titleLanguage(['這個函數為什麼回傳空陣列'])).toBe('Chinese');
        expect(titleLanguage(['この関数が空の配列を返す理由を教えて'])).toBe('Japanese');
        expect(titleLanguage(['カレーのレシピ'])).toBe('Japanese');
        expect(titleLanguage(['이 함수가 빈 배열을 반환하는 이유'])).toBe('Korean');
    });
    it('counts Chinese with code, English words and a stray kana as Chinese', () => {
        expect(titleLanguage(['用 React 写一个 useDebounce hook，参数是 delay', '再加上 TypeScript 类型'])).toBe('Chinese');
        expect(titleLanguage(['这个日文词「の」是什么意思，在句子里怎么用，举几个例子说明一下'])).toBe('Chinese');
    });
    it('says nothing for Latin text or too few CJK characters', () => {
        expect(titleLanguage(['fix the sidebar flicker'])).toBe('');
        expect(titleLanguage(['what does 猫 mean'])).toBe('');
        expect(titleLanguage([])).toBe('');
    });
    it('hints only when it knows', () => {
        expect(titleLanguageHint(['你好，今天天气怎么样'])).toBe('\n\nThe user writes in Chinese: write the title in Chinese.');
        expect(titleLanguageHint(['hello'])).toBe('');
    });
});
