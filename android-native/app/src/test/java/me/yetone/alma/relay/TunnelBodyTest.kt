package me.yetone.alma.relay

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.fail
import org.junit.Test
import java.util.concurrent.atomic.AtomicInteger

/** Port of iOS 8f9fa5223: a body read cut short by a newer load never
 *  passes for a complete body, and the Mac is told to stop sending. */
class TunnelBodyTest {
    @Test fun readsTheWholeBody() = runBlocking {
        val ch = Channel<ByteArray>(Channel.UNLIMITED)
        ch.trySend(byteArrayOf(1, 2)); ch.trySend(byteArrayOf(3)); ch.close()
        val cancels = AtomicInteger()
        assertArrayEquals(byteArrayOf(1, 2, 3), TunnelBody(ch) { cancels.incrementAndGet() }.readAll())
        assertEquals(0, cancels.get())
    }

    @Test fun aCancelledReadThrowsAndCancelsTheResponse() = runBlocking {
        val ch = Channel<ByteArray>(Channel.UNLIMITED)
        ch.trySend(byteArrayOf(1))
        val cancels = AtomicInteger()
        val body = TunnelBody(ch) { cancels.incrementAndGet() }
        val read = async { body.readAll() }
        delay(100)
        read.cancel()
        try {
            read.await()
            fail("a partial body must not come back")
        } catch (e: CancellationException) {
        }
        assertEquals(1, cancels.get())
    }
}
