package me.yetone.alma.design

import android.content.res.Configuration
import android.view.ViewGroup
import android.view.inspector.WindowInspector
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.test.core.app.ActivityScenario
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.layout.onPlaced
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.dp
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import kotlin.math.abs

/**
 * A sheet over a page is drawn in the page's window (postmortem 451): it
 * rests, follows the finger, closes and gives way to the keyboard as
 * Material's did in a window of its own.
 */
@RunWith(AndroidJUnit4::class)
class SheetLayerTest {
    @get:Rule val rule = createAndroidComposeRule<androidx.activity.ComponentActivity>()
    private var open by mutableStateOf(false)
    private var refuse = false
    private var closed by mutableIntStateOf(0)
    private var under by mutableIntStateOf(0)
    private var keyboard = 0
    private var top: LayoutCoordinates? = null
    private var pageHeight = 0

    @Before fun phone() {
        // As the app's own activity: edge to edge, and never panned.
        rule.runOnUiThread {
            androidx.core.view.WindowCompat.setDecorFitsSystemWindows(rule.activity.window, false)
            @Suppress("DEPRECATION") rule.activity.window.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
        }
        keyboard = rule.activity.resources.configuration.keyboard
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
        rule.waitUntil(5_000) { rule.runOnUiThread { rule.activity.hasWindowFocus() } }
    }

    @After fun restore() { rule.activity.resources.configuration.keyboard = keyboard }

    private val content get() = rule.activity.findViewById<ViewGroup>(android.R.id.content)
    private val dp get() = rule.activity.resources.displayMetrics.density
    private fun layers() = (0 until content.childCount).map(content::getChildAt).filterIsInstance<PageLayerView>()
    private fun windows() = WindowInspector.getGlobalWindowViews().count { it !== rule.activity.window.decorView && it.isAttachedToWindow }
    private fun insets() = ViewCompat.getRootWindowInsets(content)!!
    private fun y() = rule.runOnUiThread { top!!.positionInWindow().y }
    private fun near(what: String, want: Float, got: Float) = assertTrue("$what: want $want, got $got", abs(want - got) <= 2.5f)
    private fun gone() = rule.waitUntil(3_000) { rule.runOnUiThread { layers().isEmpty() && windows() == 0 } }

    private fun page(sheet: @Composable () -> Unit) {
        rule.setContent {
            Box(Modifier.fillMaxSize().clickable { under++ }.imePadding().onGloballyPositioned { pageHeight = it.size.height })
            if (open) sheet()
        }
        rule.waitForIdle()
        rule.runOnUiThread { open = true }
        rule.waitForIdle()
        assertEquals("a layer of the page", 1, rule.runOnUiThread { layers().size })
        assertEquals("no window", 0, rule.runOnUiThread { windows() })
    }

    @Composable private fun Sheet(two: Boolean = false, medium: Boolean = false, mayClose: () -> Boolean = { true }, content: @Composable ColumnScope.() -> Unit) =
        IosSheet({ closed++; if (!refuse) open = false }, rememberSheetState(skipPartiallyExpanded = !two, mayClose), grabber = false, medium = medium, twoDetents = two, content = content)

    @Composable private fun Tall(height: Int = 2000) =
        Box(Modifier.fillMaxWidth().height(height.dp).testTag("body").onGloballyPositioned { top = it })

    private val h get() = content.height.toFloat()
    private val statusTop get() = insets().getInsets(WindowInsetsCompat.Type.statusBars()).top.toFloat()
    private val mediumTop get() = h * (1f - 0.516f) - 8 * dp

    private fun pull(from: Offset, to: Offset, ms: Long) { rule.onNodeWithTag("body").performTouchInput { swipe(from, to, ms) }; rule.waitForIdle() }

    @Test fun restsWhereItsHeightPutsIt() {
        page { Sheet { Tall(300) } }
        near("short", h - 300 * dp, y())
    }

    @Test fun aTallOneStopsUnderTheStatusBar() {
        page { Sheet { Tall() } }
        near("tall", statusTop, y())
    }

    @Test fun aMediumOneFloats() {
        page { Sheet(medium = true) { Tall(200) } }
        near("medium", h - 8 * dp - h * 0.516f, y())
    }

    @Test fun aFlickTakesItUpAndDownAPlaceAtATime() {
        page { Sheet(two = true) { Tall() } }
        near("medium", mediumTop, y())
        pull(Offset(200f, 600f), Offset(200f, 300f), 60)
        near("large", statusTop, y())
        pull(Offset(200f, 300f), Offset(200f, 700f), 60)
        near("medium again", mediumTop, y())
        assertEquals(0, closed)
        pull(Offset(200f, 200f), Offset(200f, 600f), 60)
        gone()
        assertEquals("once", 1, closed)
    }

    /** Its last points off the screen took as long as all the rest, and the
     *  page stayed out of reach for them. */
    @Test fun flickedOutItIsGoneAsItCrossesTheEdge() {
        page { Sheet { Tall(500) } }
        rule.mainClock.autoAdvance = false
        rule.onNodeWithTag("body").performTouchInput { swipe(Offset(200f, 200f), Offset(200f, 600f), 60) }
        var ms = 0
        var last = y()
        while (closed == 0 && ms < 1_000) { last = y(); rule.mainClock.advanceTimeByFrame(); rule.waitForIdle(); ms += 16 }
        assertTrue("let go of after $ms ms", ms <= 288)
        val edge = rule.runOnUiThread { content.height }
        assertTrue("not before it is off: $last of $edge", last > edge * 0.85f)
        rule.mainClock.autoAdvance = true
        gone()
        assertEquals("once", 1, closed)
    }

    @Test fun itStaysUnderTheFinger() {
        page { Sheet { Tall(500) } }
        val was = y()
        rule.onNodeWithTag("body").performTouchInput { down(Offset(300f, 200f)); moveBy(Offset(0f, 60f)); moveBy(Offset(0f, 100f)) }
        rule.waitForIdle()
        val held = y()
        assertTrue("follows: $was → $held", held - was in 100f..161f)
        rule.onNodeWithTag("body").performTouchInput { moveBy(Offset(0f, 40f)) }
        rule.waitForIdle()
        near("px for px", held + 40f, y())
        // Not far, and at rest: back to where it was.
        rule.mainClock.advanceTimeBy(200)
        rule.onNodeWithTag("body").performTouchInput { moveBy(Offset(0f, -120f), 300); advanceEventTime(200); up() }
        rule.waitForIdle()
        near("back", was, y())
        assertEquals(0, closed)
    }

    @Test fun aListScrollsOnceTheSheetIsUpAndMovesTheSheetAtItsTop() {
        var first = { 0 }
        page {
            Sheet(two = true) {
                val list = rememberLazyListState()
                first = { list.firstVisibleItemIndex * 10_000 + list.firstVisibleItemScrollOffset }
                LazyColumn(Modifier.fillMaxWidth().testTag("body").onGloballyPositioned { top = it }, list) { items(100) { Box(Modifier.fillMaxWidth().height(60.dp)) } }
            }
        }
        near("medium", mediumTop, y())
        // The way up is the sheet's; the rest of the same pull the list's.
        rule.onNodeWithTag("body").performTouchInput { down(Offset(200f, (h - mediumTop) * 0.8f)); repeat(10) { moveBy(Offset(0f, -20f)) } }
        rule.waitForIdle()
        assertEquals("the list waits", 0, first())
        rule.onNodeWithTag("body").performTouchInput { repeat(60) { moveBy(Offset(0f, -30f)) } }
        rule.waitForIdle()
        near("large", statusTop, y())
        assertTrue("then scrolls", first() > 0)
        rule.onNodeWithTag("body").performTouchInput { advanceEventTime(300); up() }
        rule.waitForIdle()
        near("still large", statusTop, y())
        // Back to its top, and on: the sheet comes down.
        rule.onNodeWithTag("body").performTouchInput { down(Offset(200f, 200f)); repeat(100) { moveBy(Offset(0f, 30f)) } }
        rule.waitForIdle()
        assertEquals(0, first())
        assertTrue("came down: ${y()}", y() > statusTop + 100)
        rule.onNodeWithTag("body").performTouchInput { advanceEventTime(300); up() }
        gone()
        assertEquals(1, closed)
    }

    @Test fun aTapBesideItClosesItAndOneOnItDoesNot() {
        page { Sheet { Tall(300) } }
        rule.runOnUiThread { tap(content, content.width / 2f, h - 100 * dp) }
        rule.waitForIdle()
        assertEquals(0, closed)
        rule.runOnUiThread { tap(content, content.width / 2f, y() / 2) }
        rule.waitForIdle()
        gone()
        assertEquals(1, closed)
        assertEquals("not for the page", 0, under)
    }

    @Test fun itStaysWhileItMayNotClose() {
        page { Sheet(mayClose = { false }) { Tall(500) } }
        val was = y()
        rule.runOnUiThread { tap(content, 200f, 200f) }
        rule.waitForIdle()
        rule.runOnUiThread { rule.activity.onBackPressedDispatcher.onBackPressed() }
        rule.waitForIdle()
        pull(Offset(200f, 100f), Offset(200f, 900f), 80)
        near("stays", was, y())
        assertEquals(0, closed)
    }

    @Test fun itComesBackWhenTheCallerWillNotHaveIt() {
        refuse = true
        page { Sheet { Tall(300) } }
        val was = y()
        pull(Offset(200f, 50f), Offset(200f, 600f), 60)
        rule.mainClock.advanceTimeBy(1_000)
        rule.waitForIdle()
        assertEquals(1, closed)
        near("back up", was, y())
    }

    @Test fun backTakesTheContentThenAPlaceThenTheSheet() {
        var inside by mutableStateOf(true)
        page { Sheet(two = true) { Tall(); BackHandler(inside) { inside = false } } }
        pull(Offset(200f, 600f), Offset(200f, 300f), 60)
        near("large", statusTop, y())
        fun back() { rule.runOnUiThread { rule.activity.onBackPressedDispatcher.onBackPressed() }; rule.waitForIdle() }
        back(); assertFalse(inside); near("the content's", statusTop, y())
        back(); near("medium", mediumTop, y()); assertEquals(0, closed)
        back(); gone(); assertEquals(1, closed)
    }

    @Test fun takenOutItSlidesOffWithThePageAlreadyTouchable() {
        page { Sheet { Tall(500) } }
        val was = y()
        rule.mainClock.autoAdvance = false
        rule.runOnUiThread { open = false }
        repeat(6) { rule.mainClock.advanceTimeByFrame(); rule.waitForIdle() }
        assertEquals(1, rule.runOnUiThread { layers().size })
        assertTrue("on its way: $was → ${y()}", y() > was + 50)
        rule.runOnUiThread { tap(content, 200f, 200f) }
        rule.mainClock.autoAdvance = true
        gone()
        assertEquals("the page's", 1, under)
        assertEquals(0, closed)
    }

    @Test fun anotherSheetAndAnAlertStandOverIt() {
        var second by mutableStateOf(false)
        var ask by mutableStateOf(false)
        page {
            Sheet { Tall() }
            if (second) IosSheet({ second = false }, grabber = false) { Box(Modifier.fillMaxWidth().height(2000.dp).testTag("second")) }
            if (ask) IosAlert("Really?", null, listOf(AlertButton("OK", AlertButton.Role.Cancel)), { ask = false })
        }
        rule.runOnUiThread { second = true }; rule.waitForIdle()
        assertEquals(2, rule.runOnUiThread { layers().size })
        near("10dp under the first's top", statusTop + 10 * dp, rule.onNodeWithTag("second").fetchSemanticsNode().positionInWindow.y)
        rule.runOnUiThread { ask = true }; rule.waitForIdle()
        assertEquals(3, rule.runOnUiThread { layers().size })
        rule.onNodeWithText("OK").performClick(); rule.waitForIdle()
        rule.runOnUiThread { rule.activity.onBackPressedDispatcher.onBackPressed() }; rule.waitForIdle()
        rule.waitUntil(3_000) { rule.runOnUiThread { layers().size == 1 } }
        assertFalse(second); assertTrue(open)
    }

    @Test fun aMenuInItIsALayerOverIt() {
        var menu by mutableStateOf(false)
        var picked = 0
        page { Sheet { Tall(500); Box { IosMenu(menu, { menu = false }, listOf(MenuItem("Pick") { picked++ })) } } }
        rule.runOnUiThread { menu = true }; rule.waitForIdle()
        assertEquals(2, rule.runOnUiThread { layers().size })
        assertEquals(0, rule.runOnUiThread { windows() })
        rule.onNodeWithText("Pick").performClick(); rule.waitForIdle()
        rule.waitUntil(3_000) { rule.runOnUiThread { layers().size == 1 } }
        assertEquals(1, picked); assertTrue(open)
    }

    @Test fun theKeyboardLiftsTheSheetAndNotThePage() {
        var text by mutableStateOf("")
        page { Sheet { Tall(300); BasicTextField(text, { text = it }, Modifier.fillMaxWidth().height(60.dp).testTag("field")) } }
        val page = pageHeight
        val was = y()
        rule.onNodeWithTag("field").performClick()
        rule.waitUntil(8_000) { rule.runOnUiThread { insets().isVisible(WindowInsetsCompat.Type.ime()) && !rule.activity.window.decorView.isLayoutRequested } }
        rule.waitUntil(5_000) { val a = y(); Thread.sleep(300); rule.waitForIdle(); a == y() }
        val keys = rule.runOnUiThread { insets().getInsets(WindowInsetsCompat.Type.ime()).bottom }
        near("over the keyboard", maxOf(was - keys, statusTop), y())
        assertEquals("the page as it was", page, pageHeight)
        rule.runOnUiThread { open = false }
        gone()
        rule.waitUntil(5_000) { rule.runOnUiThread { !insets().isVisible(WindowInsetsCompat.Type.ime()) } }
        Thread.sleep(800); rule.waitForIdle()
        assertEquals("and never moved", page, pageHeight)
    }
}

/** On the display's own frames: a compose rule lays the page out itself before anything is drawn. */
@RunWith(AndroidJUnit4::class)
class SheetLayerFirstFrameTest {
    @Test fun itIsOnItsWayUpInTheFirstFrameItsLayerIsIn() {
        ActivityScenario.launch(androidx.activity.ComponentActivity::class.java).use { scenario ->
            var open by mutableStateOf(false)
            var at: LayoutCoordinates? = null
            var insetTop = -1
            val seen = ArrayList<Float>()
            val tops = ArrayList<Int>()
            scenario.onActivity { a ->
                androidx.core.view.WindowCompat.setDecorFitsSystemWindows(a.window, false)
                a.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
                a.setContent {
                    Box(Modifier.fillMaxSize())
                    if (open) IosSheet({ open = false }, grabber = false) {
                        insetTop = WindowInsets.navigationBars.getBottom(LocalDensity.current)
                        Box(Modifier.fillMaxWidth().height(2000.dp).onPlaced { at = it })
                    }
                }
            }
            for (round in 0 until 3) {
                Thread.sleep(700)
                scenario.onActivity { a ->
                    val content = a.findViewById<ViewGroup>(android.R.id.content)
                    seen.clear(); tops.clear()
                    if (round == 0) content.viewTreeObserver.addOnDrawListener {
                        if ((0 until content.childCount).any { (content.getChildAt(it) as? PageLayerView)?.shown == true }) {
                            seen += at?.takeIf { it.isAttached }?.positionInWindow()?.y ?: Float.NaN
                            tops += insetTop
                        }
                    }
                    open = true
                }
                Thread.sleep(900)
                scenario.onActivity { a ->
                    val h = a.findViewById<ViewGroup>(android.R.id.content).height
                    val bars = ViewCompat.getRootWindowInsets(a.window.decorView)!!.getInsets(WindowInsetsCompat.Type.systemBars())
                    assertTrue("round $round, in view at once: $seen", seen.size > 3 && seen.first() < h - 40)
                    assertTrue("round $round, only ever up: $seen", seen.zipWithNext().all { (x, y) -> y <= x + 0.5f })
                    assertEquals("round $round: $seen", bars.top.toFloat(), seen.last(), 1f)
                    assertTrue("round $round, its insets from the first frame: $tops, bars $bars", tops.all { it == bars.bottom })
                    open = false
                }
            }
        }
    }
}

private fun tap(view: android.view.View, x: Float, y: Float) {
    val at = android.os.SystemClock.uptimeMillis()
    for (action in intArrayOf(android.view.MotionEvent.ACTION_DOWN, android.view.MotionEvent.ACTION_UP)) {
        val e = android.view.MotionEvent.obtain(at, at + 10, action, x, y, 0)
        view.dispatchTouchEvent(e); e.recycle()
    }
}
