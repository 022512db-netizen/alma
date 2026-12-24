package me.yetone.alma.chat

import android.content.Intent
import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.time.LocalDateTime
import java.time.ZoneId
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import me.yetone.alma.agents.AgentPaneView
import me.yetone.alma.agents.AgentsModel
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.personal.LocalPersonalChat
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A greeting at Christmas: the reply hangs a stocking where its marker is,
 * it snows over the chat and settles on the composer, on Christmas only. The app's own clock runs
 * here (no test rule), so the snow is seen falling; the device's animations
 * must be on. iOS: ChristmasTests.testAGreetingAtChristmasSnows.
 */
@RunWith(AndroidJUnit4::class)
class ChristmasShotTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val dir: File get() = instrumentation.targetContext.getExternalFilesDir("christmas")!!

    /** The music is as on, but nothing is fetched or heard. */
    @Before fun silence() = instrumentation.runOnMainSync {
        ChristmasMusic.shared.world = object : ChristmasMusic.World {
            override var muted = false
            override fun occupied(asked: Boolean) = false
            override fun busy() = false
            override suspend fun file(asked: Boolean): File? = null
            override val playing = false
            override fun play(file: File) = Unit
            override fun pause(waiting: Boolean) = Unit
        }
    }

    private fun message(id: String, role: String, text: String) = ThreadEvent.local(
        "message_added",
        JsonValue.parse(
            """{"id":"$id","threadId":"xmas","createdAt":"2026-12-24T12:00:00Z","metadata":{},
               "message":{"role":"$role","parts":[{"type":"text","text":${JsonValue.Str(text).text},"state":"done"}]}}""",
        )!!,
    )

    private fun screen(): Bitmap = instrumentation.uiAutomation.takeScreenshot().copy(Bitmap.Config.ARGB_8888, false)

    /** How many of the page's sampled points changed. */
    private fun changed(a: Bitmap, b: Bitmap): Int {
        var n = 0
        for (y in a.height / 3 until a.height * 2 / 3 step 3) for (x in 0 until a.width step 3) if (a.getPixel(x, y) != b.getPixel(x, y)) n++
        return n
    }

    private fun shot(name: String, day: Int, dark: Boolean, snows: Boolean, own: Boolean = false) {
        val app = AppModel()
        val model = ThreadModel.draft("xmas", null, app, lazy = true)
        instrumentation.runOnMainSync {
            model.handle(message("u1", "user", "你好"))
            model.handle(message("a1", "assistant", "<span christmas>\n\n圣诞快乐！今晚想聊点什么？我可以帮你写贺卡，也可以陪你把手上的事收个尾。"))
            model.handle(ThreadEvent.local("thread_generating", JsonValue.parse("""{"isGenerating":false}""")!!))
        }
        shoot(name, day, dark, snows) { CompositionLocalProvider(LocalApp provides app, LocalPersonalChat provides own) { ChatView(app, model) } }
    }

    private fun shoot(name: String, day: Int, dark: Boolean, snows: Boolean, settle: Long = 4000, page: @Composable () -> Unit) {
        val at = LocalDateTime.of(2026, 12, day, 20, 0).atZone(ZoneId.systemDefault()).toEpochSecond()
        DevFlags.load(Intent().putExtra("ALMA_DEV_CHRISTMAS", "$at"))
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            scenario.onActivity { activity ->
                activity.enableEdgeToEdge()
                activity.setContent {
                    CompositionLocalProvider(LocalDark provides dark) { ProvideGlass { page() } }
                }
            }
            Thread.sleep(settle)
            val a = screen()
            Thread.sleep(400)
            val b = screen()
            File(dir, "android-$name.png").outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
            val moved = changed(a, b)
            if (snows) assertTrue("$name: the snow falls ($moved points changed)", moved > 40) else assertEquals("$name: nothing moves", 0, moved)
        }
    }

    /** A computer with one agent at rest, p3, whose chat is a greeting. */
    private class Mac : Backend {
        override val displayName = "Mac mini"
        override val isEncrypted = true
        private fun json(v: JsonValue) = HttpResponse(200, mapOf("content-type" to "application/json"), v.encoded())

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse = when {
            path.startsWith("/api/herdr/info") -> json(JsonValue.of("online" to true))
            path.startsWith("/api/herdr/chat?") -> json(JsonValue.of(
                "session_id" to "s-p3",
                "page" to JsonValue.of(
                    "start" to 0, "end" to 2000,
                    "items" to JsonValue.Arr(listOf(
                        JsonValue.of("id" to "c1", "kind" to "user", "text" to "Look over the release notes."),
                        JsonValue.of("id" to "c2", "kind" to "assistant", "text" to "Done — `NOTES.md` reads fine."),
                        JsonValue.of("id" to "c3", "kind" to "user", "text" to "圣诞快乐！"),
                        JsonValue.of("id" to "c4", "kind" to "assistant", "text" to "圣诞快乐！发布说明已经写好了，今晚可以早点收工。"),
                    )),
                ),
            ))
            else -> HttpResponse(404, mapOf("content-type" to "application/json"), """{"error":"Route not found"}""".toByteArray())
        }

        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")

        override suspend fun socket(path: String): BackendSocket {
            if (!path.startsWith("/ws/herdr?")) throw IllegalStateException("offline")
            val snapshot = JsonValue.of(
                "version" to "0.9.0",
                "workspaces" to JsonValue.Arr(listOf(JsonValue.of("workspace_id" to "w1", "label" to "alma", "tab_count" to 1))),
                "tabs" to JsonValue.Arr(listOf(JsonValue.of("tab_id" to "t3", "workspace_id" to "w1", "number" to 1, "label" to "Release notes", "agent_status" to "done"))),
                "panes" to JsonValue.Arr(listOf(JsonValue.of(
                    "pane_id" to "p3", "tab_id" to "t3", "workspace_id" to "w1", "agent" to "claude", "agent_status" to "done",
                    "cwd" to "/Users/me/alma", "turn_title" to "Look over the release notes",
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

    /** An agent's page, where someone said it: no marker there. */
    private fun herdr(name: String, day: Int, dark: Boolean, snows: Boolean) {
        val app = AppModel()
        val mac = Mac()
        app.useBackendForTesting(mac, asBackend = true)
        val agents = AgentsModel(mac, CoroutineScope(SupervisorJob() + Dispatchers.Main))
        app.useAgentsForTesting(agents)
        agents.start()
        try {
            shoot("herdr-$name", day, dark, snows, settle = 8000) { CompositionLocalProvider(LocalApp provides app) { AgentPaneView("p3") } }
        } finally {
            agents.stop()
        }
    }

    @Test fun herdrLight() = herdr("light", 24, dark = false, snows = true)
    @Test fun herdrDark() = herdr("dark", 25, dark = true, snows = true)
    @Test fun herdrTheDayAfter() = herdr("after", 26, dark = false, snows = false)

    @Test fun light() = shot("light", 24, dark = false, snows = true)
    @Test fun dark() = shot("dark", 25, dark = true, snows = true)
    @Test fun ownLight() = shot("own-light", 24, dark = false, snows = true, own = true)
    @Test fun ownDark() = shot("own-dark", 25, dark = true, snows = true, own = true)
    @Test fun theDayAfter() = shot("after", 26, dark = false, snows = false)
}
