package me.yetone.alma.relay

import org.junit.Assert.assertArrayEquals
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
        val again = tx.seal("x".toByteArray())
        rx.openInOrder(again)
        try {
            rx.openInOrder(again)
            fail("a replay must fail")
        } catch (_: RelayError) {
        }
    }
}
