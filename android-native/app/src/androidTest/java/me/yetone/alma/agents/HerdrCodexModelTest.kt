package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.activity.compose.setContent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import me.yetone.alma.app.AlmaActivity
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.time.Instant

/** Switching the model of a Codex chat keeps the chat on screen: picking
 *  one flipped it to the terminal (X: @Tomyu_2034). A bare `/model` opens
 *  Alma's list, and a model Codex refuses is said and taken back. The
 *  stand-in Mac's Codex answers on its screen as 0.180 does. Mirrors iOS's
 *  HerdrCodexModelUITests; shots in codex-model-shots/. */
@RunWith(AndroidJUnit4::class)
class HerdrCodexModelTest {
    @get:Rule val rule = createEmptyComposeRule()

    private class Mac : Backend {
        val prompts = mutableListOf<String>()
        private val notes = mutableListOf<String>()
        // Codex writes a switch into its session at once; the Mac reads it there.
        @Volatile private var model = "gpt-6-sol"
        override val displayName = "Mac mini"
        override val isEncrypted = true
        private fun json(v: JsonValue) = HttpResponse(200, mapOf("content-type" to "application/json"), v.encoded())
        private fun arr(vararg v: JsonValue) = JsonValue.Arr(v.toList())
        private fun iso(secondsAgo: Long) = Instant.now().minusSeconds(secondsAgo).toString()

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse = when {
            path.startsWith("/api/herdr/info") -> json(JsonValue.of("online" to true))
            path.startsWith("/api/herdr/mutes") -> json(JsonValue.of("workspaces" to arr(), "tabs" to arr()))
            path.startsWith("/api/herdr/models") -> json(JsonValue.parse("""{"models":[{"id":"gpt-6-sol","label":"GPT-6 Sol"},{"id":"gpt-5.5","label":"GPT-5.5"},{"id":"gpt-gone","label":"GPT Gone"}],
                "efforts":["low","medium","high"],"launch":{"model":["--model","{model}"],"effort":["-c","model_reasoning_effort={effort}"]},"current":{"model":"gpt-6-sol","effort":"medium"}}""")!!)
            path.startsWith("/api/herdr/chat") -> json(JsonValue.of(
                "session_id" to "s-p3",
                "settings" to JsonValue.of("model" to model, "effort" to "medium"),
                "page" to JsonValue.of(
                    "start" to 0, "end" to 2000,
                    "items" to arr(
                        JsonValue.of("id" to "c1", "kind" to "user", "time" to iso(300), "text" to "Index the docs for search."),
                        JsonValue.of("id" to "c2", "kind" to "assistant", "time" to iso(240), "text" to "Done: every page is in the index."),
                    ),
                ),
            ))
            path.startsWith("/api/herdr/rpc") -> {
                val j = body?.let { JsonValue.parse(it) }
                val text = j?.get("params")?.get("text")?.string.orEmpty()
                when (j?.get("method")?.string) {
                    "agent.prompt" -> {
                        synchronized(prompts) {
                            prompts += text
                            val id = text.removePrefix("/model ").substringBefore(' ')
                            if (id != "gpt-gone") model = id
                            notes += if (id == "gpt-gone") "■ Model '$id' is unavailable. Use /model to see available\nmodels." else "• Model changed to $id medium for this session only"
                        }
                        json(JsonValue.of("result" to JsonValue.of("ok" to true)))
                    }
                    "pane.read" -> json(JsonValue.of("result" to JsonValue.of("read" to JsonValue.of(
                        "text" to synchronized(prompts) { (notes + "› Ask Codex to do anything").joinToString("\n\n") },
                    ))))
                    else -> json(JsonValue.of("result" to JsonValue.of("ok" to true)))
                }
            }
            else -> HttpResponse(404, mapOf("content-type" to "application/json"), """{"error":"Route not found"}""".toByteArray())
        }

        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")

        override suspend fun socket(path: String): BackendSocket {
            if (!path.startsWith("/ws/herdr?")) throw IllegalStateException("offline")
            val snapshot = JsonValue.of(
                "version" to "0.9.0",
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma", "tab_count" to 1))),
                "tabs" to JsonValue.Arr(listOf(JsonValue.of("tab_id" to "t3", "workspace_id" to "w1", "number" to 1, "label" to "Docs index", "agent_status" to "done"))),
                "panes" to JsonValue.Arr(listOf(JsonValue.of(
                    "pane_id" to "p3", "tab_id" to "t3", "workspace_id" to "w1", "agent" to "codex", "agent_status" to "done",
                    "cwd" to "/Users/me/alma", "turn_title" to "Index the docs for search",
                    "agent_session" to JsonValue.of("agent" to "codex", "kind" to "id", "value" to "s-p3"),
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

    private fun save(name: String) {
        rule.waitForIdle()
        Thread.sleep(700)
        val dir = instrumentation.targetContext.getExternalFilesDir("codex-model-shots")!!
        val bmp = instrumentation.uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun waitText(text: String, ms: Long = 15_000) =
        rule.waitUntil(ms) { rule.onAllNodes(hasText(text, substring = true)).fetchSemanticsNodes().isNotEmpty() }

    private val button = hasTestTag("agentPicker")

    /** The button names [model], and the chat's own field is still there. */
    private fun shows(model: String, what: String) {
        val named = button and (hasText(model, substring = true) or hasContentDescription(model, substring = true) or
            hasAnyDescendant(hasText(model, substring = true) or hasContentDescription(model, substring = true)))
        try {
            rule.waitUntil(8_000) { rule.onAllNodes(named, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty() }
        } catch (e: Throwable) {
            save("failed")
            throw AssertionError("$what: the button doesn't say $model", e)
        }
        assertEquals("$what: the chat gave way to the terminal", 1, rule.onAllNodes(hasSetTextAction()).fetchSemanticsNodes().size)
    }

    private fun pick(model: String) {
        rule.onNode(button).performClick()
        waitText(model, 5_000)
        rule.onAllNodes(hasText(model)).onLast().performClick()
    }

    private fun sent(mac: Mac) = synchronized(mac.prompts) { mac.prompts.toList() }

    @Test fun pickingAModelStaysInTheChat() {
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
            waitText("Index the docs for search.")
            rule.waitUntil(15_000) { rule.onAllNodes(button).fetchSemanticsNodes().isNotEmpty() }
            shows("GPT-6 Sol", "at first")

            pick("GPT-5.5")
            shows("GPT-5.5", "picked")
            Thread.sleep(3_000)
            shows("GPT-5.5", "a while later")
            save("1-picked")

            // Codex doesn't have this one: its words, and the model it stays on.
            pick("GPT Gone")
            waitText("is unavailable", 8_000)
            shows("GPT-5.5", "refused")
            save("2-refused")
            assertEquals(listOf("/model gpt-5.5", "/model gpt-gone"), sent(mac))

            rule.onNode(hasSetTextAction()).performTextInput("/model")
            rule.waitForIdle()
            rule.onAllNodes(hasContentDescription("Send")).onFirst().performClick()
            waitText("GPT-6 Sol", 5_000)
            save("3-list")
            assertEquals("a bare /model isn't sent", 2, sent(mac).size)
            rule.onAllNodes(hasText("GPT-6 Sol", substring = true)).onLast().performClick()
            shows("GPT-6 Sol", "picked from the list")
            save("4-back")
            assertTrue(sent(mac).last() == "/model gpt-6-sol")
        }
        agents.stop()
    }
}
