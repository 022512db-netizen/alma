package me.yetone.alma.design

import android.content.res.Configuration
import android.os.SystemClock
import android.view.MotionEvent
import android.view.TextureView
import android.view.View
import android.view.ViewGroup
import android.view.inspector.WindowInspector
import androidx.activity.compose.setContent
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A button's menu over a page is drawn in the page's window, where and as its
 * Popup was (postmortem 444): the same place, the same answer to a touch
 * beside it, and no window to open.
 */
@RunWith(AndroidJUnit4::class)
class MenuLayerTest {
    @get:Rule val rule = createAndroidComposeRule<androidx.activity.ComponentActivity>()
    private var open by mutableStateOf(false)
    private var picked by mutableIntStateOf(0)
    private var under by mutableIntStateOf(0)
    private var keyboard = 0
    private val items = List(5) { MenuItem("Item $it") { picked++ } }

    @Before fun phone() {
        keyboard = rule.activity.resources.configuration.keyboard
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
    }

    @After fun restore() { rule.activity.resources.configuration.keyboard = keyboard }

    private val content get() = rule.activity.findViewById<ViewGroup>(android.R.id.content)
    private fun layer(): PageLayerView? = (0 until content.childCount).map(content::getChildAt).filterIsInstance<PageLayerView>().firstOrNull()
    private fun windows() = WindowInspector.getGlobalWindowViews().count { it !== rule.activity.window.decorView && it.isAttachedToWindow }

    private fun page(body: @androidx.compose.runtime.Composable BoxScope.() -> Unit) {
        rule.setContent { Box(Modifier.fillMaxSize().clickable { under++ }, content = body) }
        rule.waitForIdle()
    }

    private fun tap(at: Offset) {
        val inst = InstrumentationRegistry.getInstrumentation()
        val t = SystemClock.uptimeMillis()
        inst.sendPointerSync(MotionEvent.obtain(t, t, MotionEvent.ACTION_DOWN, at.x, at.y, 0))
        inst.sendPointerSync(MotionEvent.obtain(t, t + 40, MotionEvent.ACTION_UP, at.x, at.y, 0))
        rule.waitForIdle()
    }

    private fun middle(tag: String) = rule.onNodeWithTag(tag).fetchSemanticsNode().boundsInWindow.center

    @Test fun itStandsWhereThePopupDid() {
        val places = listOf(Alignment.TopStart, Alignment.TopEnd, Alignment.CenterStart, Alignment.CenterEnd, Alignment.BottomStart, Alignment.BottomEnd)
        val sides = listOf(Alignment.TopStart, Alignment.TopEnd, Alignment.TopCenter, Alignment.BottomStart, Alignment.BottomEnd)
        var place by mutableStateOf(places[0])
        var side by mutableStateOf(sides[0])
        page {
            Box(Modifier.align(place).size(60.dp, 44.dp)) {
                IosMenu(open, { open = false }, items, offset = DpOffset(6.dp, if (side == Alignment.BottomStart) (-40).dp else 30.dp), alignment = side)
            }
        }
        fun where(): List<Offset> {
            rule.runOnUiThread { open = true }
            rule.waitForIdle()
            val at = listOf("Item 0", "Item 4").map { rule.onNodeWithText(it, useUnmergedTree = true).fetchSemanticsNode().positionOnScreen }
            rule.runOnUiThread { open = false }
            rule.waitForIdle()
            rule.waitUntil(3_000) { rule.runOnUiThread { layer() == null && windows() == 0 } }
            return at
        }
        for (p in places) for (s in sides) {
            rule.runOnUiThread { place = p; side = s }
            rule.waitForIdle()
            val here = where()
            rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_QWERTY
            val popup = where()
            rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
            assertEquals("source $p, menu $s", popup, here)
        }
    }

    @Test fun aTapBesideItClosesItAndEndsThere() {
        page { Box(Modifier.align(Alignment.TopStart).size(60.dp)) { IosMenu(open, { open = false }, items) } }
        rule.runOnUiThread { open = true }
        rule.onNodeWithText("Item 2").assertIsDisplayed()
        val d = rule.density.density
        tap(Offset(200 * d, 600 * d))
        assertFalse(open)
        assertEquals("the page heard nothing of it", 0, under)
        tap(Offset(200 * d, 600 * d))
        assertEquals("it is out of the way while it fades", 1, under)
        assertEquals(0, picked)
    }

    @Test fun oneThatLeavesThePageItsTouchesLetsTheTapThrough() {
        page { Box(Modifier.align(Alignment.TopStart).size(60.dp)) { IosMenu(open, { open = false }, items, focusable = false) } }
        val was = rule.runOnUiThread { content.getChildAt(0).importantForAccessibility }
        rule.runOnUiThread { open = true }
        rule.onNodeWithText("Item 2").assertIsDisplayed()
        rule.runOnUiThread { assertEquals("the page can still be read", was, content.getChildAt(0).importantForAccessibility) }
        val d = rule.density.density
        tap(Offset(200 * d, 600 * d))
        assertFalse(open)
        assertEquals("closed, and the page had the tap", 1, under)
    }

    @Test fun itsOwnButtonClosesIt() {
        val menu = MenuToggle()
        page {
            Box(Modifier.align(Alignment.BottomStart).size(80.dp)) {
                Box(Modifier.size(44.dp).testTag("button").clickable { menu.toggle() })
                IosMenu(menu.open, menu::dismiss, items, offset = DpOffset(0.dp, (-60).dp), alignment = Alignment.BottomStart, focusable = false)
            }
        }
        val button = middle("button")
        tap(button)
        assertTrue(menu.open)
        rule.onNodeWithText("Item 2").assertIsDisplayed()
        tap(button)
        assertFalse("the tap that closed it did not open it again", menu.open)
        Thread.sleep(500)
        tap(button)
        assertTrue(menu.open)
    }

    @Test fun anItemIsPickedAndTheMenuGoes() {
        page { Box(Modifier.align(Alignment.TopStart).size(60.dp)) { IosMenu(open, { open = false }, items) } }
        rule.runOnUiThread { open = true }
        rule.waitForIdle()
        tap(rule.onNodeWithText("Item 3", useUnmergedTree = true).fetchSemanticsNode().boundsInWindow.center)
        rule.waitUntil(3_000) { picked == 1 }
        assertFalse(open)
        assertEquals(0, under)
        rule.waitUntil(3_000) { rule.runOnUiThread { layer() } == null }
        rule.runOnUiThread { assertEquals(View.LAYER_TYPE_NONE, content.getChildAt(0).layerType) }
    }

    @Test fun aTapOnWhatIsNoItemLeavesItOpen() {
        val rows = listOf(MenuItem("Heading", header = true), MenuItem("Off", enabled = false) { picked++ }, MenuItem.Divider, MenuItem("On") { picked++ })
        var focusable by mutableStateOf(true)
        page { Box(Modifier.align(Alignment.CenterStart).size(60.dp)) { IosMenu(open, { open = false }, rows, focusable = focusable) } }
        for (f in listOf(true, false)) {
            rule.runOnUiThread { focusable = f; open = true }
            rule.waitForIdle()
            fun box(t: String) = rule.onNodeWithText(t, useUnmergedTree = true).fetchSemanticsNode().boundsInWindow
            val off = box("Off"); val item = box("On")
            // Its heading, an item that is off, and the line between two.
            for (at in listOf(box("Heading").center, off.center, Offset(off.center.x, (off.bottom + item.top) / 2))) {
                tap(at)
                assertTrue("still open after a tap at $at", open)
            }
            assertEquals(0, picked)
            assertEquals("the page heard nothing of it", 0, under)
            rule.runOnUiThread { open = false }
            rule.waitUntil(3_000) { rule.runOnUiThread { layer() } == null }
        }
    }

    @Test fun backClosesEither() {
        var focusable by mutableStateOf(true)
        page { Box(Modifier.size(60.dp)) { IosMenu(open, { open = false }, items, focusable = focusable) } }
        for (f in listOf(true, false)) {
            rule.runOnUiThread { focusable = f; open = true }
            rule.waitForIdle()
            rule.runOnUiThread { rule.activity.onBackPressedDispatcher.onBackPressed() }
            rule.waitForIdle()
            assertFalse(open)
            assertFalse("the activity stays", rule.activity.isFinishing)
        }
    }

    @Test fun aPageWithAVideoIsNotHeldStill() {
        var video by mutableStateOf(false)
        page {
            if (video) AndroidView({ TextureView(it) }, Modifier.size(120.dp).align(Alignment.Center))
            Box(Modifier.size(60.dp)) { IosMenu(open, { open = false }, items) }
        }
        for (v in listOf(false, true)) {
            rule.runOnUiThread { video = v }
            rule.waitForIdle()
            rule.runOnUiThread { open = true }
            rule.waitForIdle()
            rule.runOnUiThread {
                assertEquals(if (v) View.LAYER_TYPE_NONE else View.LAYER_TYPE_HARDWARE, content.getChildAt(0).layerType)
                open = false
            }
            rule.waitUntil(3_000) { rule.runOnUiThread { layer() } == null }
        }
    }

    /** A sheet over the keyboard, say. */
    @Test fun inASheetThatIsAWindowItIsAPopup() {
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_QWERTY
        rule.setContent { IosSheet({}) { Box(Modifier.size(300.dp)) { IosMenu(open, { open = false }, items) } } }
        rule.waitForIdle()
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
        val before = rule.runOnUiThread { windows() }
        rule.runOnUiThread { open = true }
        rule.waitForIdle()
        rule.runOnUiThread {
            assertEquals(null, layer())
            assertEquals(before + 1, windows())
        }
    }
}

/**
 * On the display's own frames: a compose rule lays the page out itself before
 * anything is drawn, and would hide a menu that comes a frame late.
 */
@RunWith(AndroidJUnit4::class)
class MenuLayerFirstFrameTest {
    @Test fun itIsInPlaceInTheFirstFrameItsLayerIsIn() {
        ActivityScenario.launch(androidx.activity.ComponentActivity::class.java).use { scenario ->
            var open by mutableStateOf(false)
            var drawing = 0
            val seen = ArrayList<Pair<Int, Float>>()
            var at: LayoutCoordinates? = null
            val items = List(5) { MenuItem("Item $it") } +
                MenuItem("Marked", icon = { Box(Modifier.size(20.dp).onPlaced { c -> at = c }.drawBehind { at?.let { seen += drawing to it.localToRoot(Offset.Zero).y } }) })
            scenario.onActivity { a ->
                a.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
                a.setContent { Box(Modifier.fillMaxSize()) { Box(Modifier.align(Alignment.BottomEnd).size(60.dp)) { IosMenu(open, { open = false }, items, alignment = Alignment.BottomEnd) } } }
            }
            var layered = false
            for (round in 0 until 3) {
                Thread.sleep(700)
                scenario.onActivity { a ->
                    val content = a.findViewById<ViewGroup>(android.R.id.content)
                    drawing = 0; seen.clear()
                    if (round == 0) content.viewTreeObserver.addOnDrawListener {
                        if ((0 until content.childCount).any { (content.getChildAt(it) as? PageLayerView)?.shown == true }) { drawing++; layered = true }
                    }
                    open = true
                }
                Thread.sleep(700)
                scenario.onActivity { a ->
                    assertTrue("in the page's window", layered)
                    val rest = at!!.localToRoot(Offset.Zero).y
                    assertEquals("round $round, the drawing it is first in: $seen", 1, seen.first().first)
                    // What growing from 0.9 can move it, and no more: never at the page's corner first.
                    val slack = 40 * a.resources.displayMetrics.density
                    assertTrue("round $round: $seen, at rest $rest", seen.all { kotlin.math.abs(it.second - rest) < slack })
                    open = false
                }
            }
        }
    }
}
