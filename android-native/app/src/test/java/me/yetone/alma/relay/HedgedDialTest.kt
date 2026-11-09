package me.yetone.alma.relay

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.util.Collections

/** Port of ios-native/AlmaTests/HedgedDialTests.swift: the tunnel's dial
 *  must always come back, and a stalled first attempt must not hold the
 *  connect while a second one would go through. */
class HedgedDialTest {
    private class Refused : Exception()

    /** Never returns, even when cancelled. */
    private suspend fun hang(): Int = withContext(NonCancellable) { CompletableDeferred<Int>().await() }

    private fun now() = System.currentTimeMillis()

    @Test fun anAttemptThatNeverReturnsStillSettlesAtTheDeadline() = runBlocking {
        val started = now()
        try {
            HedgedDial.run(attempts = 1, staggerMs = 4_000, deadlineMs = 300) { hang() }
            fail("expected a timeout")
        } catch (e: HedgedDial.Timeout) {
        }
        assertTrue(now() - started < 2_000)
    }

    @Test fun aStalledFirstAttemptLosesToASecondOne() = runBlocking {
        val started = now()
        val winner = HedgedDial.run(attempts = 2, staggerMs = 100, deadlineMs = 5_000) { n ->
            if (n == 0) hang() else n
        }
        assertEquals(1, winner)
        assertTrue(now() - started < 2_000)
    }

    @Test fun aLateSuccessIsDiscarded() = runBlocking {
        val discarded = Collections.synchronizedList(mutableListOf<Int>())
        val winner = HedgedDial.run(
            attempts = 2, staggerMs = 50, deadlineMs = 5_000,
            discard = { discarded.add(it) },
        ) { n ->
            // Ignores cancellation (a socket stuck in a blocking call), then
            // succeeds after the winner.
            if (n == 0) { Thread.sleep(400); 0 } else n
        }
        assertEquals(1, winner)
        delay(600)
        assertEquals(listOf(0), discarded.toList())
    }

    @Test fun aFastFailureComesBackWithoutWaitingForTheStagger() = runBlocking {
        val launched = Collections.synchronizedList(mutableListOf<Int>())
        val started = now()
        try {
            HedgedDial.run<Int>(attempts = 2, staggerMs = 3_000, deadlineMs = 10_000, onLaunch = { launched.add(it) }) {
                throw Refused()
            }
            fail("expected the attempt's error")
        } catch (e: Refused) {
        }
        assertTrue(now() - started < 1_000)
        assertEquals(listOf(0), launched.toList())
    }

    @Test fun aFailedAttemptWaitsForTheOneStillRunning() = runBlocking {
        val winner = HedgedDial.run(attempts = 2, staggerMs = 50, deadlineMs = 5_000) { n ->
            if (n == 0) { delay(150); throw Refused() }
            delay(300)
            n
        }
        assertEquals(1, winner)
    }

    @Test fun cancellingTheCallerReturnsAtOnce() = runBlocking {
        val started = now()
        val dial = async {
            HedgedDial.run(attempts = 2, staggerMs = 50, deadlineMs = 30_000) { hang() }
        }
        delay(200)
        dial.cancel()
        try {
            dial.await()
            fail("expected cancellation")
        } catch (e: CancellationException) {
        }
        assertTrue(now() - started < 2_000)
    }

    @Test fun relayDialHedgesBeforeItsHandshakeTimeout() {
        assertTrue(RelayTunnel.RELAY_DIAL_ATTEMPTS > 1)
        assertTrue(RelayTunnel.RELAY_HEDGE_DELAY < RelayTunnel.RELAY_HANDSHAKE_TIMEOUT)
    }
}
