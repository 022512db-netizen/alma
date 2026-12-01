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
