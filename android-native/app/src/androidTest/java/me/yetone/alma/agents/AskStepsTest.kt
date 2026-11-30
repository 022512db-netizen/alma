package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** Claude Code asking a few questions in a row: answering the first, here
 *  or in the computer's terminal, moves it on to the second with its status
 *  unchanged (blocked throughout), and the banner must show the second. */
@RunWith(AndroidJUnit4::class)
class AskStepsTest {
    @get:Rule val rule = createComposeRule()

    private val screens = listOf(
        """
         ←  ☐ Database  ☐ Tests  ✔ Submit  →

        Which database should the sync use?

        ❯ 1. SQLite
          2. Postgres
          3. Type something.
          4. Chat about this

        Enter to select · Tab/Arrow keys to navigate · Esc to cancel
        """.trimIndent(),
        """
         ←  ☒ Database  ☐ Tests  ✔ Submit  →

        Run the tests before each sync?

        ❯ 1. Every time
          2. Never
          3. Type something.
          4. Chat about this

        Enter to select · Tab/Arrow keys to navigate · Esc to cancel
        """.trimIndent(),
    )

    /** The computer: p1 asks the first question until Enter (or a digit)
     *  reaches it, or `stage` is moved on as if answered in the terminal. */
    private inner class FakeMac : Backend {
        @Volatile var stage = 0
        val sent = mutableListOf<String>()
        override val displayName = "Mac mini"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val call = body?.let { JsonValue.parse(it) }
            val result: JsonValue = when (call?.get("method")?.string) {
                "pane.read" -> {
                    val text = screens[stage]
                    val row = text.lines().indexOfFirst { "❯" in it }
                    JsonValue.Obj(mapOf("read" to JsonValue.Obj(mapOf(
                        "text" to JsonValue.Str(text),
                        "cursor" to JsonValue.Obj(mapOf("row" to JsonValue.Num(row.toDouble()), "col" to JsonValue.Num(2.0), "visible" to JsonValue.Bool(true))),
                    ))))
                }
                "pane.send_keys" -> {
                    val keys = call["params"]?.get("keys")?.array.orEmpty().mapNotNull { it.string }
                    synchronized(sent) { sent += keys }
                    if ("enter" in keys) stage = 1
                    JsonValue.Null
                }
                "pane.send_text" -> {
                    val text = call["params"]?.get("text")?.string ?: ""
                    synchronized(sent) { sent += text }
                    if (text.firstOrNull()?.isDigit() == true) stage = 1
                    JsonValue.Null
                }
                else -> JsonValue.Null
            }
            return HttpResponse(200, mapOf("content-type" to "application/json"), JsonValue.Obj(mapOf("result" to result)).encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> = error("no streams here")
        override suspend fun socket(path: String): BackendSocket = error("no sockets here")
        override suspend fun shutdown() {}
    }

    private val pane = HerdrPane(
        id = "w1:p1", workspaceID = "w1", tabID = "w1:t1", cwd = "/tmp/sync", agent = "claude",
        title = "Sync", agentStatus = AgentStatus.Blocked, sessionAgent = "claude", sessionKind = null,
        blockedKind = "ask",
    )

    private fun show(mac: FakeMac) {
        val agents = AgentsModel(mac, CoroutineScope(SupervisorJob() + Dispatchers.Main))
        val app = AppModel()
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app) { ProvideGlass {
                Box(Modifier.fillMaxSize().statusBarsPadding(), contentAlignment = Alignment.BottomCenter) {
                    AgentPromptBanner(agents, pane)
                }
            } }
        }
    }

    private fun save(name: String) {
        rule.waitForIdle()
        Thread.sleep(500)
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("ask-steps-shots")!!
        val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun answeredHere() {
        val mac = FakeMac()
        show(mac)
        rule.waitUntil(10_000) { rule.onAllNodes(hasText("Which database should the sync use?", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        save("ask-1-first")
        rule.onNodeWithText("SQLite", substring = true).performClick()
        rule.waitUntil(10_000) { rule.onAllNodes(hasText("Run the tests before each sync?", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        rule.waitUntil(5_000) { rule.onAllNodes(hasText("Every time", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        assertEquals(0, rule.onAllNodes(hasText("SQLite", substring = true)).fetchSemanticsNodes().size)
        assertEquals(1, mac.stage)
        save("ask-2-second")
    }

    @Test fun answeredOnTheMac() {
        val mac = FakeMac()
        show(mac)
        rule.waitUntil(10_000) { rule.onAllNodes(hasText("Which database should the sync use?", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        Thread.sleep(1000)
        mac.stage = 1
        rule.waitUntil(6_000) { rule.onAllNodes(hasText("Run the tests before each sync?", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        assertEquals(0, rule.onAllNodes(hasText("SQLite", substring = true)).fetchSemanticsNodes().size)
        save("ask-3-mac")
    }
}
