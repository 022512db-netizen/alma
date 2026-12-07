package me.yetone.alma.agents

import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs

/**
 * The working matrix, as desktop-native's TestHdsWorkingLevels: the light
 * goes round with no jump, each step of the 25 fps clock moves every dot only
 * a little, and the band is always somewhere in the matrix.
 */
class AgentWorkingIndicatorTest {
    @Test
    fun theLightGoesRoundWithNoJump() {
        val first = workingLevels(0.0)
        val last = workingLevels(0.99999)
        for (i in 0 until 9) assertTrue("dot $i jumps at the wrap", abs(first[i] - last[i]) < 1e-3f)
        val steps = 40 // a 1.6s pass on the 25 fps clock
        var prev = workingLevels(0.0)
        for (s in 1..steps) {
            val lv = workingLevels(s.toDouble() / steps)
            for (i in 0 until 9) assertTrue("step $s: dot $i moves too far in one tick", abs(lv[i] - prev[i]) <= .45f)
            assertTrue("step $s: the matrix is dark", lv.max() >= .2f)
            prev = lv
        }
        val early = workingLevels(1.0 / 7)
        assertTrue("the top-left dot lights before the bottom-right", early[0] > early[8])
    }
}
