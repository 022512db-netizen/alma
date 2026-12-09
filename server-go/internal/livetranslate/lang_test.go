package livetranslate

import "testing"

// The table of electron/live-translate.etest.ts ("live translation language
// detection"): the server and this port must agree on every block.
func TestDetectLang(t *testing.T) {
	cases := []struct {
		block string
		want  Lang
	}{
		// English
		{"I traced the flicker to the reset broadcast.", "en"},
		{"## What I changed", "en"},
		{"- **Fix:** wait for the button itself with `waitForExistence(timeout: 2)` before tapping it.", "en"},
		{"Plan", "en"},
		// Chinese
		{"我把闪烁的原因追到了重置广播上。", "zh-Hans"},
		{"我把閃爍的原因追到了重置廣播上，這個問題已經修好。", "zh-Hant"},
		{"修复在 `src/lib/threadStateLedger.ts` 里，React 组件不再重排。", "zh-Hans"},
		{"- **原因：** 菜单动画 0.25 s，测试太早点了 `Settings`。", "zh-Hans"},
		{"好的", "zh"},
		// Japanese and Korean
		{"メニューが開く前にテストが設定をタップしています。", "ja"},
		{"修正は `src/lib/x.ts` にあります。", "ja"},
		{"메뉴가 열리기 전에 테스트가 설정을 누릅니다.", "ko"},
		// Other Latin languages
		{"La prueba falla porque el menú no está listo para los usuarios.", "es"},
		{"Le test échoue parce que le menu ne est pas prêt pour les clics.", "fr"},
		{"Der Test schlägt fehl, weil das Menü noch nicht bereit ist und die Animation läuft.", "de"},
		// Nothing to translate: code, commands, URLs, paths, identifiers, errors
		{"```ts\nif (!generating) onTurnDone(threadId);\n```", LangNone},
		{"`pnpm exec vitest run src/lib/threadStateLedger.test.ts`", LangNone},
		{"pnpm exec vitest run src/lib/threadStateLedger.test.ts", LangNone},
		{"https://github.com/yetone/alma/pull/123", LangNone},
		{"<https://alma.now/docs>", LangNone},
		{"src/lib/threadStateLedger.ts", LangNone},
		{"- `electron/live-translate.ts`", LangNone},
		{"threadStateLedger.reconcileSnapshot()", LangNone},
		{"MAX_SEGMENTS", LangNone},
		{"MenuUITests", LangNone},
		{"Error: expected 3 messages, got 1 (thread t_42 vanished after reset)", LangNone},
		{"TypeError: Cannot read properties of undefined", LangNone},
		{"v0.4.1263", LangNone},
		// Mixed: whichever carries the sentence
		{"The `设置` label in `zh.json` was wrong, so I fixed it.", "en"},
		{"这里的 commit message 和 PR title 都用英文写。", "zh-Hans"},
	}
	for _, c := range cases {
		if got := DetectLang(c.block); got != c.want {
			t.Errorf("DetectLang(%q) = %s, want %s", c.block, got, c.want)
		}
	}
}

func TestShouldTranslate(t *testing.T) {
	en := "The test taps Settings too early."
	zh := "测试点设置点得太早了。"
	code := "`go test ./...`"
	check := func(name string, blocks []string, source, target string, want ...bool) {
		t.Helper()
		for i, b := range blocks {
			if got := ShouldTranslate(b, source, target); got != want[i] {
				t.Errorf("%s: ShouldTranslate(%q, %s, %s) = %v, want %v", name, b, source, target, got, want[i])
			}
		}
	}
	check("auto → zh-Hans: English yes, Chinese (either script) and code no",
		[]string{en, zh, "測試點設定點得太早了。", code}, "auto", "zh-Hans", true, false, false, false)
	check("auto → en: the Chinese is translated, the English is not",
		[]string{en, zh}, "auto", "en", false, true)
	check("en → ja: only English",
		[]string{en, zh, "メニューが開く前です。"}, "en", "ja", true, false, false)
	check("zh-Hant → zh-Hans: Traditional and undecided Chinese, not Simplified",
		[]string{"這個問題已經修好。", "好的", "这个问题已经修好。"}, "zh-Hant", "zh-Hans", true, true, false)
	check("source = target: nothing",
		[]string{en, zh}, "en", "en", false, false)
}
