package me.yetone.alma.threads

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.chat.ChatThread
import me.yetone.alma.design.Theme
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Ctrl+K's palette from the keyboard: Up/Down pick (and wrap), Enter
 *  opens, Esc closes, typing filters by title and project. */
@OptIn(ExperimentalTestApi::class)
@RunWith(AndroidJUnit4::class)
class ChatPaletteTest {
    @get:Rule val rule = createComposeRule()

    private fun t(id: String, title: String) = ChatThread.from(JsonValue.of(
        "id" to id, "title" to title, "createdAt" to "2027-01-15T08:00:00Z", "updatedAt" to "2027-01-15T08:00:00Z",
    ))!!

    private val chats = listOf(t("a", "Alpha plan"), t("b", "Beta release"), t("c", "Gamma notes"))
    private var opened: String? = null
    private var newChats = 0
    private var closed = 0

    private fun show() {
        rule.setContent {
            Box(Modifier.fillMaxSize().background(Theme.Surface.background).padding(16.dp)) {
                ChatPalette(chats, { if (it.id == "c") "research" else null }, { opened = it }, { newChats++ }, { closed++ })
            }
        }
        rule.waitForIdle()
    }

    private fun key(k: Key) = rule.onNodeWithTag("paletteField").performKeyInput { pressKey(k) }

    @Test fun arrowsWrapAndEnterOpens() {
        show()
        rule.onNodeWithTag("paletteRow-new").assertIsSelected()
        key(Key.DirectionDown)
        rule.onNodeWithTag("paletteRow-a").assertIsSelected()
        rule.onNodeWithTag("paletteRow-new").assertIsNotSelected()
        key(Key.DirectionUp); key(Key.DirectionUp)
        rule.onNodeWithTag("paletteRow-c").assertIsSelected()
        key(Key.DirectionDown)
        rule.onNodeWithTag("paletteRow-new").assertIsSelected()
        key(Key.Enter)
        assertEquals(1, newChats)
        key(Key.DirectionDown); key(Key.DirectionDown); key(Key.Enter)
        assertEquals("b", opened)
        key(Key.Escape)
        assertEquals(1, closed)
    }

    @Test fun typingFilters() {
        show()
        rule.onNodeWithTag("paletteField").performTextInput("beta")
        rule.waitForIdle()
        assertEquals(1, rule.onAllNodes(hasTestTag("paletteRow-b")).fetchSemanticsNodes().size)
        assertEquals(0, rule.onAllNodesWithTag("paletteRow-a").fetchSemanticsNodes().size)
        assertEquals(0, rule.onAllNodesWithTag("paletteRow-new").fetchSemanticsNodes().size)
        // The first match is picked; Enter opens it.
        rule.onNodeWithTag("paletteRow-b").assertIsSelected()
        key(Key.Enter)
        assertEquals("b", opened)
        // By project too.
        rule.onNodeWithTag("paletteField").performTextClearance()
        rule.onNodeWithTag("paletteField").performTextInput("research")
        rule.onNodeWithTag("paletteRow-c").assertIsDisplayed()
        rule.onNodeWithTag("paletteField").performTextClearance()
        rule.onNodeWithTag("paletteField").performTextInput("zzz")
        rule.onNodeWithText("No chats match").assertIsDisplayed()
    }
}
