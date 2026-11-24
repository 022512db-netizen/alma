// One raw WebSocket for the tunnel, over Java-WebSocket: it is the only
// Android client that lets the app send its own pings and see the pongs, which
// the heartbeat's "busy upload" grace needs (see RelayTunnel).

package me.yetone.alma.relay

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.channels.Channel
import org.java_websocket.client.WebSocketClient
import org.java_websocket.framing.Framedata
import org.java_websocket.handshake.ServerHandshake
import java.net.URI
import java.nio.ByteBuffer
import javax.net.SocketFactory

sealed class WsIn {
    class Text(val text: String) : WsIn()
    class Binary(val data: ByteArray) : WsIn()
    class Closed(val code: Int, val reason: String, val status: Int?) : WsIn()
}

class WsLink(uri: URI, socketFactory: SocketFactory? = null) {
    val incoming = Channel<WsIn>(Channel.UNLIMITED)
    val opened = CompletableDeferred<Unit>()
    @Volatile var lastPongAt = 0L
        private set
    @Volatile var closed = false
        private set

    private val client = object : WebSocketClient(uri) {
        override fun onOpen(handshakedata: ServerHandshake?) {
            opened.complete(Unit)
        }

        override fun onMessage(message: String) {
            incoming.trySend(WsIn.Text(message))
        }

        override fun onMessage(bytes: ByteBuffer) {
            val b = ByteArray(bytes.remaining())
            bytes.get(b)
            incoming.trySend(WsIn.Binary(b))
        }

        override fun onWebsocketPong(conn: org.java_websocket.WebSocket?, f: Framedata?) {
            lastPongAt = System.nanoTime()
        }

        override fun onClose(code: Int, reason: String?, remote: Boolean) {
            closed = true
            val status = reason?.let { STATUS.find(it)?.groupValues?.get(1)?.toIntOrNull() }
            val c = WsIn.Closed(code, reason ?: "", status)
            opened.completeExceptionally(DialFailure(status, reason ?: "closed ($code)"))
            incoming.trySend(c)
            incoming.close()
        }

        override fun onError(ex: Exception?) {
            // onClose follows.
        }
    }

    init {
        client.connectionLostTimeout = 0
        if (socketFactory != null) client.setSocketFactory(socketFactory)
        client.isTcpNoDelay = true
    }

    fun connect() = client.connect()

    /** The socket is open for sending; false once it is closing or closed. */
    val isOpen: Boolean get() = runCatching { client.isOpen }.getOrDefault(false)

    fun sendText(text: String): Boolean = try {
        client.send(text); true
    } catch (_: Throwable) {
        false
    }

    fun sendBinary(data: ByteArray): Boolean = try {
        client.send(data); true
    } catch (_: Throwable) {
        false
    }

    /** Returns the nanoTime the ping went out, or null when the socket is gone. */
    fun ping(): Long? = try {
        val t = System.nanoTime()
        client.sendPing()
        t
    } catch (_: Throwable) {
        null
    }

    fun cancel() {
        closed = true
        runCatching { client.close() }
        // A socket still connecting may ignore close(); drop the TCP too.
        runCatching { client.socket?.close() }
    }

    class DialFailure(val status: Int?, message: String) : Exception(message)

    companion object {
        private val STATUS = Regex("""(?:status code received|HTTP/1\.1)\D{0,4}(\d{3})""", RegexOption.IGNORE_CASE)
    }
}
