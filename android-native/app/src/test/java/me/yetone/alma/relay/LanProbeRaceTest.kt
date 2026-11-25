package me.yetone.alma.relay

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.ConnectException
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketTimeoutException

/**
 * Android went to the relay on the Wi-Fi where iOS went direct (Discord,
 * 2026-11-25). The probe joined every candidate before answering, and a
 * blocking connect or `.local` lookup can't be cancelled: one candidate that
 * held on for the whole timeout threw away the one that had answered.
 */
class LanProbeRaceTest {
    private fun blocking(ms: Long): LanProbe.Outcome<String> {
        Thread.sleep(ms)
        return LanProbe.Outcome.Failed("no answer in ${ms}ms")
    }

    @Test fun aDeadAddressDoesNotSinkTheOneThatAnswered() = runBlocking {
        val started = System.currentTimeMillis()
        val r = LanProbe.firstAnswering(listOf("mac.local", "192.168.1.5", "192.168.64.1"), 700) { h ->
            when (h) {
                "192.168.1.5" -> { Thread.sleep(20); LanProbe.Outcome.Ok(h) }
                "mac.local" -> blocking(3_000) // the resolver sitting on a .local name
                else -> blocking(700) // a connect that runs the whole timeout
            }
        }
        assertEquals("192.168.1.5", r.answer)
        assertTrue(r.failures.isEmpty())
        val took = System.currentTimeMillis() - started
        assertTrue("took ${took}ms", took < 400)
    }

    @Test fun realSocketsOneListeningOneBlackholed() = runBlocking {
        ServerSocket(0).use { server ->
            val port = server.localPort
            val r = LanProbe.firstAnswering(listOf("10.255.255.1", "127.0.0.1"), 700) { h ->
                Socket().use { it.connect(InetSocketAddress(h, port), 700) }
                LanProbe.Outcome.Ok(h)
            }
            assertEquals("127.0.0.1", r.answer)
        }
    }

    @Test fun everyFailureSaysWhy() = runBlocking {
        val r = LanProbe.firstAnswering(listOf("mac.local", "192.168.1.5", "192.168.1.9", "10.0.0.2"), 300) { h ->
            when (h) {
                "mac.local" -> throw java.net.UnknownHostException(h)
                "192.168.1.5" -> throw ConnectException("failed to connect to /192.168.1.5 (port 23001) from /192.168.1.20 (port 40000) after 300ms: isConnected failed: ECONNREFUSED (Connection refused)")
                "192.168.1.9" -> throw SocketTimeoutException("failed to connect after 300ms")
                else -> blocking(2_000)
            }
        }
        assertNull(r.answer)
        assertEquals(
            listOf(
                "mac.local: name not resolved",
                "192.168.1.5: ECONNREFUSED",
                "192.168.1.9: no answer in 300ms",
                "10.0.0.2: no answer in 300ms",
            ),
            r.describe(null),
        )
        assertEquals(listOf("mac.local (via the VPN): name not resolved"), r.describe("via the VPN").take(1))
    }

    @Test fun anAnswerArrivesBeforeEveryOtherFailureIsIn() = runBlocking {
        val r = LanProbe.firstAnswering(listOf("a", "b"), 500) { h ->
            if (h == "a") LanProbe.Outcome.Failed("ECONNREFUSED") else { Thread.sleep(50); LanProbe.Outcome.Ok(h) }
        }
        assertEquals("b", r.answer)
    }

    @Test fun noHostsIsNoAnswer() = runBlocking {
        assertNull(LanProbe.firstAnswering<String>(emptyList(), 500) { LanProbe.Outcome.Ok(it) }.answer)
    }

    @Test fun permissionDenialReadsAsSuch() {
        assertEquals("EPERM", LanProbe.describe(java.net.SocketException("bind failed: EPERM (Operation not permitted)"), 700))
        assertEquals("EHOSTUNREACH", LanProbe.describe(java.net.NoRouteToHostException("isConnected failed: EHOSTUNREACH (No route to host)"), 700))
    }
}
