// SenseVoice-Small, run on the phone by sherpa-onnx: Chinese, English,
// Japanese, Korean and Cantonese, with punctuation, in a 240 MB model the
// reader downloads once from Settings → Voice Input (as on iOS: nothing is
// bundled; the app carries only sherpa-onnx's runtime, app/libs/*.aar). The
// model hears a whole stretch of audio at a time rather than a stream, so
// while the reader talks the stretch so far is decoded again every moment
// (a few tens of milliseconds per pass), and a long dictation is cut into
// stretches at a pause.

package me.yetone.alma.artifacts

import android.content.ComponentCallbacks2
import android.content.res.Configuration
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.k2fsa.sherpa.onnx.FeatureConfig
import com.k2fsa.sherpa.onnx.OfflineModelConfig
import com.k2fsa.sherpa.onnx.OfflineRecognizer
import com.k2fsa.sherpa.onnx.OfflineRecognizerConfig
import com.k2fsa.sherpa.onnx.OfflineSenseVoiceModelConfig
import java.io.File
import java.util.concurrent.Executors
import kotlin.coroutines.cancellation.CancellationException
import kotlin.math.sqrt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.yetone.alma.support.Platform
import okhttp3.OkHttpClient
import okhttp3.Request

// MARK: - The model files

object SenseVoiceModel {
    sealed class Status {
        data object Missing : Status()
        data class Downloading(val fraction: Double) : Status()
        data object Ready : Status()
        data class Failed(val message: String) : Status()
    }

    var status: Status by mutableStateOf(if (isInstalled) Status.Ready else Status.Missing)
        private set

    private var download: Job? = null
    private val main = MainScope()

    /** The July 2024 export: the September 2025 one drops punctuation and
     *  number formatting, and clips the first syllable. */
    private const val REPO = "csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17"
    /** Hugging Face first, its mirror when that is out of reach. */
    private val hosts = listOf("https://huggingface.co", "https://hf-mirror.com")
    /** The model, by its download size, for the download button. */
    const val downloadSize: Long = 239_233_841L + 315_894L

    /** Kept out of backups (`isExcludedFromBackup` on iOS). */
    val directory: File get() = File(Platform.context.noBackupFilesDir, "SenseVoice/int8-2024-07-17")
    val modelFile: File get() = File(directory, "model.int8.onnx")
    val tokensFile: File get() = File(directory, "tokens.txt")
    val isInstalled: Boolean get() = modelFile.exists() && tokensFile.exists()

    private val client by lazy { OkHttpClient.Builder().followRedirects(true).build() }

    fun startDownload() {
        if (download != null || status == Status.Ready) return
        status = Status.Downloading(0.0)
        download = main.launch {
            try {
                withContext(Dispatchers.IO) {
                    directory.mkdirs()
                    // Tokens first: small, and the model's presence means "done".
                    fetch("tokens.txt", tokensFile) {}
                    fetch("model.int8.onnx", modelFile) { fraction ->
                        main.launch { if (status is Status.Downloading) status = Status.Downloading(fraction) }
                    }
                }
                status = Status.Ready
            } catch (e: CancellationException) {
                status = Status.Missing
            } catch (e: Throwable) {
                status = Status.Failed(e.message ?: "The download failed.")
            }
            download = null
        }
    }

    fun cancelDownload() {
        download?.cancel()
    }

    fun remove() {
        download?.cancel()
        SenseVoiceRecognizer.unload()
        directory.deleteRecursively()
        status = Status.Missing
    }

    private suspend fun fetch(name: String, destination: File, progress: (Double) -> Unit) {
        var last: Throwable? = null
        for (host in hosts) {
            kotlin.coroutines.coroutineContext.ensureActive()
            try {
                fetchURL("$host/$REPO/resolve/main/$name", destination, progress)
                return
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                last = e
            }
        }
        throw last ?: java.io.IOException("Couldn't reach the download.")
    }

    /** Into a partial file, renamed into place once whole. */
    private suspend fun fetchURL(url: String, destination: File, progress: (Double) -> Unit) {
        val call = client.newCall(Request.Builder().url(url).build())
        val ctx = kotlin.coroutines.coroutineContext
        val watch = ctx[Job]?.invokeOnCompletion { if (it != null) call.cancel() }
        try {
            call.execute().use { response ->
                if (response.code != 200) throw java.io.IOException("The server answered ${response.code}.")
                val body = response.body ?: throw java.io.IOException("The server sent nothing.")
                val total = body.contentLength()
                val partial = File(destination.path + ".part")
                partial.outputStream().use { out ->
                    body.byteStream().use { input ->
                        val buf = ByteArray(64 * 1024)
                        var done = 0L
                        var reported = -1.0
                        while (true) {
                            ctx.ensureActive()
                            val n = input.read(buf)
                            if (n < 0) break
                            out.write(buf, 0, n)
                            done += n
                            if (total > 0) {
                                val f = done.toDouble() / total
                                if (f - reported >= 0.005) {
                                    reported = f
                                    progress(f)
                                }
                            }
                        }
                    }
                }
                destination.delete()
                if (!partial.renameTo(destination)) throw java.io.IOException("Couldn't save the model.")
            }
        } catch (e: java.io.IOException) {
            ctx.ensureActive()
            throw e
        } finally {
            watch?.dispose()
        }
    }
}

// MARK: - The recognizer

/** One loaded model, shared by every dictation: loading it takes a second
 *  or two and a few hundred MB, so it stays until memory runs short or the
 *  model is removed. */
class SenseVoiceRecognizer private constructor(private val recognizer: OfflineRecognizer) {
    companion object {
        private val lock = Any()
        private var loaded: SenseVoiceRecognizer? = null
        private var memoryWatch: ComponentCallbacks2? = null

        /** The shared recognizer, loading it on first use. Slow: call off
         *  the main thread. */
        fun shared(): SenseVoiceRecognizer = synchronized(lock) {
            loaded?.let { return it }
            val r = try {
                SenseVoiceRecognizer(make())
            } catch (e: Throwable) {
                throw IllegalStateException("The SenseVoice model couldn't be loaded. Download it again in Settings → Voice Input.")
            }
            loaded = r
            if (memoryWatch == null) {
                val watch = object : ComponentCallbacks2 {
                    override fun onTrimMemory(level: Int) {
                        if (level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW) unload()
                    }
                    override fun onConfigurationChanged(newConfig: Configuration) {}
                    @Deprecated("Deprecated in Java")
                    override fun onLowMemory() = unload()
                }
                Platform.context.registerComponentCallbacks(watch)
                memoryWatch = watch
            }
            r
        }

        fun unload() {
            val r = synchronized(lock) { loaded.also { loaded = null } }
            // A pass in flight still holds it; release only what nobody uses.
            r?.let { runCatching { it.recognizer.release() } }
        }

        private fun make(): OfflineRecognizer {
            val config = OfflineRecognizerConfig(
                featConfig = FeatureConfig(sampleRate = 16000, featureDim = 80),
                modelConfig = OfflineModelConfig(
                    senseVoice = OfflineSenseVoiceModelConfig(
                        model = SenseVoiceModel.modelFile.path,
                        language = "auto",
                        useInverseTextNormalization = true,
                    ),
                    tokens = SenseVoiceModel.tokensFile.path,
                    numThreads = 2,
                    provider = "cpu",
                    debug = false,
                ),
                decodingMethod = "greedy_search",
            )
            return OfflineRecognizer(null, config)
        }
    }

    /** 16 kHz mono samples in, words out. */
    fun transcribe(samples: FloatArray): String {
        val stream = recognizer.createStream()
        try {
            stream.acceptWaveform(samples, 16000)
            recognizer.decode(stream)
            return recognizer.getResult(stream).text.trim()
        } finally {
            stream.release()
        }
    }
}

// MARK: - The pipe

class SenseVoicePipe : DictationPipe {
    private companion object {
        const val RATE = 16000
        /** A stretch longer than this is closed at the next pause… */
        const val SOFT_CUT = RATE * 12
        /** …and at this length regardless (the model is trained on short clips). */
        const val HARD_CUT = RATE * 25
        /** One decoder thread for every pipe: passes queue behind each other. */
        val decoder = Executors.newSingleThreadExecutor { Thread(it, "alma-sensevoice") }.asCoroutineDispatcher()

        /** The last third of a second is near silence: a place to cut. */
        fun endsQuiet(s: FloatArray): Boolean {
            val n = RATE / 3
            if (s.size <= n) return false
            var sum = 0.0
            for (i in s.size - n until s.size) sum += s[i] * s[i]
            return sqrt(sum / n) < 0.01
        }

        /** Stretches of Chinese run together; stretches of a spaced language
         *  get a space between them. */
        fun join(a: String, b: String): String {
            if (a.isEmpty()) return b
            if (b.isEmpty()) return a
            val spaced = a.last().code < 128 && b.first().code < 128
            return if (spaced) "$a $b" else a + b
        }
    }

    private val mic = MicTap()
    private val lock = Any()
    private var recognizer: SenseVoiceRecognizer? = null
    /** The current stretch, and what is settled before it. */
    private var samples = FloatArray(RATE * 4)
    private var count = 0
    private var settled = ""
    private var decodedCount = 0
    private var decoding = false
    private var ticker: Job? = null
    private var onText: ((String) -> Unit)? = null
    @Volatile private var stopped = false
    private val scope = CoroutineScope(Dispatchers.Default)

    override suspend fun start(onText: (String) -> Unit, onLevel: (Double) -> Unit, onError: (String) -> Unit) {
        this.onText = onText
        recognizer = withContext(decoder) { SenseVoiceRecognizer.shared() }
        if (stopped) return
        mic.start(onLevel) { buf, n ->
            synchronized(lock) {
                if (count + n > samples.size) samples = samples.copyOf(maxOf(samples.size * 2, count + n))
                for (i in 0 until n) samples[count + i] = buf[i] / 32768f
                count += n
            }
        }
        ticker = scope.launch {
            while (isActive) {
                delay(600)
                tick()
            }
        }
    }

    /** Decode the stretch so far, unless a pass is already running. */
    private fun tick() {
        val snapshot: FloatArray
        val recognizer: SenseVoiceRecognizer
        synchronized(lock) {
            val r = this.recognizer
            if (stopped || decoding || r == null || count <= decodedCount || count < RATE / 3) return
            recognizer = r
            decoding = true
            snapshot = samples.copyOf(count)
        }
        scope.launch(decoder) {
            val text = runCatching { recognizer.transcribe(snapshot) }.getOrDefault("")
            val shown: String
            synchronized(lock) {
                decoding = false
                if (stopped) return@launch
                decodedCount = snapshot.size
                val cut = snapshot.size >= HARD_CUT || (snapshot.size >= SOFT_CUT && endsQuiet(snapshot))
                if (cut) {
                    settled = join(settled, text)
                    // Drop the decoded stretch; what arrived during the pass stays.
                    val rest = count - snapshot.size
                    System.arraycopy(samples, snapshot.size, samples, 0, rest)
                    count = rest
                    decodedCount = 0
                }
                shown = if (cut) settled else join(settled, text)
            }
            onText?.invoke(shown)
        }
    }

    override suspend fun finish(): String? {
        mic.stop()
        ticker?.cancel()
        ticker = null
        val (snapshot, settled, recognizer) = synchronized(lock) { Triple(samples.copyOf(count), this.settled, this.recognizer) }
        recognizer ?: return null
        // Behind any pass still running, on the same thread.
        return withContext(decoder) {
            val tail = if (snapshot.size >= RATE / 5) runCatching { recognizer.transcribe(snapshot) }.getOrDefault("") else ""
            join(settled, tail)
        }
    }

    override fun stop() {
        synchronized(lock) { stopped = true }
        mic.stop()
        ticker?.cancel()
        ticker = null
    }
}
