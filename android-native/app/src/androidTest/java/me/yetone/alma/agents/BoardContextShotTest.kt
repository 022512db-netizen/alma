package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import me.yetone.alma.design.*
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** A card's chat: the board context Alma adds under the task folded under
 *  the bubble (then opened), and the title menu leading to the board, to
 *  look at by eye. The menu's board comes from GET /api/boards/by-pane. */
@RunWith(AndroidJUnit4::class)
class BoardContextShotTest {
    @get:Rule val rule = createComposeRule()

    private object Fake : Backend {
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            if (path != "/api/boards/by-pane/p1") return HttpResponse(200, mapOf("content-type" to "application/json"), """{"card":null,"board":null}""".toByteArray())
            val j = JsonValue.of(
                "card" to JsonValue.of(
                    "id" to "c4", "boardId" to "b_alma", "title" to "Fix the iOS archive", "column" to "doing",
                    "chat" to JsonValue.of("paneId" to "p1", "workspaceId" to "w1", "workspace" to "alma", "agent" to "claude", "status" to "blocked"),
                ),
                "board" to JsonValue.of("id" to "b_alma", "name" to "Alma", "workspace" to "alma", "parallel" to 1),
            )
            return HttpResponse(200, mapOf("content-type" to "application/json"), j.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    private val ask = "The archive fails on CI since the deployment target went to 17. Find out why and fix it."
    private val context = """
         Added by Alma; the task is everything above the line.
        You are the chat of card c4 "Fix the iOS archive" on the board "Alma" (b_alma), in the column In progress (doing).
        It runs in: workspace alma, agent claude.
        Other open cards on this board:
        - To do: c1 "Add a dark variant of the app icon"; c2 "Speed up thread search on big histories"
        - In progress: c5 "Deflake the menu test"
        The board, through the `alma board` CLI (run it in your shell; if `alma` is not found, `~/.local/bin/alma`):
        - `alma board card c4` — this card: its board, column, chat and history
        - `alma board move c4 review` — when your work is done, move this card to Review
    """.trimIndent().let { " $it" }

    private fun item(id: String, kind: HerdrChatItem.Kind, text: String) = HerdrChatItem(id, kind, text, emptyList(), null, false)

    @Test fun foldedContextAndBoardMenu() {
        val store = BoardStore(CoroutineScope(SupervisorJob() + Dispatchers.Main))
        runBlocking { store.lookUp(AlmaApi(Fake), "p1") }
        val card = store.panes["p1"]!!
        assertEquals("Alma", card.board.name)
        runBlocking { store.lookUp(AlmaApi(Fake), "p3") }
        assertEquals(null, store.panes["p3"])

        val items = listOf(
            item("c1", HerdrChatItem.Kind.User, ask + BoardContext.MARKER + context),
            item("c4", HerdrChatItem.Kind.Assistant, "The vendored SQLite framework only has an iOS 15 slice, so the linker skips it once the target is 17. I'll rebuild it for every slice."),
            item("c6", HerdrChatItem.Kind.User, "Also run the UI tests." + BoardContext.MARKER + " Card c4 \"Fix the iOS archive\" on the board \"Alma\" (b_alma) is back In progress."),
        )
        val groups = AgentChatGroup.grouping(items)
        var dark by mutableStateOf(false)
        var menu by mutableStateOf(false)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(Modifier.fillMaxSize().background(Theme.Surface.background).padding(top = 32.dp)) {
                    NavBar(
                        principal = true,
                        title = {
                            Box {
                                TitleCapsule("Rebuild the vendored SQLite", 200.dp, chevron = true) {
                                    TitleToken(AgentStatus.Blocked.label, firm = true) { AgentStatusDot(AgentStatus.Blocked) }
                                    TitleToken("alma", "folder.fill")
                                    AgentGlyph("claude", size = 10.dp)
                                }
                                IosMenu(
                                    menu, { menu = false },
                                    boardMenuItems(card) {} + MenuItem.Divider + listOf(
                                        MenuItem("Restart Claude", "arrow.clockwise", subtitle = "Quit and open the same session"),
                                        MenuItem("Restart & Continue", "arrow.clockwise.circle", subtitle = "Then send “Continue”"),
                                    ),
                                    offset = DpOffset(0.dp, 1.dp), alignment = Alignment.TopCenter,
                                )
                            }
                        },
                        leading = { NavCircleButton("chevron.left", "Back") {} },
                        trailing = { NavButtonGroup { NavGroupIcon("magnifyingglass") {}; NavGroupIcon("ellipsis") {} } },
                    )
                    Column(
                        Modifier.weight(1f).padding(horizontal = 16.dp),
                        verticalArrangement = Arrangement.spacedBy(14.dp, Alignment.Top),
                    ) {
                        Spacer(Modifier.height(8.dp))
                        groups.forEach { AgentChatGroupView(it) }
                    }
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("board-context-shots")!!
        dir.listFiles()?.forEach { it.delete() }
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(700)
            val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            save("1-folded-$scheme")
            rule.onAllNodes(androidx.compose.ui.test.hasContentDescription("Board context, hidden"))[0].performClick()
            save("2-open-$scheme")
            rule.onNodeWithContentDescription("Board context, shown").performClick()
            menu = true
            save("3-menu-$scheme")
            menu = false
        }
    }
}
