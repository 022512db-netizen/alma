// One raw WebSocket for the tunnel, over Java-WebSocket: it is the only
// Android client that lets the app send its own pings and see the pongs, which
// the heartbeat's "busy upload" grace needs (see RelayTunnel).

package me.yetone.alma.relay

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.channels.Channel
import org.java_websocket.client.WebSocketClient
import org.java_websocket.framing.Framedata
import org.java_websocket.handshake.ServerHandshake
import java.net.InetAddress
import java.net.URI
import android.os.Build
import java.nio.ByteBuffer
import javax.net.SocketFactory
import javax.net.ssl.SSLParameters

/** What a tunnel link runs on: this WebSocket, or a WebRTC data channel
 *  ([RtcLink]). The handshake is text messages, the AEAD frames binary. */
interface TunnelLink {
    val incoming: Channel<WsIn>
    val opened: CompletableDeferred<Unit>
    /** nanoTime of the latest pong. */
    val lastPongAt: Long
    val closed: Boolean
    val isOpen: Boolean
    fun sendText(text: String): Boolean
    fun sendBinary(data: ByteArray): Boolean
    /** Returns the nanoTime the ping went out, or null when the link is gone. */
    fun ping(): Long?
    fun cancel()
}

sealed class WsIn {
    class Text(val text: String) : WsIn()
    class Binary(val data: ByteArray) : WsIn()
    class Closed(val code: Int, val reason: String, val status: Int?) : WsIn()
}

/** `address`: dial this resolved address of the URI's host (TLS and the
 *  Host header still use the name); null resolves it the library's way. */
class WsLink(uri: URI, socketFactory: SocketFactory? = null, address: InetAddress? = null) : TunnelLink {
    private val dialed = address
    override val incoming = Channel<WsIn>(Channel.UNLIMITED)
    override val opened = CompletableDeferred<Unit>()
    @Volatile override var lastPongAt = 0L
        private set
    @Volatile override var closed = false
        private set
    /** What broke a socket that never opened: Java-WebSocket hands it to
     *  onError and then closes with a blank reason, so without it the log
     *  read "Couldn't reach the relay: " and nothing more (Discord: starryard). */
    @Volatile private var lastError: Exception? = null
    /** Set by [cancel] before it closes: a socket this app gave up on is
     *  told apart from one the socket library closed by itself. */
    @Volatile private var cancelledByApp = false
    @Volatile private var connectStartedAt = 0L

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
            val why = closeReason(
                code, reason, remote, lastError, dialed,
                byApp = cancelledByApp,
                tcpUp = runCatching { socket?.isConnected == true }.getOrDefault(false),
                afterMs = if (connectStartedAt > 0) (System.nanoTime() - connectStartedAt) / 1_000_000 else -1,
            )
            opened.completeExceptionally(DialFailure(status, why))
            incoming.trySend(c)
            incoming.close()
        }

        override fun onError(ex: Exception?) {
            lastError = ex // onClose follows.
        }

        override fun onSetSSLParameters(sslParameters: SSLParameters) {
            super.onSetSSLParameters(sslParameters)
            // The ClientHello made to span two TCP segments (Discord:
            // starryard): a filter on some paths resets a TLS connection
            // whose whole hello fits in one segment, and Android's hello,
            // without a post-quantum key share, is about 300 bytes, so a
            // self-hosted relay on such a path never answered. Hellos over
            // one MSS (a browser's, ML-KEM and all) pass. http/1.1 comes
            // first, so a server that does ALPN picks it and ignores the rest.
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                sslParameters.applicationProtocols = PADDED_ALPN
            }
        }
    }

    init {
        client.connectionLostTimeout = 0
        if (socketFactory != null) client.setSocketFactory(socketFactory)
        if (address != null) client.setDnsResolver { address }
        client.isTcpNoDelay = true
    }

    fun connect() {
        connectStartedAt = System.nanoTime()
        client.connect()
    }

    /** The socket is open for sending; false once it is closing or closed. */
    override val isOpen: Boolean get() = runCatching { client.isOpen }.getOrDefault(false)

    override fun sendText(text: String): Boolean = try {
        client.send(text); true
    } catch (_: Throwable) {
        false
    }

    override fun sendBinary(data: ByteArray): Boolean = try {
        client.send(data); true
    } catch (_: Throwable) {
        false
    }

    /** Returns the nanoTime the ping went out, or null when the socket is gone. */
    override fun ping(): Long? = try {
        val t = System.nanoTime()
        client.sendPing()
        t
    } catch (_: Throwable) {
        null
    }

    override fun cancel() {
        cancelledByApp = true
        closed = true
        runCatching { client.close() }
        // A socket still connecting may ignore close(); drop the TCP too.
        runCatching { client.socket?.close() }
    }

    class DialFailure(val status: Int?, message: String) : Exception(message)

    companion object {
        /** ALPN offered on the relay's TLS: http/1.1, then names no server
         *  knows, enough of them to take the ClientHello past one TCP
         *  segment's worth (1460 bytes at the most) with room to spare.
         *  Each name stays at 127 bytes or less: Conscrypt reads a name's
         *  length byte as signed, so a 230-byte name came back as -26 and
         *  failed every handshake, the official relay's too (Discord:
         *  starryard, Android 6.58/6.59). */
        val PADDED_ALPN: Array<String> = arrayOf("http/1.1") +
            (1..12).map { i -> "x-alma-pad-$i-".padEnd(120, 'p') }

        /** Bytes the ALPN extension adds to the hello: its header, the list
         *  length, and each name's length byte and bytes. */
        fun alpnExtensionBytes(names: Array<String>): Int = 4 + 2 + names.sumOf { 1 + it.length }

        /** A failure as "Type: message", down its causes to the one that
         *  says what happened (an SSLHandshakeException's trust anchor, a
         *  ConnectException's refused port). */
        fun describe(t: Throwable): String {
            val parts = mutableListOf<String>()
            var e: Throwable? = t
            val seen = HashSet<Throwable>()
            while (e != null && seen.add(e) && parts.size < 3) {
                val m = e.message?.trim().orEmpty()
                val name = e.javaClass.simpleName.ifEmpty { e.javaClass.name }
                val part = if (m.isEmpty()) name else "$name: $m"
                if (parts.none { it.endsWith(m) && m.isNotEmpty() }) parts += part
                e = e.cause
            }
            return parts.joinToString(" ← ")
        }
        /**
         * Why a socket that never opened closed. A far end that hangs up
         * before answering the upgrade (EOF, no HTTP reply) used to read
         * "closed (-1)", the same as a dial this app gave up on itself; and
         * neither said which of the relay's addresses was dialed, so a
         * proxy's fake address or one edge IP a carrier drops could not be
         * told from the relay itself (Discord: starryard).
         */
        fun closeReason(
            code: Int,
            reason: String?,
            remote: Boolean,
            error: Throwable?,
            dialed: InetAddress?,
            byApp: Boolean = false,
            tcpUp: Boolean = false,
            afterMs: Long = -1,
        ): String {
            val why = reason?.takeIf { it.isNotBlank() }
                ?: error?.let(::describe)
                ?: if (code == NEVER_CONNECTED && remote) "the server hung up before answering the WebSocket upgrade (no HTTP reply)"
                // A socket closed before it opened with nothing said: which
                // side closed it and how far it got (TCP up or not, how long)
                // is all there is to go on (Discord: starryard, Android 6.43).
                else if (code == NEVER_CONNECTED) {
                    val who = if (byApp) "closed by the app" else "closed by the socket library"
                    val tcp = if (tcpUp) "TCP connected" else "TCP not connected"
                    val t = if (afterMs >= 0) ", ${afterMs}ms after dialing" else ""
                    "closed (-1): $who before the WebSocket upgrade, $tcp$t"
                } else "closed ($code)"
            return if (dialed != null) "$why [${dialed.hostAddress}]" else why
        }
        private const val NEVER_CONNECTED = -1
        private val STATUS = Regex("""(?:status code received|HTTP/1\.1)\D{0,4}(\d{3})""", RegexOption.IGNORE_CASE)
    }
}
