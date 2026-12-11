package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import me.yetone.alma.design.Theme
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

/** An opened card draws its text and last reply as Markdown, not their
 *  source; the pencil opens the source (X: @JonahFu). Shots go to the
 *  app's files, board-shots/. */
@RunWith(AndroidJUnit4::class)
class BoardMarkdownShotTest {
    @get:Rule val rule = createComposeRule()

    private val body = "## Why\n\nSettings is **one long list**; people [scroll past](https://alma.now/docs) what they need.\n\n" +
        "- [ ] General\n- [ ] Chats and Agents\n\n```kotlin\nSection(\"General\") { }\n```"
    private val card = JsonValue.of(
        "id" to "r1", "boardId" to "b1", "title" to "Group the settings by use", "column" to "review", "order" to 0.0, "body" to body,
        "chat" to JsonValue.of("paneId" to "p3", "workspaceId" to "w1", "workspace" to "alma", "agent" to "claude", "status" to "done", "title" to "Group the settings"),
        "lastReply" to "Settings are now grouped into **General**, **Chats** and **Agents**.\n\n1. The build passes\n2. The UI tests are green",
    )
    private val boardJson = JsonValue.of("id" to "b1", "name" to "Alma", "workspace" to "alma", "counts" to JsonValue.of("review" to 1))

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

    @Test fun cardMarkdown() {
        Fake.routes = mapOf(
            "GET /api/boards" to JsonValue.of("boards" to JsonValue.Arr(listOf(boardJson))),
            "GET /api/boards/b1" to JsonValue.of("board" to boardJson, "cards" to JsonValue.Arr(listOf(card))),
        )
        val api = AlmaApi(Fake)
        val store = BoardStore(CoroutineScope(SupervisorJob() + Dispatchers.Main))
        val ui = BoardUi(BoardColumn.Review)
        rule.setContent {
            Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                BoardScreen(api, store, "b1", HerdrSnapshot.empty, {}, {}, {}, ui)
            }
        }
        rule.waitUntil(15_000) { rule.onAllNodes(hasText("Group the settings by use", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        // The column keeps to the reply's words.
        rule.onNodeWithText("Settings are now grouped into General, Chats and Agents.", substring = true).assertExists()
        rule.runOnIdle { ui.open = "r1" }
        rule.waitUntil(10_000) { rule.onAllNodes(hasText("Why")).fetchSemanticsNodes().isNotEmpty() }
        Thread.sleep(800)
        rule.waitForIdle()
        for (raw in listOf("**", "## ", "](https://", "```")) {
            assertEquals("Markdown source \"$raw\" shown", 0, rule.onAllNodes(hasText(raw, substring = true)).fetchSemanticsNodes().size)
        }
        rule.onNodeWithText("scroll past", substring = true).assertExists()
        // The reply drawn on its own, besides the card's merged row behind the sheet.
        rule.onNodeWithText("The build passes").assertExists()
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("board-shots")!!
        fun save(name: String) {
            Thread.sleep(500)
            rule.waitForIdle()
            val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        save("card-markdown")
        rule.onNodeWithContentDescription("Edit").performClick()
        rule.waitUntil(5_000) { rule.onAllNodes(hasText("## Why", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        save("card-markdown-edit")
    }
}
