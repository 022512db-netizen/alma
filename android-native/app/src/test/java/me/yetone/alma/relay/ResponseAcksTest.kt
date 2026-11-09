package me.yetone.alma.relay

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The response window (`rw: 1`): body bytes are acknowledged in 64 KB
 *  steps, and what is left goes out when the response ends. */
class ResponseAcksTest {
    @Test fun acksInStepsAndFlushesTheRest() {
        val acks = ResponseAcks()
        assertNull(acks.received(40_000))
        assertEquals(80_000, acks.received(40_000))
        assertEquals(0, acks.pending)
        assertNull(acks.received(1_000))
        assertEquals(1_000, acks.flush())
        assertNull(acks.flush())
    }

    @Test fun neverHoldsBackAWholeWindow() {
        // The Mac stops at 256 KB unacknowledged; one step must be well under it.
        assertTrue(ResponseAcks.STEP * 2 <= 256 * 1024)
        val acks = ResponseAcks()
        var acked = 0
        repeat(64) { acks.received(16 * 1024)?.let { acked += it }; assertTrue(acks.pending < ResponseAcks.STEP) }
        assertEquals(64 * 16 * 1024, acked + (acks.flush() ?: 0))
    }
}
