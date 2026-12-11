package me.yetone.alma.agents

import android.os.SystemClock
import android.view.InputDevice
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import androidx.activity.compose.setContent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ReceiveChannel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.app.MainActivity
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.util.Collections

/** A long conversation with a working agent in the terminal, the keyboard
 *  up: a slow drag moves the text with the finger, a frame at a time — no
 *  jumps over whole stretches of it, no snapping back — while the agent
 *  keeps drawing its spinner and new lines, and the lines above the screen
 *  are read and put back (X: @Orz_C). And the keyboard going up or down
 *  never draws a frame without the screen's text. */
@RunWith(AndroidJUnit4::class)
class TerminalKeyboardDragTest {
    /** An agent at work in a pane 60 rows tall with 3000 lines above: its
     *  transcript grows a line a second and the spinner on its last row
     *  turns every 120 ms, pushed as herdr pushes the screen. */
    private class Mac : Backend {
        @Volatile var lines = 30000
        @Volatile var spin = 0
        val ownRows = 60
        @Volatile var rows = ownRows
        /** Until when a resize has the agent redrawing: agy clears its
         *  screen and prints it all again, and herdr pushes what's there. */
        @Volatile var tornUntil = 0L
        val sizes: MutableList<String> = Collections.synchronizedList(mutableListOf())
        val reads: MutableList<Int> = Collections.synchronizedList(mutableListOf())
        override val displayName = "test"
        override val isEncrypted = false
        fun line(k: Int) = String.format("L%05d ", k) + "·".repeat(k % 17)
        fun footer() = listOf("╭──────────╮", "│ > " + "|/-\\"[spin % 4] + " working  │", "╰──────────╯")
        fun screen(r: Int) = ((lines - (r - 3) until lines).map(::line) + footer()).joinToString("\n")
        fun recent(n: Int) = ((max(0, lines - (n - 3)) until lines).map(::line) + footer()).joinToString("\n")
        private fun max(a: Int, b: Int) = if (a > b) a else b
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val json = body?.let { JsonValue.parse(it) }
            val params = json?.get("params")
            val out = when (json?.get("method")?.string) {
                "pane.read" -> {
                    val text = if (params?.get("source")?.string == "recent") {
                        val n = params["lines"]?.double?.toInt() ?: 500
                        reads += n
                        // Over the relay a read takes a while.
                        delay(250)
                        recent(n)
                    } else screen(rows)
                    JsonValue.of("result" to JsonValue.of("read" to JsonValue.of("text" to text)))
                }
                "pane.get" -> JsonValue.of("result" to JsonValue.of("pane" to JsonValue.of(
                    "agent" to "agy", "scroll" to JsonValue.of("max_offset_from_bottom" to 30000),
                )))
                "pane.layout" -> JsonValue.of("result" to JsonValue.of("layout" to JsonValue.of("panes" to JsonValue.Arr(listOf(
                    JsonValue.of("pane_id" to "p1", "rect" to JsonValue.of("width" to 50, "height" to rows)),
                )))))
                else -> JsonValue.of("result" to JsonValue.Null)
            }
            return HttpResponse(200, mapOf("content-type" to "application/json"), out.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        override suspend fun socket(path: String): BackendSocket {
            if (!path.startsWith("/ws/herdr/screen")) throw IllegalStateException("offline")
            return object : BackendSocket {
                val ch = Channel<SocketMessage>(Channel.UNLIMITED)
                var seq = 0
                @Synchronized fun push() {
                    seq += 1
                    val torn = System.nanoTime() < tornUntil
                    val text = if (torn) (List(rows - 3) { "" } + footer()).joinToString("\n") else screen(rows)
                    val m = JsonValue.of("type" to "screen", "seq" to seq, "cols" to 50, "rows" to rows, "read" to JsonValue.of("text" to text))
                    ch.trySend(SocketMessage.Text(m.text))
                }
                init {
                    push()
                    scope.launch {
                        var t = 0
                        while (true) {
                            delay(120)
                            t += 1
                            spin += 1
                            if (t % 8 == 0) lines += 1
                            push()
                        }
                    }
                }
                override val messages: ReceiveChannel<SocketMessage> get() = ch
                override suspend fun send(text: String) {
                    val j = JsonValue.parse(text) ?: return
                    when (j["type"]?.string) {
                        "size" -> rows = j["rows"]?.double?.toInt() ?: rows
                        "release" -> rows = ownRows
                        else -> return
                    }
                    sizes.add(text)
                    tornUntil = System.nanoTime() + 250_000_000L
                    push()
                    scope.launch { delay(270); push() }
                }
                override suspend fun close() { ch.close() }
            }
        }
        override suspend fun shutdown() { scope.cancel() }
    }

    /** One drawn frame: the topmost and bottommost transcript lines in
     *  sight, and how many lines of the screen were drawn at all. */
    private data class Frame(val top: Int, val bottom: Int, val drawn: Int, val at: Long = 0, val finger: Boolean = false) {
        fun same(o: Frame) = top == o.top && bottom == o.bottom && drawn == o.drawn
    }

    private fun composeRoot(v: View): ViewRootForTest? {
        if (v is ViewRootForTest) return v
        if (v is ViewGroup) for (i in 0 until v.childCount) composeRoot(v.getChildAt(i))?.let { return it }
        return null
    }

    private fun frame(root: ViewRootForTest, viewTop: Float, viewBottom: Float): Frame {
        val seen = mutableListOf<Int>()
        var drawn = 0
        fun walk(n: SemanticsNode) {
            val t = n.config.getOrNull(SemanticsProperties.Text)?.joinToString("")
            if (t != null && n.boundsInRoot.height > 1f && n.boundsInRoot.top >= viewTop && n.boundsInRoot.bottom <= viewBottom) {
                if (t.startsWith("L")) t.substring(1, 6).toIntOrNull()?.let { seen += it; drawn += 1 }
                else if (t.startsWith("│ >") || t.startsWith("╭") || t.startsWith("╰")) drawn += 1
            }
            n.children.forEach(::walk)
        }
        walk(root.semanticsOwner.unmergedRootSemanticsNode)
        if (seen.isEmpty()) return Frame(-1, -1, drawn)
        return Frame(seen.min(), seen.max(), drawn)
    }

    private val instrumentation get() = InstrumentationRegistry.getInstrumentation()
    private val automation get() = instrumentation.uiAutomation
    private val height get() = instrumentation.targetContext.resources.displayMetrics.heightPixels.toFloat()
    private val width get() = instrumentation.targetContext.resources.displayMetrics.widthPixels.toFloat()

    private fun inject(action: Int, down: Long, x: Float, y: Float) {
        val ev = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, x, y, 0)
        ev.source = InputDevice.SOURCE_TOUCHSCREEN
        automation.injectInputEvent(ev, true)
        ev.recycle()
    }

    /** A finger set down, rested [restFirst] ms (still, as a thumb lands),
     *  then carried [dy] px at an even pace over [ms], held a moment so it
     *  doesn't fling, and lifted. */
    private val fingerDown = java.util.concurrent.atomic.AtomicBoolean(false)

    private fun drag(x: Float, y: Float, dy: Float, ms: Long, restFirst: Long = 0) {
        val down = SystemClock.uptimeMillis()
        fingerDown.set(true)
        inject(MotionEvent.ACTION_DOWN, down, x, y)
        val restEnd = down + restFirst
        while (SystemClock.uptimeMillis() < restEnd) { Thread.sleep(16); inject(MotionEvent.ACTION_MOVE, down, x, y) }
        val steps = (ms / 16).coerceAtLeast(1)
        for (s in 1..steps) {
            Thread.sleep(16)
            inject(MotionEvent.ACTION_MOVE, down, x, y + dy * s / steps)
        }
        repeat(15) { Thread.sleep(16); inject(MotionEvent.ACTION_MOVE, down, x, y + dy) }
        inject(MotionEvent.ACTION_UP, down, x, y + dy)
        fingerDown.set(false)
    }

    private fun tap(x: Float, y: Float) {
        val down = SystemClock.uptimeMillis()
        inject(MotionEvent.ACTION_DOWN, down, x, y)
        Thread.sleep(40)
        inject(MotionEvent.ACTION_UP, down, x, y)
    }

    private var scenarioRef: ActivityScenario<MainActivity>? = null
    private fun imeShown(): Boolean {
        var up = false
        scenarioRef?.onActivity { a ->
            up = androidx.core.view.ViewCompat.getRootWindowInsets(a.window.decorView)
                ?.isVisible(androidx.core.view.WindowInsetsCompat.Type.ime()) == true
        }
        return up
    }

    private fun waitUntil(ms: Long, what: String, cond: () -> Boolean) {
        val end = SystemClock.uptimeMillis() + ms
        while (!cond()) {
            if (SystemClock.uptimeMillis() > end) throw AssertionError("timed out: $what")
            Thread.sleep(50)
        }
    }

    @Test fun aSlowDragWithTheKeyboardUpMovesWithTheFinger() {
        val mac = Mac()
        val app = AppModel()
        app.useBackendForTesting(mac)
        val pane = HerdrPane("p1", "w1", "t1", "/Users/me/alma", "agy", "agy", AgentStatus.Working, null, null)
        // The emulator has a hardware keyboard: show the soft one anyway.
        automation.executeShellCommand("settings put secure show_ime_with_hard_keyboard 1").close()
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            scenarioRef = scenario
            val frames: MutableList<Pair<String, Frame>> = Collections.synchronizedList(mutableListOf())
            val phaseRef = java.util.concurrent.atomic.AtomicReference("open")
            val recording = java.util.concurrent.atomic.AtomicBoolean(false)
            scenario.onActivity { a ->
                a.setContent {
                    CompositionLocalProvider(LocalApp provides app) {
                        val scope = rememberCoroutineScope()
                        val agents = remember { AgentsModel(mac, scope) }
                        AgentScreenView(agents, pane)
                    }
                }
            }
            var root: ViewRootForTest? = null
            waitUntil(15_000, "the screen") {
                var ok = false
                scenario.onActivity { a ->
                    root = composeRoot(a.window.decorView)
                    ok = root?.let { frame(it, 0f, height).top } ?: -1 > 0
                }
                ok
            }
            Thread.sleep(1500)
            scenario.onActivity { a ->
                val r = root!!
                recording.set(true)
                // What each frame draws, above the keyboard: read as it is
                // drawn, after its layout.
                a.window.decorView.viewTreeObserver.addOnDrawListener {
                    if (!recording.get()) return@addOnDrawListener
                    // Compose lays out in its own draw, after this: as it will.
                    r.measureAndLayoutForTest()
                    val visible = android.graphics.Rect()
                    a.window.decorView.getWindowVisibleDisplayFrame(visible)
                    frames.add(phaseRef.get() to frame(r, 0f, visible.bottom.toFloat()).copy(at = System.nanoTime(), finger = fingerDown.get()))
                }
            }
            // The keyboard up, with a tap on the screen.
            phaseRef.set("kbd-up")
            tap(width * 0.5f, height * 0.4f)
            waitUntil(8_000, "the keyboard") { imeShown() }
            Thread.sleep(1500)
            // Down and up again at the live screen: each resizes the pane,
            // and the agent's redraw is pushed half done.
            phaseRef.set("kbd-down0")
            tap(width * 0.5f, height * 0.2f)
            waitUntil(8_000, "the keyboard away") { !imeShown() }
            Thread.sleep(1500)
            phaseRef.set("kbd-up1")
            tap(width * 0.5f, height * 0.4f)
            waitUntil(8_000, "the keyboard") { imeShown() }
            Thread.sleep(1500)
            // Reading back: slow drags down, the first starting from a rest.
            for (i in 0 until 4) {
                phaseRef.set("down$i")
                drag(width * 0.5f, height * 0.15f, height * 0.3f, 1400, restFirst = if (i == 0) 250 else 60)
                Thread.sleep(700)
            }
            // And back towards the end.
            for (i in 0 until 5) {
                phaseRef.set("up$i")
                drag(width * 0.5f, height * 0.45f, -height * 0.3f, 1400, restFirst = 60)
                Thread.sleep(700)
            }
            // Quick flicks up through the history: the reads grow to 2000
            // and 8000 lines, and the frames keep coming.
            for (i in 0 until 12) {
                phaseRef.set("flick$i")
                drag(width * 0.5f, height * 0.1f, height * 0.4f, 120)
                Thread.sleep(600)
            }
            phaseRef.set("settle")
            Thread.sleep(1500)
            phaseRef.set("kbd-down")
            tap(width * 0.5f, height * 0.2f)
            waitUntil(8_000, "the keyboard away") { !imeShown() }
            Thread.sleep(1500)
            phaseRef.set("kbd-up2")
            tap(width * 0.5f, height * 0.4f)
            waitUntil(8_000, "the keyboard") { imeShown() }
            Thread.sleep(1500)
            scenario.onActivity { recording.set(false) }
            val seen = synchronized(frames) { frames.toList() }
            println("TERMDRAG sizes=${mac.sizes} reads=${mac.reads}")
            // Runs of the same frame, per phase.
            seen.groupBy { it.first }.forEach { (p, fs) ->
                val runs = mutableListOf<Pair<Frame, Int>>()
                fs.forEach { (_, f) -> if (runs.lastOrNull()?.first?.same(f) == true) runs[runs.size - 1] = f to runs.last().second + 1 else runs += f to 1 }
                val gap = fs.zipWithNext().maxOfOrNull { (a, b) -> b.second.at - a.second.at }?.div(1_000_000) ?: 0
                println("TERMDRAG $p maxgap=${gap}ms frames=${fs.size} " + runs.take(40).joinToString(" ") { (f, n) -> "${f.top}-${f.bottom}/${f.drawn}×$n" })
            }
            // Under the finger, the top line moves with it, at most a few
            // lines a frame, and only the finger's way. (Once it lifts, back
            // at the bottom, the live screen takes the history's place.)
            val jumps = mutableListOf<String>()
            seen.zipWithNext().forEach { (a, b) ->
                if (a.first != b.first || !a.first.startsWith("down") && !a.first.startsWith("up")) return@forEach
                if (!a.second.finger || !b.second.finger) return@forEach
                if (a.second.top < 0 || b.second.top < 0) return@forEach
                // Lines come into sight at one edge without the text moving
                // (the history filling the top): a move shows at both edges.
                val dt = b.second.top - a.second.top
                val db = b.second.bottom - a.second.bottom
                val d = if (kotlin.math.abs(dt) <= kotlin.math.abs(db)) dt else db
                val wrong = if (a.first.startsWith("down")) d > 1 else d < -1
                if (kotlin.math.abs(d) > 6 || wrong) jumps += "${a.first}: ${a.second.top}-${a.second.bottom}→${b.second.top}-${b.second.bottom}"
            }
            println("TERMDRAG jumps=$jumps")
            // The conversation never leaves the screen as the keyboard goes
            // up or down: not while the agent draws it again for the new size.
            val blank = seen.filter { it.first.startsWith("kbd") && it.second.top < 0 }
            println("TERMDRAG blank=${blank.size}")
            mac.scope.cancel()
            assertTrue("the text jumped under a slow drag: $jumps", jumps.isEmpty())
            assertTrue("frames drawn without the screen while the keyboard moved: ${blank.size}", blank.isEmpty())
        }
    }
}
