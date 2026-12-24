package me.yetone.alma.design

import android.content.res.Configuration
import android.os.SystemClock
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.view.inspector.WindowInspector
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.chat.longPressMenu
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A context menu over a page is drawn in the page's window: no window to
 * open, there with its panel in its first frame (postmortem 442). Where only
 * a window will do, in a sheet, it is a window as before.
 */
@RunWith(AndroidJUnit4::class)
class PageLayerTest {
    @get:Rule val rule = createAndroidComposeRule<androidx.activity.ComponentActivity>()
    private val items = listOf(MenuItem("One") {}, MenuItem("Two") {})
    private var open by mutableStateOf(false)
    private var under by mutableIntStateOf(0)
    private var keyboard = 0

    /** A phone, whatever the emulator this runs on has plugged in. */
    @Before fun phone() {
        keyboard = rule.activity.resources.configuration.keyboard
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
    }

    @After fun restore() { rule.activity.resources.configuration.keyboard = keyboard }

    private val content get() = rule.activity.findViewById<ViewGroup>(android.R.id.content)
    private fun layer(): PageLayerView? = (0 until content.childCount).map(content::getChildAt).filterIsInstance<PageLayerView>().firstOrNull()
    private fun windows() = WindowInspector.getGlobalWindowViews().count { it !== rule.activity.window.decorView && it.isAttachedToWindow }

    @Composable private fun Menu(top: Dp = 200.dp) {
        val anchor = rememberContextMenuAnchor()
        Box(Modifier.offset(40.dp, top).size(120.dp).testTag("source").contextMenuAnchor(anchor).longPressMenu { open = true }.clickable { under++ })
        IosContextMenu(open, { open = false }, items, anchor) { Box(Modifier.fillMaxSize().testTag("preview")) }
    }

    private fun page(top: Dp = 200.dp) {
        // Clear of the bars, as every page is: its insets are known before a menu asks.
        rule.setContent { Box(Modifier.fillMaxSize().navigationBarsPadding()) { Menu(top) } }
        rule.waitForIdle()
    }

    private fun tap(xDp: Float, yDp: Float) {
        val d = rule.activity.resources.displayMetrics.density
        val inst = InstrumentationRegistry.getInstrumentation()
        val t = SystemClock.uptimeMillis()
        inst.sendPointerSync(MotionEvent.obtain(t, t, MotionEvent.ACTION_DOWN, xDp * d, yDp * d, 0))
        inst.sendPointerSync(MotionEvent.obtain(t, t + 40, MotionEvent.ACTION_UP, xDp * d, yDp * d, 0))
    }

    @Test fun theMenuIsInThePagesWindowFromItsFirstFrame() {
        // Low enough that the menu has to rise clear of the bar below it.
        page(with(rule.density) { rule.runOnUiThread { content.height }.toDp() - 140.dp })
        rule.mainClock.autoAdvance = false
        rule.runOnUiThread { open = true }
        val centres = ArrayList<Float>()
        repeat(12) {
            rule.mainClock.advanceTimeByFrame()
            InstrumentationRegistry.getInstrumentation().waitForIdleSync()
            var there = false
            rule.runOnUiThread {
                assertEquals("windows opened", 0, windows())
                there = layer()?.let { it.shown && it.alpha == 1f && it.height == content.height } == true
            }
            // The preview lifts about its centre: that moves only if it is laid out again.
            if (there) centres += rule.onNodeWithTag("preview", useUnmergedTree = true).fetchSemanticsNode().boundsInRoot.center.y
        }
        assertTrue("the menu came", centres.isNotEmpty())
        assertTrue("laid out once, over the bars from the start: $centres", centres.max() - centres.min() < 1f)
    }

    @Test fun backClosesItAndThePageIsReadAgain() {
        page()
        val was = rule.runOnUiThread { content.getChildAt(0).importantForAccessibility }
        rule.runOnUiThread { open = true }
        rule.onNodeWithText("Two").assertIsDisplayed()
        rule.runOnUiThread {
            assertEquals("the page is out of a screen reader's way", View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS, content.getChildAt(0).importantForAccessibility)
            rule.activity.onBackPressedDispatcher.onBackPressed()
        }
        rule.waitForIdle()
        assertFalse(open)
        rule.runOnUiThread { assertEquals(was, content.getChildAt(0).importantForAccessibility) }
        rule.waitUntil(3_000) { rule.runOnUiThread { layer() } == null }
        assertFalse("the activity stays", rule.activity.isFinishing)
    }

    @Test fun aTapBesideItClosesItAndTheNextReachesThePage() {
        page()
        rule.runOnUiThread { open = true }
        rule.onNodeWithText("Two").assertIsDisplayed()
        Thread.sleep(300)
        tap(100f, 260f)
        rule.waitForIdle()
        assertFalse(open)
        assertEquals("the tap that closed it did nothing else", 0, under)
        // While it fades it is already out of the way.
        tap(100f, 260f)
        rule.waitForIdle()
        assertEquals(1, under)
    }

    @Test fun openedAgainWhileTheLastOneFades() {
        page()
        val was = rule.runOnUiThread { content.getChildAt(0).importantForAccessibility }
        repeat(4) {
            rule.runOnUiThread { open = true }
            rule.waitForIdle()
            rule.runOnUiThread { open = false }
            rule.waitForIdle()
        }
        rule.runOnUiThread { open = true }
        rule.waitForIdle()
        // Past the others' fade: it alone is left, and the page is still its picture.
        rule.waitUntil(3_000) { rule.runOnUiThread { content.childCount } == 2 }
        rule.onNodeWithText("Two").assertIsDisplayed()
        rule.runOnUiThread {
            assertTrue(layer()!!.shown)
            assertEquals(View.LAYER_TYPE_HARDWARE, content.getChildAt(0).layerType)
            assertEquals(View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS, content.getChildAt(0).importantForAccessibility)
            open = false
        }
        rule.waitUntil(3_000) { rule.runOnUiThread { content.childCount } == 1 }
        rule.runOnUiThread {
            assertEquals(View.LAYER_TYPE_NONE, content.getChildAt(0).layerType)
            assertEquals(was, content.getChildAt(0).importantForAccessibility)
        }
    }

    @Test fun aRestingFingerHasItReadyAndTheLongPressOnlyShowsIt() {
        page()
        rule.onNodeWithTag("source").performTouchInput { down(center) }
        rule.mainClock.advanceTimeBy(150)
        rule.waitForIdle()
        assertEquals("not for a tap", null, rule.runOnUiThread { layer() })
        rule.mainClock.advanceTimeBy(150)
        rule.waitForIdle()
        val ready = rule.runOnUiThread { layer() }
        rule.runOnUiThread {
            assertTrue("made ready", ready != null)
            assertFalse(ready!!.shown)
            assertEquals(0f, ready.alpha)
            assertEquals(View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS, ready.importantForAccessibility)
            assertEquals("laid out", content.height, ready.height)
            assertEquals(View.LAYER_TYPE_NONE, content.getChildAt(0).layerType)
        }
        rule.mainClock.advanceTimeBy(400)
        rule.waitForIdle()
        assertTrue(open)
        rule.runOnUiThread {
            assertTrue("the same one", layer() === ready)
            assertTrue(ready!!.shown)
            assertEquals(1f, ready.alpha)
            assertEquals("the page is one picture meanwhile", View.LAYER_TYPE_HARDWARE, content.getChildAt(0).layerType)
        }
        rule.onNodeWithText("Two").assertIsDisplayed()
        // Closed with the finger still there: not made ready a second time.
        rule.runOnUiThread { open = false }
        rule.waitUntil(3_000) { rule.runOnUiThread { layer() } == null }
        rule.mainClock.advanceTimeBy(1_000)
        rule.waitForIdle()
        rule.runOnUiThread {
            assertEquals(null, layer())
            assertEquals(View.LAYER_TYPE_NONE, content.getChildAt(0).layerType)
        }
        rule.onNodeWithTag("source").performTouchInput { up() }
        rule.waitForIdle()
        assertEquals("the long press was no tap", 0, under)
    }

    @Test fun aSlowTapIsStillATapAndWhatWasReadyGoes() {
        page()
        rule.onNodeWithTag("source").performTouchInput { down(center) }
        rule.mainClock.advanceTimeBy(300)
        rule.waitForIdle()
        assertTrue(rule.runOnUiThread { layer() } != null)
        rule.onNodeWithTag("source").performTouchInput { up() }
        rule.waitForIdle()
        assertEquals("the page had the touch all along", 1, under)
        assertFalse(open)
        rule.mainClock.advanceTimeBy(600)
        rule.waitForIdle()
        assertEquals(null, rule.runOnUiThread { layer() })
    }

    @Test fun aFingerThatSetsOffHasNothingMadeReady() {
        page()
        rule.onNodeWithTag("source").performTouchInput { down(center); moveBy(androidx.compose.ui.geometry.Offset(0f, 200f)) }
        rule.mainClock.advanceTimeBy(700)
        rule.waitForIdle()
        assertEquals(null, rule.runOnUiThread { layer() })
        assertFalse(open)
        rule.onNodeWithTag("source").performTouchInput { up() }
    }

    @Test fun overASheetThatIsAWindowItIsOne() {
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_QWERTY
        rule.setContent { IosSheet({}) { Box(Modifier.size(400.dp)) { Menu() } } }
        rule.waitForIdle()
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
        val before = rule.runOnUiThread { windows() }
        assertTrue("the sheet is a window", before > 0)
        rule.runOnUiThread { open = true }
        rule.waitForIdle()
        rule.runOnUiThread {
            assertEquals(null, layer())
            assertEquals(before + 1, windows())
        }
    }

    @Test fun withAHardwareKeyboardItIsAWindow() {
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_QWERTY
        page()
        rule.runOnUiThread { open = true }
        rule.waitForIdle()
        rule.runOnUiThread {
            assertEquals(null, layer())
            assertEquals(1, windows())
        }
    }
}
