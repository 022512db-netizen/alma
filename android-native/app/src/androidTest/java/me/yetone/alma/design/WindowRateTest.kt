package me.yetone.alma.design

import android.view.WindowManager
import android.view.inspector.WindowInspector
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.support.HighRefresh
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Whatever opens over a page asks for the page's refresh rate. The system
 * lets only the focused window past its default, so a sheet that asked for
 * nothing ran the whole app at 60 Hz, and one that came in with the system's
 * own animation did so until that had ended (postmortem 425).
 */
@OptIn(ExperimentalMaterial3Api::class)
@RunWith(AndroidJUnit4::class)
class WindowRateTest {
    @get:Rule val rule = createAndroidComposeRule<androidx.activity.ComponentActivity>()
    private val before = HighRefresh.want

    @After fun restore() { HighRefresh.want = before }

    private fun asks(name: String, content: @Composable () -> Unit) {
        // A mode the display has, so asking for it changes nothing on screen.
        val mode = rule.activity.windowManager.defaultDisplay.mode.modeId
        HighRefresh.want = mode
        var open by mutableStateOf(false)
        rule.setContent { Box(Modifier.size(200.dp)) { if (open) content() } }
        rule.waitForIdle()
        val page = rule.activity.window.decorView
        assertEquals(0, WindowInspector.getGlobalWindowViews().count { it !== page && it.isAttachedToWindow })
        rule.runOnUiThread { open = true }
        rule.waitForIdle()
        val over = WindowInspector.getGlobalWindowViews().filter { it !== page && it.isAttachedToWindow }
        assertTrue("$name opened no window", over.isNotEmpty())
        for (v in over) {
            val lp = v.layoutParams as WindowManager.LayoutParams
            assertEquals(name, mode, lp.preferredDisplayModeId)
            // While the system's own entrance plays, the rate asked for is ignored.
            val enter = if (lp.windowAnimations == 0) 0 else
                v.context.obtainStyledAttributes(lp.windowAnimations, intArrayOf(android.R.attr.windowEnterAnimation)).run { getResourceId(0, 0).also { recycle() } }
            assertEquals("$name comes in with the system's animation", 0, enter)
        }
    }

    private val items = listOf(MenuItem("One") {}, MenuItem("Two") {})

    // A window only where the page's own won't do: here, with a hardware keyboard (PageLayer.kt).
    @Test fun sheet() = withKeyboard { asks("sheet") { IosSheet({}) { Box(Modifier.size(100.dp)) } } }
    @Test fun twoDetentSheet() = withKeyboard { asks("two-detent sheet") { IosSheet({}, twoDetents = true) { Box(Modifier.size(100.dp)) } } }
    @Test fun menu() = withKeyboard { asks("menu") { IosMenu(true, {}, items) } }
    @Test fun contextMenu() = withKeyboard { asks("context menu") { IosContextMenu(true, {}, items, rememberContextMenuAnchor()) { Box(Modifier.size(80.dp)) } } }
    private fun withKeyboard(body: () -> Unit) {
        val c = rule.activity.resources.configuration
        val was = c.keyboard
        c.keyboard = android.content.res.Configuration.KEYBOARD_QWERTY
        try { body() } finally { c.keyboard = was }
    }
    @Test fun alert() = withKeyboard { asks("alert") { IosAlert("Title", null, listOf(AlertButton("OK") {}), {}) } }
    @Test fun confirmation() = withKeyboard { asks("confirmation") { IosConfirmationDialog("Title", null, listOf(AlertButton("OK") {}), {}) } }
    @Test fun cover() = asks("cover") { FullScreenCover(true, {}) { Box(Modifier.size(100.dp)) } }
}
