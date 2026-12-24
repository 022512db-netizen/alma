package me.yetone.alma.design

import android.view.inspector.WindowInspector
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A menu's or alert's window holds its panel from its first frame. A flag
 * that a LaunchedEffect turned on opened it empty, filled it a frame later
 * and had the system size it a second time (postmortem 440).
 */
@RunWith(AndroidJUnit4::class)
class WindowArrivesFilledTest {
    @get:Rule val rule = createAndroidComposeRule<androidx.activity.ComponentActivity>()

    private fun arrives(name: String, text: String, content: @Composable () -> Unit) {
        var open by mutableStateOf(false)
        rule.setContent { Box(Modifier.size(200.dp)) { if (open) content() } }
        rule.waitForIdle()
        val page = rule.activity.window.decorView
        // From here a frame comes only when asked for.
        rule.mainClock.autoAdvance = false
        rule.runOnUiThread { open = true }
        val heights = ArrayList<Int>()
        var filled: Boolean? = null
        repeat(12) {
            rule.mainClock.advanceTimeByFrame()
            InstrumentationRegistry.getInstrumentation().waitForIdleSync()
            var h = 0
            rule.runOnUiThread {
                h = WindowInspector.getGlobalWindowViews().firstOrNull { it !== page && it.isAttachedToWindow }?.height ?: 0
            }
            if (h == 0) return@repeat
            heights += h
            if (filled == null) filled = rule.onAllNodesWithText(text, useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()
        }
        assertTrue("$name opened no window", heights.isNotEmpty())
        assertEquals("$name: its first frame held its panel", true, filled)
        assertEquals("$name: the window was sized once, $heights", 1, heights.distinct().size)
    }

    /** A window only where the page's own won't do: here, with a hardware keyboard (PageLayer.kt). */
    @Test fun menu() = withKeyboard { arrives("menu", "Two") { IosMenu(true, {}, listOf(MenuItem("One") {}, MenuItem("Two") {})) } }
    private fun withKeyboard(body: () -> Unit) {
        val c = rule.activity.resources.configuration
        val was = c.keyboard
        c.keyboard = android.content.res.Configuration.KEYBOARD_QWERTY
        try { body() } finally { c.keyboard = was }
    }
    @Test fun alert() = withKeyboard { arrives("alert", "Fine") { IosAlert("Title", "Message", listOf(AlertButton("Fine") {}), {}) } }
    @Test fun confirmation() = withKeyboard { arrives("confirmation", "Fine") { IosConfirmationDialog("Title", "Message", listOf(AlertButton("Fine") {}), {}) } }
}
