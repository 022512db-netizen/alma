package me.yetone.alma.chat

// Live translation of agent output, under each finished block of Alma Chat
// and herdr replies (iOS: Chat/LiveTranslate.swift). The block cutting is a
// port of src/lib/liveTranslateChunks.ts and must cut the same text into the
// same blocks: the Mac caches translations by block text, so a block the
// desktop already paid for is free here. LiveTranslateTest runs the shared
// golden file against it.

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import me.yetone.alma.networking.Backend
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.Log

data class LiveBlock(
    /** The block's markdown, trimmed: what is sent and the cache key. */
    val text: String,
    /** First and last line (0-based, inclusive). */
    val start: Int,
    val end: Int,
    /** Finished: something follows it, or the reply is. */
    val done: Boolean,
    /** Reads as Latin-script prose. */
    val translate: Boolean,
)

object LiveChunks {
    private val fence = Regex("^ {0,3}(`{3,}|~{3,})")
    private val heading = Regex("^ {0,3}#{1,6}(\\s|$)")
    private val item = Regex("^\\s*([-*+]|\\d{1,9}[.)])\\s+\\S")
    private val quote = Regex("^ {0,3}>")
    private val table = Regex("^\\s*\\|")
    private val rule = Regex("^ {0,3}([-*_])(\\s*\\1){2,}\\s*$")
    private val html = Regex("^\\s*</?[A-Za-z][^>]*>\\s*$")
    private val error = Regex(
        "^\\s*(?:(?:error|fatal|panic|warning|exception)(?:\\[[^\\]]*\\])?:|Traceback \\(most recent call last\\)|[A-Za-z_.]*(?:Error|Exception):|at\\s+\\S+\\s+\\(.*:\\d+(?::\\d+)?\\)\\s*$)",
        RegexOption.IGNORE_CASE,
    )
    private val strips = listOf(
        Regex("`+[^`]*`+") to " ",
        Regex("\\]\\([^)]*\\)") to "]",
        Regex("https?://\\S+") to " ",
        Regex("(?:^|\\s)(?:~|\\.{1,2})?/[^\\s]*") to " ",
        Regex("[A-Za-z0-9_.-]+\\.[A-Za-z]{1,5}(?::\\d+)?\\b") to " ",
    )

    private enum class Kind { Para, Heading, Item, Quote, Skip }

    private fun kind(line: String): Kind = when {
        heading.containsMatchIn(line) -> Kind.Heading
        rule.containsMatchIn(line) || table.containsMatchIn(line) || html.containsMatchIn(line) -> Kind.Skip
        item.containsMatchIn(line) -> Kind.Item
        quote.containsMatchIn(line) -> Kind.Quote
        else -> Kind.Para
    }

    fun worthTranslating(text: String): Boolean {
        if (text.split("\n").all { error.containsMatchIn(it) }) return false
        var prose = text
        for ((re, with) in strips) prose = re.replace(prose, Regex.escapeReplacement(with))
        var latin = 0
        var cjk = 0
        prose.codePoints().forEach { c ->
            if (c in 65..90 || c in 97..122) latin++
            else if (c in 0x3040..0x30ff || c in 0x3400..0x9fff || c in 0xac00..0xd7af || c in 0xf900..0xfaff) cjk++
        }
        return latin >= 3 && latin > cjk
    }

    fun blocks(source: String, streaming: Boolean): List<LiveBlock> {
        val lines = source.split("\n")
        val out = ArrayList<LiveBlock>()
        var cur: Triple<Kind, Int, Int>? = null
        var fenceCh = ' '
        var fenceLen = 0
        var inFence = false
        fun close(followed: Boolean) {
            val c = cur ?: return
            val text = lines.subList(c.second, c.third + 1).joinToString("\n").trim()
            if (text.isNotEmpty() && c.first != Kind.Skip) out += LiveBlock(text, c.second, c.third, followed, worthTranslating(text))
            cur = null
        }
        for ((i, line) in lines.withIndex()) {
            val m = fence.find(line)?.groupValues?.get(1)
            if (inFence) {
                if (m != null && m[0] == fenceCh && m.length >= fenceLen && line.trim() == m) inFence = false
                continue
            }
            if (m != null) {
                close(true)
                fenceCh = m[0]; fenceLen = m.length; inFence = true
                continue
            }
            if (line.isBlank()) { close(true); continue }
            val k = kind(line)
            val c = cur
            if (c != null) {
                val joins = when (k) {
                    Kind.Para -> c.first != Kind.Heading && c.first != Kind.Skip
                    Kind.Quote -> c.first == Kind.Quote
                    Kind.Skip -> c.first == Kind.Skip
                    else -> false
                }
                if (joins) { cur = Triple(c.first, c.second, i); continue }
                close(true)
            }
            cur = Triple(k, i, i)
        }
        cur?.let { c -> close(!streaming || (c.third < lines.size - 1 && c.first == Kind.Heading)) }
        return out
    }
}

enum class LiveMode(val label: String) {
    Original("Original"), Translation("Translation"), Bilingual("Bilingual");

    companion object {
        fun of(raw: String?) = entries.firstOrNull { it.name.lowercase() == raw } ?: Original
    }
}

/**
 * Queues the blocks on screen, sends them to the computer in small batches
 * (two at a time), and keeps what comes back for the session. Blocks gone
 * from the screen leave the queue, and a batch nobody waits for any more is
 * cancelled. Failures leave the original showing, silently.
 */
object LiveTranslator {
    const val MODE_KEY = "liveTranslation.mode"
    private const val MAX_BATCH = 12
    private const val MAX_CHARS = 4000
    private const val MAX_IN_FLIGHT = 2
    private const val RETRY_MS = 120_000L

    var mode by mutableStateOf(LiveMode.of(runCatching { Defaults.string(MODE_KEY) }.getOrNull()))
        private set

    /** Translations got this session, by block text. */
    val got = mutableStateMapOf<String, String>()

    private val scope = MainScope()
    private var backend: Backend? = null
    private val interest = HashMap<String, Int>()
    private val queue = ArrayList<String>()
    private val pending = HashSet<String>()
    private val failedAt = HashMap<String, Long>()
    private val batches = HashMap<Int, Pair<List<String>, Job>>()
    private var nextBatch = 0
    private var flushJob: Job? = null
    private var unsupported = false

    fun choose(m: LiveMode) {
        if (m == mode) return
        mode = m
        Defaults.set(MODE_KEY, m.name.lowercase())
        if (m == LiveMode.Original) dropAll()
        Log.translate.info("mode → ${m.name.lowercase()}")
    }

    fun attach(b: Backend?) {
        dropAll()
        backend = b
        unsupported = false
    }

    /** The view showing [texts] is on screen. */
    fun want(texts: List<String>) {
        if (mode == LiveMode.Original || backend == null || unsupported || texts.isEmpty()) return
        var hits = 0
        for (t in texts) {
            interest[t] = (interest[t] ?: 0) + 1
            if (got.containsKey(t)) { hits++; continue }
            if (t in pending || t in queue) continue
            val failed = failedAt[t]
            if (failed != null && System.currentTimeMillis() - failed < RETRY_MS) continue
            queue += t
        }
        if (hits > 0) Log.translate.debug("$hits block(s) from this session's cache, no request")
        scheduleFlush()
    }

    /** The view showing [texts] is gone. */
    fun release(texts: List<String>) {
        for (t in texts) {
            val n = (interest[t] ?: 0) - 1
            if (n > 0) interest[t] = n else interest.remove(t)
        }
        queue.removeAll { (interest[it] ?: 0) == 0 }
        for ((id, b) in batches.toList()) {
            if (b.first.none { (interest[it] ?: 0) > 0 }) {
                b.second.cancel()
                batches.remove(id)
                b.first.forEach { pending.remove(it) }
                Log.translate.info("cancelled a batch of ${b.first.size} block(s) no longer on screen")
            }
        }
    }

    private fun dropAll() {
        flushJob?.cancel(); flushJob = null
        batches.values.forEach { it.second.cancel() }
        batches.clear(); queue.clear(); pending.clear()
    }

    private fun scheduleFlush() {
        if (flushJob != null || queue.isEmpty()) return
        flushJob = scope.launch {
            delay(250)
            flushJob = null
            flush()
        }
    }

    private fun flush() {
        while (batches.size < MAX_IN_FLIGHT && queue.isNotEmpty()) {
            val batch = ArrayList<String>()
            var chars = 0
            while (queue.isNotEmpty() && batch.size < MAX_BATCH && (batch.isEmpty() || chars + queue[0].length <= MAX_CHARS)) {
                val t = queue.removeAt(0)
                chars += t.length
                batch += t
            }
            send(batch)
        }
    }

    private fun send(texts: List<String>) {
        val b = backend ?: return
        pending += texts
        val id = nextBatch++
        val started = System.currentTimeMillis()
        val job = scope.launch {
            val body = JsonValue.Obj(mapOf("segments" to JsonValue.Arr(texts.map { JsonValue.Str(it) })))
            val r = withTimeoutOrNull(30_000) { runCatching { b.post("/api/translate/live", body) }.getOrNull() }
            if (batches.remove(id) == null) return@launch
            texts.forEach { pending.remove(it) }
            if (backend !== b) return@launch
            if (r?.status == 404) {
                unsupported = true
                Log.translate.info("this computer's Alma has no live translation; showing originals")
                return@launch
            }
            val json = r?.takeIf { it.isOK }?.json
            val list = json?.get("translations")?.array
            var ok = 0
            var failed = 0
            for ((i, t) in texts.withIndex()) {
                val tr = list?.getOrNull(i)?.string
                if (!tr.isNullOrEmpty()) { got[t] = tr; ok++ } else { failedAt[t] = System.currentTimeMillis(); failed++ }
            }
            val hits = json?.get("hits")?.int ?: 0
            Log.translate.info("${texts.size} block(s): $hits from the server's cache, ${ok - hits} translated, $failed failed, ${System.currentTimeMillis() - started}ms")
            flush()
        }
        batches[id] = texts to job
    }
}

/** Set by the chat views whose assistant text may be translated. */
val LocalLiveTranslatable = compositionLocalOf { false }

/**
 * A prose block of an assistant reply ([text]), with its translation under it
 * or in its place. Outside a chat, or with translation off, it is [original]
 * alone. [render] draws markdown (muted: the quieter look under the original).
 */
@Composable
fun LiveProse(text: String, live: Boolean, render: @Composable (String, Boolean) -> Unit, original: @Composable () -> Unit) {
    val mode = LiveTranslator.mode
    if (!LocalLiveTranslatable.current || mode == LiveMode.Original) { original(); return }
    // The text as it last stood still for LiveCompose.SETTLE_MS; null until
    // first seen (a reply seen first is settled). A herdr reply grows without
    // `live`, so one still changing holds its last block back: it may be half
    // a sentence.
    var settled by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(text) {
        if (settled == null) settled = text
        else { delay(LiveCompose.SETTLE_MS); settled = text }
    }
    val writing = settled != null && settled != text
    val blocks = remember(text, live, writing) { LiveChunks.blocks(text, live || writing) }
    val wanted = remember(blocks) { blocks.filter { it.done && it.translate }.map { it.text } }
    DisposableEffect(wanted) {
        LiveTranslator.want(wanted)
        onDispose { LiveTranslator.release(wanted) }
    }
    val got = wanted.mapNotNull { t -> LiveTranslator.got[t]?.let { t to it } }.toMap()
    if (mode == LiveMode.Translation && got.isNotEmpty()) {
        render(LiveCompose.replacing(text, blocks, got), false)
        return
    }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        original()
        if (mode == LiveMode.Bilingual && got.isNotEmpty()) {
            Row(Modifier.height(IntrinsicSize.Min)) {
                Box(Modifier.width(2.dp).fillMaxHeight().background(me.yetone.alma.design.Sys.secondaryLabel.copy(alpha = 0.25f), RoundedCornerShape(1.dp)))
                Box(Modifier.padding(start = 10.dp)) { render(LiveCompose.joined(blocks, got), true) }
            }
        }
    }
}

/** Puts translations into a reply's prose. */
object LiveCompose {
    /** How long a reply's text stands still before its last block counts as done. */
    const val SETTLE_MS = 1200L

    /** The text with each translated block put where it stood. */
    fun replacing(text: String, blocks: List<LiveBlock>, got: Map<String, String>): String {
        val lines = text.split("\n").toMutableList()
        for (b in blocks.asReversed()) {
            val t = got[b.text] ?: continue
            if (b.end >= lines.size) continue
            for (i in b.end downTo b.start) lines.removeAt(i)
            lines.add(b.start, t)
        }
        return lines.joinToString("\n")
    }

    /** The translations alone, in order (list items stay one list). */
    fun joined(blocks: List<LiveBlock>, got: Map<String, String>): String {
        val out = StringBuilder()
        var prevItem = false
        for (b in blocks) {
            val t = got[b.text] ?: continue
            val item = b.text.firstOrNull()?.let { it in "-*+0123456789" } ?: false
            if (out.isNotEmpty()) out.append(if (item && prevItem) "\n" else "\n\n")
            out.append(t)
            prevItem = item
        }
        return out.toString()
    }
}
