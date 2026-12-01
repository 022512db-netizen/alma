package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.net.URLDecoder

/** New Workspace picks its folder by walking the computer's folders, never
 *  by typing a path: Folder → workspace → projects → alma → Use This Folder
 *  lands back in the form with that folder chosen and the name taken from
 *  it (iOS: HerdrNewWorkspaceFolderUITests). Shots in newws-shots/. */
@RunWith(AndroidJUnit4::class)
class NewWorkspaceFolderTest {
    @get:Rule val rule = createComposeRule()

    private object Folders : Backend {
        const val HOME = "/Users/me"
        val tree = mapOf(
            "/" to listOf("Applications", "Library", "System", "Users"),
            "/Users" to listOf("me", "Shared"),
            HOME to listOf("Desktop", "Documents", "Downloads", "workspace"),
            "$HOME/workspace" to listOf("projects", "scratch"),
            "$HOME/workspace/projects" to listOf("alma", "magpie", "website"),
        )
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            if (!path.startsWith("/api/fs/browse")) return HttpResponse(404, emptyMap(), "{}".toByteArray())
            val q = path.substringAfter('?', "").split('&').mapNotNull { kv ->
                kv.split('=', limit = 2).takeIf { it.size == 2 }?.let { it[0] to URLDecoder.decode(it[1], "UTF-8") }
            }.toMap()
            val p = q["path"]?.replace(Regex("^~"), HOME)?.ifEmpty { null } ?: HOME
            val parent = if (p == "/") null else p.substringBeforeLast('/').ifEmpty { "/" }
            val entries = (tree[p] ?: emptyList()).map { n -> JsonValue.of("name" to n, "path" to (if (p == "/") "/$n" else "$p/$n")) }
            val json = JsonValue.of("path" to p, "parent" to parent, "home" to HOME, "truncated" to false, "entries" to JsonValue.Arr(entries))
            return HttpResponse(200, mapOf("content-type" to "application/json"), json.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    private fun save(name: String) {
        rule.waitForIdle()
        Thread.sleep(700)
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("newws-shots")!!
        val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    private fun waitText(text: String) {
        rule.waitUntil(10_000) { rule.onAllNodes(hasText(text)).fetchSemanticsNodes().isNotEmpty() }
    }

    @Test fun pickFolderByWalking() {
        val app = AppModel()
        app.useBackendForTesting(Folders)
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app) {
                val scope = rememberCoroutineScope()
                val agents = remember { AgentsModel(Folders, scope) }
                NewWorkspaceSheet(listOf(AgentFleet.Member("here", "Mac", agents, null)), "here", { emptyList() }, onDismiss = {}) { _, _, _ -> }
            }
        }
        waitText("Folder")
        rule.onNodeWithText("Home").assertExists()
        save("newws-form")
        rule.onNodeWithText("Folder").performClick()
        for (name in listOf("workspace", "projects", "alma")) {
            waitText(name)
            rule.onNodeWithText(name).performClick()
        }
        waitText("~/workspace/projects/alma")
        save("newws-walk")
        // The pages walked through stay composed off to the left: tap the one on screen.
        val use = rule.onAllNodesWithText("Use This Folder")
        val onScreen = use.fetchSemanticsNodes().indexOfFirst { it.boundsInRoot.left >= 0f }
        use[onScreen].performClick()
        rule.waitUntil(10_000) {
            rule.onAllNodes(hasText("Use This Folder")).fetchSemanticsNodes().isEmpty() &&
                rule.onAllNodes(hasText("~/workspace/projects/alma")).fetchSemanticsNodes().isNotEmpty()
        }
        // The name defaults to the folder's own.
        rule.onNodeWithText("alma").assertExists()
        save("newws-picked")
    }
}
