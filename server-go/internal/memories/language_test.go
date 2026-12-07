package memories

import (
	"strings"
	"testing"
)

func TestMemoryLanguage(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"I prefer Go over Python for backend work", ""},
		{"我大部分是中文对话，平时用 Go 写后端", "Chinese"},
		{"帮我把 React 组件的 bug 修一下", "Chinese"},
		{"我想用 TypeScript 写一个 CLI 工具", "Chinese"},
		{"私はバックエンドエンジニアです", "Japanese"},
		{"저는 백엔드 개발자입니다", "Korean"},
		{"ok 好", ""},
		{"Please translate this into English: export const x = 1; // 好的谢谢 and also refactor the whole module", ""},
		{"帮我看看 ~/.chatmemo/*/memory-hub/conversations 和 ~/Library/Application Support/ChatMemo/*/cache/search.sqlite 怎么备份", "Chinese"},
		{"这段报错是什么意思\n```\nError: Cannot find module 'express' from /Users/me/project/src/index.js at Function.resolve\n```", "Chinese"},
		{"see ~/Library/Application Support/ChatMemo for the backup", ""},
	} {
		if got := memoryLanguage(c.text); got != c.want {
			t.Errorf("memoryLanguage(%q) = %q, want %q", c.text, got, c.want)
		}
	}
	if h := memoryLanguageHint("我是一名后端工程师"); !strings.Contains(h, "in Chinese, not English") {
		t.Errorf("hint = %q", h)
	}
	if h := memoryLanguageHint("hello there my friend"); h != "" {
		t.Errorf("English hint = %q", h)
	}
}

func TestMemoriesLanguage(t *testing.T) {
	zh := "用户在 macOS 上使用 Codex 和 Claude Code"
	en := "ChatMemo keeps raw conversation data as JSONL"
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{zh, zh, en}, "Chinese"},
		{[]string{zh, en}, ""},
		{[]string{en, en, zh}, ""},
		{nil, ""},
		{[]string{"私はバックエンドエンジニアです", "ユーザーは Go を好む", en}, "Japanese"},
	} {
		if got := memoriesLanguage(c.in); got != c.want {
			t.Errorf("memoriesLanguage(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if l := memoryLanguageLine("Chinese"); !strings.Contains(l, "in Chinese, not English") {
		t.Errorf("line = %q", l)
	}
}
