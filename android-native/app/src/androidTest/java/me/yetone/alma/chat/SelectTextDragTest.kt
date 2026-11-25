package me.yetone.alma.chat

import android.os.SystemClock
import android.util.Log
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Discord: flyingcrp (4.67) — in Select Text, a message taller than the
 * screen could not be scrolled while selecting, nor a selection dragged
 * past the bottom of what shows.
 */
@RunWith(AndroidJUnit4::class)
class SelectTextDragTest {
    @get:Rule val rule = createComposeRule()
    private val inst get() = InstrumentationRegistry.getInstrumentation()
    private val text = (1..150).joinToString("\n") { "Line $it of a long answer, long enough to scroll the sheet." }

    private fun all(v: View, out: MutableList<View> = mutableListOf()): List<View> {
        out.add(v)
        if (v is ViewGroup) for (i in 0 until v.childCount) all(v.getChildAt(i), out)
        return out
    }

    private fun textView(): TextView? {
        var found: TextView? = null
        inst.runOnMainSync {
            @Suppress("UNCHECKED_CAST")
            val views = runCatching {
                val wmg = Class.forName("android.view.WindowManagerGlobal")
                val i = wmg.getMethod("getInstance").invoke(null)
                val f = wmg.getDeclaredField("mViews").apply { isAccessible = true }
                (f.get(i) as List<View>).toList()
            }.getOrDefault(emptyList())
            found = views.flatMap { all(it) }.filterIsInstance<TextView>()
                .firstOrNull { it.isAttachedToWindow && it.height > 0 && it.text.startsWith("Line 1 ") }
        }
        return found
    }

    /** The scroll offset of whatever scrolls the text: the TextView itself, or a scroll parent. */
    private fun scrolled(tv: TextView): Int {
        var y = 0
        inst.runOnMainSync {
            y = tv.scrollY
            var p = tv.parent
            while (p is View) { y += p.scrollY; p = p.parent }
        }
        return y
    }

    /** The visible window of the text on screen: top and bottom. */
    private fun visible(tv: TextView): Pair<Float, Float> {
        var r = 0f to 0f
        inst.runOnMainSync {
            val rect = android.graphics.Rect()
            tv.getGlobalVisibleRect(rect)
            val loc = IntArray(2); tv.getLocationOnScreen(loc)
            val win = IntArray(2); tv.rootView.getLocationOnScreen(win)
            r = (rect.top + win[1]).toFloat() to (rect.bottom + win[1]).toFloat()
        }
        return r
    }

    private fun x(tv: TextView): Float {
        val loc = IntArray(2)
        inst.runOnMainSync { tv.getLocationOnScreen(loc) }
        return loc[0] + tv.width * 0.12f
    }

    private fun ev(down: Long, t: Long, action: Int, x: Float, y: Float) =
        inst.sendPointerSync(MotionEvent.obtain(down, t, action, x, y, 0).apply { source = android.view.InputDevice.SOURCE_TOUCHSCREEN })

    private fun open(): TextView {
        rule.setContent { SelectTextSheet(text) {} }
        var tv: TextView? = null
        rule.waitUntil(10_000) { tv = textView(); tv != null }
        Thread.sleep(900)
        return tv!!
    }

    private fun selection(tv: TextView): Pair<Int, Int> {
        var s = 0 to 0
        inst.runOnMainSync { s = tv.selectionStart to tv.selectionEnd }
        return s
    }

    private fun longPress(x: Float, y: Float): Long {
        val down = SystemClock.uptimeMillis()
        ev(down, down, MotionEvent.ACTION_DOWN, x, y)
        Thread.sleep(900)
        return down
    }

    private fun move(down: Long, x: Float, fromY: Float, toY: Float, steps: Int = 20) {
        for (i in 1..steps) {
            ev(down, SystemClock.uptimeMillis(), MotionEvent.ACTION_MOVE, x, fromY + (toY - fromY) * i / steps)
            Thread.sleep(16)
        }
    }

    /** Long-press a word, then scroll the text with a fresh drag: the selection stays, the text moves. */
    @Test fun scrollsWhileSomethingIsSelected() {
        val tv = open()
        val (top, bottom) = visible(tv)
        val x = x(tv)
        val d = longPress(x, top + (bottom - top) * 0.3f)
        ev(d, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, x, top + (bottom - top) * 0.3f)
        Thread.sleep(600)
        val sel = selection(tv)
        val before = scrolled(tv)
        val d2 = SystemClock.uptimeMillis()
        val y0 = top + (bottom - top) * 0.8f
        ev(d2, d2, MotionEvent.ACTION_DOWN, x, y0)
        move(d2, x, y0, top + (bottom - top) * 0.2f)
        ev(d2, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, x, top + (bottom - top) * 0.2f)
        Thread.sleep(600)
        val after = scrolled(tv)
        Log.i("SelectTextDragTest", "scroll while selected: sel=$sel scroll $before -> $after, sel now ${selection(tv)}")
        assertTrue("selected something: $sel", sel.first != sel.second)
        assertTrue("the text scrolled while selected ($before -> $after)", after > before + 50)
        assertTrue("the selection outlived the scroll (${selection(tv)})", selection(tv) == sel)
    }

    /** Long-press, then drag down to the bottom edge and hold: the text scrolls on and the selection grows past what showed. */
    @Test fun dragSelectRunsPastTheBottom() {
        val tv = open()
        val (top, bottom) = visible(tv)
        val x = x(tv)
        val y0 = top + (bottom - top) * 0.3f
        val d = longPress(x, y0)
        val before = scrolled(tv)
        move(d, x, y0, bottom - 4f)
        repeat(60) { ev(d, SystemClock.uptimeMillis(), MotionEvent.ACTION_MOVE, x, bottom - 4f + (it % 2)); Thread.sleep(33) }
        val after = scrolled(tv)
        val sel = selection(tv)
        ev(d, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, x, bottom - 4f)
        Log.i("SelectTextDragTest", "drag-select: scroll $before -> $after, sel=$sel")
        assertTrue("the text scrolled under a drag-select held at the bottom ($before -> $after)", after > before + 100)
    }

    /** Drag the end handle to the bottom edge and hold: the text scrolls on. */
    @Test fun handleHeldAtTheBottomScrolls() {
        val tv = open()
        val (top, bottom) = visible(tv)
        val x = x(tv)
        val y0 = top + (bottom - top) * 0.3f
        val d = longPress(x, y0)
        ev(d, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, x, y0)
        Thread.sleep(1500)
        // The end handle: the selection handle popup lowest and furthest right.
        var hx = 0f; var hy = 0f
        inst.runOnMainSync {
            @Suppress("UNCHECKED_CAST")
            val roots = runCatching {
                val wmg = Class.forName("android.view.WindowManagerGlobal")
                val i = wmg.getMethod("getInstance").invoke(null)
                val f = wmg.getDeclaredField("mViews").apply { isAccessible = true }
                (f.get(i) as List<View>).toList()
            }.getOrDefault(emptyList())
            val handles = roots.flatMap { all(it) }
                .filter { it.javaClass.name.contains("HandleView") && it.isShown && it.width > 0 }
                .map { h -> val loc = IntArray(2); h.getLocationOnScreen(loc); Triple(h, loc[0] + h.width / 2f, loc[1] + h.height / 2f) }
            Log.i("SelectTextDragTest", "handles: " + handles.map { "${it.first.javaClass.simpleName}@${it.second},${it.third} ${it.first.width}x${it.first.height}" })
            val end = handles.maxWithOrNull(compareBy({ it.third }, { it.second }))
            if (end != null) { hx = end.second; hy = end.third }
        }
        assertTrue("an end handle shows", hy > 0f)
        val before = scrolled(tv)
        val selBefore = selection(tv)
        val d2 = SystemClock.uptimeMillis()
        ev(d2, d2, MotionEvent.ACTION_DOWN, hx, hy)
        move(d2, hx, hy, bottom - 4f)
        repeat(60) { ev(d2, SystemClock.uptimeMillis(), MotionEvent.ACTION_MOVE, hx, bottom - 4f + (it % 2)); Thread.sleep(33) }
        val after = scrolled(tv)
        val sel = selection(tv)
        ev(d2, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, hx, bottom - 4f)
        Log.i("SelectTextDragTest", "handle: scroll $before -> $after, sel $selBefore -> $sel")
        assertTrue("the end handle moved (${selBefore} -> $sel)", sel.second > selBefore.second)
        assertTrue("the text scrolled with the handle held at the bottom ($before -> $after)", after > before + 100)
    }

    /** A tap off the selection still clears it, as LinkMovementMethod did. */
    @Test fun aTapClearsTheSelection() {
        val tv = open()
        val (top, bottom) = visible(tv)
        val x = x(tv)
        val y0 = top + (bottom - top) * 0.3f
        val d = longPress(x, y0)
        ev(d, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, x, y0)
        Thread.sleep(800)
        val sel = selection(tv)
        val y1 = top + (bottom - top) * 0.6f
        val d2 = SystemClock.uptimeMillis()
        ev(d2, d2, MotionEvent.ACTION_DOWN, x, y1)
        Thread.sleep(60)
        ev(d2, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, x, y1)
        Thread.sleep(500)
        val after = selection(tv)
        Log.i("SelectTextDragTest", "tap: sel $sel -> $after")
        assertTrue("something was selected ($sel)", sel.first != sel.second)
        assertTrue("a tap cleared it ($after)", after.first == after.second)
    }
}
