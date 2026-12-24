package me.yetone.alma.design

import android.view.ViewGroup
import android.view.inspector.WindowInspector
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** A picture's cover is drawn in the page's window, and gives the page back
 *  its touches, its back and its bars as it goes. */
@RunWith(AndroidJUnit4::class)
class CoverLayerTest {
    @get:Rule val rule = createAndroidComposeRule<ComponentActivity>()
    private var open by mutableStateOf(false)
    private var hide by mutableStateOf(false)
    private var inner by mutableStateOf(false)
    private var under by mutableIntStateOf(0)
    private var innerBack by mutableIntStateOf(0)
    private var pageHeight by mutableIntStateOf(0)

    @Before fun focus() {
        rule.runOnUiThread { WindowCompat.setDecorFitsSystemWindows(rule.activity.window, false) }
        rule.waitUntil(5_000) { rule.runOnUiThread { rule.activity.hasWindowFocus() } }
        rule.runOnUiThread { PageBars.page(rule.activity.window, false) }
        rule.setContent {
            Box(Modifier.fillMaxSize().clickable { under++ }.statusBarsPadding().onGloballyPositioned { pageHeight = it.size.height })
            FullScreenCover(open, onDismiss = { open = false }, darkTop = true, inPage = true) {
                BackHandler(inner) { innerBack++; inner = false }
                CoverStatusBar(hide)
                Box(Modifier.fillMaxSize().background(Color.Black).testTag("cover"))
            }
        }
        rule.waitForIdle()
    }

    private val window get() = rule.activity.window
    private val content get() = rule.activity.findViewById<ViewGroup>(android.R.id.content)
    private fun layers() = rule.runOnUiThread { (0 until content.childCount).map(content::getChildAt).filterIsInstance<PageLayerView>() }
    private fun windows() = rule.runOnUiThread { WindowInspector.getGlobalWindowViews().count { it !== window.decorView && it.isAttachedToWindow } }
    private fun lightBars() = rule.runOnUiThread { WindowCompat.getInsetsController(window, window.decorView).run { isAppearanceLightStatusBars to isAppearanceLightNavigationBars } }
    private fun statusShown() = rule.runOnUiThread { ViewCompat.getRootWindowInsets(content)!!.isVisible(WindowInsetsCompat.Type.statusBars()) }
    private fun back() = rule.runOnUiThread { rule.activity.onBackPressedDispatcher.onBackPressed() }
    private fun open() { rule.runOnUiThread { open = true }; rule.waitForIdle() }
    private fun gone() = rule.waitUntil(3_000) { layers().isEmpty() }

    @Test fun itIsALayerOfThePageAndTakesItsTouches() {
        open()
        assertEquals("a layer", 1, layers().size)
        assertEquals("no window", 0, windows())
        rule.onNodeWithTag("cover").performClick()
        rule.waitForIdle()
        assertEquals(0, under)
        rule.waitUntil(3_000) { layers().single().alpha == 1f }
    }

    @Test fun backClosesWhatIsInsideFirst() {
        open()
        rule.runOnUiThread { inner = true }
        rule.waitForIdle()
        back(); rule.waitForIdle()
        assertEquals(1, innerBack)
        assertTrue(open)
        back(); rule.waitForIdle()
        assertFalse(open)
        gone()
    }

    @Test fun theBarsAreLightOverItAndThePagesAgainAfter() {
        assertEquals(true to true, lightBars())
        open()
        assertEquals(false to false, lightBars())
        rule.runOnUiThread { open = false }
        rule.waitForIdle()
        assertEquals("as it starts to go", true to true, lightBars())
        gone()
    }

    @Test fun aPageThatTurnsDarkUnderItKeepsItsOwnGlyphs() {
        open()
        rule.runOnUiThread { PageBars.page(window, true); open = false }
        rule.waitForIdle()
        assertEquals(false to false, lightBars())
    }

    @Test fun thePageStaysPutWhileTheStatusBarIsAway() {
        open()
        val before = pageHeight
        rule.runOnUiThread { hide = true }
        rule.waitUntil(5_000) { !statusShown() }
        rule.waitForIdle()
        assertEquals(before, pageHeight)
        rule.runOnUiThread { open = false }
        rule.waitUntil(5_000) { statusShown() }
        rule.waitForIdle()
        assertEquals(before, pageHeight)
    }

    @Test fun closedAndOpenedAgainInOneGo() {
        open()
        repeat(3) { rule.runOnUiThread { open = false }; rule.waitForIdle(); open() }
        rule.waitUntil(3_000) { layers().size == 1 }
        rule.runOnUiThread { open = false }
        rule.waitForIdle()
        gone()
        assertEquals(true to true, lightBars())
    }
}
