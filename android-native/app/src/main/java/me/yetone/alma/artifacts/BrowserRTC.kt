// The WebRTC half of the live Mac browser: one peer connection that receives
// the Mac's H.264 video track (the same screencast the JPEG frames come
// from, but encoded once and paced by the network instead of by us) and
// carries taps, scrolls and typing back on an ordered data channel.
//
// The Mac is the offerer; BrowserLiveModel relays the SDP and ICE messages
// over the existing `/ws/iab/<threadId>` socket. Everything here is
// best-effort: any failure reports `failed` and the model falls back to
// JPEG frames without the user noticing more than a redraw.

package me.yetone.alma.artifacts

import java.nio.ByteBuffer
import kotlin.coroutines.resume
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform
import org.webrtc.AudioTrack
import org.webrtc.DataChannel
import org.webrtc.DefaultVideoDecoderFactory
import org.webrtc.DefaultVideoEncoderFactory
import org.webrtc.EglBase
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.PeerConnection
import org.webrtc.PeerConnectionFactory
import org.webrtc.RtpReceiver
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.VideoTrack
import org.webrtc.audio.JavaAudioDeviceModule

/** Process-wide WebRTC setup: one factory and one EGL context shared by the
 *  decoder and every renderer. */
object WebRtcEnv {
    val egl: EglBase by lazy { EglBase.create() }

    /** Where a peer connection is closed and a renderer released: both wait
     *  on WebRTC's own threads (closing stops the hardware decoder, which
     *  WebRTC gives up to 5 s), so on the main thread a few tab switches in
     *  a row held it past Android's ANR limit, and the app froze, then was
     *  killed (Discord: Sloan). One thread, so they finish in order. */
    val teardown: java.util.concurrent.ExecutorService by lazy {
        java.util.concurrent.Executors.newSingleThreadExecutor { r -> Thread(r, "webrtc-teardown").apply { isDaemon = true } }
    }

    val factory: PeerConnectionFactory by lazy {
        PeerConnectionFactory.initialize(
            PeerConnectionFactory.InitializationOptions.builder(Platform.context).createInitializationOptions()
        )
        // The Mac's sound in the Screen tab is music and films, not a call:
        // played as media (the loudspeaker and media volume, not the call
        // stream), in stereo. Nothing here ever sends audio, so the
        // microphone is never opened.
        val audio = JavaAudioDeviceModule.builder(Platform.context)
            .setUseStereoOutput(true)
            .setAudioAttributes(
                android.media.AudioAttributes.Builder()
                    .setUsage(android.media.AudioAttributes.USAGE_MEDIA)
                    .setContentType(android.media.AudioAttributes.CONTENT_TYPE_MUSIC)
                    .build()
            )
            .createAudioDeviceModule()
        PeerConnectionFactory.builder()
            .setAudioDeviceModule(audio)
            .setVideoEncoderFactory(DefaultVideoEncoderFactory(egl.eglBaseContext, true, true))
            .setVideoDecoderFactory(DefaultVideoDecoderFactory(egl.eglBaseContext))
            .createPeerConnectionFactory()
    }
}

/** [onAudio]: the Mac's sound arrived (only the Screen tab asks for it,
 *  `rtc_start {audio: true}`); it plays by itself while enabled. */
/** The negotiated id of the pointer-move channel (the Mac uses the same). */
const val MOTION_CHANNEL_ID = 100

class BrowserRTC(val onAudio: ((AudioTrack) -> Unit)? = null, val onEvent: (Event) -> Unit) {
    sealed class Event {
        data class Answer(val sdp: String) : Event()
        data class Ice(val json: JsonValue) : Event()
        /** RTCPeerConnection.connectionState as the Mac would name it. */
        data class State(val name: String) : Event()
        /** The Mac's video track arrived; attach it to a renderer. */
        data class Track(val track: VideoTrack) : Event()
        data class InputChannelOpen(val open: Boolean) : Event()
    }

    /** The remote video track, once it arrives. Attach it to a renderer. */
    var videoTrack: VideoTrack? = null
        private set
    var audioTrack: AudioTrack? = null
        private set
    var inputOpen = false
        private set

    private val main = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var pc: PeerConnection? = null
    private var input: DataChannel? = null
    /** Pointer moves only: unordered, never retransmitted, so a lost or late
     *  move never holds up the next one (or a click on [input]). Negotiated
     *  out of band (id [MOTION_CHANNEL_ID]) when the Mac offers it. */
    private var motion: DataChannel? = null
    private var remoteSet = false
    private val pendingIce = mutableListOf<IceCandidate>()
    /** Our own candidates gathered before the answer went out (main). The
     *  Java API reports setLocalDescription's success after the first (LAN)
     *  candidates, and a Mac takes none before the answer: sent first,
     *  they were lost and the link fell back to the relay on a shared LAN
     *  (Discord: haohaolalahao). */
    private var answerSent = false
    private val earlyIce = mutableListOf<JsonValue>()
    private var closed = false

    // MARK: - Signaling

    /** The Mac's offer arrived: build the peer connection and answer it. */
    fun accept(offer: String, iceServers: JsonValue?, relayOnly: Boolean, wantsMotion: Boolean = false) {
        if (closed || pc != null) return
        val servers = (iceServers?.array ?: emptyList()).mapNotNull { s ->
            val urls = s["urls"]?.string?.let { listOf(it) } ?: (s["urls"]?.array?.mapNotNull { it.string } ?: emptyList())
            if (urls.isEmpty()) return@mapNotNull null
            val b = PeerConnection.IceServer.builder(urls)
            val u = s["username"]?.string
            val c = s["credential"]?.string
            if (u != null && c != null) b.setUsername(u).setPassword(c)
            b.createIceServer()
        }
        val config = PeerConnection.RTCConfiguration(servers).apply {
            sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
            bundlePolicy = PeerConnection.BundlePolicy.MAXBUNDLE
            continualGatheringPolicy = PeerConnection.ContinualGatheringPolicy.GATHER_CONTINUALLY
            iceTransportsType = if (relayOnly) PeerConnection.IceTransportsType.RELAY else PeerConnection.IceTransportsType.ALL
        }
        val constraints = MediaConstraints()
        val pc = try { WebRtcEnv.factory.createPeerConnection(config, observer) } catch (_: Throwable) { null }
        if (pc == null) {
            onEvent(Event.State("failed"))
            return
        }
        this.pc = pc
        if (wantsMotion) {
            val init = DataChannel.Init().apply {
                negotiated = true
                id = MOTION_CHANNEL_ID
                ordered = false
                maxRetransmits = 0
            }
            motion = try { pc.createDataChannel("motion", init) } catch (_: Throwable) { null }
        }
        main.launch { negotiate(pc, SessionDescription(SessionDescription.Type.OFFER, offer), constraints) }
    }

    private suspend fun negotiate(pc: PeerConnection, offer: SessionDescription, constraints: MediaConstraints) {
        try {
            setDescription(pc, offer, remote = true)
            if (closed) return
            remoteSet = true
            for (c in pendingIce) pc.addIceCandidate(c)
            pendingIce.clear()
            val answer = createAnswer(pc, constraints)
            if (closed) return
            setDescription(pc, answer, remote = false)
            if (closed) return
            onEvent(Event.Answer(answer.description))
            answerSent = true
            for (c in earlyIce) onEvent(Event.Ice(c))
            earlyIce.clear()
        } catch (e: Throwable) {
            fail("negotiation: ${e.message}")
        }
    }

    private suspend fun setDescription(pc: PeerConnection, sdp: SessionDescription, remote: Boolean) =
        suspendCancellableCoroutine<Unit> { cont ->
            val obs = object : SdpObserver {
                override fun onCreateSuccess(p0: SessionDescription?) {}
                override fun onCreateFailure(p0: String?) {}
                override fun onSetSuccess() { if (cont.isActive) cont.resume(Unit) }
                override fun onSetFailure(error: String?) {
                    if (cont.isActive) cont.resumeWith(Result.failure(IllegalStateException(error ?: "set description failed")))
                }
            }
            if (remote) pc.setRemoteDescription(obs, sdp) else pc.setLocalDescription(obs, sdp)
        }

    private suspend fun createAnswer(pc: PeerConnection, constraints: MediaConstraints) =
        suspendCancellableCoroutine<SessionDescription> { cont ->
            pc.createAnswer(object : SdpObserver {
                override fun onCreateSuccess(sdp: SessionDescription?) {
                    if (!cont.isActive) return
                    if (sdp != null) cont.resume(sdp) else cont.resumeWith(Result.failure(IllegalStateException("no answer")))
                }
                override fun onCreateFailure(error: String?) {
                    if (cont.isActive) cont.resumeWith(Result.failure(IllegalStateException(error ?: "answer failed")))
                }
                override fun onSetSuccess() {}
                override fun onSetFailure(p0: String?) {}
            }, constraints)
        }

    fun add(ice: JsonValue) {
        val sdp = ice["candidate"]?.string ?: return
        val candidate = IceCandidate(ice["sdpMid"]?.string ?: "", ice["sdpMLineIndex"]?.int ?: 0, sdp)
        val pc = pc
        if (pc == null || !remoteSet) {
            pendingIce.add(candidate)
            return
        }
        pc.addIceCandidate(candidate)
    }

    // MARK: - Input

    /** Sends one JSON input message on the data channel; false when it is
     *  not open or its SCTP send buffer is backed up (the caller then uses
     *  the WebSocket instead of queueing into a stalled peer). */
    fun send(msg: JsonValue): Boolean {
        val input = input ?: return false
        if (input.state() != DataChannel.State.OPEN || input.bufferedAmount() >= MAX_BUFFERED_BYTES) return false
        return input.send(DataChannel.Buffer(ByteBuffer.wrap(msg.encoded()), false))
    }

    /** A pointer move on the motion channel; false when there is none open
     *  or its SCTP send buffer is backed up. */
    fun sendMotion(msg: JsonValue): Boolean {
        val motion = motion ?: return false
        if (motion.state() != DataChannel.State.OPEN || motion.bufferedAmount() >= MAX_BUFFERED_BYTES) return false
        return motion.send(DataChannel.Buffer(ByteBuffer.wrap(msg.encoded()), false))
    }

    companion object {
        const val MAX_BUFFERED_BYTES = 65_536L
    }

    fun close() {
        if (closed) return
        closed = true
        val channels = listOfNotNull(input, motion)
        val peer = pc
        input = null
        motion = null
        videoTrack = null
        audioTrack = null
        pc = null
        // Off the main thread: closing waits on WebRTC's threads.
        WebRtcEnv.teardown.execute {
            channels.forEach { runCatching { it.close() } }
            runCatching { peer?.close() }
        }
    }

    private fun fail(reason: String) {
        Log.view.info("[BrowserRTC] $reason")
        onEvent(Event.State("failed"))
    }

    private fun name(s: PeerConnection.PeerConnectionState): String = when (s) {
        PeerConnection.PeerConnectionState.NEW -> "new"
        PeerConnection.PeerConnectionState.CONNECTING -> "connecting"
        PeerConnection.PeerConnectionState.CONNECTED -> "connected"
        PeerConnection.PeerConnectionState.DISCONNECTED -> "disconnected"
        PeerConnection.PeerConnectionState.FAILED -> "failed"
        PeerConnection.PeerConnectionState.CLOSED -> "closed"
    }

    // MARK: - PeerConnection.Observer (called on WebRTC's signaling thread)

    private val channelObserver = object : DataChannel.Observer {
        override fun onBufferedAmountChange(p0: Long) {}
        override fun onStateChange() {
            val dc = input ?: return
            val open = dc.state() == DataChannel.State.OPEN
            main.launch {
                if (closed) return@launch
                inputOpen = open
                onEvent(Event.InputChannelOpen(open))
            }
        }
        override fun onMessage(p0: DataChannel.Buffer?) {}
    }

    private val observer = object : PeerConnection.Observer {
        override fun onSignalingChange(p0: PeerConnection.SignalingState?) {}
        override fun onIceConnectionChange(newState: PeerConnection.IceConnectionState?) {
            Log.view.debug("[BrowserLive] ice connection $newState")
        }
        override fun onIceConnectionReceivingChange(p0: Boolean) {}
        override fun onIceGatheringChange(newState: PeerConnection.IceGatheringState?) {
            Log.view.debug("[BrowserLive] ice gathering $newState")
        }
        override fun onIceCandidatesRemoved(p0: Array<out IceCandidate>?) {}
        override fun onAddStream(p0: MediaStream?) {}
        override fun onRemoveStream(p0: MediaStream?) {}
        override fun onRenegotiationNeeded() {}

        override fun onConnectionChange(newState: PeerConnection.PeerConnectionState) {
            val n = name(newState)
            main.launch {
                if (closed) return@launch
                onEvent(Event.State(n))
            }
        }

        override fun onIceCandidate(candidate: IceCandidate) {
            // Only the candidate type (host/srflx/relay) is logged; never the address.
            val typ = candidate.sdp.split(" typ ").lastOrNull()?.split(" ")?.firstOrNull() ?: "?"
            Log.view.debug("[BrowserLive] ice candidate typ $typ")
            val json = JsonValue.of(
                "candidate" to candidate.sdp,
                "sdpMid" to candidate.sdpMid,
                "sdpMLineIndex" to candidate.sdpMLineIndex,
            )
            main.launch {
                if (closed) return@launch
                if (!answerSent) earlyIce.add(json) else onEvent(Event.Ice(json))
            }
        }

        override fun onTrack(transceiver: RtpTransceiver) {
            (transceiver.receiver.track() as? AudioTrack)?.let { gotAudio(it) }
            (transceiver.receiver.track() as? VideoTrack)?.let { gotTrack(it) }
        }

        override fun onAddTrack(receiver: RtpReceiver, streams: Array<out MediaStream>?) {
            (receiver.track() as? AudioTrack)?.let { gotAudio(it) }
            (receiver.track() as? VideoTrack)?.let { gotTrack(it) }
        }

        override fun onDataChannel(dataChannel: DataChannel) {
            main.launch {
                if (closed) return@launch
                input = dataChannel
                dataChannel.registerObserver(channelObserver)
                val open = dataChannel.state() == DataChannel.State.OPEN
                inputOpen = open
                onEvent(Event.InputChannelOpen(open))
            }
        }
    }

    private fun gotAudio(track: AudioTrack) {
        main.launch {
            if (closed || audioTrack === track) return@launch
            audioTrack = track
            onAudio?.invoke(track)
        }
    }

    private fun gotTrack(track: VideoTrack) {
        main.launch {
            if (closed || videoTrack === track) return@launch
            videoTrack = track
            onEvent(Event.Track(track))
        }
    }
}
