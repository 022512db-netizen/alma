package me.yetone.alma.chat

import android.graphics.Bitmap
import android.os.SystemClock
import android.util.Log
import android.view.KeyEvent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.time.Instant

/**
 * What a plain tap in an open chat redoes ("每次点个按钮都会卡一下"): the
 * composer's Attach, the Workspace button, and holding the title for its
 * menu, each opened and closed five times over a 40-turn conversation.
 * Counts the chat, message-row and composer bodies run and the main
 * thread's CPU; printed as `CHATTAP` lines.
 */
@RunWith(AndroidJUnit4::class)
class ChatTapCostTest {
    @get:Rule val rule = createComposeRule()

    private val turns = 40
    private var dark by mutableStateOf(false)

    private fun message(id: String, role: String, text: String, at: Instant) = ThreadEvent.local(
        "message_added",
        JsonValue.parse(
            """{"id":"$id","threadId":"tap","createdAt":"$at","metadata":{},
               "message":{"role":"$role","parts":[{"type":"text","text":${JsonValue.Str(text).text},"state":"done"}]}}""",
        )!!,
    )

    private fun answer(i: Int) = """
Answer $i. 先说结论：归档失败是因为 `vendor/Frameworks` 里只有旧的 slice。

1. **重新编译**：对每个 slice 跑一遍 `xcodebuild -create-xcframework`。
2. **检查依赖**：`otool -L` 看一下 `libalma.dylib`。

```swift
let url = URL(fileURLWithPath: "/tmp/build-$i")
```
""".trim()

    private class Cost(val chat: Int, val rows: Int, val composer: Int, val cpu: Long) {
        override fun toString() = "chat=$chat rows=$rows composer=$composer cpu=${cpu}ms"
    }

    private fun cpu(): Long { var t = 0L; rule.runOnIdle { t = SystemClock.currentThreadTimeMillis() }; return t }

    private fun measure(rounds: Int, open: () -> Unit, close: () -> Unit): Cost {
        // One round first: the first open pays for class loading.
        open(); rule.waitForIdle(); close(); rule.waitForIdle()
        val c0 = ChatStats.chat; val r0 = ChatStats.rows; val k0 = ChatStats.composer
        val t0 = cpu()
        repeat(rounds) { open(); rule.waitForIdle(); close(); rule.waitForIdle() }
        val t1 = cpu()
        return Cost(ChatStats.chat - c0, ChatStats.rows - r0, ChatStats.composer - k0, t1 - t0)
    }

    private fun back() {
        InstrumentationRegistry.getInstrumentation().sendKeyDownUpSync(KeyEvent.KEYCODE_BACK)
    }

    @Test fun tapsInAnOpenChat() {
        val app = AppModel()
        val model = ThreadModel.draft("tap", null, app, lazy = true)
        val t0 = Instant.now().minusSeconds(10_000)
        for (i in 0 until turns) {
            model.handle(message("u$i", "user", "Question $i: 为什么 CI 上 archive 会失败？", t0.plusSeconds(i * 120L)))
            model.handle(message("a$i", "assistant", answer(i), t0.plusSeconds(i * 120L + 60)))
        }
        model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
        rule.setContent {
            // Back with nothing open stays in the test's activity: what is
            // opened registers its own handler later, which goes first.
            androidx.activity.compose.BackHandler(true) {}
            CompositionLocalProvider(LocalApp provides app, LocalDark provides dark) { ProvideGlass { ChatView(app, model) } }
        }
        rule.waitForIdle()
        rule.mainClock.advanceTimeBy(2000)
        rule.waitForIdle()

        // `-e prof N`: N more title-menu rounds, for a profiler attached meanwhile.
        androidx.test.platform.app.InstrumentationRegistry.getArguments().getString("prof")?.toIntOrNull()?.let { n ->
            Log.i("CHATTAP", "prof start")
            SystemClock.sleep(3000)
            val c = measure(n, { rule.onNodeWithText("Model", substring = true).performTouchInput { longClick() } }, { back() })
            Log.i("CHATTAP", "prof: $c")
            return
        }
        val attach = measure(5, { rule.onNodeWithContentDescription("Attach").performClick() }, { back() })
        rule.onNodeWithContentDescription("Attach").assertExists()
        Log.i("CHATTAP", "attach: $attach")
        val workspace = measure(5, { rule.onNodeWithContentDescription("Workspace").performClick() }, { back() })
        Log.i("CHATTAP", "workspace: $workspace")
        val title = measure(5, { rule.onNodeWithText("Model", substring = true).performTouchInput { longClick() } }, { back() })
        Log.i("CHATTAP", "title: $title")
        val idle = run {
            val c0 = ChatStats.chat; val r0 = ChatStats.rows; val k0 = ChatStats.composer
            val a = cpu()
            repeat(5) { rule.mainClock.advanceTimeBy(1200); rule.waitForIdle() }
            Cost(ChatStats.chat - c0, ChatStats.rows - r0, ChatStats.composer - k0, cpu() - a)
        }
        Log.i("CHATTAP", "idle: $idle")

        // A reply streaming in: 30 flushes of a few words each.
        rule.runOnIdle {
            model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":true}""")!!))
            model.handle(ThreadEvent.local("message_added", JsonValue.parse(
                """{"id":"s","threadId":"tap","createdAt":"${Instant.now()}","metadata":{},
                   "message":{"role":"assistant","parts":[{"type":"text","text":"Streaming","state":"streaming"}]}}""",
            )!!))
        }
        // The thinking orb animates until the reply ends, so the clock goes
        // by hand from here: three frames after each flush.
        rule.mainClock.autoAdvance = false
        repeat(20) { rule.mainClock.advanceTimeByFrame() }
        val stream = run {
            val c0 = ChatStats.chat; val r0 = ChatStats.rows; val k0 = ChatStats.composer
            val a = cpu()
            for (k in 1..30) {
                SystemClock.sleep(40)
                rule.runOnIdle {
                    model.handle(ThreadEvent.local("message_delta", JsonValue.parse(
                        """{"messageId":"s","deltas":[{"type":"text_append","seq":$k,"partIndex":0,"text":" word$k and more words"}]}""",
                    )!!))
                }
                repeat(3) { rule.mainClock.advanceTimeByFrame() }
            }
            Cost(ChatStats.chat - c0, ChatStats.rows - r0, ChatStats.composer - k0, cpu() - a)
        }
        Log.i("CHATTAP", "stream: $stream")

        // The composer as it rests (the context ring) and its More menu, in
        // both schemes: the whole screen, as the menu is a window of its own.
        rule.runOnIdle {
            model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
            model.contextUsage = ContextUsage(42.0, 84_000, 200_000)
        }
        rule.mainClock.autoAdvance = true
        rule.mainClock.advanceTimeBy(2000); rule.waitForIdle()
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("chat-tap")!!
        fun shot(name: String) {
            SystemClock.sleep(600)
            val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            rule.runOnIdle { dark = scheme == "dark" }
            rule.mainClock.advanceTimeBy(1000); rule.waitForIdle()
            shot("composer-$scheme")
            rule.onNodeWithContentDescription("More").performClick()
            rule.mainClock.advanceTimeBy(1000); rule.waitForIdle()
            rule.onNodeWithText("Rename").assertExists()
            shot("more-$scheme")
            back(); rule.mainClock.advanceTimeBy(1000); rule.waitForIdle()
        }
    }
}
