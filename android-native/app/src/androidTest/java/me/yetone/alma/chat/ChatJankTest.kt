package me.yetone.alma.chat

import android.accessibilityservice.AccessibilityServiceInfo
import android.app.UiAutomation
import android.graphics.Rect
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import android.view.FrameMetrics
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.Window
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
import me.yetone.alma.agents.AgentPaneView
import me.yetone.alma.agents.AgentsModel
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.support.JsonValue
import org.junit.Test
import org.junit.runner.RunWith
import java.time.Instant

/**
 * Frame cost of a long conversation while it is scrolled, while the keyboard
 * comes and goes, and while words are typed (X: @Orz_C, "键盘弹出时候卡顿，
 * 上下滑动对话和打字也卡顿"), in Alma's own chat and in an agent's. Each
 * frame's main-thread time (input, animation, measure/layout, draw) comes
 * from FrameMetrics; a frame is late when it missed its deadline. Printed as
 * `JANK <chat> <phase> …` lines; nothing is asserted, the numbers are for
 * comparing builds on the same device.
 */
@RunWith(AndroidJUnit4::class)
class ChatJankTest {
    private val turns = 40

    private fun answer(i: Int) = """
Answer $i. 先说结论：归档失败是因为 `vendor/Frameworks` 里只有旧的 slice，目标升级之后链接器就跳过了它。

1. **重新编译**：对每个 slice 跑一遍 `xcodebuild -create-xcframework`，输出放到 `build/xcframeworks/` 下面。
2. **检查依赖**：`otool -L` 看一下 `libalma.dylib` 有没有链到旧路径，The other targets were already fine.
3. 最后在 CI 上清一次缓存再跑。

```swift
let url = URL(fileURLWithPath: "/tmp/build-$i")
try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
```

The archive passes again; 其它的 target 本来就没问题。
""".trim()

    private fun question(i: Int) = "Question $i: 为什么 CI 上 archive 会失败？"

    private val instrumentation get() = InstrumentationRegistry.getInstrumentation()
    private val automation by lazy {
        instrumentation.getUiAutomation(UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES).also { a ->
            a.serviceInfo = a.serviceInfo.apply { flags = flags or AccessibilityServiceInfo.FLAG_RETRIEVE_INTERACTIVE_WINDOWS }
        }
    }
    private val height get() = instrumentation.targetContext.resources.displayMetrics.heightPixels.toFloat()
    private val width get() = instrumentation.targetContext.resources.displayMetrics.widthPixels.toFloat()

    // MARK: the Alma chat

    private fun message(id: String, role: String, text: String, at: Instant) = ThreadEvent.local(
        "message_added",
        JsonValue.parse(
            """{"id":"$id","threadId":"jank","createdAt":"$at","metadata":{},
               "message":{"role":"$role","parts":[{"type":"text","text":${JsonValue.Str(text).text},"state":"done"}]}}""",
        )!!,
    )

    @Test fun almaChat() {
        val app = AppModel()
        val model = ThreadModel.draft("jank", null, app, lazy = true)
        val t0 = Instant.now().minusSeconds(10_000)
        for (i in 0 until turns) {
            model.handle(message("u$i", "user", question(i), t0.plusSeconds(i * 120L)))
            model.handle(message("a$i", "assistant", answer(i), t0.plusSeconds(i * 120L + 60)))
        }
        model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
        run("alma") { a ->
            a.setContent { CompositionLocalProvider(LocalApp provides app) { ProvideGlass { ChatView(app, model) } } }
        }
    }

    // MARK: an agent's chat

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
                            JsonValue.of("id" to "u$i", "kind" to "user", "time" to iso(6000L - i * 120), "text" to question(i)),
                            JsonValue.of("id" to "a$i", "kind" to "assistant", "time" to iso(6000L - i * 120 + 60), "text" to answer(i)),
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

    @Test fun agentChat() {
        val mac = Mac()
        val app = AppModel()
        app.useBackendForTesting(mac, asBackend = true)
        val agents = AgentsModel(mac, CoroutineScope(SupervisorJob() + Dispatchers.Main))
        app.useAgentsForTesting(agents)
        agents.start()
        run("agent") { a ->
            a.setContent { CompositionLocalProvider(LocalApp provides app) { AgentPaneView("p3") } }
        }
        agents.stop()
    }

    // MARK: the run

    private class Frame(val phase: String, val ui: Double, val total: Double, val late: Boolean)

    private fun run(chat: String, show: (AlmaActivity) -> Unit) {
        val frames = java.util.Collections.synchronizedList(ArrayList<Frame>())
        val phase = java.util.concurrent.atomic.AtomicReference<String?>(null)
        // Composition passes applied in each phase: a count, so unlike frame
        // times it doesn't move with the load on the machine running the device.
        val passes = HashMap<String, Long>()
        fun applied() = androidx.compose.runtime.Recomposer.runningRecomposers.value.sumOf { it.changeCount }
        var since = 0L
        fun enter(p: String?) {
            phase.get()?.let { passes[it] = (passes[it] ?: 0L) + applied() - since }
            since = applied()
            println("JANKPHASE ${p ?: "-"}")
            phase.set(p)
        }
        val thread = HandlerThread("frames").apply { start() }
        val listener = Window.OnFrameMetricsAvailableListener { _, m, _ ->
            val p = phase.get() ?: return@OnFrameMetricsAvailableListener
            if (m.getMetric(FrameMetrics.FIRST_DRAW_FRAME) == 1L) return@OnFrameMetricsAvailableListener
            val ns = { k: Int -> m.getMetric(k).toDouble() / 1e6 }
            val ui = ns(FrameMetrics.INPUT_HANDLING_DURATION) + ns(FrameMetrics.ANIMATION_DURATION) +
                ns(FrameMetrics.LAYOUT_MEASURE_DURATION) + ns(FrameMetrics.DRAW_DURATION)
            val total = ns(FrameMetrics.TOTAL_DURATION)
            val deadline = if (android.os.Build.VERSION.SDK_INT >= 31) ns(FrameMetrics.DEADLINE) else 16.67
            frames += Frame(p, ui, total, total > deadline)
        }
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                show(a)
                a.window.addOnFrameMetricsAvailableListener(listener, Handler(thread.looper))
            }
            waitUntil(30_000, "the conversation") { bounds("Answer ${turns - 1}.") != null }
            Thread.sleep(3000)
            shot("$chat-rest")

            for (round in 0 until 2) {
                // Scrolling: flings up through the conversation and back down.
                enter("scroll")
                repeat(6) { fling(height * 0.3f, height * 0.75f); Thread.sleep(900) }
                repeat(6) { fling(height * 0.75f, height * 0.3f); Thread.sleep(900) }
                enter(null)
                Thread.sleep(1500)

                // The keyboard: up from a tap on the field, down with Back.
                enter("keyboard")
                repeat(4) {
                    val f = bounds(null) ?: throw AssertionError("no composer ($chat)")
                    tap(f.exactCenterX(), f.exactCenterY())
                    waitUntil(5_000, "the keyboard") { imeShown() }
                    Thread.sleep(900)
                    if (round == 0 && it == 0) shot("$chat-keyboard")
                    key(KeyEvent.KEYCODE_BACK)
                    waitUntil(5_000, "the keyboard gone") { !imeShown() }
                    Thread.sleep(900)
                }
                enter(null)
                Thread.sleep(1000)

                // Typing, the keyboard up.
                val f = bounds(null) ?: throw AssertionError("no composer ($chat)")
                tap(f.exactCenterX(), f.exactCenterY())
                waitUntil(5_000, "the keyboard") { imeShown() }
                Thread.sleep(1200)
                enter("typing")
                val words = "the archive fails on ci because the vendored slice is old "
                for (c in words) {
                    key(if (c == ' ') KeyEvent.KEYCODE_SPACE else KeyEvent.KEYCODE_A + (c - 'a'))
                    Thread.sleep(90)
                }
                Thread.sleep(600)
                enter(null)
                repeat(words.length) { key(KeyEvent.KEYCODE_DEL) }
                key(KeyEvent.KEYCODE_BACK)
                waitUntil(5_000, "the keyboard gone") { !imeShown() }
                Thread.sleep(1000)
            }
            scenario.onActivity { a -> a.window.removeOnFrameMetricsAvailableListener(listener) }
        }
        thread.quitSafely()
        val all = synchronized(frames) { frames.toList() }
        for (p in listOf("scroll", "keyboard", "typing")) {
            val fs = all.filter { it.phase == p }
            if (fs.isEmpty()) { println("JANK $chat $p frames=0"); continue }
            val ui = fs.map { it.ui }.sorted()
            fun pct(q: Double) = ui[((ui.size - 1) * q).toInt()]
            println(
                "JANK $chat $p frames=${fs.size} late=${fs.count { it.late }} (${"%.1f".format(100.0 * fs.count { it.late } / fs.size)}%) " +
                    "ui p50=${"%.1f".format(pct(0.5))} p90=${"%.1f".format(pct(0.9))} p99=${"%.1f".format(pct(0.99))} " +
                    "mean=${"%.1f".format(ui.average())} ui>16ms=${ui.count { it > 16.0 }} compositions=${passes[p] ?: 0}",
            )
        }
    }

    /** The screen, where adb can pull it once the app is gone. */
    private fun shot(name: String) {
        val label = InstrumentationRegistry.getArguments().getString("label") ?: "run"
        val dir = java.io.File(instrumentation.targetContext.getExternalFilesDir(null), "chat-jank").apply { mkdirs() }
        val f = java.io.File(dir, "$name.png")
        automation.takeScreenshot()?.let { b -> f.outputStream().use { b.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it) } }
        for (cmd in listOf("mkdir -p /data/local/tmp/chat-jank-$label", "cp ${f.path} /data/local/tmp/chat-jank-$label/")) {
            android.os.ParcelFileDescriptor.AutoCloseInputStream(automation.executeShellCommand(cmd)).use { it.readBytes() }
        }
    }

    // MARK: touch and keys

    private fun waitUntil(ms: Long, what: String, cond: () -> Boolean) {
        val end = SystemClock.uptimeMillis() + ms
        while (!cond()) {
            if (SystemClock.uptimeMillis() > end) throw AssertionError("timed out: $what")
            Thread.sleep(50)
        }
    }

    /** Where [t] is drawn; null finds the one text field. */
    private fun bounds(t: String?): Rect? {
        fun find(n: AccessibilityNodeInfo?, depth: Int): Rect? {
            if (n == null || depth > 40) return null
            if (if (t == null) n.isEditable else n.text?.toString()?.contains(t) == true) {
                val r = Rect()
                n.getBoundsInScreen(r)
                if (r.height() > 1) return r
            }
            for (c in 0 until n.childCount) find(n.getChild(c), depth + 1)?.let { return it }
            return null
        }
        if (android.os.Build.VERSION.SDK_INT >= 34) automation.clearCache()
        return automation.windows.firstNotNullOfOrNull { find(it.root, 0) }
    }

    private fun imeShown() = automation.windows.any { it.type == android.view.accessibility.AccessibilityWindowInfo.TYPE_INPUT_METHOD }

    private fun inject(action: Int, down: Long, x: Float, y: Float) {
        val ev = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, x, y, 0)
        ev.source = InputDevice.SOURCE_TOUCHSCREEN
        automation.injectInputEvent(ev, true)
        ev.recycle()
    }

    private fun tap(x: Float, y: Float) {
        val down = SystemClock.uptimeMillis()
        inject(MotionEvent.ACTION_DOWN, down, x, y)
        Thread.sleep(40)
        inject(MotionEvent.ACTION_UP, down, x, y)
    }

    /** A quick drag let go while moving: the list flings on. */
    private fun fling(fromY: Float, toY: Float) {
        val x = width * 0.5f
        val down = SystemClock.uptimeMillis()
        inject(MotionEvent.ACTION_DOWN, down, x, fromY)
        val steps = 10
        for (s in 1..steps) {
            Thread.sleep(12)
            inject(MotionEvent.ACTION_MOVE, down, x, fromY + (toY - fromY) * s / steps)
        }
        inject(MotionEvent.ACTION_UP, down, x, toY)
    }

    private fun key(code: Int) {
        val t = SystemClock.uptimeMillis()
        automation.injectInputEvent(KeyEvent(t, t, KeyEvent.ACTION_DOWN, code, 0), true)
        automation.injectInputEvent(KeyEvent(t, SystemClock.uptimeMillis(), KeyEvent.ACTION_UP, code, 0), true)
    }
}
