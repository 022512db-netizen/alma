// WebRTC direct: the E2E tunnel over a WebRTC data channel, for when the
// Mac can't be reached at any address it told us (no shared LAN, no
// tailnet, no public address that answers) but the two NATs let a UDP hole
// be punched. The phone offers through the tunnel it already has (POST
// /__alma_rtc__ {sdp}, every candidate gathered first); the Mac answers with
// its own, and the channel then carries what the WebSocket carries: the
// handshake as text, AEAD frames as binary. No TURN: NATs that can't be
// punched keep the phone on the relay. iOS: RTCDirect.swift; the Mac:
// server-go rtcdirect.go.
//
// A channel message is one chunk of at most [RtcChunks.MAX_BYTES]: byte 0
// is its kind, the rest its payload.
//
//   0x00 binary, last chunk   0x02 binary, more follow
//   0x01 text, last chunk     0x03 text, more follow
//   0x04 ping                 0x05 pong (the ping's payload back)

package me.yetone.alma.relay

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import me.yetone.alma.artifacts.WebRtcEnv
import org.webrtc.DataChannel
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.PeerConnection
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import java.nio.ByteBuffer
import java.util.concurrent.Executors
import kotlin.coroutines.resume

object RtcChunks {
    const val MAX_BYTES = 16 * 1024
    const val BINARY: Byte = 0x00
    const val TEXT: Byte = 0x01
    const val MORE: Byte = 0x02
    const val PING: Byte = 0x04
    const val PONG: Byte = 0x05
    /** The largest tunnel message taken (the Mac's lanMaxPayload). */
    const val MAX_MESSAGE = 64 * 1024 * 1024

    fun split(kind: Byte, data: ByteArray): List<ByteArray> {
        val room = MAX_BYTES - 1
        val out = mutableListOf<ByteArray>()
        var i = 0
        do {
            val n = minOf(room, data.size - i)
            val last = i + n == data.size
            val chunk = ByteArray(n + 1)
            chunk[0] = if (last) kind else (kind.toInt() or MORE.toInt()).toByte()
            System.arraycopy(data, i, chunk, 1, n)
            out.add(chunk)
            i += n
        } while (i < data.size)
        return out
    }

    sealed class Piece {
        class Text(val text: String) : Piece()
        class Binary(val data: ByteArray) : Piece()
        class Ping(val data: ByteArray) : Piece()
        class Pong(val data: ByteArray) : Piece()
    }

    class ChunkError(message: String) : Exception(message)

    /** Joins chunks back into tunnel messages. */
    class Assembler {
        private val buf = java.io.ByteArrayOutputStream()
        private var started = false
        private var isText = false

        /** A whole message once its last chunk came, a ping or pong, or null. */
        fun push(chunk: ByteArray): Piece? {
            if (chunk.isEmpty()) throw ChunkError("empty WebRTC message")
            val k = chunk[0].toInt()
            val payload = chunk.copyOfRange(1, chunk.size)
            when (k) {
                PING.toInt() -> return Piece.Ping(payload)
                PONG.toInt() -> return Piece.Pong(payload)
            }
            if (k < 0 || k > (TEXT.toInt() or MORE.toInt())) throw ChunkError("unknown WebRTC chunk kind $k")
            val t = k and TEXT.toInt() != 0
            if (started && t != isText) throw ChunkError("WebRTC chunk of another message")
            if (buf.size() + payload.size > MAX_MESSAGE) throw ChunkError("WebRTC message too large")
            if (k and MORE.toInt() != 0) {
                started = true
                isText = t
                buf.write(payload)
                return null
            }
            var whole = payload
            if (started) {
                buf.write(payload)
                whole = buf.toByteArray()
                buf.reset()
                started = false
            }
            return if (t) Piece.Text(String(whole, Charsets.UTF_8)) else Piece.Binary(whole)
        }
    }
}

sealed class RtcError(message: String) : Exception(message) {
    /** The Mac answered the offer with this HTTP status (404: an older Mac, or WebRTC direct off). */
    class Refused(val status: Int) : RtcError("the Mac refused the WebRTC offer (HTTP $status)")
    class Failed(message: String) : RtcError(message)
}

/** The data channel road (see the top of the file). */
class RtcLink private constructor() : TunnelLink {
    override val incoming = Channel<WsIn>(Channel.UNLIMITED)
    /** Completes when the data channel opens. */
    override val opened = CompletableDeferred<Unit>()
    @Volatile override var lastPongAt = 0L
        private set
    @Volatile override var closed = false
        private set
    override val isOpen: Boolean get() = !closed && runCatching { dc?.state() == DataChannel.State.OPEN }.getOrDefault(false)

    @Volatile private var pc: PeerConnection? = null
    @Volatile private var dc: DataChannel? = null
    private val gathered = CompletableDeferred<Unit>()
    private val assembler = RtcChunks.Assembler()
    /** Sends in order, off the tunnel's thread: it waits while the channel's buffer is full. */
    private val writer = Executors.newSingleThreadExecutor { r -> Thread(r, "alma-rtc-send").apply { isDaemon = true } }

    companion object {
        const val LABEL = "alma"
        const val SIGNAL_PATH = "/__alma_rtc__"
        /** Where both sides learn their public addresses (server-go uses the same). */
        val STUN_SERVERS = listOf(
            "stun:stun.cloudflare.com:3478",
            "stun:stun.l.google.com:19302",
            "stun:stun.miwifi.com:3478",
        )
        /** How long the offer waits for our own candidates (a STUN server that never answers). */
        const val GATHER_TIMEOUT = 6_000L
        /** The channel's own buffer is kept under this; WebRTC closes a channel whose buffer passes 16 MB. */
        const val SEND_HIGH = 1L shl 20

        /** Offers, signals with [signal] (offer SDP → answer SDP) and waits
         *  for the channel to open, all within [timeoutMs]. The E2E handshake is the caller's. */
        suspend fun connect(timeoutMs: Long, signal: suspend (String) -> String): RtcLink {
            val link = RtcLink()
            try {
                withTimeout(timeoutMs) { link.open(signal) }
                return link
            } catch (e: TimeoutCancellationException) {
                link.cancel()
                throw RtcError.Failed("WebRTC connection timed out")
            } catch (e: Throwable) {
                link.cancel()
                throw e
            }
        }
    }

    private val observer = object : PeerConnection.Observer {
        override fun onSignalingChange(state: PeerConnection.SignalingState?) {}
        override fun onIceConnectionChange(state: PeerConnection.IceConnectionState?) {}
        override fun onIceConnectionReceivingChange(receiving: Boolean) {}
        override fun onIceGatheringChange(state: PeerConnection.IceGatheringState?) {
            if (state == PeerConnection.IceGatheringState.COMPLETE) gathered.complete(Unit)
        }
        override fun onIceCandidate(candidate: IceCandidate?) {}
        override fun onIceCandidatesRemoved(candidates: Array<out IceCandidate>?) {}
        override fun onAddStream(stream: MediaStream?) {}
        override fun onRemoveStream(stream: MediaStream?) {}
        override fun onDataChannel(channel: DataChannel?) {}
        override fun onRenegotiationNeeded() {}
        override fun onConnectionChange(state: PeerConnection.PeerConnectionState?) {
            when (state) {
                PeerConnection.PeerConnectionState.FAILED -> fail("WebRTC connection failed")
                PeerConnection.PeerConnectionState.CLOSED -> fail("WebRTC connection closed")
                else -> Unit
            }
        }
    }

    private val channelObserver = object : DataChannel.Observer {
        override fun onBufferedAmountChange(previousAmount: Long) {}
        override fun onStateChange() {
            when (runCatching { dc?.state() }.getOrNull()) {
                DataChannel.State.OPEN -> opened.complete(Unit)
                DataChannel.State.CLOSING, DataChannel.State.CLOSED -> fail("The Mac closed the WebRTC channel")
                else -> Unit
            }
        }
        override fun onMessage(buffer: DataChannel.Buffer) {
            val bytes = ByteArray(buffer.data.remaining())
            buffer.data.get(bytes)
            val piece = try {
                synchronized(assembler) { assembler.push(bytes) }
            } catch (e: RtcChunks.ChunkError) {
                fail(e.message ?: "bad WebRTC message")
                return
            } ?: return
            when (piece) {
                is RtcChunks.Piece.Text -> incoming.trySend(WsIn.Text(piece.text))
                is RtcChunks.Piece.Binary -> incoming.trySend(WsIn.Binary(piece.data))
                is RtcChunks.Piece.Ping -> enqueue(listOf(byteArrayOf(RtcChunks.PONG) + piece.data))
                is RtcChunks.Piece.Pong -> lastPongAt = System.nanoTime()
            }
        }
    }

    private suspend fun open(signal: suspend (String) -> String) {
        val config = PeerConnection.RTCConfiguration(STUN_SERVERS.map { PeerConnection.IceServer.builder(it).createIceServer() }).apply {
            sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
            bundlePolicy = PeerConnection.BundlePolicy.MAXBUNDLE
            continualGatheringPolicy = PeerConnection.ContinualGatheringPolicy.GATHER_ONCE
            tcpCandidatePolicy = PeerConnection.TcpCandidatePolicy.DISABLED
        }
        val pc = WebRtcEnv.factory.createPeerConnection(config, observer) ?: throw RtcError.Failed("no WebRTC peer connection")
        this.pc = pc
        val dc = pc.createDataChannel(LABEL, DataChannel.Init().apply { ordered = true })
            ?: throw RtcError.Failed("no WebRTC data channel")
        dc.registerObserver(channelObserver)
        this.dc = dc
        if (closed) throw RtcError.Failed("WebRTC channel closed")
        val offer = create { pc.createOffer(it, MediaConstraints()) }
        set { pc.setLocalDescription(it, offer) }
        withTimeoutOrNull(GATHER_TIMEOUT) { gathered.await() }
        if (closed) throw RtcError.Failed("WebRTC channel closed")
        val sdp = pc.localDescription?.description ?: throw RtcError.Failed("no local description")
        val answer = signal(sdp)
        if (closed) throw RtcError.Failed("WebRTC channel closed")
        set { pc.setRemoteDescription(it, SessionDescription(SessionDescription.Type.ANSWER, answer)) }
        opened.await()
    }

    private suspend fun create(start: (SdpObserver) -> Unit) = suspendCancellableCoroutine<SessionDescription> { cont ->
        start(object : SdpObserver {
            override fun onCreateSuccess(sdp: SessionDescription?) {
                if (!cont.isActive) return
                if (sdp != null) cont.resume(sdp) else cont.resumeWith(Result.failure(RtcError.Failed("no offer")))
            }
            override fun onCreateFailure(error: String?) {
                if (cont.isActive) cont.resumeWith(Result.failure(RtcError.Failed(error ?: "offer failed")))
            }
            override fun onSetSuccess() {}
            override fun onSetFailure(error: String?) {}
        })
    }

    private suspend fun set(start: (SdpObserver) -> Unit) = suspendCancellableCoroutine<Unit> { cont ->
        start(object : SdpObserver {
            override fun onCreateSuccess(sdp: SessionDescription?) {}
            override fun onCreateFailure(error: String?) {}
            override fun onSetSuccess() { if (cont.isActive) cont.resume(Unit) }
            override fun onSetFailure(error: String?) {
                if (cont.isActive) cont.resumeWith(Result.failure(RtcError.Failed(error ?: "set description failed")))
            }
        })
    }

    /** Ends everything once: the waiters and the reader hear `why`. */
    private fun fail(why: String) {
        synchronized(this) {
            if (closed) return
            closed = true
        }
        opened.completeExceptionally(RtcError.Failed(why))
        gathered.complete(Unit)
        incoming.trySend(WsIn.Closed(1006, why, null))
        incoming.close()
        val channel = dc
        val peer = pc
        dc = null
        pc = null
        writer.shutdown()
        // Off this thread: closing waits on WebRTC's own threads, and this
        // may be one of them.
        WebRtcEnv.teardown.execute {
            runCatching { channel?.unregisterObserver() }
            runCatching { channel?.close() }
            runCatching { peer?.close() }
            runCatching { channel?.dispose() }
            runCatching { peer?.dispose() }
        }
    }

    // MARK: TunnelLink

    override fun sendText(text: String): Boolean = enqueue(RtcChunks.split(RtcChunks.TEXT, text.toByteArray(Charsets.UTF_8)))

    override fun sendBinary(data: ByteArray): Boolean = enqueue(RtcChunks.split(RtcChunks.BINARY, data))

    override fun ping(): Long? {
        val t = System.nanoTime()
        val payload = ByteBuffer.allocate(9).put(RtcChunks.PING).putLong(t).array()
        return if (enqueue(listOf(payload))) t else null
    }

    override fun cancel() = fail("WebRTC channel closed")

    private fun enqueue(chunks: List<ByteArray>): Boolean {
        if (closed) return false
        return try {
            writer.execute { write(chunks) }
            true
        } catch (_: java.util.concurrent.RejectedExecutionException) {
            false
        }
    }

    private fun write(chunks: List<ByteArray>) {
        for (chunk in chunks) {
            val channel = dc ?: return
            while (!closed && runCatching { channel.bufferedAmount() }.getOrDefault(0L) > SEND_HIGH) Thread.sleep(5)
            if (closed) return
            val ok = runCatching { channel.send(DataChannel.Buffer(ByteBuffer.wrap(chunk), true)) }.getOrDefault(false)
            if (!ok) {
                fail("WebRTC send failed")
                return
            }
        }
    }
}
