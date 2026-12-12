package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.Density
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The board screens, to look at by eye: the list, a phone's columns, the
 *  move menu, the card and add sheets, the More menu, the settings, and a
 *  wide window. */
@RunWith(AndroidJUnit4::class)
class BoardShotTest {
    @get:Rule val rule = createComposeRule()

    private fun chat(pane: String, agent: String, status: String, title: String?) =
        JsonValue.of("paneId" to pane, "workspaceId" to "w1", "workspace" to "alma", "agent" to agent, "status" to status, "title" to title)

    private fun card(id: String, column: String, order: Int, title: String, vararg more: Pair<String, Any?>) =
        JsonValue.of("id" to id, "boardId" to "b1", "title" to title, "column" to column, "order" to order.toDouble(), *more)

    private val cards = listOf(
        card("t1", "todo", 0, "Port thread search to the Go server", "body" to "Mirror electron/search.ts, keep the ranking, and add the FTS migration."),
        card("t2", "todo", 1, "Fix the flaky relay reconnect test", "error" to "herdr isn't running on this computer."),
        card("t3", "todo", 2, "Write the 0.4.1044 release notes"),
        card("d1", "doing", 0, "Android boards screen", "chat" to chat("p1", "claude", "working", "Wiring the drag between columns")),
        card("d2", "doing", 1, "Migrate settings to the new store", "needsYou" to true, "chat" to chat("p2", "codex", "blocked", "Approve: rm -rf out/")),
        card(
            "r1", "review", 0, "Lavender badge for merged PRs",
            "chat" to chat("p3", "claude", "done", "Lavender for merged"),
            "lastReply" to "Done: merged PRs now wear the lavender badge, closed ones stay grey. Unit tests pass; I checked light and dark.",
        ),
        card("r2", "review", 1, "Drop the legacy migration", "chat" to chat("p4", "codex", "gone", "Old migration")),
        card("x1", "done", 0, "Ship 0.4.1043", "chat" to chat("p5", "claude", "done", "Tag v0.4.1043")),
    )

    private val boardJson = JsonValue.of(
        "id" to "b1", "name" to "Alma release", "workspace" to "alma", "cwd" to "~/code/alma", "agent" to "claude",
        "parallel" to 2, "follow" to true,
        "counts" to JsonValue.of("todo" to 3, "doing" to 2, "review" to 2, "done" to 1, "needsYou" to 1),
    )

    private val boardsJson = JsonValue.of(
        "boards" to JsonValue.Arr(
            listOf(
                boardJson,
                JsonValue.of("id" to "b2", "name" to "Website", "counts" to JsonValue.of("todo" to 4)),
                JsonValue.of("id" to "b3", "name" to "iOS polish", "counts" to JsonValue.of("review" to 1, "done" to 6)),
                JsonValue.of("id" to "b4", "name" to "Ideas"),
            ),
        ),
    )

    private object Fake : Backend {
        lateinit var routes: Map<String, JsonValue>
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val j = routes["$method $path"] ?: return HttpResponse(404, emptyMap(), """{"error":{"code":"not_found","message":"No such board"}}""".toByteArray())
            return HttpResponse(200, mapOf("content-type" to "application/json"), j.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    @Test fun boards() {
        Fake.routes = mapOf(
            "GET /api/boards" to boardsJson,
            "GET /api/boards/b1" to JsonValue.of("board" to boardJson, "cards" to JsonValue.Arr(cards)),
        )
        val api = AlmaApi(Fake)
        val store = BoardStore(CoroutineScope(SupervisorJob() + Dispatchers.Main))
        var dark by mutableStateOf(false)
        // list | board | settings | wide
        var screen by mutableStateOf("list")
        var round by mutableIntStateOf(0)
        var ui = BoardUi()
        rule.mainClock.autoAdvance = false
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                key(round) {
                    Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                        val snapshot = HerdrSnapshot.empty
                        when (screen) {
                            "list" -> {
                                androidx.compose.runtime.LaunchedEffect(Unit) { store.refresh(api) }
                                BoardsList(store.boards, store.supported, {}, {}, {})
                            }
                            "settings" -> {
                                val d = store.details["b1"]
                                if (d != null) BoardSettingsSheet(d.board, snapshot, {}, {}, delete = {}, advancedOpen = true)
                            }
                            "wide" -> {
                                // A tablet's width on the phone: the same pixels, smaller dp.
                                val density = LocalDensity.current
                                CompositionLocalProvider(LocalDensity provides Density(density.density * 0.5f, density.fontScale)) {
                                    BoardScreen(api, store, "b1", snapshot, {}, {}, {}, ui)
                                }
                            }
                            else -> BoardScreen(api, store, "b1", snapshot, {}, {}, {}, ui)
                        }
                    }
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("board-shots")!!
        dir.listFiles()?.forEach { it.delete() }
        fun save(name: String) {
            repeat(2) {
                rule.mainClock.advanceTimeBy(900)
                rule.waitForIdle()
                Thread.sleep(300)
            }
            val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        fun settle() {
            rule.mainClock.advanceTimeBy(900)
            rule.waitForIdle()
            Thread.sleep(200)
        }
        fun fresh(s: String, column: BoardColumn = BoardColumn.Todo) {
            ui = BoardUi(column)
            screen = s
            round++
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            fresh("list")
            save("board-1-list-$scheme")
            fresh("board", BoardColumn.Todo)
            save("board-2-todo-$scheme")
            ui.column = BoardColumn.Doing
            save("board-3-doing-$scheme")
            ui.column = BoardColumn.Review
            save("board-4-review-$scheme")
            fresh("board", BoardColumn.Doing)
            settle()
            ui.menu = "d2"
            save("board-5-move-menu-$scheme")
            ui.menu = null
            fresh("board", BoardColumn.Review)
            settle()
            ui.open = "r1"
            save("board-6-card-$scheme")
            fresh("board", BoardColumn.Todo)
            settle()
            ui.adding = true
            save("board-7-add-$scheme")
            fresh("board", BoardColumn.Doing)
            settle()
            ui.switcher = true
            save("board-8-switcher-$scheme")
            // The board's More menu: Board Settings, Sync from Agents (X: @Orz_C), New Board.
            fresh("board", BoardColumn.Todo)
            settle()
            ui.more = true
            save("board-11-more-$scheme")
            fresh("settings")
            save("board-9-settings-$scheme")
            fresh("wide")
            save("board-10-wide-$scheme")
        }
    }
}
