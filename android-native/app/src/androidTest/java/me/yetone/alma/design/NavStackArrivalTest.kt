package me.yetone.alma.design

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * A page pushed is composed in the first frame after the tap, its rows come
 * from the end up over the next ones, and none of it is left half done when
 * the path changes on the way (postmortem/424).
 */
@RunWith(AndroidJUnit4::class)
class NavStackArrivalTest {
    @get:Rule val rule = createComposeRule()

    private val path = NavPath()
    private val lists = HashMap<String, LazyListState>()
    private val heights = HashMap<String, Int>()
    private val drawn = HashSet<String>()

    private fun show() {
        rule.mainClock.autoAdvance = false
        rule.setContent {
            NavStack(path, root = { Box(Modifier.fillMaxSize()) }) { id ->
                val list = lists.getOrPut(id) { LazyListState(firstVisibleItemIndex = 59) }
                val arrival = LocalArrival.current
                androidx.compose.runtime.DisposableEffect(Unit) { drawn += id; onDispose { drawn -= id } }
                LazyColumn(Modifier.fillMaxSize().onSizeChanged { heights[id] = it.height }.arrivesFromEnd(), list) {
                    if (!arrival.begun) return@LazyColumn
                    items(60) { Box(Modifier.fillMaxWidth().height(40.dp)) }
                }
            }
        }
        rule.waitForIdle()
    }

    private fun frame() { rule.mainClock.advanceTimeByFrame(); rule.waitForIdle() }

    /** Of the list's own height, from the top of the first row in it to its end. */
    private fun laidOut(id: String): Int = lists[id]!!.layoutInfo.viewportSize.height

    private fun assertWhole(id: String) {
        val info = lists[id]!!.layoutInfo
        assertEquals(heights[id], info.viewportSize.height)
        assertEquals(59, info.visibleItemsInfo.last().index)
        assertTrue("rows up to the top", info.visibleItemsInfo.first().offset <= 0)
    }

    @Test fun rowsComeFromTheEndUp() {
        show()
        rule.runOnIdle { path.push("a") }
        frame()
        assertTrue("composed in the first frame", "a" in drawn)
        val seen = ArrayList<Int>()
        repeat(12) {
            val info = lists["a"]!!.layoutInfo
            if (info.totalItemsCount > 0) {
                assertEquals("the end in view all along", 59, info.visibleItemsInfo.last().index)
                assertTrue(info.visibleItemsInfo.last().let { it.offset + it.size } <= info.viewportEndOffset)
            }
            seen += if (info.totalItemsCount == 0) 0 else laidOut("a")
            frame()
        }
        assertEquals("no rows in the page's first frame", 0, seen.first())
        assertTrue("over more than one frame: $seen", seen.filter { it > 0 }.distinct().size >= 2)
        assertEquals("only ever more: $seen", seen.sorted(), seen)
        assertWhole("a")
    }

    @Test fun anotherPageOverOneOnItsWayIn() {
        show()
        rule.runOnIdle { path.push("a") }
        repeat(3) { frame() }
        rule.runOnIdle { path.push("b") }
        repeat(80) { frame() }
        assertEquals(setOf("a", "b"), drawn)
        assertWhole("a")
        assertWhole("b")
    }

    @Test fun goneAgainAtOnce() {
        show()
        rule.runOnIdle { path.push("a") }
        frame()
        rule.runOnIdle { path.pop() }
        repeat(80) { frame() }
        assertFalse("a" in drawn)
        // And the next one comes in whole.
        rule.runOnIdle { path.push("b") }
        repeat(80) { frame() }
        assertEquals(setOf("b"), drawn)
        assertWhole("b")
    }

    @Test fun oneInPlaceOfAnother() {
        show()
        rule.runOnIdle { path.push("a") }
        repeat(80) { frame() }
        rule.runOnIdle { path.set(listOf("b")) }
        frame()
        assertEquals("the old one under it", setOf("a", "b"), drawn)
        repeat(80) { frame() }
        assertEquals(setOf("b"), drawn)
        assertWhole("b")
    }
}
