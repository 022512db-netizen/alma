package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.agents.AgentChatGroup
import me.yetone.alma.agents.AgentChatGroupView
import me.yetone.alma.agents.HerdrChatItem
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.design.LocalSectionFill
import me.yetone.alma.design.Sys
import me.yetone.alma.networking.DirectBackend
import me.yetone.alma.settings.LiveTranslateSection
import me.yetone.alma.support.L10n
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.net.URI

/** An agent's English reply translated live, against a real Alma (the
 *  `translateUrl` instrumentation argument, e.g. http://10.0.2.2:23002),
 *  as PNGs in the app's files/lt-shots. Skipped without it. */
@RunWith(AndroidJUnit4::class)
class LiveTranslateShotTest {
    @get:Rule val rule = createComposeRule()

    private val reply = "The menu test taps Settings before the menu has finished opening, so on a slow runner the tap lands on nothing.\n\n" +
        "- **What fails:** `MenuUITests.testOpensSettings`, 3 runs in 20, only on CI.\n" +
        "- **Why:** the menu animates in for 0.25 s and the test taps the button as soon as the menu exists, not when it can be hit.\n" +
        "- **Fix:** wait for the button itself with `waitForExistence(timeout: 2)` before tapping it.\n\n" +
        "```swift\nXCTAssertTrue(app.buttons[\"Settings\"].waitForExistence(timeout: 2))\napp.buttons[\"Settings\"].tap()\n```\n\n" +
        "Next I'll run the whole UI suite once to make sure nothing else taps a menu too early.\n"

    @Test fun threeModes() {
        val url = InstrumentationRegistry.getArguments().getString("translateUrl")
        assumeTrue("no translateUrl", url != null)
        val items = listOf(
            HerdrChatItem("u1", HerdrChatItem.Kind.User, "Find why it flakes and fix it.", emptyList(), null, false),
            HerdrChatItem("a1", HerdrChatItem.Kind.Assistant, reply, emptyList(), null, false),
        )
        val groups = AgentChatGroup.grouping(items)
        LiveTranslator.attach(DirectBackend(URI(url!!)))
        var dark by mutableStateOf(false)
        rule.runOnUiThread { LiveTranslator.choose(LiveMode.Bilingual) }
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(
                    Modifier.fillMaxSize().background(Theme.Surface.background).verticalScroll(rememberScrollState())
                        .padding(top = 48.dp, bottom = 24.dp, start = 16.dp, end = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) { groups.forEach { AgentChatGroupView(it) } }
            }
        }
        rule.waitUntil(60_000) { LiveTranslator.got.size >= 5 }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("lt-shots")!!
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(700)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            for (m in listOf(LiveMode.Bilingual, LiveMode.Translation, LiveMode.Original)) {
                rule.runOnUiThread { LiveTranslator.choose(m) }
                save("android-lt-${m.name.lowercase()}-$scheme")
            }
            rule.runOnUiThread { LiveTranslator.choose(LiveMode.Bilingual) }
            rule.waitUntil(30_000) { LiveTranslator.got.size >= 5 }
        }
    }

    // desktop-native/internal/app/lt_e2e_test.go ltMixedReply: English and
    // Chinese blocks in one reply.
    private val mixed = "I traced the flicker to the reset broadcast: the sidebar re-sorts the whole list on every `thread_generating:false`, even a reset.\n\n" +
        "我先确认了一下：这个问题只在线程结束流式输出时出现，重新进入会话不会复现。\n\n" +
        "- The reset broadcast now carries `reason: 'reset'`, and nothing re-sorts on it.\n" +
        "- 侧边栏只在真正的回合切换时才重新排序，`src/lib/threadStateLedger.ts` 里加了测试。\n\n" +
        "```ts\nif (!generating && reason !== 'reset') {\n  onTurnDone(threadId);\n}\n```\n\n" +
        "All 48 tests pass now, and the row no longer jumps when a thread finishes.\n"

    /**
     * The languages: the mixed reply auto → 简体中文 (only the English
     * blocks get a line), en → 日本語 (only the English ones, in Japanese),
     * the same language on both sides (no lines, Settings says why), and
     * Settings in Chinese with the model line. The languages are set here
     * only: the computer's settings are left as they are.
     */
    @Test fun languages() {
        val url = InstrumentationRegistry.getArguments().getString("translateUrl")
        assumeTrue("no translateUrl", url != null)
        val items = listOf(
            HerdrChatItem("u1", HerdrChatItem.Kind.User, "Why does the sidebar flicker? 顺便用中文说一下你确认了什么。", emptyList(), null, false),
            HerdrChatItem("a1", HerdrChatItem.Kind.Assistant, mixed, emptyList(), null, false),
        )
        val groups = AgentChatGroup.grouping(items)
        val blocks = LiveChunks.blocks(mixed, false).filter { it.translate }.map { it.text }
        LiveTranslator.attach(DirectBackend(URI(url!!)))
        kotlinx.coroutines.runBlocking { LiveTranslator.settingsJob?.join() }
        val was = Triple(LiveTranslator.source, LiveTranslator.target, L10n.choice)
        var dark by mutableStateOf(false)
        var settings by mutableStateOf(false)
        rule.runOnUiThread { LiveTranslator.choose(LiveMode.Bilingual); LiveTranslator.adopt("auto", "zh-Hans"); L10n.set(L10n.EN) }
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(
                    Modifier.fillMaxSize().background(if (settings) Theme.Surface.grouped else Theme.Surface.background).verticalScroll(rememberScrollState())
                        .padding(top = 48.dp, bottom = 24.dp, start = if (settings) 0.dp else 16.dp, end = if (settings) 0.dp else 16.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    if (settings) CompositionLocalProvider(LocalSectionFill provides Sys.tertiarySystemBackground) { LiveTranslateSection() }
                    else groups.forEach { AgentChatGroupView(it) }
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("lt-shots")!!
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(700)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        fun settled() = blocks.all { LiveTranslator.got.containsKey(it) || LiveTranslator.isSkipped(it) }
        try {
            // (a) auto → 简体中文: the English blocks translated, the Chinese ones as they are.
            rule.waitUntil(90_000) { settled() }
            val english = listOf(0, 2, 4).map { blocks[it] }
            val chinese = listOf(1, 3).map { blocks[it] }
            check(english.all { LiveTranslator.got.containsKey(it) }) { "English blocks untranslated: ${english.filterNot { LiveTranslator.got.containsKey(it) }}" }
            check(chinese.all { LiveTranslator.isSkipped(it) }) { "Chinese blocks not skipped" }
            save("android-lt-mixed-auto-zh-light")
            dark = true
            save("android-lt-mixed-auto-zh-dark")
            dark = false

            // (b) en → 日本語.
            rule.runOnUiThread { LiveTranslator.adopt("en", "ja") }
            rule.waitUntil(90_000) { settled() }
            check(english.all { LiveTranslator.got.containsKey(it) }) { "en → ja: English blocks untranslated" }
            save("android-lt-mixed-en-ja-light")

            // (c) the same language on both sides: nothing asked, no lines; Settings says why.
            rule.runOnUiThread { LiveTranslator.adopt("en", "en") }
            rule.waitForIdle()
            Thread.sleep(1500)
            check(LiveTranslator.got.isEmpty()) { "translated with source = target" }
            save("android-lt-same-chat-light")
            settings = true
            rule.waitUntil(20_000) { LiveTranslator.model != null }
            save("android-lt-same-settings-light")

            // (d) Settings in Chinese, auto → 简体中文, with the model line.
            rule.runOnUiThread { LiveTranslator.adopt("auto", "zh-Hans"); L10n.set(L10n.ZH) }
            save("android-lt-settings-zh-light")
            dark = true
            save("android-lt-settings-zh-dark")
        } finally {
            rule.runOnUiThread { LiveTranslator.adopt(was.first, was.second); L10n.set(was.third) }
        }
    }
}
