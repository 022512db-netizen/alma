package me.yetone.alma.chat

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.media.MediaPlayer
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform
import java.io.File
import java.security.MessageDigest

/**
 * The one voice capsule playing. Audio is fetched through the API client
 * (the relay or the LAN) into a cache keyed by url, then played from the
 * file; starting a capsule stops the one before, and starting dictation
 * stops it (`stop`). Never starts on its own. Main thread only.
 */
object VoicePlayback {
    /** The capsule this state belongs to; null when none is loaded. */
    var currentUrl by mutableStateOf<String?>(null); private set
    var loading by mutableStateOf(false); private set
    var playing by mutableStateOf(false); private set
    var positionMs by mutableLongStateOf(0L); private set
    /** The player's duration once known, else the stored one. */
    var durationMs by mutableLongStateOf(0L); private set

    private val scope = MainScope()
    private var player: MediaPlayer? = null
    private var job: Job? = null
    private var ticker: Job? = null
    private var focus: AudioFocusRequest? = null

    private val cacheDir: File get() = File(Platform.context.cacheDir, "voice-cache").apply { mkdirs() }

    /** Tap on the button: play, pause, or resume [note]. */
    fun toggle(note: VoiceNote, api: AlmaApi?) {
        if (currentUrl == note.url) {
            val p = player
            when {
                p == null -> stop() // still loading: a second tap gives up
                playing -> pause()
                else -> resume()
            }
            return
        }
        play(note, api, 0f)
    }

    /** Tap or drag on the waveform: jump there, starting the capsule if needed. */
    fun seek(note: VoiceNote, api: AlmaApi?, fraction: Float) {
        val f = fraction.coerceIn(0f, 1f)
        val p = player
        if (currentUrl == note.url && p != null) {
            val ms = (f * durationMs).toLong()
            try { p.seekTo(ms.toInt()) } catch (_: Throwable) {}
            positionMs = ms
            if (!playing) resume()
            return
        }
        if (currentUrl == note.url && loading) return
        play(note, api, f)
    }

    fun stop() {
        job?.cancel()
        job = null
        ticker?.cancel()
        ticker = null
        player?.let { p ->
            try { p.stop() } catch (_: Throwable) {}
            p.release()
        }
        player = null
        abandonFocus()
        currentUrl = null
        loading = false
        playing = false
        positionMs = 0L
        durationMs = 0L
    }

    /** Record that [url] is the audio in [file] (the sender's own recording),
     *  so their capsule plays without a download. */
    fun seed(url: String, file: File) {
        try {
            val dest = cached(url)
            if (!dest.exists()) file.copyTo(dest, overwrite = true)
        } catch (e: Throwable) {
            Log.chat.error("voice: seed failed: ${e.message}")
        }
    }

    private fun play(note: VoiceNote, api: AlmaApi?, from: Float) {
        // The microphone is open: playing now would be heard by it.
        if (me.yetone.alma.artifacts.Dictation.anyActive) return
        stop()
        // One voice at a time: a voice message stops Alma reading aloud.
        VoiceOut.stop()
        val url = note.url
        currentUrl = url
        loading = true
        durationMs = note.durationMs
        job = scope.launch {
            try {
                val file = file(note, api)
                val p = withContext(Dispatchers.IO) {
                    MediaPlayer().apply {
                        setAudioAttributes(
                            AudioAttributes.Builder()
                                .setUsage(AudioAttributes.USAGE_MEDIA)
                                .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                                .build(),
                        )
                        setDataSource(file.absolutePath)
                        prepare()
                    }
                }
                if (currentUrl != url || !isActive) { p.release(); return@launch }
                player = p
                val d = p.duration.toLong()
                if (d > 0) durationMs = d
                p.setOnCompletionListener { if (player === p) finished() }
                p.setOnErrorListener { _, what, extra ->
                    Log.chat.error("voice: playback error $what/$extra")
                    if (player === p) stop()
                    true
                }
                if (from > 0f && durationMs > 0) {
                    val ms = (from * durationMs).toLong()
                    p.seekTo(ms.toInt())
                    positionMs = ms
                }
                loading = false
                requestFocus()
                p.start()
                playing = true
                tick()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                Log.chat.error("voice: couldn't play ${url.takeLast(48)}: ${e.message}")
                if (currentUrl == url) stop()
            }
        }
    }

    private fun pause() {
        try { player?.pause() } catch (_: Throwable) {}
        playing = false
        ticker?.cancel()
        ticker = null
        abandonFocus()
    }

    private fun resume() {
        val p = player ?: return
        if (me.yetone.alma.artifacts.Dictation.anyActive) return
        VoiceOut.stop()
        requestFocus()
        try { p.start() } catch (_: Throwable) { stop(); return }
        playing = true
        tick()
    }

    /** Played to the end: back to the start, ready to play again. */
    private fun finished() = stop()

    private fun tick() {
        ticker?.cancel()
        ticker = scope.launch {
            while (isActive && playing) {
                player?.let { p -> try { positionMs = p.currentPosition.toLong() } catch (_: Throwable) {} }
                delay(50)
            }
        }
    }

    private suspend fun file(note: VoiceNote, api: AlmaApi?): File {
        VoiceNote.localFile(note.url)?.let { path ->
            val f = File(path)
            if (f.exists()) return f
            throw IllegalStateException("recording is gone")
        }
        val dest = cached(note.url)
        if (dest.exists() && dest.length() > 0) return dest
        val path = VoiceNote.serverPath(note.url) ?: note.url
        val a = api ?: throw IllegalStateException("not connected")
        val data = a.imageData(path)
        withContext(Dispatchers.IO) {
            val tmp = File(dest.parentFile, dest.name + ".part")
            tmp.writeBytes(data)
            tmp.renameTo(dest)
        }
        return dest
    }

    private fun cached(url: String): File {
        val key = VoiceNote.serverPath(url) ?: url
        val digest = MessageDigest.getInstance("SHA-1").digest(key.toByteArray()).joinToString("") { "%02x".format(it) }
        return File(cacheDir, "$digest.audio")
    }

    private fun requestFocus() {
        val am = Platform.context.getSystemService(Context.AUDIO_SERVICE) as? AudioManager ?: return
        val req = focus ?: AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_MAY_DUCK)
            .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
            .setOnAudioFocusChangeListener { change ->
                if (change == AudioManager.AUDIOFOCUS_LOSS || change == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT) scope.launch { if (playing) pause() }
            }
            .build()
        focus = req
        try { am.requestAudioFocus(req) } catch (_: Throwable) {}
    }

    private fun abandonFocus() {
        val req = focus ?: return
        val am = Platform.context.getSystemService(Context.AUDIO_SERVICE) as? AudioManager ?: return
        try { am.abandonAudioFocusRequest(req) } catch (_: Throwable) {}
    }
}
