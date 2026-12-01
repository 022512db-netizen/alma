package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Test

/** electron/live-translate.etest.ts 'live translation language detection': the same table, the same answers. */
class LiveTranslateLangTest {
    private val cases = listOf(
        // English
        "I traced the flicker to the reset broadcast." to "en",
        "## What I changed" to "en",
        "- **Fix:** wait for the button itself with `waitForExistence(timeout: 2)` before tapping it." to "en",
        "Plan" to "en",
        // Chinese
        "我把闪烁的原因追到了重置广播上。" to "zh-Hans",
        "我把閃爍的原因追到了重置廣播上，這個問題已經修好。" to "zh-Hant",
        "修复在 `src/lib/threadStateLedger.ts` 里，React 组件不再重排。" to "zh-Hans",
        "- **原因：** 菜单动画 0.25 s，测试太早点了 `Settings`。" to "zh-Hans",
        "好的" to "zh",
        // Japanese and Korean
        "メニューが開く前にテストが設定をタップしています。" to "ja",
        "修正は `src/lib/x.ts` にあります。" to "ja",
        "메뉴가 열리기 전에 테스트가 설정을 누릅니다." to "ko",
        // Other Latin languages
        "La prueba falla porque el menú no está listo para los usuarios." to "es",
        "Le test échoue parce que le menu ne est pas prêt pour les clics." to "fr",
        "Der Test schlägt fehl, weil das Menü noch nicht bereit ist und die Animation läuft." to "de",
        // Nothing to translate: code, commands, URLs, paths, identifiers, errors
        "```ts\nif (!generating) onTurnDone(threadId);\n```" to "none",
        "`pnpm exec vitest run src/lib/threadStateLedger.test.ts`" to "none",
        "pnpm exec vitest run src/lib/threadStateLedger.test.ts" to "none",
        "https://github.com/yetone/alma/pull/123" to "none",
        "<https://alma.now/docs>" to "none",
        "src/lib/threadStateLedger.ts" to "none",
        "- `electron/live-translate.ts`" to "none",
        "threadStateLedger.reconcileSnapshot()" to "none",
        "MAX_SEGMENTS" to "none",
        "MenuUITests" to "none",
        "Error: expected 3 messages, got 1 (thread t_42 vanished after reset)" to "none",
        "TypeError: Cannot read properties of undefined" to "none",
        "v0.4.1263" to "none",
        // Mixed: whichever carries the sentence
        "The `设置` label in `zh.json` was wrong, so I fixed it." to "en",
        "这里的 commit message 和 PR title 都用英文写。" to "zh-Hans",
    )

    @Test
    fun detectsTheLanguageOfEachBlock() {
        val wrong = cases.filter { (block, want) -> LiveLangDetect.detect(block) != want }
            .map { (block, want) -> "$block → ${LiveLangDetect.detect(block)}, want $want" }
        assertEquals(wrong.joinToString("\n"), 0, wrong.size)
        assertEquals(30, cases.size)
    }

    @Test
    fun decidesWhatToSendForEachSourceAndTarget() {
        val en = "The test taps Settings too early."
        val zh = "测试点设置点得太早了。"
        val code = "`go test ./...`"
        fun send(blocks: List<String>, source: String, target: String) = blocks.map { LiveLangDetect.shouldTranslate(it, source, target) }
        // auto → zh-Hans: English yes, Chinese (either script) and code no
        assertEquals(listOf(true, false, false, false), send(listOf(en, zh, "測試點設定點得太早了。", code), "auto", "zh-Hans"))
        // auto → en: the Chinese is translated, the English is not
        assertEquals(listOf(false, true), send(listOf(en, zh), "auto", "en"))
        // en → ja: only English
        assertEquals(listOf(true, false, false), send(listOf(en, zh, "メニューが開く前です。"), "en", "ja"))
        // zh-Hant → zh-Hans: Traditional and undecided Chinese, not Simplified
        assertEquals(listOf(true, true, false), send(listOf("這個問題已經修好。", "好的", "这个问题已经修好。"), "zh-Hant", "zh-Hans"))
        // source = target: nothing
        assertEquals(listOf(false, false), send(listOf(en, zh), "en", "en"))
    }

    @Test
    fun langIsTakesPlainChineseAsBothScripts() {
        assertEquals(true, LiveLangDetect.langIs("zh", "zh-Hant"))
        assertEquals(true, LiveLangDetect.langIs("zh", "zh-Hans"))
        assertEquals(false, LiveLangDetect.langIs("zh-Hans", "zh-Hant"))
        assertEquals(true, LiveLangDetect.langIs("en", "en"))
    }
}
