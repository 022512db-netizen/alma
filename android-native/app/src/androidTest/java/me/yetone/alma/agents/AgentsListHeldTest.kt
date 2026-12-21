package me.yetone.alma.agents

import android.graphics.Bitmap
import android.os.SystemClock
import android.util.Log
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.NavPath
import me.yetone.alma.design.NavStack
import me.yetone.alma.design.Theme
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** PM-382: the agents list under an open page doesn't recompose on herdr
 *  ticks, still looks as it did, and catches up once it's back on top. */
@RunWith(AndroidJUnit4::class)
class AgentsListHeldTest {
    @get:Rule val rule = createComposeRule()

    private object NoBackend : Backend {
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse = throw IllegalStateException("offline")
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    private val tabs = 480

    /** Tab i's agent: every 5th waits on you, every 3rd works, the rest are done. */
    private fun snapshot(round: Int, firstLabel: String = "Chat 0") = HerdrSnapshot.from(
        JsonValue.of(
            "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma"))),
            "tabs" to JsonValue.Arr(
                (0 until tabs).map { i ->
                    val status = if (i % 5 == 0) "blocked" else if (i % 3 == 0) "working" else "done"
                    JsonValue.of("tab_id" to "t$i", "workspace_id" to "w1", "label" to if (i == 0) firstLabel else "Chat $i", "agent_status" to status)
                },
            ),
            "panes" to JsonValue.Arr(
                (0 until tabs).map { i ->
                    val status = if (i % 5 == 0) "blocked" else if (i % 3 == 0) "working" else "done"
                    // Another agent at work: its turn title moves each round.
                    val title = if (i == 7) "Step $round" else "Turn $i"
                    JsonValue.of(
                        "pane_id" to "p$i", "workspace_id" to "w1", "tab_id" to "t$i", "agent" to "claude",
                        "agent_status" to status, "turn_title" to title, "cwd" to "/Users/me/alma",
                        "last_active" to 1_765_000_000_000L - i * 60_000L,
                    )
                },
            ),
        ),
    )

    private fun shot(name: String) {
        rule.waitForIdle()
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("agents-held")!!
        val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    /** Ten herdr ticks: the list's bodies and the main thread's time for them. */
    private fun ticks(model: AgentsModel, from: Int): Pair<Int, Long> {
        // One tick first: the list lets go of what it read last live.
        rule.runOnIdle { model.devShow(snapshot(from)) }
        rule.waitForIdle()
        // Parsed off the main thread, as /ws/herdr's are.
        val snaps = (1..10).map { snapshot(from + it) }
        val before = AgentsHomeStats.bodies
        var t0 = 0L
        rule.runOnIdle { t0 = SystemClock.currentThreadTimeMillis() }
        var cpu = 0L
        for (s in snaps) {
            rule.runOnIdle { model.devShow(s) }
            rule.waitForIdle()
            rule.runOnIdle { cpu = SystemClock.currentThreadTimeMillis() }
        }
        return (AgentsHomeStats.bodies - before) to (cpu - t0)
    }

    @Test fun heldUnderAnOpenPage() {
        val app = AppModel()
        val path = NavPath()
        var dark by mutableStateOf(false)
        lateinit var model: AgentsModel
        rule.setContent {
            val scope = rememberCoroutineScope()
            model = remember { AgentsModel(NoBackend, scope).also { it.devShow(snapshot(0)); app.devUseAgents(it) } }
            CompositionLocalProvider(LocalDark provides dark, LocalApp provides app) {
                NavStack(path, root = { AgentsHomeView() }) { id ->
                    Box(Modifier.fillMaxSize().background(Theme.Surface.background)) { Text(id) }
                }
            }
        }
        rule.waitForIdle()
        val (liveBodies, liveCpu) = ticks(model, 100)

        rule.runOnIdle { path.push("page") }
        rule.waitForIdle()
        rule.mainClock.advanceTimeBy(1000)
        rule.waitForIdle()
        val (heldBodies, heldCpu) = ticks(model, 200)
        Log.i("AGENTLIST", "live: $liveBodies bodies ${liveCpu}ms; held: $heldBodies bodies ${heldCpu}ms")
        assertTrue("live list recomposes ($liveBodies)", liveBodies >= 10)
        assertEquals("held list recomposed", 0, heldBodies)

        // Renamed while held: shows once back, after the slide.
        val renamed = snapshot(300, firstLabel = "Renamed while away")
        rule.runOnIdle { model.devShow(renamed) }
        rule.waitForIdle()
        rule.runOnIdle { path.pop() }
        rule.waitForIdle()
        rule.mainClock.advanceTimeBy(1000)
        rule.waitForIdle()
        assertTrue(rule.onAllNodesWithText("Renamed while away", substring = true).fetchSemanticsNodes().isNotEmpty())

        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            shot("agents-held-$scheme")
        }
    }
}
