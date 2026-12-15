package me.yetone.alma.agents

import android.accessibilityservice.AccessibilityServiceInfo
import android.app.UiAutomation
import android.graphics.Bitmap
import android.graphics.Rect
import android.os.SystemClock
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.accessibility.AccessibilityNodeInfo
import androidx.activity.compose.setContent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.time.Instant

/** A long conversation with an agent in chat mode: a press held on a
 *  message long enough to bring up its menu, then let go of — the menu put
 *  away, or the finger carried on as if to scroll — leaves the conversation
 *  scrolling as before. It used to lock the whole screen (X: @Orz_C).
 *  The touches go through the system (UiAutomation), so the menu's own
 *  window takes the screen over a held finger as on a phone. */
@RunWith(AndroidJUnit4::class)
class AgentChatLongPressTest {
    private val turns = 40

    private inner class Mac : Backend {
        override val displayName = "Mac mini"
        override val isEncrypted = true
        private fun json(v: JsonValue) = HttpResponse(200, mapOf("content-type" to "application/json"), v.encoded())
        private fun iso(secondsAgo: Long) = Instant.now().minusSeconds(secondsAgo).toString()

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse = when {
            path.startsWith("/api/herdr/info") -> json(JsonValue.of("online" to true))
            path.startsWith("/api/herdr/mutes") -> json(JsonValue.of("workspaces" to JsonValue.Arr(emptyList()), "tabs" to JsonValue.Arr(emptyList())))
            path.startsWith("/api/herdr/chat") -> json(JsonValue.of(
                "session_id" to "s-p3",
                "page" to JsonValue.of(
                    "start" to 0, "end" to 2000,
                    "items" to JsonValue.Arr((0 until turns).flatMap { i ->
                        listOf(
                            JsonValue.of("id" to "u$i", "kind" to "user", "time" to iso(6000L - i * 120), "text" to "Question $i: why does the archive fail on CI?"),
                            JsonValue.of(
                                "id" to "a$i", "kind" to "assistant", "time" to iso(6000L - i * 120 + 60),
                                "text" to "Answer $i. The vendored framework only has an older slice, so the linker skips it once the target moves on. " +
                                    "I rebuilt it for every slice and the archive passes again; the other targets were already there.",
                            ),
                        )
                    }),
                ),
            ))
            path.startsWith("/api/herdr/rpc") -> json(JsonValue.of("result" to JsonValue.of("ok" to true)))
            else -> HttpResponse(404, mapOf("content-type" to "application/json"), """{"error":"Route not found"}""".toByteArray())
        }

        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")

        override suspend fun socket(path: String): BackendSocket {
            if (!path.startsWith("/ws/herdr?")) throw IllegalStateException("offline")
            val snapshot = JsonValue.of(
                "version" to "0.9.0",
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma", "tab_count" to 1))),
                "tabs" to JsonValue.Arr(listOf(JsonValue.of("tab_id" to "t3", "workspace_id" to "w1", "number" to 1, "label" to "Archive", "agent_status" to "done"))),
                "panes" to JsonValue.Arr(listOf(JsonValue.of(
                    "pane_id" to "p3", "tab_id" to "t3", "workspace_id" to "w1", "agent" to "claude", "agent_status" to "done",
                    "cwd" to "/Users/me/alma", "turn_title" to "Why does the archive fail",
                    "agent_session" to JsonValue.of("agent" to "claude", "kind" to "id", "value" to "s-p3"),
                ))),
            )
            val ch = Channel<SocketMessage>(Channel.UNLIMITED)
            ch.trySend(SocketMessage.Text(JsonValue.of("type" to "snapshot", "seq" to 1, "snapshot" to snapshot).encoded().toString(Charsets.UTF_8)))
            return object : BackendSocket {
                override val messages = ch
                override suspend fun send(text: String) {}
                override suspend fun close() { ch.close() }
            }
        }

        override suspend fun shutdown() {}
    }

    private val instrumentation get() = InstrumentationRegistry.getInstrumentation()
    private val automation by lazy {
        instrumentation.getUiAutomation(UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES).also { a ->
            a.serviceInfo = a.serviceInfo.apply { flags = flags or AccessibilityServiceInfo.FLAG_RETRIEVE_INTERACTIVE_WINDOWS }
        }
    }

    private fun save(name: String) {
        val dir = instrumentation.targetContext.getExternalFilesDir("chat-long-press")!!
        val bmp = automation.takeScreenshot() ?: return
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun waitUntil(ms: Long, what: String, cond: () -> Boolean) {
        val end = SystemClock.uptimeMillis() + ms
        while (!cond()) {
            if (SystemClock.uptimeMillis() > end) {
                throw AssertionError("timed out: $what")
            }
            Thread.sleep(50)
        }
    }

    /** Where text [t] is on screen, in any window, as accessibility sees it.
     *  No ComposeTestRule here: its clock would hold the app's timers (the
     *  menu's wait) while a real finger is down. */
    private fun bounds(t: String): Rect? {
        // Compose's nodes don't answer findAccessibilityNodeInfosByText.
        fun find(n: AccessibilityNodeInfo?, depth: Int): Rect? {
            if (n == null || depth > 40) return null
            if (n.text?.toString()?.contains(t) == true) {
                val r = Rect()
                n.getBoundsInScreen(r)
                if (r.height() > 1) return r
            }
            for (c in 0 until n.childCount) find(n.getChild(c), depth + 1)?.let { return it }
            return null
        }
        // Read afresh: the cached nodes keep where the rows were.
        if (android.os.Build.VERSION.SDK_INT >= 34) automation.clearCache()
        return automation.windows.firstNotNullOfOrNull { find(it.root, 0) }
    }

    private val height get() = instrumentation.targetContext.resources.displayMetrics.heightPixels.toFloat()
    private val width get() = instrumentation.targetContext.resources.displayMetrics.widthPixels.toFloat()

    /** An answer whose first line is in the middle of the screen. */
    private fun anAnswer(): Pair<Int, Rect> =
        (0 until turns).firstNotNullOfOrNull { i -> bounds("Answer $i.")?.takeIf { it.top > height * 0.2f && it.top < height * 0.5f }?.let { i to it } }
            ?: throw AssertionError("no answer in the middle of the screen")

    private fun inject(action: Int, down: Long, x: Float, y: Float) {
        val ev = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, x, y, 0)
        ev.source = InputDevice.SOURCE_TOUCHSCREEN
        automation.injectInputEvent(ev, true)
        ev.recycle()
    }

    /** A finger down at ([x],[y]), held [holdMs] with a tremor inside the
     *  touch slop, then carried [dy] px over [moveMs], rested [restMs], and
     *  lifted. */
    private fun press(x: Float, y: Float, holdMs: Long, dy: Float = 0f, moveMs: Long = 300, restMs: Long = 0) {
        val down = SystemClock.uptimeMillis()
        inject(MotionEvent.ACTION_DOWN, down, x, y)
        val holdEnd = down + holdMs
        var k = 0
        while (SystemClock.uptimeMillis() < holdEnd) {
            Thread.sleep(16)
            k += 1
            inject(MotionEvent.ACTION_MOVE, down, x + (k % 3 - 1) * 1.5f, y + (k % 2) * 1.5f)
        }
        if (dy != 0f) {
            val steps = (moveMs / 16).coerceAtLeast(1)
            for (s in 1..steps) {
                Thread.sleep(16)
                inject(MotionEvent.ACTION_MOVE, down, x, y + dy * s / steps)
            }
        }
        val restEnd = SystemClock.uptimeMillis() + restMs
        while (SystemClock.uptimeMillis() < restEnd) {
            Thread.sleep(16)
            inject(MotionEvent.ACTION_MOVE, down, x, y + dy)
        }
        inject(MotionEvent.ACTION_UP, down, x, y + dy)
    }

    /** A drag that comes to rest before the finger lifts: no fling, so the
     *  list is still when the next touch comes. */
    private fun swipe(x: Float, fromY: Float, toY: Float) = press(x, fromY, 0, toY - fromY, 250, restMs = 250)

    private fun back() {
        automation.injectInputEvent(KeyEvent(SystemClock.uptimeMillis(), SystemClock.uptimeMillis(), KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_BACK, 0), true)
        automation.injectInputEvent(KeyEvent(SystemClock.uptimeMillis(), SystemClock.uptimeMillis(), KeyEvent.ACTION_UP, KeyEvent.KEYCODE_BACK, 0), true)
    }

    private fun imeShown() = automation.windows.any { it.type == android.view.accessibility.AccessibilityWindowInfo.TYPE_INPUT_METHOD }

    private fun menuShown() = bounds("Select Text") != null

    /** A drag down the middle of the screen brings earlier answers in: the
     *  answer that was in the middle moves down, or off the bottom. */
    private fun assertScrolls(step: String) {
        Thread.sleep(600)
        val (i, before) = anAnswer()
        swipe(width * 0.5f, height * 0.3f, height * 0.6f)
        Thread.sleep(700)
        val after = bounds("Answer $i.")
        save(step)
        println("CHATLP $step answer $i before=${before.top} after=${after?.top}")
        assertTrue("$step: the conversation no longer scrolls (answer $i at ${before.top}, then ${after?.top})", after == null || after.top > before.top + 100)
    }

    @Test fun aLongPressLetGoLeavesTheChatScrolling() {
        val mac = Mac()
        val app = AppModel()
        app.useBackendForTesting(mac, asBackend = true)
        val agents = AgentsModel(mac, CoroutineScope(SupervisorJob() + Dispatchers.Main))
        app.useAgentsForTesting(agents)
        agents.start()
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent { CompositionLocalProvider(LocalApp provides app) { AgentPaneView("p3") } }
            }
            waitUntil(20_000, "the conversation") { bounds("Answer ${turns - 1}.") != null }
            Thread.sleep(1500)
            save("0-open")
            assertScrolls("1-plain")

            // Held on an answer: the menu comes up; Back puts it away.
            fun target() = anAnswer().second.let { (it.left + 120f) to (it.top + 25f) }
            var (x, y) = target()
            println("CHATLP press at $x,$y")
            press(x, y, 900)
            Thread.sleep(800)
            save("2-menu")
            assertTrue("a held answer brings up its menu", menuShown())
            back()
            waitUntil(5_000, "the menu put away") { !menuShown() }
            assertScrolls("3-after-back")

            // Held, then the finger carried on as if to scroll; the menu
            // put away with a tap on the dimmed page.
            target().let { x = it.first; y = it.second }
            press(x, y, 800, dy = 300f)
            Thread.sleep(500)
            save("4-held-dragged")
            if (menuShown()) {
                press(20f, height * 0.12f, 0)
                waitUntil(5_000, "the menu put away") { !menuShown() }
            }
            assertScrolls("5-after-drag")

            // Held just past the menu's wait and let go at once, put away
            // with a tap.
            target().let { x = it.first; y = it.second }
            press(x, y, 600)
            Thread.sleep(400)
            if (menuShown()) {
                press(20f, height * 0.12f, 0)
                waitUntil(5_000, "the menu put away") { !menuShown() }
            }
            assertScrolls("6-after-short")

            // The same with the keyboard up: held, carried down over the
            // keyboard's top edge, let go, the menu put away.
            fun keyboardUp() {
                val field = bounds("Message Claude") ?: throw AssertionError("no composer")
                press(field.exactCenterX(), field.exactCenterY(), 0)
                waitUntil(5_000, "the keyboard") { imeShown() }
                Thread.sleep(800)
            }
            keyboardUp()
            save("7-keyboard")
            target().let { x = it.first; y = it.second }
            press(x, y, 800, dy = height * 0.45f, moveMs = 400)
            Thread.sleep(600)
            save("8-held-over-keyboard")
            println("CHATLP 8 menu=${menuShown()} ime=${imeShown()}")
            if (menuShown()) {
                press(20f, height * 0.12f, 0)
                waitUntil(5_000, "the menu put away") { !menuShown() }
            }
            Thread.sleep(800)
            save("9-after-keyboard-drag")
            println("CHATLP 9 ime=${imeShown()}")
            assertScrolls("10-after-keyboard-drag")

            // Held with the keyboard up and let go; Back puts the menu away.
            if (!imeShown()) keyboardUp()
            target().let { x = it.first; y = it.second }
            press(x, y, 700)
            Thread.sleep(600)
            println("CHATLP 11 menu=${menuShown()} ime=${imeShown()}")
            save("11-keyboard-menu")
            if (menuShown()) {
                back()
                waitUntil(5_000, "the menu put away") { !menuShown() }
            }
            Thread.sleep(800)
            println("CHATLP 12 ime=${imeShown()}")
            assertScrolls("12-after-keyboard-menu")
        }
        agents.stop()
    }
}
