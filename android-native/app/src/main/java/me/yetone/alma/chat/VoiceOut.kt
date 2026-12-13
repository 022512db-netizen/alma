// Alma's replies, read out (iOS: VoiceOut.swift). In the personal
// conversation each reply has a speaker: tap it and she reads it, tap
// again and she stops. A message the reader said out loud (hold to talk)
// is answered out loud too, once the turn ends, when Settings → Voice
// says to (off unless turned on).
//
// The voice is the Mac's (POST /api/tts/generate, the on-device sherpa
// voice the desktop reads with), so she sounds the same on both. The reply
// is cut into sentences and each is fetched while the one before it plays.
// A Mac that can't answer (unreachable, no voice installed, too slow)
// hands over to the phone's own voice (TextToSpeech) for the rest, so
// reading works offline too.
//
// Sound goes out with transient, ducking audio focus. Dictation stops the
// reading when it starts, and a reading never starts while the microphone
// is open.

package me.yetone.alma.chat

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.media.MediaPlayer
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import me.yetone.alma.artifacts.Dictation
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Theme
import me.yetone.alma.design.medium
import me.yetone.alma.design.pressable
import me.yetone.alma.networking.Backend
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform
import java.io.File
import java.util.Locale
import me.yetone.alma.support.L10n
import java.util.UUID

// MARK: - Text

object SpeechText {
    private val fenceRe = Regex("""```[\s\S]*?(```|$)""")
    private val imageRe = Regex("""!\[[^\]]*\]\([^)]*\)""")
    private val linkRe = Regex("""@?\[([^\]]*)\]\([^)]*\)""")
    private val urlRe = Regex("""https?://[^\s)）]+""")
    private val htmlTagRe = Regex("""</?[A-Za-z][^>\n]*>""")
    private val inlineCodeRe = Regex("""`([^`\n]*)`""")
    private val tableRuleRe = Regex("""^\s*\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?\s*$""")
    private val hrRe = Regex("""^\s*([-*_]\s*){3,}$""")
    private val headingRe = Regex("""^\s{0,3}#{1,6}\s+""")
    private val quoteRe = Regex("""^\s*>\s?""")
    private val bulletRe = Regex("""^\s*([-*+]|\d+[.)])\s+(\[[ xX]\]\s+)?""")
    private val emphRe = Regex("""(\*\*|__|~~|\*)""")
    private val horizSpaceRe = Regex("""[ \t]+""")

    /** Markdown as a voice says it: no code, no URLs, no markup. */
    fun spoken(markdown: String): String {
        var s = markdown
        if ("```" in s) s = fenceRe.replace(s, "\n")
        if ("![" in s) s = imageRe.replace(s, "")
        if ('[' in s) s = linkRe.replace(s, "$1")
        if ("http" in s) s = urlRe.replace(s, "")
        if ('<' in s) s = htmlTagRe.replace(s, "")
        if ('`' in s) s = inlineCodeRe.replace(s, "$1")
        val lines = mutableListOf<String>()
        for (raw in s.split("\n")) {
            // Table rules and horizontal rules say nothing.
            if (tableRuleRe.containsMatchIn(raw) || hrRe.containsMatchIn(raw)) continue
            var line = if ('#' in raw) headingRe.replace(raw, "") else raw
            if ('>' in line) line = quoteRe.replace(line, "")
            line = bulletRe.replace(line, "")
            lines.add(if ('|' in line) line.replace("|", " ") else line)
        }
        s = lines.joinToString("\n")
        s = emphRe.replace(s, "")
        s = horizSpaceRe.replace(s, " ")
        return s.trim()
    }

    /** The longest piece fetched at once: a sentence longer than this is
     *  cut at a comma (or anywhere) so the first sound comes quickly.
     *  Mirrors the desktop's TTS_MAX_CHUNK_RUNES_ZH / _EN. */
    const val MAX_HAN = 30
    const val MAX_LATIN = 80

    /** Sentence-sized pieces of already spoken text, in order. */
    fun chunks(text: String): List<String> {
        val out = mutableListOf<String>()
        for (sentence in sentences(text)) {
            val max = if (isMostlyHan(sentence)) MAX_HAN else MAX_LATIN
            for (piece in cut(sentence, max)) {
                val t = piece.trim()
                if (t.isEmpty()) continue
                if (!hasContent(t)) {
                    // A lone "……" or emoji rides with the sentence before it.
                    if (out.isNotEmpty()) out[out.lastIndex] = out.last() + t
                    continue
                }
                out.add(t)
            }
        }
        return out
    }

    private val enders = setOf("。", "！", "？", "!", "?", "；", ";", "…")
    private val closers = setOf("”", "’", "」", "』", "）", ")", "\"", "'", "》", "】")
    private val softBreaks = setOf("，", ",", "、", "：", ":", " ")

    /** Grapheme-ish units: code points, enough for punctuation checks. */
    private fun units(s: String): List<String> {
        val out = ArrayList<String>(s.length)
        var i = 0
        while (i < s.length) {
            val n = Character.charCount(s.codePointAt(i))
            out.add(s.substring(i, i + n))
            i += n
        }
        return out
    }

    fun sentences(text: String): List<String> {
        val chars = units(text)
        val out = mutableListOf<String>()
        val current = StringBuilder()
        var i = 0
        fun emit() {
            val t = current.toString().trim()
            if (t.isNotEmpty()) out.add(t)
            current.setLength(0)
        }
        while (i < chars.size) {
            val c = chars[i]
            if (c == "\n") {
                emit()
                i += 1
                continue
            }
            current.append(c)
            val next = chars.getOrNull(i + 1)
            // A full stop ends a sentence only before a space or the end:
            // "3.14" and "v1.2" stay whole.
            val ends = c in enders || (c == "." && (next == null || next.isBlank()))
            i += 1
            if (ends) {
                // "？！", "……" and a closing quote stay with their sentence.
                while (i < chars.size && (chars[i] in enders || chars[i] in closers || chars[i] == ".")) {
                    current.append(chars[i])
                    i += 1
                }
                emit()
            }
        }
        emit()
        return out
    }

    private fun cut(sentence: String, max: Int): List<String> {
        var rest = units(sentence)
        val out = mutableListOf<String>()
        while (rest.size > max) {
            // The last comma (or space) inside the limit, not too early.
            var at = -1
            for (j in (max - 1) downTo (max / 3)) {
                if (rest[j] in softBreaks) { at = j; break }
            }
            val end = if (at >= 0) at + 1 else max
            out.add(rest.subList(0, end).joinToString(""))
            rest = rest.subList(end, rest.size)
        }
        if (rest.isNotEmpty()) out.add(rest.joinToString(""))
        return out
    }

    fun hasContent(s: String): Boolean = s.codePoints().anyMatch { Character.isLetterOrDigit(it) }

    fun isHan(cp: Int): Boolean = cp in 0x4E00..0x9FFF || cp in 0x3400..0x4DBF || cp in 0x3040..0x30FF

    fun isMostlyHan(s: String): Boolean {
        var han = 0
        var latin = 0
        s.codePoints().forEach { if (isHan(it)) han++ else if (Character.isLetter(it)) latin++ }
        // A Han character carries about a word; a Latin letter a fifth of one.
        return han * 5 >= latin && han > 0
    }

    /** The phone voice for a piece: Chinese unless it is plainly English. */
    fun language(s: String): Locale = when {
        s.codePoints().anyMatch { it in 0x3040..0x30FF } -> Locale.JAPAN
        s.codePoints().anyMatch { isHan(it) } -> Locale.SIMPLIFIED_CHINESE
        s.codePoints().anyMatch { Character.isLetter(it) } -> Locale.US
        else -> Locale.SIMPLIFIED_CHINESE
    }
}

// MARK: - Seams

/** The Mac's voice: a piece of text in, a playable clip out. */
fun interface VoiceSource {
    suspend fun audio(text: String): ByteArray
}

/** Where the sound comes out: MediaPlayer and TextToSpeech on a phone. */
interface VoiceSink {
    /** Takes audio focus for playback; false if it can't be had. */
    fun begin(): Boolean
    /** Plays a clip to its end; false if it couldn't be played at all. */
    suspend fun play(audio: ByteArray): Boolean
    /** The phone's own voice, to the end of the text. */
    suspend fun say(text: String)
    /** Whether the phone has a voice for [locale]: many phones sold in
     *  China ship no text-to-speech engine, or one without Chinese. */
    suspend fun canSay(locale: Locale): Boolean
    /** Cuts off what is playing; a pending play or say returns at once. */
    fun halt()
    /** Done for now: lets the focus go so other audio comes back up. */
    fun end()
}

class MacVoice(private val backend: Backend) : VoiceSource {
    override suspend fun audio(text: String): ByteArray {
        val body = me.yetone.alma.support.JsonValue.wrap(mapOf("text" to text)).encoded()
        // The raw body: the reply is a WAV, not JSON.
        val r = backend.request("POST", "/api/tts/generate", mapOf("content-type" to "application/json"), body)
        val type = r.headers.entries.firstOrNull { it.key.equals("content-type", ignoreCase = true) }?.value
        if (!r.isOK || r.body.isEmpty() || (type != null && !type.startsWith("audio/"))) {
            throw IllegalStateException(r.json?.get("error")?.string ?: "No voice from the Mac (HTTP ${r.status})")
        }
        return r.body
    }
}

// MARK: - The reader

object VoiceOut {
    enum class Phase {
        Idle,
        /** Waiting for the first sound. */
        Loading,
        Speaking,
    }

    /** Settings → Voice: read out her reply to each message sent from this
     *  phone, said or typed. Off unless turned on (never set reads as off);
     *  off, only the speaker reads. */
    const val AUTO_READ_KEY = "voiceOut.autoRead"
    private val autoReadState by lazy { mutableStateOf(Defaults.bool(AUTO_READ_KEY)) }
    var autoRead: Boolean
        get() = autoReadState.value
        set(value) {
            autoReadState.value = value
            Defaults.set(AUTO_READ_KEY, value)
        }

    /** Settings → Voice: read with the phone's own voice first; the Mac's
     *  only when the phone has none for the language. Off (never set): Alma's
     *  voice from the Mac, the phone's when the Mac can't. */
    const val PHONE_FIRST_KEY = "voiceOut.phoneFirst"
    private val phoneFirstState by lazy { mutableStateOf(Defaults.bool(PHONE_FIRST_KEY)) }
    var phoneFirst: Boolean
        get() = phoneFirstState.value
        set(value) {
            phoneFirstState.value = value
            Defaults.set(PHONE_FIRST_KEY, value)
            if (value) forgetMacFailure()
        }

    /** The message being read (the last one of a turn read as one). */
    var activeId by mutableStateOf<String?>(null); private set
    var phase by mutableStateOf(Phase.Idle); private set

    fun phase(of: String): Phase = if (activeId == of) phase else Phase.Idle

    private val sink: VoiceSink by lazy { SystemVoiceSink() }
    private val scope = MainScope()
    /** How long one piece may take on the Mac before the phone reads it. */
    private const val PIECE_TIMEOUT_MS = 12_000L
    /** With no voice on the phone to hand over to, the Mac gets this long:
     *  its first sentence loads the voice model. */
    private const val PIECE_TIMEOUT_ALONE_MS = 60_000L

    /** Why the last reading made no sound, for the reader (null when it did). */
    var failure by mutableStateOf<String?>(null)
    /** Pieces fetched ahead of the one playing. */
    private const val LOOKAHEAD = 2
    /** After the Mac fails, how long to go straight to the phone's voice. */
    private const val MAC_COOLDOWN_MS = 120_000L
    /** A voice turn not answered within this long is not read when it is. */
    const val REPLY_WINDOW_MS = 15 * 60 * 1000L

    private var macQuietUntil = 0L
    private var job: Job? = null
    private var generation = 0
    private class Awaiting(val known: Set<String>, val since: Long)
    private val awaiting = mutableMapOf<String, Awaiting>()

    /** The speaker: reads the message, or stops it if it is the one reading. */
    fun toggle(id: String, text: String, source: VoiceSource?) {
        if (activeId == id) {
            stop()
            return
        }
        speak(id, text, source)
    }

    fun speak(id: String, text: String, source: VoiceSource?): Boolean {
        stop()
        // One voice at a time: reading aloud stops a voice message playing.
        VoicePlayback.stop()
        val pieces = SpeechText.chunks(SpeechText.spoken(text))
        if (pieces.isEmpty() || Dictation.anyActive) return false
        if (!sink.begin()) {
            failure = L10n.tr("Another app is using the audio.")
            return false
        }
        failure = null
        generation += 1
        val mine = generation
        activeId = id
        phase = Phase.Loading
        val mac = if (System.currentTimeMillis() < macQuietUntil) null else source
        job = scope.launch { run(pieces, mac, mine) }
        return true
    }

    fun stop() {
        if (activeId == null && job == null) return
        generation += 1
        job?.cancel()
        job = null
        sink.halt()
        activeId = null
        phase = Phase.Idle
        sink.end()
    }

    private suspend fun run(pieces: List<String>, macSource: VoiceSource?, mine: Int) {
        // The phone's voice for this reply's language, if it has one. Without
        // it, the Mac is the only voice: it is waited for longer and never
        // dropped for silence, and a reply neither can read says why.
        val phone = sink.canSay(SpeechText.language(pieces.joinToString(" ")))
        if (mine != generation) return
        var mac = if (phone && phoneFirst) null else macSource ?: if (!phone) lastSource else null
        val timeout = if (phone) PIECE_TIMEOUT_MS else PIECE_TIMEOUT_ALONE_MS
        val fetches = mutableMapOf<Int, Deferred<ByteArray?>>()
        try {
            for (i in pieces.indices) {
                mac?.let { source ->
                    for (j in i..minOf(i + LOOKAHEAD, pieces.lastIndex)) {
                        if (fetches[j] == null) {
                            val text = pieces[j]
                            fetches[j] = scope.async { fetch(text, source, timeout) }
                        }
                    }
                }
                var played = false
                val fetch = fetches[i]
                if (mac != null && fetch != null) {
                    val audio = fetch.await()
                    if (mine != generation) return
                    if (audio != null) {
                        phase = Phase.Speaking
                        played = sink.play(audio)
                        if (mine != generation) return
                    }
                    if (!played && !phone) {
                        failure = (macError ?: L10n.tr("The computer's voice didn't answer.")) + " " + L10n.tr(NO_PHONE_VOICE)
                        Log.chat.error("voice out: no voice left: $failure")
                        break
                    }
                    if (!played) {
                        // One voice for the whole reply: the phone's from here on.
                        mac = null
                        macQuietUntil = System.currentTimeMillis() + MAC_COOLDOWN_MS
                        fetches.values.forEach { it.cancel() }
                        fetches.clear()
                    }
                }
                if (!played) {
                    if (!phone) {
                        failure = L10n.tr("Not connected to the computer.") + " " + L10n.tr(NO_PHONE_VOICE)
                        break
                    }
                    phase = Phase.Speaking
                    sink.say(pieces[i])
                    if (mine != generation) return
                }
            }
            if (mine != generation) return
            job = null
            activeId = null
            phase = Phase.Idle
            sink.end()
        } finally {
            fetches.values.forEach { it.cancel() }
        }
    }

    const val NO_PHONE_VOICE = "This phone has no text-to-speech voice for this language to read it instead."

    /** The Mac's voice from the last reading, for a reading started without one. */
    private var lastSource: VoiceSource? = null
    /** Why the Mac's voice last failed. */
    private var macError: String? = null

    /** One piece from the Mac, or null when it fails or takes too long. */
    private suspend fun fetch(text: String, source: VoiceSource, timeout: Long): ByteArray? = try {
        lastSource = source
        withTimeoutOrNull(timeout) { source.audio(text) }.also {
            macError = if (it == null) L10n.tr("The computer's voice took too long.") else null
        }
    } catch (e: CancellationException) {
        throw e
    } catch (e: Throwable) {
        Log.chat.info("voice out: Mac voice failed: ${e.message}")
        macError = e.message
        null
    }

    /** Mac failures are forgotten (a voice was just installed, the Mac is back). */
    fun forgetMacFailure() { macQuietUntil = 0L }

    // MARK: Voice in, voice out

    /** The reader just said a message out loud in [thread]: the reply to it
     *  is read when the turn ends. Everything already there is not the reply. */
    fun expectReply(thread: String, messages: List<ChatMessage>) {
        awaiting[thread] = Awaiting(messages.filter { it.role == MessageRole.Assistant }.map { it.id }.toSet(), System.currentTimeMillis())
    }

    /** A typed message: its reply is read only by the speaker. */
    fun forgetReply(thread: String) {
        awaiting.remove(thread)
    }

    fun isAwaitingReply(thread: String): Boolean = awaiting.containsKey(thread)

    /** The turn in [thread] is over (or a message landed while it is idle):
     *  read what she said since the spoken message, if anything. Returns
     *  the id read under, null if nothing started. */
    fun turnEnded(thread: String, messages: List<ChatMessage>, source: VoiceSource?): String? {
        val wait = awaiting[thread] ?: return null
        if (System.currentTimeMillis() - wait.since >= REPLY_WINDOW_MS) {
            awaiting.remove(thread)
            return null
        }
        val replies = replies(messages, wait.known)
        // Not answered yet (the turn hasn't really started): keep waiting.
        val last = replies.lastOrNull() ?: return null
        awaiting.remove(thread)
        if (!autoRead) return null
        val text = replies.joinToString("\n") { it.plainText }
        return if (speak(last.id, text, source)) last.id else null
    }

    /** What she said that wasn't there before: her own words, not a notice
     *  of no output or a repeat the Mac hid. */
    fun replies(messages: List<ChatMessage>, known: Set<String>): List<ChatMessage> = messages.filter { m ->
        m.role == MessageRole.Assistant && m.id !in known && !m.isOptimistic &&
            !m.isSilentReply && !m.isHiddenRepeat && !m.metadata.isCompactionSummary &&
            SpeechText.hasContent(m.plainText)
    }

    /** Leaving the conversation (another page, another thread) ends both
     *  the reading and the wait. */
    fun leave(thread: String) {
        awaiting.remove(thread)
        stop()
    }
}

// MARK: - Android audio

/** Plays the Mac's clips with MediaPlayer and the phone's voice with
 *  TextToSpeech, under one transient, ducking audio focus request. */
private class SystemVoiceSink : VoiceSink {
    private val attributes = AudioAttributes.Builder()
        .setUsage(AudioAttributes.USAGE_ASSISTANT)
        .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
        .build()
    private var focus: AudioFocusRequest? = null
    private var player: MediaPlayer? = null
    private var waiting: CompletableDeferred<Unit>? = null
    private var tts: TextToSpeech? = null
    private var ttsReady: CompletableDeferred<Boolean>? = null
    private val audioManager get() = Platform.context.getSystemService(Context.AUDIO_SERVICE) as? AudioManager

    override fun begin(): Boolean {
        val am = audioManager ?: return false
        val req = focus ?: AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_MAY_DUCK)
            .setAudioAttributes(attributes)
            .setOnAudioFocusChangeListener { change ->
                // A call, or another app taking the audio: stop rather
                // than sit "speaking" over silence.
                if (change == AudioManager.AUDIOFOCUS_LOSS || change == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT) {
                    android.os.Handler(android.os.Looper.getMainLooper()).post { VoiceOut.stop() }
                }
            }
            .build()
        focus = req
        return try {
            am.requestAudioFocus(req) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED
        } catch (e: Throwable) {
            Log.chat.error("voice out: no audio focus: ${e.message}")
            false
        }
    }

    override suspend fun play(audio: ByteArray): Boolean {
        val file = File(Platform.context.cacheDir, "voice-out-${UUID.randomUUID()}.wav")
        val p = try {
            withContext(Dispatchers.IO) {
                file.writeBytes(audio)
                MediaPlayer().apply {
                    setAudioAttributes(attributes)
                    setDataSource(file.absolutePath)
                    prepare()
                }
            }
        } catch (e: CancellationException) {
            file.delete()
            throw e
        } catch (e: Throwable) {
            file.delete()
            return false
        }
        val done = CompletableDeferred<Unit>()
        waiting = done
        player = p
        p.setOnCompletionListener { done.complete(Unit) }
        p.setOnErrorListener { _, _, _ -> done.complete(Unit); true }
        try {
            p.start()
            done.await()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Throwable) {
        } finally {
            if (player === p) player = null
            if (waiting === done) waiting = null
            try { p.release() } catch (_: Throwable) {}
            file.delete()
        }
        return true
    }

    private suspend fun engine(): TextToSpeech? {
        tts?.let { t -> return if (ttsReady?.await() == true) t else null }
        val ready = CompletableDeferred<Boolean>()
        ttsReady = ready
        val t = TextToSpeech(Platform.context) { status -> ready.complete(status == TextToSpeech.SUCCESS) }
        tts = t
        if (!ready.await()) {
            tts = null
            ttsReady = null
            try { t.shutdown() } catch (_: Throwable) {}
            return null
        }
        t.setAudioAttributes(attributes)
        return t
    }

    override suspend fun canSay(locale: Locale): Boolean {
        val t = engine() ?: return false
        return voiceLocale(t, locale) != null
    }

    /** The locale the engine speaks for [locale]: as asked, or just its
     *  language (an engine may know "zh" but not "zh-CN"). */
    private fun voiceLocale(t: TextToSpeech, locale: Locale): Locale? =
        listOf(locale, Locale(locale.language)).firstOrNull { l ->
            try { t.isLanguageAvailable(l) >= TextToSpeech.LANG_AVAILABLE } catch (_: Throwable) { false }
        }

    override suspend fun say(text: String) {
        val t = engine() ?: return
        val id = UUID.randomUUID().toString()
        val done = CompletableDeferred<Unit>()
        waiting = done
        t.setOnUtteranceProgressListener(object : UtteranceProgressListener() {
            override fun onStart(utteranceId: String?) {}
            override fun onDone(utteranceId: String?) { if (utteranceId == id) done.complete(Unit) }
            @Deprecated("Deprecated in Java")
            override fun onError(utteranceId: String?) { if (utteranceId == id) done.complete(Unit) }
            override fun onError(utteranceId: String?, errorCode: Int) { if (utteranceId == id) done.complete(Unit) }
            override fun onStop(utteranceId: String?, interrupted: Boolean) { if (utteranceId == id) done.complete(Unit) }
        })
        val locale = SpeechText.language(text)
        voiceLocale(t, locale)?.let { t.language = it }
        if (t.speak(text, TextToSpeech.QUEUE_FLUSH, null, id) != TextToSpeech.SUCCESS) {
            if (waiting === done) waiting = null
            return
        }
        try {
            done.await()
        } finally {
            if (waiting === done) waiting = null
        }
    }

    override fun halt() {
        player?.let { p -> try { p.stop() } catch (_: Throwable) {} }
        player = null
        try { tts?.stop() } catch (_: Throwable) {}
        // MediaPlayer.stop() calls no listener: end the wait by hand.
        waiting?.complete(Unit)
        waiting = null
    }

    override fun end() {
        val req = focus ?: return
        try { audioManager?.abandonAudioFocusRequest(req) } catch (_: Throwable) {}
    }
}

// MARK: - The speaker

/** Beside her last bubble: read this reply, or stop. */
@Composable
fun SpeakButton(id: String, text: String, modifier: Modifier = Modifier) {
    val app = me.yetone.alma.app.LocalApp.current
    val phase = VoiceOut.phase(id)
    Box(
        modifier
            .size(28.dp)
            .clip(CircleShape)
            .semantics { contentDescription = if (phase == VoiceOut.Phase.Idle) "Read Aloud" else "Stop Reading" }
            .pressable {
                Haptics.selection()
                VoiceOut.toggle(id, text, app?.api?.let { MacVoice(it.backend) })
            },
        contentAlignment = Alignment.Center,
    ) {
        when (phase) {
            VoiceOut.Phase.Idle -> Sym("speaker.wave.2", IosFont.footnote.medium, Theme.Personal.muted)
            VoiceOut.Phase.Loading -> me.yetone.alma.design.Spinner(size = 12.dp, color = Theme.accent)
            VoiceOut.Phase.Speaking -> Sym("stop.fill", IosFont.footnote.medium, Theme.accent)
        }
    }
}
