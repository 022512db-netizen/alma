package me.yetone.alma.relay

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** Strict order (`so: 1`): a frame lost on the way, as a Mac relay link that
 *  dropped and resumed may lose one, fails the next frame instead of going
 *  unnoticed. iOS and server-go relaye2e pin the same rule. */
class AeadStreamOrderTest {
    private val key = ByteArray(32) { it.toByte() }

    @Test fun lostFrameFailsTheNext() {
        val tx = AeadStream(key)
        val rx = AeadStream(key)
        val a = tx.seal("a".toByteArray())
        tx.seal("lost".toByteArray())
        val c = tx.seal("c".toByteArray())
        assertArrayEquals("a".toByteArray(), rx.openInOrder(a))
        try {
            rx.openInOrder(c)
            fail("a gap must fail")
        } catch (e: RelayError) {
            assertTrue(e.message, e.message!!.contains("expected #1, got #2"))
        }
        // Plain open still takes any frame, as with a Mac without strict order.
        assertArrayEquals("c".toByteArray(), rx.open(c))
    }

    @Test fun framesInSequenceAndNoReplay() {
        val tx = AeadStream(key)
        val rx = AeadStream(key)
        for (i in 0 until 5) assertArrayEquals(byteArrayOf(i.toByte()), rx.openInOrder(tx.seal(byteArrayOf(i.toByte()))))
        // A replayed frame is dropped (null), not a failure: the relay must
        // not get a kill switch out of it (yetone/alma-relay#2).
        val again = tx.seal("x".toByteArray())
        assertArrayEquals("x".toByteArray(), rx.openInOrder(again))
        assertNull(rx.openInOrder(again))
        assertArrayEquals("y".toByteArray(), rx.openInOrder(tx.seal("y".toByteArray())))
    }

    /** The replay window: a frame the relay sends again, or one older than
     *  the window, is dropped; reordering inside the window and gaps go through. */
    @Test fun replayWindow() {
        val tx = AeadStream(key)
        val rx = AeadStream(key)
        val size = ReplayWindow.SIZE
        val sealed = (0 until size + 10).map { tx.seal(byteArrayOf((it and 0xff).toByte(), (it shr 8).toByte())) }
        fun open(i: Int): Boolean {
            val pt = rx.open(sealed[i]) ?: return false
            assertArrayEquals(byteArrayOf((i and 0xff).toByte(), (i shr 8).toByte()), pt)
            return true
        }
        for (i in 0 until 3) assertTrue("in order $i", open(i))
        assertFalse("duplicate", open(1))
        assertTrue("5 before 4", open(5))
        assertTrue("4 after 5", open(4))
        assertFalse("4 again", open(4))
        assertFalse("5 again", open(5))
        assertTrue("a gap", open(size + 2))
        assertTrue("late, still inside the window", open(3))
        assertFalse("more than a window old", open(2))
        // A forged frame neither passes nor moves the window.
        val forged = sealed[size + 9].copyOf()
        forged[forged.size - 1] = (forged[forged.size - 1].toInt() xor 1).toByte()
        try {
            rx.open(forged)
            fail("a forged frame must fail")
        } catch (_: RelayError) {
        }
        assertTrue("the real frame after a forged copy", open(size + 9))
        try {
            rx.open(sealed[0].copyOf(27))
            fail("a short frame must fail")
        } catch (e: RelayError) {
            assertTrue(e.message, e.message!!.contains("too short"))
        }
    }
}
