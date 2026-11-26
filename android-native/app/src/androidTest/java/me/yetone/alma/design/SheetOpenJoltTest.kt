package me.yetone.alma.design

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import kotlin.math.abs

/**
 * A `[.medium, .large]` sheet opens in one movement. Its lift to iOS's
 * medium spot was applied only once the sheet had settled, so it slid up,
 * stopped, then jumped up again (Discord: tangcuyu, the subagent page).
 */
@RunWith(AndroidJUnit4::class)
class SheetOpenJoltTest {
    @get:Rule val rule = createComposeRule()

    @Test fun opensWithoutAJumpAtTheEnd() {
        val tops = mutableListOf<Float>()
        var latest = Float.NaN
        var windowHeight = 0
        rule.mainClock.autoAdvance = false
        rule.setContent {
            windowHeight = androidx.compose.ui.platform.LocalWindowInfo.current.containerSize.height
            IosSheet({}, rememberModalBottomSheetState(skipPartiallyExpanded = false), grabber = false, twoDetents = true) {
                Box(Modifier.fillMaxWidth().height(2000.dp).onGloballyPositioned { latest = it.positionInWindow().y })
            }
        }
        repeat(150) {
            rule.mainClock.advanceTimeByFrame()
            rule.waitForIdle()
            if (!latest.isNaN()) tops += latest
        }
        val steps = tops.zipWithNext { a, b -> b - a }
        android.util.Log.i("SheetOpenJolt", "tops=${tops.map { it.toInt() }}")
        assertTrue("never drawn", tops.size > 10)
        // A spring slows down and stops: past its fastest frame, no frame
        // moves further than the one before it.
        val peak = steps.indices.maxByOrNull { abs(steps[it]) }!!
        for (i in peak + 1 until steps.size) {
            assertTrue("frame $i jumped ${steps[i]}px after ${steps[i - 1]}px: ${tops.map { it.toInt() }}", abs(steps[i]) <= abs(steps[i - 1]) + 3f)
        }
        // And it rests where iOS's medium card does: 51.6% of the window tall, 8dp off the bottom.
        val want = windowHeight * (1f - 0.516f) - 8f * androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().targetContext.resources.displayMetrics.density
        assertTrue("rests at ${tops.last()}, want $want", abs(tops.last() - want) < 3f)
    }
}
