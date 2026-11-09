package me.yetone.alma.chat

import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.support.JsonValue
import kotlin.math.max
import kotlin.math.min

/**
 * A voice message's audio, as the Mac stores it in `metadata.voice`:
 * `{url, mediaType, durationMs, waveform}`. `url` is a gallery-cache path
 * (`/api/gallery/cache/attachment-….m4a`, or the legacy
 * `http://localhost:<port>/…` form) that resolves through the relay like an
 * image; on this phone, before the upload lands, it is the local recording's
 * `file://` URL. `durationMs` 0 means unknown (the player's duration wins);
 * an empty waveform draws a flat row of dim bars.
 */
data class VoiceNote(val url: String, val mediaType: String, val durationMs: Long, val waveform: List<Float>) {
    val json: JsonValue
        get() = JsonValue.of("url" to url, "mediaType" to mediaType, "durationMs" to durationMs, "waveform" to waveform.map { it.toDouble() })

    /** Whether the audio is this phone's own file (not yet, or never, uploaded). */
    val isLocal: Boolean get() = localFile(url) != null

    companion object {
        const val MAX_BARS = 64

        fun from(j: JsonValue?): VoiceNote? {
            val url = j?.get("url")?.string?.takeIf { it.isNotBlank() } ?: return null
            val wave = j["waveform"]?.array.orEmpty()
                .mapNotNull { it.double }
                .filter { !it.isNaN() }
                .map { it.coerceIn(0.0, 1.0).toFloat() }
            return VoiceNote(
                url = url,
                mediaType = j["mediaType"]?.string?.takeIf { it.isNotBlank() } ?: "audio/mp4",
                durationMs = max(0L, j["durationMs"]?.double?.takeIf { !it.isNaN() }?.toLong() ?: 0L),
                waveform = if (wave.size > MAX_BARS) Waveform.downsample(wave, MAX_BARS) else wave,
            )
        }

        /** The phone-local file a voice url names (`file://…` or an absolute path), or null. */
        fun localFile(url: String): String? = when {
            url.startsWith("file://") -> url.removePrefix("file://").takeIf { it.startsWith("/") }
            url.startsWith("/") && !url.startsWith("/api/") -> url
            else -> null
        }

        /**
         * The path a server voice url is fetched at through the backend (the
         * relay or the LAN): legacy `http://localhost:<port>/api/…` loses its
         * origin like an image url; a bare `/api/…` path stays as it is. Null
         * for a url that is neither (a phone-local file, a foreign host).
         */
        fun serverPath(url: String): String? {
            if (localFile(url) != null) return null
            AlmaApi.localPath(url)?.let { return it }
            return url.takeIf { it.startsWith("/") }
        }

        /** "0:04", "1:23", "12:05" — the capsule's duration and elapsed label. */
        fun clock(ms: Long): String {
            val s = max(0L, ms) / 1000
            return String.format(java.util.Locale.ROOT, "%d:%02d", s / 60, s % 60)
        }
    }
}

val MessageMetadata.voice: VoiceNote? get() = VoiceNote.from(raw["voice"])

/**
 * A voice message on its way to the computer: the recording on this phone
 * and, once `POST /api/voice-notes` took it, the server's url. Kept with the
 * text through Retry and the outbox, so a resend never re-records or loses
 * the audio (a resend after the upload does not upload again).
 */
data class VoiceSend(
    val localPath: String,
    val durationMs: Long,
    val waveform: List<Float>,
    val url: String? = null,
    val mediaType: String = "audio/mp4",
) {
    /** What the sender's own bubble shows: the phone's file, playable at once. */
    val local: VoiceNote get() = VoiceNote("file://$localPath", mediaType, durationMs, waveform)
    /** What the computer stores (`userMessageMetadata.voice`), once uploaded. */
    val server: VoiceNote? get() = url?.let { VoiceNote(it, mediaType, durationMs, waveform) }

    val json: JsonValue
        get() = JsonValue.of(
            "localPath" to localPath, "durationMs" to durationMs, "waveform" to waveform.map { it.toDouble() },
            "url" to url, "mediaType" to mediaType,
        )

    companion object {
        fun from(j: JsonValue?): VoiceSend? {
            val path = j?.get("localPath")?.string?.takeIf { it.isNotEmpty() } ?: return null
            val note = VoiceNote.from(JsonValue.of("url" to path, "mediaType" to j["mediaType"], "durationMs" to j["durationMs"], "waveform" to j["waveform"])) ?: return null
            return VoiceSend(path, note.durationMs, note.waveform, j["url"]?.string?.takeIf { it.isNotEmpty() }, note.mediaType)
        }
    }
}

object Waveform {
    /**
     * Reduce a run of levels (0…1, one per ~50 ms) to at most [max] bars, each
     * the peak of its stretch so a short loud word survives the squeeze.
     */
    fun downsample(levels: List<Float>, max: Int = VoiceNote.MAX_BARS): List<Float> {
        if (max <= 0 || levels.isEmpty()) return emptyList()
        if (levels.size <= max) return levels.map { it.coerceIn(0f, 1f) }
        return List(max) { i ->
            val from = i * levels.size / max
            val to = max(from + 1, (i + 1) * levels.size / max)
            var peak = 0f
            for (k in from until min(to, levels.size)) peak = max(peak, levels[k])
            peak.coerceIn(0f, 1f)
        }
    }

    /** Fit a stored waveform to the [bars] the capsule has room for; empty stays flat (zeros). */
    fun resample(waveform: List<Float>, bars: Int): List<Float> {
        if (bars <= 0) return emptyList()
        if (waveform.isEmpty()) return List(bars) { 0f }
        if (waveform.size == bars) return waveform
        if (waveform.size > bars) return downsample(waveform, bars)
        return List(bars) { i -> waveform[(i * waveform.size / bars).coerceIn(0, waveform.size - 1)] }
    }

    /**
     * Normalise so the loudest bar reaches the top: a quiet speaker's message
     * should still read as speech, not a flat line. Silence stays silence.
     */
    fun normalized(levels: List<Float>): List<Float> {
        val peak = levels.maxOrNull() ?: return levels
        if (peak <= 0.02f) return levels.map { 0f }
        return levels.map { (it / peak).coerceIn(0f, 1f) }
    }
}

/**
 * Levels of a recording as it is made: one 0…1 value per [window] samples
 * (50 ms at 16 kHz), on the same dB scale as the dictation meter. Fed on the
 * microphone thread.
 */
class WaveformMeter(private val window: Int = 800) {
    private val levels = ArrayList<Float>()
    private var sum = 0.0
    private var count = 0

    @Synchronized
    fun feed(buf: ShortArray, n: Int) {
        for (i in 0 until min(n, buf.size)) {
            val s = buf[i] / 32768.0
            sum += s * s
            count += 1
            if (count == window) flush()
        }
    }

    /** The bars for `metadata.voice.waveform`: at most 64, the loudest at 1. */
    @Synchronized
    fun waveform(): List<Float> {
        if (count >= window / 4) flush()
        return Waveform.normalized(Waveform.downsample(levels, VoiceNote.MAX_BARS))
    }

    private fun flush() {
        levels.add(level(kotlin.math.sqrt(sum / max(1, count))))
        sum = 0.0
        count = 0
    }

    companion object {
        /** RMS (0…1) to a meter level: -45 dB is silence, -10 dB is full. */
        fun level(rms: Double): Float {
            if (rms <= 0.0) return 0f
            val db = 20 * kotlin.math.log10(rms)
            return ((db + 45) / 35).coerceIn(0.0, 1.0).toFloat()
        }
    }
}
