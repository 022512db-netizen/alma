// The Alma dictation engine (iOS: RescoredPipe + Rescorer in
// ScreenDictation.swift / LocalASR.swift): the phone's recognizer shows the
// words while the reader talks, and SenseVoice re-reads the audio once
// they let go, sending its words if they are ready in time.
//
// On Android the system recognizer listens in another process, so the app
// can't share its microphone. From Android 13 a recognizer can be handed
// the audio instead (RecognizerIntent.EXTRA_AUDIO_SOURCE): the app reads
// the microphone (MicTap) and feeds the same audio to the recognizer, to
// SenseVoice, and to the voice-message recorder. Below Android 13, or
// without the model or the memory for it, Alma's engine is the phone's
// recognizer alone.

package me.yetone.alma.artifacts

import android.app.ActivityManager
import android.content.Context
import android.content.Intent
import android.media.AudioFormat
import android.os.Bundle
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import androidx.annotation.RequiresApi
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withTimeoutOrNull
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform
import java.io.IOException
import java.io.OutputStream
import java.util.Locale
import java.util.concurrent.Executors
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.math.max
import kotlin.math.sqrt

/** What a dictation costs, for the log. */
object AppMemory {
    /** This process's memory now, in MB (proportional set size). */
    val footprint: Int
        get() = try {
            val info = android.os.Debug.MemoryInfo()
            android.os.Debug.getMemoryInfo(info)
            info.totalPss / 1024
        } catch (_: Throwable) {
            0
        }

    /** The phone's memory, in bytes. */
    val physical: Long
        get() = try {
            val am = Platform.context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
            ActivityManager.MemoryInfo().also { am.getMemoryInfo(it) }.totalMem
        } catch (_: Throwable) {
            0L
        }
}

object AlmaEngine {
    /** SenseVoice can re-read the phone's words: the recognizer can be fed
     *  our audio (Android 13+), the model is here, and the phone has the
     *  memory for it (about 900 MB while dictating; phones with 6 GB
     *  report a little under it). */
    val canRescore: Boolean
        get() = android.os.Build.VERSION.SDK_INT >= 33 && ASRModel.senseVoice.isInstalled && AppMemory.physical >= (5L shl 30)

    /** Worth fetching the model for: it could be used here. */
    val couldRescore: Boolean
        get() = android.os.Build.VERSION.SDK_INT >= 33 && AppMemory.physical >= (5L shl 30)
}

/** A growing float buffer. */
private class Floats {
    var data = FloatArray(16000 * 4)
    var size = 0
    fun add(v: Float) {
        if (size == data.size) data = data.copyOf(data.size * 2)
        data[size++] = v
    }
    fun take(): FloatArray = data.copyOf(size).also { size = 0 }
}

/**
 * SenseVoice reading what the reader said, a stretch at a time: the audio
 * is cut at pauses and each finished stretch read while the reader goes
 * on, so letting go leaves only the last few seconds to read. The model is
 * loaded when dictation starts and let go as soon as it ends.
 */
class Rescorer(
    softCut: Double = 6.0,
    hardCut: Double = 20.0,
    pause: Double = 0.4,
    private val unload: () -> Unit = {},
    private val load: () -> ((FloatArray) -> String),
) {
    companion object {
        const val RATE = 16000

        fun senseVoice(): Rescorer = Rescorer(unload = { LocalRecognizers.release(ASRModel.senseVoice) }) {
            LocalRecognizers.hold(ASRModel.senseVoice)
            val asr = OfflineASR.senseVoice()
            return@Rescorer { samples -> asr.transcribe(samples) }
        }

        /** More than punctuation: SenseVoice writes "。" for a cough. */
        fun hasWords(text: String): Boolean = text.codePoints().anyMatch { Character.isLetterOrDigit(it) }
    }

    private val softCut = (softCut * RATE).toInt()
    private val hardCut = (hardCut * RATE).toInt()
    private val pause = (pause * RATE).toInt()
    private val queue = Executors.newSingleThreadExecutor { r -> Thread(r, "alma-rescore") }
    private val lock = Any()
    // Under `lock`.
    private var reader: ((FloatArray) -> String)? = null
    private val pending = Floats()
    private var quiet = 0
    private var settled = ""
    private var reading = false
    private var closed = false
    private var final: String? = null
    private var began = false
    private var memoryBefore = 0
    private var memoryHeld = 0
    private var loadMs: Long? = null
    private var tail = 0.0

    /** Each stretch read, with all the words so far (for a recognizer
     *  that gave up: its words are these). Called on the reading thread. */
    @Volatile var onSettled: ((String) -> Unit)? = null

    val settledSoFar: String get() = synchronized(lock) { settled }

    /** Load the model, behind the microphone: audio gathers meanwhile. */
    fun begin() {
        val before = AppMemory.footprint
        synchronized(lock) {
            began = true
            memoryBefore = before
        }
        queue.execute {
            val start = SystemClock.elapsedRealtime()
            val r = try { load() } catch (e: Throwable) {
                Log.app.error("dictation: SenseVoice didn't load: ${e.message}")
                null
            }
            val took = SystemClock.elapsedRealtime() - start
            val held = AppMemory.footprint
            synchronized(lock) {
                reader = r
                loadMs = if (r == null) null else took
                memoryHeld = max(memoryHeld, held)
            }
            cutIfDue()
        }
    }

    /** 16 kHz mono PCM, as the microphone reads it. Microphone thread. */
    fun take(samples: ShortArray, count: Int) {
        if (count <= 0) return
        var sum = 0.0
        synchronized(lock) {
            if (closed) return
            for (i in 0 until count) {
                val v = samples[i] / 32768f
                sum += v * v
                pending.add(v)
            }
            val loud = sqrt(sum / count) >= 0.01
            quiet = if (loud) 0 else quiet + count
        }
        cutIfDue()
    }

    /** Read the stretch so far once it is long enough and the reader has
     *  paused, one stretch at a time. */
    private fun cutIfDue() {
        val stretch = synchronized(lock) {
            if (closed || reading || reader == null) return
            if (!(pending.size >= hardCut || (pending.size >= softCut && quiet >= pause))) return
            reading = true
            pending.take()
        }
        try {
            queue.execute {
                val r = synchronized(lock) { reader } ?: return@execute
                val text = runCatching { r(stretch) }.getOrDefault("")
                val all = synchronized(lock) {
                    settled = joinStretches(settled, text)
                    reading = false
                    settled
                }
                onSettled?.invoke(all)
                cutIfDue()
            }
        } catch (_: java.util.concurrent.RejectedExecutionException) {
        }
    }

    /** The audio has ended: SenseVoice's words for all of it, or null when
     *  they aren't ready within [limitMs] (or the model didn't load, or
     *  heard nothing). A late answer is kept for [late]. */
    suspend fun finish(limitMs: Long): String? {
        val rest = synchronized(lock) {
            closed = true
            tail = pending.size.toDouble() / RATE
            pending.take()
        }
        val done = CompletableDeferred<String?>()
        try {
            // Behind any stretch still being read, on the same thread.
            queue.execute {
                val (r, so) = synchronized(lock) { reader to settled }
                if (r == null) { done.complete(null); return@execute }
                val text = joinStretches(so, if (rest.size >= RATE / 5) runCatching { r(rest) }.getOrDefault("") else "")
                val words = if (hasWords(text)) text else null
                synchronized(lock) { final = words }
                done.complete(words)
            }
        } catch (_: java.util.concurrent.RejectedExecutionException) {
            return null
        }
        return withTimeoutOrNull(limitMs) { done.await() }
    }

    /** Seconds of audio left to read when the reader let go. */
    val tailSeconds: Double get() = synchronized(lock) { tail }

    /** SenseVoice's words, if they arrived after [finish] gave up. */
    val late: String? get() = synchronized(lock) { final }

    fun stop() {
        val wasBegun = synchronized(lock) {
            closed = true
            pending.size = 0
            began.also { began = false }
        }
        onSettled = null
        try {
            // Behind the load and any reading in flight; the reader goes
            // too, or it would keep the model alive.
            queue.execute {
                val held = AppMemory.footprint
                val (before, peak, loaded) = synchronized(lock) {
                    reader = null
                    Triple(memoryBefore, max(memoryHeld, held), loadMs)
                }
                if (!wasBegun) return@execute
                unload()
                val loadText = loaded?.let { "loaded in $it ms" } ?: "not loaded"
                Log.app.info("dictation: SenseVoice $loadText; memory $before MB before, $peak MB while dictating, ${AppMemory.footprint} MB after letting it go")
            }
        } catch (_: java.util.concurrent.RejectedExecutionException) {
        }
        queue.shutdown()
    }
}

/**
 * The Alma engine on Android 13+: the microphone read here, its audio fed
 * to the phone's recognizer (words while talking) and to SenseVoice (the
 * words sent, if ready within [DEADLINE_MS] of letting go).
 */
@RequiresApi(33)
class AlmaPipe(private val rescorer: Rescorer) : DictationPipe {
    companion object {
        /** How long letting go may wait for SenseVoice beyond the
         *  recognizer's own settling: past it, the phone's words are sent. */
        const val DEADLINE_MS = 300L
        /** How long the recognizer may take to settle its last words. */
        const val LIVE_SETTLE_MS = 2_000L
    }

    private val mic = MicTap()
    private var recognizer: SpeechRecognizer? = null
    /** The recognizer is the phone's on-device one. */
    private var onDevice = false
    @Volatile private var stopped = false
    private var finishing = false
    private var settle: CompletableDeferred<String>? = null
    /** Words from recognizer sessions that already ended. */
    private var committed = ""
    /** The words shown now. */
    private var shown = ""
    /** The recognizer gave up on our audio: SenseVoice's words are shown. */
    private var liveDead = false
    private val locale: Locale = Locale.getDefault()
    private val spaced = locale.language !in setOf("zh", "ja", "ko", "th")
    private var onText: (String) -> Unit = {}
    private var onError: (String) -> Unit = {}
    private val main = android.os.Handler(android.os.Looper.getMainLooper())

    // The audio to the recognizer, through a pipe per session.
    @Volatile private var out: OutputStream? = null
    private var readEnd: ParcelFileDescriptor? = null
    private val chunks = LinkedBlockingQueue<ByteArray>(400)
    private var writer: Thread? = null

    override suspend fun start(onText: (String) -> Unit, onLevel: (Double) -> Unit, onError: (String) -> Unit) {
        this.onText = onText
        this.onError = onError
        rescorer.begin()
        open()
        writer = Thread({
            while (!stopped) {
                val chunk = try { chunks.poll(200, TimeUnit.MILLISECONDS) } catch (_: InterruptedException) { break } ?: continue
                val o = out ?: continue
                try {
                    o.write(chunk)
                } catch (_: IOException) {
                    // The recognizer closed its end (its session ended):
                    // the next session brings a new pipe.
                    if (out === o) out = null
                }
            }
        }, "alma-dictation-feed").apply { start() }
        listen()
        mic.start(onLevel) { buf, n ->
            rescorer.take(buf, n)
            if (out != null) {
                val bytes = ByteArray(n * 2)
                for (i in 0 until n) {
                    val v = buf[i].toInt()
                    bytes[2 * i] = (v and 0xff).toByte()
                    bytes[2 * i + 1] = ((v shr 8) and 0xff).toByte()
                }
                chunks.offer(bytes)
            }
        }
    }

    private fun open() {
        val (r, local) = SystemRecognizer.create()
        r.setRecognitionListener(listener)
        recognizer = r
        onDevice = local
    }

    private fun closeSession() {
        val o = out
        out = null
        try { o?.close() } catch (_: Throwable) {}
        try { readEnd?.close() } catch (_: Throwable) {}
        readEnd = null
    }

    private fun listen() {
        if (stopped) return
        closeSession()
        val (read, write) = ParcelFileDescriptor.createPipe().let { it[0] to it[1] }
        readEnd = read
        out = ParcelFileDescriptor.AutoCloseOutputStream(write)
        val intent = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
            putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            putExtra(RecognizerIntent.EXTRA_LANGUAGE, locale.toLanguageTag())
            putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true)
            putExtra(RecognizerIntent.EXTRA_PREFER_OFFLINE, true)
            putExtra(RecognizerIntent.EXTRA_ENABLE_FORMATTING, RecognizerIntent.FORMATTING_OPTIMIZE_QUALITY)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE, read)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE_CHANNEL_COUNT, 1)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE_ENCODING, AudioFormat.ENCODING_PCM_16BIT)
            putExtra(RecognizerIntent.EXTRA_AUDIO_SOURCE_SAMPLING_RATE, Rescorer.RATE)
        }
        recognizer?.startListening(intent)
    }

    private fun joined(partial: String): String {
        if (committed.isEmpty()) return partial
        if (partial.isEmpty()) return committed
        return if (spaced) "$committed $partial" else committed + partial
    }

    private fun show(text: String) {
        shown = text
        onText(text)
    }

    /** The recognizer can't go on: SenseVoice's words stand in, stretch by
     *  stretch, as the live words. */
    private fun liveGaveUp(error: Int) {
        if (liveDead) return
        liveDead = true
        Log.app.error("dictation: the recognizer gave up on Alma's audio (error $error); SenseVoice's words are shown")
        closeSession()
        try { recognizer?.cancel() } catch (_: Throwable) {}
        rescorer.onSettled = { words -> main.post { if (!stopped) show(joined(words)) } }
        rescorer.settledSoFar.takeIf { it.isNotEmpty() }?.let { show(joined(it)) }
        settle?.complete(shown)
    }

    private val listener = object : RecognitionListener {
        override fun onReadyForSpeech(params: Bundle?) {}
        override fun onBeginningOfSpeech() {}
        override fun onRmsChanged(rmsdB: Float) {}
        override fun onBufferReceived(buffer: ByteArray?) {}
        override fun onEndOfSpeech() {}

        override fun onError(error: Int) {
            if (stopped || liveDead) return
            when (error) {
                // A pause with nothing said: keep listening, or settle.
                SpeechRecognizer.ERROR_NO_MATCH, SpeechRecognizer.ERROR_SPEECH_TIMEOUT ->
                    if (finishing) settle?.complete(shown) else listen()
                // Alma holds the microphone (its own audio feeds this): a
                // refusal is the phone's speech service, so SenseVoice goes on.
                SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS ->
                    if (Dictation.authorized()) { if (finishing) settle?.complete(shown) else liveGaveUp(error) }
                    else onError("Allow Alma to use the microphone in Settings.")
                SpeechRecognizer.ERROR_RECOGNIZER_BUSY -> {}
                else -> if (finishing) {
                    settle?.complete(shown)
                } else if (onDevice) {
                    // The on-device recognizer without this language: the
                    // phone's regular one takes over before SenseVoice does.
                    SystemRecognizer.onDeviceFailed(error)
                    recognizer?.let { try { it.destroy() } catch (_: Throwable) {} }
                    open()
                    listen()
                } else {
                    liveGaveUp(error)
                }
            }
        }

        override fun onResults(results: Bundle?) {
            if (stopped || liveDead) return
            val text = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull().orEmpty()
            committed = joined(text)
            show(committed)
            if (finishing) settle?.complete(committed) else listen()
        }

        override fun onPartialResults(partialResults: Bundle?) {
            if (stopped || liveDead) return
            val text = partialResults?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull() ?: return
            show(joined(text))
        }

        override fun onEvent(eventType: Int, params: Bundle?) {}
    }

    /** Both at once: the recognizer settling its last words, SenseVoice
     *  reading the last stretch. Main thread. */
    override suspend fun finish(): String? = coroutineScope {
        val start = SystemClock.elapsedRealtime()
        mic.stop()
        val live = async {
            if (liveDead) return@async shown to 0L
            finishing = true
            val s = CompletableDeferred<String>()
            settle = s
            // The end of the audio: the recognizer reads to it and answers.
            closeSession()
            try { recognizer?.stopListening() } catch (_: Throwable) {}
            val words = withTimeoutOrNull(LIVE_SETTLE_MS) { s.await() } ?: shown
            words to (SystemClock.elapsedRealtime() - start)
        }
        val words = rescorer.finish(DEADLINE_MS)
        val tail = String.format(Locale.US, "%.1f", rescorer.tailSeconds)
        if (words != null) {
            live.cancel()
            Log.app.info("dictation: let go: SenseVoice in ${SystemClock.elapsedRealtime() - start} ms (last $tail s), sent SenseVoice's words")
            return@coroutineScope words
        }
        val (phone, settled) = live.await()
        val late = rescorer.late
        Log.app.info(
            "dictation: let go: SenseVoice not ready in ${SystemClock.elapsedRealtime() - start} ms (last $tail s), " +
                "the recognizer settled in $settled ms, sent ${if (late == null) "the recognizer's" else "SenseVoice's"} words",
        )
        late ?: phone
    }

    override fun stop() {
        if (stopped) return
        stopped = true
        mic.stop()
        writer?.interrupt()
        writer = null
        chunks.clear()
        closeSession()
        recognizer?.let {
            try { it.cancel() } catch (_: Throwable) {}
            try { it.destroy() } catch (_: Throwable) {}
        }
        recognizer = null
        settle?.complete(shown)
        rescorer.stop()
    }
}
