package me.yetone.alma.personal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs

class BotAvatarLiveTest {
    @Test
    fun profilesFollowTheShapes() {
        BotAvatarShape.entries.forEachIndexed { i, sh ->
            BotLive.shapeProfiles[i].forEachIndexed { k, r ->
                assertTrue("${sh.id}: radius $k is $r", r in 6f..17f)
            }
        }
        BotLive.shapeProfiles[BotAvatarShape.ORB.ordinal].forEach { assertEquals(12.4f, it, 0.05f) }
        val m = BotLive.markProfile
        // The bar stands up: its rays up and down reach far past the sides.
        assertTrue(m[54] > 3 * m[0] && m[18] > 3 * m[0])
    }

    @Test
    fun moodPoses() {
        val idle = BotLive.pose(BotMood.IDLE, 0, 1.0, false)
        assertEquals(1f, idle.eyes)
        val notify = BotLive.pose(BotMood.NOTIFY, 0, 1.0, false)
        assertTrue(notify.badge.a == 1f && notify.badge.x > 16 && notify.badge.y < 16)
        val think = BotLive.pose(BotMood.THINKING, 0, 1.0, false)
        assertTrue(think.dots.all { it.a > 0 } && think.eyes == 0f)
        val err0 = BotLive.pose(BotMood.ERROR, 0, 0.04, false)
        val err2 = BotLive.pose(BotMood.ERROR, 0, 2.0, false)
        assertTrue(abs(err0.cx) > 0.1f && err2.cx == 0f && err2.danger == 1f)
        val sleep = BotLive.pose(BotMood.SLEEP, 0, 1.0, false)
        assertTrue(sleep.r.all { it < 3f })
    }

    @Test
    fun morphsBetweenMoods() {
        val a = BotLiveAnim(BotMood.IDLE, 0.0)
        val (from, _) = a.pose(0, 5.0, false)
        val b = BotLiveAnim(BotMood.SLEEP, 5.0, from)
        val (mid, morphing) = b.pose(0, 5.1, false)
        assertTrue(morphing)
        assertTrue(mid.r[0] < 12.4f && mid.r[0] > 2.7f)
        val (_, done) = b.pose(0, 6.0, false)
        assertTrue(!done)
        // Asleep it holds still once the change has played (postmortem 371).
        assertTrue(b.moving(5.3))
        assertTrue(!b.moving(6.0))
        assertTrue(b.pose(0, 7.0, false).first.cy == b.pose(0, 9.3, false).first.cy)
        assertTrue(!BotLiveAnim(BotMood.IDLE, 0.0).moving(5.0))
    }
}
