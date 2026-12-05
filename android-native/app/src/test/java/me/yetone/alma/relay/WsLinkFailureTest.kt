package me.yetone.alma.relay

import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException
import java.net.ServerSocket
import java.net.URI
import java.security.cert.CertPathValidatorException
import javax.net.ssl.SSLHandshakeException
import kotlin.concurrent.thread

// Discord (starryard): a self-hosted relay the phone could not reach logged
// "Couldn't reach the relay: " and nothing more — the socket's own error was
// dropped, so a bad certificate chain and a closed port read the same.
class WsLinkFailureTest {
    private fun failureOf(uri: String): String = runBlocking {
        val ws = WsLink(URI(uri))
        ws.connect()
        withTimeout(10_000) {
            try {
                ws.opened.await()
                "opened"
            } catch (e: WsLink.DialFailure) {
                e.message.orEmpty()
            }
        }
    }

    @Test
    fun aRefusedPortSaysSo() {
        val port = ServerSocket(0).use { it.localPort }
        val why = failureOf("ws://127.0.0.1:$port/")
        assertTrue("got \"$why\"", why.isNotBlank() && why != "opened")
    }

    @Test
    fun aTlsFailureSaysSo() {
        // Plain TCP that answers the TLS hello with garbage, then hangs up.
        val server = ServerSocket(0)
        thread(isDaemon = true) {
            runCatching {
                server.accept().use { s ->
                    s.getInputStream().read(ByteArray(512))
                    s.getOutputStream().write("HTTP/1.1 400 Bad Request\r\n\r\n".toByteArray())
                }
            }
        }
        val why = failureOf("wss://127.0.0.1:${server.localPort}/")
        server.close()
        assertTrue("got \"$why\"", why.isNotBlank() && why != "opened")
    }

    @Test
    fun aHangUpBeforeTheUpgradeSaysSo() {
        // Accepts, reads the upgrade request, closes without a reply.
        val server = ServerSocket(0)
        thread(isDaemon = true) {
            runCatching { server.accept().use { s -> s.getInputStream().read(ByteArray(2048)) } }
        }
        val why = failureOf("ws://127.0.0.1:${server.localPort}/")
        server.close()
        assertTrue("got \"$why\"", why.contains("hung up before answering"))
    }

    @Test
    fun theDialedAddressIsNamed() {
        val a = java.net.InetAddress.getByAddress(byteArrayOf(198.toByte(), 18, 0, 7))
        val why = WsLink.closeReason(-1, "", true, null, a)
        assertTrue(why, why.endsWith("[198.18.0.7]"))
        assertEquals(
            "closed (-1): closed by the socket library before the WebSocket upgrade, TCP not connected",
            WsLink.closeReason(-1, "", false, null, null),
        )
        assertEquals("closed (1006)", WsLink.closeReason(1006, "", false, null, null))
    }

    @Test
    fun aSilentLocalCloseSaysWhoAndHowFar() {
        val why = WsLink.closeReason(-1, null, false, null, null, byApp = true, tcpUp = true, afterMs = 104)
        assertEquals("closed (-1): closed by the app before the WebSocket upgrade, TCP connected, 104ms after dialing", why)
    }

    @Test
    fun describeReachesTheCause() {
        val e = SSLHandshakeException("").apply {
            initCause(CertPathValidatorException("Trust anchor for certification path not found."))
        }
        val why = WsLink.describe(e)
        assertTrue(why, why.startsWith("SSLHandshakeException") && why.contains("Trust anchor"))
        assertTrue(WsLink.describe(IOException("")) == "IOException")
    }
}
