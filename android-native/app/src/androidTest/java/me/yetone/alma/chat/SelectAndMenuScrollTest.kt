package me.yetone.alma.chat

import android.os.SystemClock
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.swipe
import androidx.compose.ui.geometry.Offset
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.MenuItem
import me.yetone.alma.design.rememberContextMenuAnchor
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Discord: flyingcrp — Select Text and a message's long-press menu could not be scrolled. */
@RunWith(AndroidJUnit4::class)
class SelectAndMenuScrollTest {
    @get:Rule val rule = createComposeRule()

    private fun scrollers(v: View, out: MutableList<SelectableScrollText> = mutableListOf()): List<SelectableScrollText> {
        if (v is SelectableScrollText) out.add(v)
        if (v is ViewGroup) for (i in 0 until v.childCount) scrollers(v.getChildAt(i), out)
        return out
    }

    /** A real finger drag, injected the way the screen sends it. */
    private fun drag(x: Float, fromY: Float, toY: Float) {
        val inst = InstrumentationRegistry.getInstrumentation()
        val down = SystemClock.uptimeMillis()
        inst.sendPointerSync(MotionEvent.obtain(down, down, MotionEvent.ACTION_DOWN, x, fromY, 0))
        val steps = 20
        for (i in 1..steps) {
            val y = fromY + (toY - fromY) * i / steps
            inst.sendPointerSync(MotionEvent.obtain(down, down + i * 16L, MotionEvent.ACTION_MOVE, x, y, 0))
        }
        inst.sendPointerSync(MotionEvent.obtain(down, down + (steps + 1) * 16L, MotionEvent.ACTION_UP, x, toY, 0))
    }

    @Test fun selectTextScrollsUnderTheFinger() {
        val text = (1..120).joinToString("\n") { "Line $it of a long answer, long enough to scroll." }
        rule.setContent { SelectTextSheet(text) {} }
        var scroller: SelectableScrollText? = null
        // The sheet is a window of its own: look through every window.
        rule.waitUntil(10_000) {
            scroller = findScroller()
            scroller != null
        }
        Thread.sleep(800) // the sheet's slide-in
        val s = scroller!!
        val loc = IntArray(2)
        rule.runOnIdle { s.getLocationOnScreen(loc) }
        val x = loc[0] + s.width / 2f
        val y0 = loc[1] + s.height * 0.8f
        val y1 = loc[1] + s.height * 0.2f
        drag(x, y0, y1)
        rule.waitForIdle()
        val scrolled = rule.runOnIdle { s.scrollY }
        val info = rule.runOnIdle { "h=${s.height} layout=${s.layout?.height} loc=${loc.toList()} canScroll=${s.canScrollVertically(1)} win=${s.rootView.javaClass.name}" }
        assertTrue("the text scrolled (scrollY=$scrolled) $info", scrolled > 0)
    }

    /** Claiming the text's touches must not cost the sheet its pull-down. */
    @Test fun pullingDownAtTheTopStillDismissesTheSheet() {
        val text = (1..120).joinToString("\n") { "Line $it of a long answer, long enough to scroll." }
        var dismissed = false
        rule.setContent { SelectTextSheet(text) { dismissed = true } }
        var scroller: SelectableScrollText? = null
        rule.waitUntil(10_000) { scroller = findScroller(); scroller != null }
        Thread.sleep(800)
        val s = scroller!!
        val loc = IntArray(2)
        rule.runOnIdle { s.getLocationOnScreen(loc) }
        drag(loc[0] + s.width / 2f, loc[1] + s.height * 0.1f, loc[1] + s.height * 0.9f)
        rule.waitUntil(5_000) { dismissed }
    }

    private fun findScroller(): SelectableScrollText? {
        var found: SelectableScrollText? = null
        InstrumentationRegistry.getInstrumentation().runOnMainSync {
            @Suppress("UNCHECKED_CAST")
            val views = runCatching {
                val wmg = Class.forName("android.view.WindowManagerGlobal")
                val inst = wmg.getMethod("getInstance").invoke(null)
                val f = wmg.getDeclaredField("mViews").apply { isAccessible = true }
                (f.get(inst) as List<View>).toList()
            }.getOrDefault(emptyList())
            found = views.flatMap { scrollers(it) }.firstOrNull { it.isAttachedToWindow && it.height > 0 }
        }
        return found
    }

    @Test fun aLongMessageMenuScrollsToItsLastItem() {
        val items = (1..24).map { MenuItem("Action $it", "doc.on.doc") {} }
        rule.setContent {
            val anchor = rememberContextMenuAnchor()
            MessageContextMenu({ true }, items, alignEnd = false, anchor = anchor, onDismiss = {}) {
                MessagePreview((1..60).joinToString("\n") { "Paragraph $it" }, user = false)
            }
        }
        rule.waitForIdle()
        Thread.sleep(500)
        // The menu's own root, in the page's window or in one of its own; drag within its lower part.
        repeat(4) {
            rule.onNode(isRoot() and hasAnyDescendant(hasText("Action 1"))).performTouchInput {
                swipe(Offset(centerX, height * 0.9f), Offset(centerX, height * 0.45f), 300)
            }
            rule.waitForIdle()
        }
        rule.onNodeWithText("Action 24").assertIsDisplayed()
    }
}
