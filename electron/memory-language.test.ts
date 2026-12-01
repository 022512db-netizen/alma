import { describe, expect, it } from 'vitest';
import { memoryLanguage, memoryLanguageHint } from './memory-service';

// Mirrors server-go/internal/memories/language_test.go.
describe('memoryLanguage', () => {
    it.each([
        ['I prefer Go over Python for backend work', ''],
        ['我大部分是中文对话，平时用 Go 写后端', 'Chinese'],
        ['帮我把 React 组件的 bug 修一下', 'Chinese'],
        ['我想用 TypeScript 写一个 CLI 工具', 'Chinese'],
        ['私はバックエンドエンジニアです', 'Japanese'],
        ['저는 백엔드 개발자입니다', 'Korean'],
        ['ok 好', ''],
        ['Please translate this into English: export const x = 1; // 好的谢谢 and also refactor the whole module', ''],
    ])('%s → %s', (text, want) => {
        expect(memoryLanguage(text)).toBe(want);
    });

    it('names the language in the extraction prompt', () => {
        expect(memoryLanguageHint('我是一名后端工程师')).toContain('in Chinese, not English');
        expect(memoryLanguageHint('hello there my friend')).toBe('');
    });
});
