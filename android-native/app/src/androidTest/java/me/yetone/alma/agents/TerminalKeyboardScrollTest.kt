package me.yetone.alma.agents

import android.view.View
import android.view.ViewGroup
import androidx.activity.compose.setContent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ReceiveChannel
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.util.Collections

/** An agent's terminal, live at its bottom, while the phone's keyboard goes
 *  up and comes down: the pane is asked to be as tall as the rows above
 *  the keyboard, then given its own height back. Every frame drawn keeps
 *  the screen's last line in sight — it never jumps to the top and scrolls
 *  back down (X: @Orz_C). */
@RunWith(AndroidJUnit4::class)
class TerminalKeyboardScrollTest {
    @get:Rule val rule = createEmptyComposeRule()

    /** A shell's transcript of 300 lines in a pane 80 rows tall: the screen
     *  is its last `rows` lines, pushed again whenever the phone asks for a
     *  size or gives it back, as herdr's resize does. */
    private class Mac : Backend {
        val transcript = (0 until 300).map { String.format("scr %03d ", it) + "·".repeat(it % 20) }
        val ownRows = 80
        @Volatile var rows = ownRows
        val sizes: MutableList<String> = Collections.synchronizedList(mutableListOf())
        override val displayName = "test"
        override val isEncrypted = false
        fun screen(r: Int) = transcript.takeLast(r).joinToString("\n")
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val json = body?.let { JsonValue.parse(it) }
            val out = when (json?.get("method")?.string) {
                "pane.read" -> JsonValue.of("result" to JsonValue.of("read" to JsonValue.of("text" to screen(rows))))
                "pane.layout" -> JsonValue.of("result" to JsonValue.of("layout" to JsonValue.of("panes" to JsonValue.Arr(listOf(
                    JsonValue.of("pane_id" to "p1", "rect" to JsonValue.of("width" to 60, "height" to rows)),
                )))))
                else -> JsonValue.of("result" to JsonValue.Null)
            }
            return HttpResponse(200, mapOf("content-type" to "application/json"), out.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket {
            if (!path.startsWith("/ws/herdr/screen")) throw IllegalStateException("offline")
            return object : BackendSocket {
                val ch = Channel<SocketMessage>(Channel.UNLIMITED)
                var seq = 0
                fun push() {
                    seq += 1
                    val m = JsonValue.of("type" to "screen", "seq" to seq, "cols" to 60, "rows" to rows, "read" to JsonValue.of("text" to screen(rows)))
                    ch.trySend(SocketMessage.Text(m.text))
                }
                init { push() }
                override val messages: ReceiveChannel<SocketMessage> get() = ch
                override suspend fun send(text: String) {
                    val j = JsonValue.parse(text) ?: return
                    when (j["type"]?.string) {
                        "size" -> rows = j["rows"]?.double?.toInt() ?: rows
                        "release" -> rows = ownRows
                        else -> return
                    }
                    sizes.add(text)
                    push()
                }
                override suspend fun close() { ch.close() }
            }
        }
        override suspend fun shutdown() {}
    }

    /** What one drawn frame showed: the top and bottom `scr` lines in sight. */
    private data class Frame(val top: Int, val bottom: Int)

    private fun composeRoot(v: View): ViewRootForTest? {
        if (v is ViewRootForTest) return v
        if (v is ViewGroup) for (i in 0 until v.childCount) composeRoot(v.getChildAt(i))?.let { return it }
        return null
    }

    private fun frame(root: ViewRootForTest): Frame? {
        val seen = mutableListOf<Int>()
        fun walk(n: SemanticsNode) {
            val t = n.config.getOrNull(SemanticsProperties.Text)?.joinToString("")
            if (t != null && t.startsWith("scr ") && n.boundsInRoot.height > 1f) t.substring(4, 7).toIntOrNull()?.let { seen += it }
            n.children.forEach(::walk)
        }
        walk(root.semanticsOwner.unmergedRootSemanticsNode)
        if (seen.isEmpty()) return null
        return Frame(seen.min(), seen.max())
    }

    /** Waits `ms` while the test's clock runs frames: the composition
     *  (effects, a tap's double-tap wait) runs on that clock, not on sleeps. */
    private fun pump(ms: Long) {
        val end = System.currentTimeMillis() + ms
        rule.waitUntil(ms + 5_000) { System.currentTimeMillis() >= end }
    }

    @Test fun keyboardUpAndDownKeepsTheBottomInSight() {
        val mac = Mac()
        val app = AppModel()
        app.useBackendForTesting(mac)
        val pane = HerdrPane("p1", "w1", "t1", "/Users/me/alma", "shell", "zsh", AgentStatus.Idle, null, null)
        val shell = InstrumentationRegistry.getInstrumentation().uiAutomation
        // The emulator has a hardware keyboard: show the soft one anyway.
        shell.executeShellCommand("settings put secure show_ime_with_hard_keyboard 1").close()
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            val frames: MutableList<Frame> = Collections.synchronizedList(mutableListOf())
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
            rule.waitUntil(15_000) { rule.onAllNodes(hasText("scr 299", substring = true)).fetchSemanticsNodes().isNotEmpty() }
            pump(1000)
            // Each frame, before it is laid out: what the frame before it put
            // on screen.
            scenario.onActivity { a ->
                val root = composeRoot(a.window.decorView)!!
                recording.set(true)
                val c = android.view.Choreographer.getInstance()
                val cb = object : android.view.Choreographer.FrameCallback {
                    override fun doFrame(t: Long) {
                        if (!recording.get()) return
                        frame(root)?.let { frames.add(it) }
                        c.postFrameCallback(this)
                    }
                }
                c.postFrameCallback(cb)
            }
            // Up: a tap on the screen brings the keyboard, and the pane is
            // asked for the rows above it.
            rule.onRoot().performTouchInput { click(center) }
            rule.waitUntil(10_000) { mac.sizes.any { it.contains("\"size\"") } }
            pump(1500)
            val upRows = mac.rows
            // Down: another tap puts it away, and the pane its own height back.
            rule.onRoot().performTouchInput { click(Offset(centerX, height * 0.25f)) }
            rule.waitUntil(10_000) { mac.sizes.any { it.contains("release") } }
            pump(1500)
            scenario.onActivity { recording.set(false) }
            val seen = synchronized(frames) { frames.toList() }
            // Runs of the same frame: "top-bottom×frames".
            val runs = mutableListOf<Pair<Frame, Int>>()
            seen.forEach { f -> if (runs.lastOrNull()?.first == f) runs[runs.size - 1] = f to runs.last().second + 1 else runs += f to 1 }
            println("TERMKBD rows up=$upRows sizes=${mac.sizes}")
            println("TERMKBD frames=" + runs.joinToString(" ") { (f, n) -> "${f.top}-${f.bottom}×$n" })
            assertTrue("the keyboard never asked for a size: ${mac.sizes}", upRows < mac.ownRows)
            val lost = seen.filter { it.bottom != 299 }
            assertTrue("frames drawn without the last line, scrolled up to the top: " + lost.distinct().joinToString(" ") { "${it.top}-${it.bottom}" }, lost.isEmpty())
        }
    }
}
