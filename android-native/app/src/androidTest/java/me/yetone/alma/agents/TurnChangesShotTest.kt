package me.yetone.alma.agents

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.time.Instant

/** A finished turn's footer with its "+N −M ›", and the changes sheet it
 *  opens, to look at by eye. */
@RunWith(AndroidJUnit4::class)
class TurnChangesShotTest {
    @get:Rule val rule = createComposeRule()

    private fun tool(id: String, name: String, vararg input: Pair<String, Any?>) =
        HerdrToolCall(id, name, null, input.associate { it.first to JsonValue.wrap(it.second) }, null, emptyList(), false, true)

    private fun at(secondsAgo: Long) = Instant.now().minusSeconds(secondsAgo)

    private val items = listOf(
        HerdrChatItem("c0", HerdrChatItem.Kind.User, "Raise the deployment target to iOS 17.", emptyList(), null, false, time = at(900)),
        HerdrChatItem("e1", HerdrChatItem.Kind.Tool, null, emptyList(), tool(
            "e1", "Edit", "file_path" to "/Users/me/alma/ios-native/project.yml",
            "old_string" to "  deploymentTarget:\n    iOS: \"16.0\"", "new_string" to "  deploymentTarget:\n    iOS: \"17.0\"",
        ), false, time = at(860)),
        HerdrChatItem("e2", HerdrChatItem.Kind.Tool, null, emptyList(), tool(
            "e2", "MultiEdit", "file_path" to "/Users/me/alma/ios-native/Alma/Chat/ChatView.swift",
            "edits" to listOf(
                mapOf("old_string" to "        if #available(iOS 17, *) {\n            content.scrollPosition(id: \$anchor)\n        } else {\n            content\n        }", "new_string" to "        content.scrollPosition(id: \$anchor)"),
                mapOf("old_string" to "@available(iOS 16, *)\nstruct LegacyAnchor: View {\n    var body: some View { EmptyView() }\n}\n", "new_string" to ""),
            ),
        ), false, time = at(820)),
        HerdrChatItem("c0r", HerdrChatItem.Kind.Assistant, "Raised the deployment target to 17 in `project.yml` and dropped the iOS 16 availability checks it made dead.", emptyList(), null, false, time = at(780)),
    )

    @Test fun footerAndSheet() {
        var dark by mutableStateOf(false)
        val groups = AgentChatGroup.grouping(items)
        val ends = AgentTurnEnd.ends(items, working = false)
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(
                    Modifier.fillMaxSize().background(Theme.Surface.background).padding(horizontal = 16.dp, vertical = 48.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    groups.forEach { g ->
                        AgentChatGroupView(g)
                        ends[g.id]?.let { AgentTurnFooter(it) }
                    }
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("turn-shots")!!
        fun save(name: String) {
            rule.waitForIdle()
            Thread.sleep(700)
            val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            save("footer-$scheme")
            rule.onNodeWithContentDescription("Changes", substring = true).performClick()
            save("sheet-$scheme")
            rule.onNodeWithText("Done").performClick()
            rule.waitForIdle()
            Thread.sleep(500)
        }
    }
}
