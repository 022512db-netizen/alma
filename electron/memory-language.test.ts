import { describe, expect, it } from 'vitest';
import { memoriesLanguage, memoryLanguage, memoryLanguageHint } from './memory-service';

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
        ['帮我看看 ~/.chatmemo/*/memory-hub/conversations 和 ~/Library/Application Support/ChatMemo/*/cache/search.sqlite 怎么备份', 'Chinese'],
        ["这段报错是什么意思\n```\nError: Cannot find module 'express' from /Users/me/project/src/index.js at Function.resolve\n```", 'Chinese'],
        ['see ~/Library/Application Support/ChatMemo for the backup', ''],
    ])('%s → %s', (text, want) => {
        expect(memoryLanguage(text)).toBe(want);
    });

    it('names the language in the extraction prompt', () => {
        expect(memoryLanguageHint('我是一名后端工程师')).toContain('in Chinese, not English');
        expect(memoryLanguageHint('hello there my friend')).toBe('');
    });
});

describe('memoriesLanguage', () => {
    const zh = '用户在 macOS 上使用 Codex 和 Claude Code';
    const en = 'ChatMemo keeps raw conversation data as JSONL';
    it.each([
        [[zh, zh, en], 'Chinese'],
        [[zh, en], ''],
        [[en, en, zh], ''],
        [[], ''],
        [['私はバックエンドエンジニアです', 'ユーザーは Go を好む', en], 'Japanese'],
    ])('%j → %s', (contents, want) => {
        expect(memoriesLanguage(contents)).toBe(want);
    });
});
