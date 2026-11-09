package me.yetone.alma.chat

import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.MediaMuxer
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform
import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.UUID

/** A finished hold-to-talk recording: an AAC .m4a on this phone. */
data class VoiceRecording(val file: File, val durationMs: Long, val waveform: List<Float>) {
    val note: VoiceNote get() = VoiceNote("file://${file.absolutePath}", "audio/mp4", durationMs, waveform)
}

/**
 * Encodes the dictation microphone's PCM (16 kHz mono 16-bit, teed off
 * `MicTap`) into AAC-LC at 32 kbps in an MPEG-4 file, and keeps the levels
 * for the capsule's waveform. [write] runs on the microphone thread;
 * [finish] and [cancel] on any other, once the tee is detached.
 */
class VoiceRecorder private constructor(val file: File) {
    private val codec: MediaCodec
    private val muxer: MediaMuxer
    private var track = -1
    private var muxing = false
    private var samples = 0L
    private var closed = false
    private val info = MediaCodec.BufferInfo()
    private val meter = WaveformMeter(RATE / 20)

    init {
        val format = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_AAC, RATE, 1).apply {
            setInteger(MediaFormat.KEY_AAC_PROFILE, MediaCodecInfo.CodecProfileLevel.AACObjectLC)
            setInteger(MediaFormat.KEY_BIT_RATE, BIT_RATE)
            setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 16 * 1024)
        }
        codec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_AAC)
        try {
            codec.configure(format, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            codec.start()
        } catch (e: Throwable) {
            codec.release()
            throw e
        }
        muxer = try {
            MediaMuxer(file.absolutePath, MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4)
        } catch (e: Throwable) {
            codec.stop(); codec.release()
            throw e
        }
    }

    @Synchronized
    fun write(buf: ShortArray, n: Int) {
        if (closed || n <= 0) return
        meter.feed(buf, n)
        val bytes = ByteBuffer.allocate(n * 2).order(ByteOrder.LITTLE_ENDIAN)
        bytes.asShortBuffer().put(buf, 0, n)
        var offset = 0
        val total = n * 2
        var waits = 0
        try {
            while (offset < total) {
                val index = codec.dequeueInputBuffer(10_000)
                if (index < 0) {
                    drain(false)
                    // A wedged encoder must not stall the microphone (and the words).
                    if (++waits > 20) throw IllegalStateException("encoder stalled")
                    continue
                }
                val input = codec.getInputBuffer(index) ?: continue
                input.clear()
                val chunk = minOf(input.remaining(), total - offset)
                input.put(bytes.array(), offset, chunk)
                val pts = samples * 1_000_000L / RATE
                codec.queueInputBuffer(index, 0, chunk, pts, 0)
                offset += chunk
                samples += chunk / 2
                drain(false)
            }
        } catch (e: Throwable) {
            Log.chat.error("voice: encode failed: ${e.message}")
            closed = true
        }
    }

    /** Close the file. Null when nothing usable was recorded (the file is gone). */
    @Synchronized
    fun finish(): VoiceRecording? {
        if (closed && !muxing) { release(); file.delete(); return null }
        val ok = try {
            if (!closed) {
                val index = codec.dequeueInputBuffer(100_000)
                if (index >= 0) codec.queueInputBuffer(index, 0, 0, samples * 1_000_000L / RATE, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                drain(true)
            }
            muxing
        } catch (e: Throwable) {
            Log.chat.error("voice: finish failed: ${e.message}")
            false
        }
        closed = true
        release()
        if (!ok || samples == 0L) { file.delete(); return null }
        return VoiceRecording(file, samples * 1000L / RATE, meter.waveform())
    }

    @Synchronized
    fun cancel() {
        closed = true
        release()
        file.delete()
    }

    private var released = false

    private fun release() {
        if (released) return
        released = true
        try { codec.stop() } catch (_: Throwable) {}
        codec.release()
        if (muxing) try { muxer.stop() } catch (_: Throwable) {}
        try { muxer.release() } catch (_: Throwable) {}
    }

    private fun drain(toEnd: Boolean) {
        var idle = 0
        while (true) {
            val index = codec.dequeueOutputBuffer(info, if (toEnd) 10_000 else 0)
            when {
                index == MediaCodec.INFO_TRY_AGAIN_LATER -> {
                    if (!toEnd || ++idle > 50) return
                }
                index == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                    if (track < 0) {
                        track = muxer.addTrack(codec.outputFormat)
                        muxer.start()
                        muxing = true
                    }
                }
                index >= 0 -> {
                    val out = codec.getOutputBuffer(index)
                    val config = info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0
                    if (out != null && info.size > 0 && muxing && !config) {
                        out.position(info.offset)
                        out.limit(info.offset + info.size)
                        muxer.writeSampleData(track, out, info)
                    }
                    val end = info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0
                    codec.releaseOutputBuffer(index, false)
                    if (end) return
                }
            }
        }
    }

    companion object {
        const val RATE = 16_000
        /** Kept as long as the outbox keeps an unsent message (SendOutbox.MAX_AGE_S). */
        private const val KEEP_MS = 8L * 24 * 3600 * 1000

        private fun prune() {
            val cutoff = System.currentTimeMillis() - KEEP_MS
            folder.listFiles()?.forEach { if (it.lastModified() < cutoff) it.delete() }
        }

        const val BIT_RATE = 32_000

        /** Where recordings live until they are sent (and after, so the
         *  sender's bubble plays from the phone). */
        val folder: File get() = File(Platform.context.filesDir, "voice-notes").apply { mkdirs() }

        /** A new recorder, or null when this phone has no AAC encoder. */
        fun create(): VoiceRecorder? = try {
            prune()
            VoiceRecorder(File(folder, "voice-${UUID.randomUUID()}.m4a"))
        } catch (e: Throwable) {
            Log.chat.error("voice: no AAC encoder: ${e.message}")
            null
        }
    }
}
