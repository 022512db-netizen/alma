package me.yetone.alma.relay

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketTimeoutException
import kotlin.concurrent.thread

/**
 * With FlClash on, the phone stayed on the relay at home (Discord:
 * flyingcrp, 2026-11-26). Through the VPN, `<computer>.local` resolved to
 * the proxy's fake-ip 198.18.x.x and its TUN accepted the connect at once:
 * that won the probe over the computer's real address, failed the
 * handshake, and the relay stayed. A connect alone no longer counts.
 */
class LanKnockTest {
    /** Alma's LAN server: a 404 for anything that isn't the upgrade. */
    private fun alma(server: ServerSocket, delayMs: Long = 0) = thread(isDaemon = true) {
        while (!server.isClosed) {
            val s = runCatching { server.accept() }.getOrNull() ?: return@thread
            thread(isDaemon = true) {
                s.use {
                    val reader = it.getInputStream().bufferedReader()
                    while (reader.readLine()?.isNotEmpty() == true) Unit
                    Thread.sleep(delayMs)
                    it.getOutputStream().write("HTTP/1.1 404 Not Found\r\ncontent-length: 0\r\nConnection: close\r\n\r\n".toByteArray())
                }
            }
        }
    }

    /** A proxy's TUN: takes the connection, then can't reach the address and drops it. */
    private fun tun(server: ServerSocket) = thread(isDaemon = true) {
        while (!server.isClosed) {
            val s = runCatching { server.accept() }.getOrNull() ?: return@thread
            // Read first, so the close lands as an end of stream, not a reset.
            s.use { val r = it.getInputStream().bufferedReader(); while (r.readLine()?.isNotEmpty() == true) Unit }
        }
    }

    private fun knock(port: Int, timeoutMs: Int = 700): String? =
        Socket().use { LanProbe.knock(it, InetSocketAddress("127.0.0.1", port), "127.0.0.1", timeoutMs) }

    @Test fun almasServerAnswers() {
        ServerSocket(0).use { server ->
            alma(server)
            assertNull(knock(server.localPort))
        }
    }

    @Test fun aConnectThatClosesIsNotTheComputer() {
        ServerSocket(0).use { server ->
            tun(server)
            assertEquals("connected, then closed without an answer (a VPN's proxy?)", knock(server.localPort))
        }
    }

    @Test fun aConnectThatSaysNothingTimesOut() {
        ServerSocket(0).use { server ->
            // Accepted by the backlog, never answered.
            val started = System.currentTimeMillis()
            val e = runCatching { knock(server.localPort, 300) }.exceptionOrNull()
            assertTrue("got $e", e is SocketTimeoutException)
            assertTrue(System.currentTimeMillis() - started < 2_000)
        }
    }

    @Test fun anotherServerOnThePortIsNotAlma() {
        ServerSocket(0).use { server ->
            thread(isDaemon = true) {
                server.accept().use { it.getOutputStream().write("SSH-2.0-OpenSSH_9.6\r\n".toByteArray()); Thread.sleep(200) }
            }
            assertEquals("connected, but not Alma's server answering", knock(server.localPort))
        }
    }

    @Test fun theRealComputerWinsOverAFasterFakeAnswer() = runBlocking {
        ServerSocket(0).use { fake ->
            ServerSocket(0).use { real ->
                tun(fake)
                alma(real, delayMs = 30)
                val ports = mapOf("mac.local" to fake.localPort, "192.168.1.5" to real.localPort)
                val r = LanProbe.firstAnswering(listOf("mac.local", "192.168.1.5"), 700) { h ->
                    val why = Socket().use { LanProbe.knock(it, InetSocketAddress("127.0.0.1", ports.getValue(h)), h, 700) }
                    if (why == null) LanProbe.Outcome.Ok(h) else LanProbe.Outcome.Failed(why)
                }
                assertEquals("192.168.1.5", r.answer)
            }
        }
    }

    @Test fun fakeIpAddressesAreStandIns() {
        fun ip(s: String) = InetAddress.getByName(s)
        assertTrue(LanProbe.isProxyStandIn(ip("198.18.0.1")))
        assertTrue(LanProbe.isProxyStandIn(ip("198.19.255.254")))
        assertFalse(LanProbe.isProxyStandIn(ip("198.20.0.1")))
        assertFalse(LanProbe.isProxyStandIn(ip("198.17.255.255")))
        assertFalse(LanProbe.isProxyStandIn(ip("192.168.1.5")))
        assertFalse(LanProbe.isProxyStandIn(ip("10.0.0.2")))
        assertFalse(LanProbe.isProxyStandIn(ip("fe80::1")))
    }
}
