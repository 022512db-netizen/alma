package me.yetone.alma.agents

import androidx.activity.compose.setContent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** An agent's terminal screen a little taller than the phone: a short
 *  scroll up reaches its top, which reads the lines above it from the Mac.
 *  They arrive while the finger is still down (or the fling still runs),
 *  and the reader must stay on the lines they scrolled to — not be thrown
 *  to the top of the history (X: @Orz_C). */
@RunWith(AndroidJUnit4::class)
class TerminalHistoryScrollTest {
    @get:Rule val rule = createEmptyComposeRule()

    /** A Mac whose pane keeps 1500 lines above an 80-line screen. Its
     *  reads of them wait for `gate` (opened from the start unless asked). */
    private class Mac(held: Boolean) : Backend {
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>().apply { if (!held) complete(Unit) }
        val screen = (0 until 80).map { String.format("scr %02d ", it) + "·".repeat(it % 20) }
        val above = (0 until 1500).map { String.format("hist %04d", it) }
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val json = body?.let { JsonValue.parse(it) }
            val params = json?.get("params")
            val out = if (json?.get("method")?.string == "pane.read") {
                val text = if (params?.get("source")?.string == "recent") {
                    gate.await()
                    (above + screen).takeLast(params["lines"]?.double?.toInt() ?: 500).joinToString("\n")
                } else screen.joinToString("\n")
                JsonValue.of("result" to JsonValue.of("read" to JsonValue.of("text" to text)))
            } else JsonValue.of("result" to JsonValue.Null)
            return HttpResponse(200, mapOf("content-type" to "application/json"), out.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    private fun open(held: Boolean = false, body: (Mac) -> Unit) {
        val mac = Mac(held)
        val app = AppModel()
        app.useBackendForTesting(mac)
        val pane = HerdrPane("p1", "w1", "t1", "/Users/me/alma", "shell", "zsh", AgentStatus.Idle, null, null)
        ActivityScenario.launch(AlmaActivity::class.java).use { scenario ->
            scenario.onActivity { a ->
                a.setContent {
                    CompositionLocalProvider(LocalApp provides app) {
                        val scope = rememberCoroutineScope()
                        val agents = remember { AgentsModel(mac, scope) }
                        AgentScreenView(agents, pane)
                    }
                }
            }
            rule.waitUntil(15_000) { rule.onAllNodes(hasText("scr 79", substring = true)).fetchSemanticsNodes().isNotEmpty() }
            rule.waitForIdle()
            body(mac)
        }
    }

    /** The topmost `scr`/`hist` line on screen (lines scrolled out of view
     *  are clipped to nothing). */
    private fun topLine(): String {
        val nodes = rule.onAllNodes(hasText("scr ", substring = true) or hasText("hist ", substring = true)).fetchSemanticsNodes()
        return nodes.filter { it.boundsInRoot.height > 1f }
            .minByOrNull { it.boundsInRoot.top }
            ?.let { n -> n.config.getOrNull(SemanticsProperties.Text)?.joinToString("")?.take(9) } ?: "none"
    }

    private fun historyShown() =
        rule.onAllNodes(hasText("hist ", substring = true)).fetchSemanticsNodes().isNotEmpty()

    /** The screen's own lines, or the last few read above them: not the
     *  top of a read (hist 1080 for 500 lines, hist 0000 for all of them). */
    private fun kept(top: String) = top.startsWith("scr ") || top.startsWith("hist 149")

    @Test fun historyArrivingUnderAHeldFingerKeepsThePlace() = open(held = true) { mac ->
        // Down to the top of the screen, slowly, and the finger stays there
        // while the lines above arrive.
        rule.onRoot().performTouchInput {
            down(Offset(centerX, height * 0.3f))
            repeat(60) { moveBy(Offset(0f, 40f)) }
        }
        rule.waitForIdle()
        mac.gate.complete(Unit)
        rule.waitUntil(10_000) { historyShown() }
        rule.waitForIdle()
        Thread.sleep(500)
        rule.waitForIdle()
        val held = topLine()
        println("TERMSCROLL held top=$held")
        rule.onRoot().performTouchInput { moveBy(Offset.Zero, delayMillis = 300); up() }
        rule.waitForIdle()
        Thread.sleep(1000)
        rule.waitForIdle()
        val after = topLine()
        println("TERMSCROLL held-up top=$after")
        assertTrue("finger down: thrown up into the history (top line $held)", kept(held))
        assertTrue("finger up: thrown up into the history (top line $after)", kept(after))
    }

    @Test fun historyArrivingInAFlickKeepsThePlace() = open {
        rule.onRoot().performTouchInput { swipeDown(height * 0.3f, height * 0.8f, durationMillis = 120) }
        rule.waitUntil(10_000) { historyShown() }
        rule.waitForIdle()
        Thread.sleep(1500)
        rule.waitForIdle()
        val top = topLine()
        println("TERMSCROLL flick top=$top")
        assertTrue("thrown up into the history (top line $top)", kept(top))
    }
}
