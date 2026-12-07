package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ScreenAutoUnlockTest {
    @Test
    fun keepsRememberedPasswordUntilThreshold() {
        assertEquals(3, AUTO_UNLOCK_FORGET_THRESHOLD)

        val first = recordAutoUnlockFailure(0)
        assertEquals(1, first.first)
        assertFalse("a single transient still_locked must not wipe Keychain", first.second)

        val second = recordAutoUnlockFailure(first.first)
        assertEquals(2, second.first)
        assertFalse("two misses still keep the saved password", second.second)

        val third = recordAutoUnlockFailure(second.first)
        assertEquals(0, third.first)
        assertTrue("three consecutive misses clear a stale password", third.second)
    }

    @Test
    fun clampsNegativePriorCount() {
        val step = recordAutoUnlockFailure(-4)
        assertEquals(1, step.first)
        assertFalse(step.second)
    }
}
