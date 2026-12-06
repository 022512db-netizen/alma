package me.yetone.alma

import me.yetone.alma.agents.AgentChatGroup
import me.yetone.alma.agents.HerdrChatItem
import me.yetone.alma.agents.HerdrQuote
import me.yetone.alma.markdown.Highlighter
import me.yetone.alma.markdown.MarkdownSplitter
import me.yetone.alma.relay.Base64URL
import me.yetone.alma.relay.InnerFrame
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import kotlin.math.roundToLong

/**
 * PR-0 Reproducible Performance Baseline — Android Native (Kotlin JVM)
 *
 * ZERO behavior change. Executes real production Kotlin classes (`Highlighter`,
 * `MarkdownSplitter`, `HerdrQuote`, `AgentChatGroup`, `Base64URL`/`JsonValue`)
 * to establish exact wall-clock and allocation baselines before optimization.
 *
 * Run:
 *   cd android-native && ALMA_PERF_BASELINE=1 ANDROID_HOME=$HOME/Library/Android/sdk \
 *     ./gradlew :app:testDebugUnitTest --tests me.yetone.alma.PerfBaselineTest --info
 */
class PerfBaselineTest {

    private data class Result(
        val id: String,
        val name: String,
        val iters: Int,
        val p50Ms: Double,
        val p95Ms: Double,
        val meanMs: Double,
        val maxMs: Double,
        val note: String = "",
    )

    private fun measure(id: String, name: String, warmup: Int, iters: Int, note: String = "", block: (Int) -> Unit): Result {
        for (i in 0 until warmup) block(-1 - i)
        val samples = DoubleArray(iters)
        for (i in 0 until iters) {
            val t0 = System.nanoTime()
            block(i)
            samples[i] = (System.nanoTime() - t0) / 1_000_000.0
        }
        val sorted = samples.sortedArray()
        fun pct(p: Double) = sorted[((sorted.size - 1) * p).toInt().coerceIn(0, sorted.lastIndex)]
        val mean = sorted.sum() / sorted.size
        fun r3(v: Double) = (v * 1000.0).roundToLong() / 1000.0
        return Result(id, name, iters, r3(pct(0.5)), r3(pct(0.95)), r3(mean), r3(sorted.last()), note)
    }

    private fun makeTypeScriptCode(targetBytes: Int): String {
        val unit = """
            export async function reconcileThreadSnapshot(prev: ThreadState | null, snapshot: ThreadSnapshot, requestedAt: number): Promise<ReconcileResult> {
                const liveMap = new Map<string, MessageRecord>();
                for (const message of prev?.messages ?? []) {
                    if (message.id && !tombstones.has(message.id)) {
                        liveMap.set(message.id, { ...message, status: "settled", version: message.version + 1 });
                    }
                }
                const merged = snapshot.messages.filter((item) => item.createdAt >= requestedAt || liveMap.has(item.id));
                return { threadId: snapshot.id, count: merged.length, latencyMs: performance.now() - requestedAt };
            }
        """.trimIndent() + "\n"
        val sb = StringBuilder(targetBytes + unit.length)
        while (sb.length < targetBytes) sb.append(unit)
        return sb.toString()
    }

    @Test
    fun runAndroidBaseline() {
        assumeTrue("Set ALMA_PERF_BASELINE=1 to run baseline", System.getenv("ALMA_PERF_BASELINE") == "1")
        val results = mutableListOf<Result>()

        // A1a/A1b/A1c: Highlighter.attributed cold (cache miss per block — mirrors scrolling new code blocks)
        val ts5k = makeTypeScriptCode(5_000)
        val ts15k = makeTypeScriptCode(15_000)
        val ts19k = makeTypeScriptCode(19_500) // right under 20,000 highlight cap

        results += measure("A1a", "Highlighter.attributed(TypeScript 5 KB, cold)", warmup = 2, iters = 15, note = "O(N^2) code.drop().trimStart() on Main thread") { i ->
            val s = Highlighter.attributed("$ts5k// v$i", "typescript", dark = true)
            assertTrue(s.length > 4000)
        }
        results += measure("A1b", "Highlighter.attributed(TypeScript 15 KB, cold)", warmup = 1, iters = 8, note = "O(N^2) code.drop().trimStart() on Main thread") { i ->
            val s = Highlighter.attributed("$ts15k// v$i", "typescript", dark = true)
            assertTrue(s.length > 14000)
        }
        results += measure("A1c", "Highlighter.attributed(TypeScript 19.5 KB, cold)", warmup = 1, iters = 6, note = "Worst case under 20k limit — main thread composition") { i ->
            val s = Highlighter.attributed("$ts19k// v$i", "typescript", dark = true)
            assertTrue(s.length > 18000)
        }

        // A2: HerdrQuote.cites on 400-item transcript with 20 quoted user replies (O(N^2 * L))
        val items = ArrayList<HerdrChatItem>(400)
        val bodyPara = "The **reconciliation** pipeline validates every `activePath` transition against the ledger before committing to SQLite. ".repeat(12)
        for (i in 0 until 400) {
            if (i % 20 == 19) {
                // Quote a phrase from an early assistant message so reverse scan walks far back
                val quote = "unique marker phrase from assistant turn 10 about reconciliation latency"
                items += HerdrChatItem(
                    id = "u-$i",
                    kind = HerdrChatItem.Kind.User,
                    text = HerdrQuote.compose(quote, "Can we optimize this path further?"),
                    images = emptyList(),
                    tool = null,
                    queued = false,
                )
            } else {
                val extra = if (i == 10) " unique marker phrase from assistant turn 10 about reconciliation latency." else " turn=$i."
                items += HerdrChatItem(
                    id = "a-$i",
                    kind = HerdrChatItem.Kind.Assistant,
                    text = bodyPara + extra,
                    images = emptyList(),
                    tool = null,
                    queued = false,
                )
            }
        }
        results += measure("A2a", "HerdrQuote.cites(400 items, 20 quotes)", warmup = 1, iters = 10, note = "O(N^2 * L) on Main thread whenever items change") {
            val cites = HerdrQuote.cites(items, "pane-1")
            assertTrue(cites.size == 20)
        }
        results += measure("A2b", "AgentChatGroup.grouping(400 items)", warmup = 2, iters = 30) {
            val g = AgentChatGroup.grouping(items)
            assertTrue(g.isNotEmpty())
        }

        // A3: Streaming MarkdownSplitter.split vs splitStreaming on growing 20 KB markdown reply
        val md20k = ("## Section Heading\n\nHere is **加粗中文测试。**继续说明与 `inline_code`。\n\n```kotlin\nfun f(x: Int) = x * 2\n```\n\n").repeat(180)
        results += measure("A3a", "MarkdownSplitter.split(20 KB full re-split, per delta)", warmup = 5, iters = 50) { i ->
            val blocks = MarkdownSplitter.split(md20k + "tok$i")
            assertTrue(blocks.isNotEmpty())
        }
        var streamBuf = md20k
        results += measure("A3b", "MarkdownSplitter.splitStreaming(20 KB incremental, per delta)", warmup = 5, iters = 50) { i ->
            streamBuf += " tok$i"
            val blocks = MarkdownSplitter.splitStreaming(streamBuf)
            assertTrue(blocks.isNotEmpty())
        }

        // A4: RelayTunnel JSON+Base64URL vs Binary InnerFrame encode+decode (256 KB chunk)
        val payload256k = ByteArray(256 * 1024) { (it * 31).toByte() }
        var jsonWireBytes = 0
        var binWireBytes = 0
        results += measure("A4a", "RelayTunnel JSON+Base64URL encode+decode (256 KB)", warmup = 3, iters = 25) {
            val frameText = JsonValue.of("t" to "hchunk", "id" to "req-1", "b" to Base64URL.encode(payload256k)).text
            jsonWireBytes = frameText.toByteArray().size
            val parsed = JsonValue.parse(frameText)!!
            val decoded = Base64URL.decode(parsed["b"]!!.string!!)!!
            assertTrue(decoded.size == payload256k.size)
        }
        results += measure("A4b", "RelayTunnel Binary InnerFrame encode+decode (256 KB)", warmup = 3, iters = 25) {
            val frameBytes = InnerFrame.encode(listOf("t" to "hchunk", "id" to "req-1"), binary = true, bytes = payload256k)
            binWireBytes = frameBytes.size
            val decoded = InnerFrame.decode(frameBytes)!!
            assertTrue(decoded.bytes!!.size == payload256k.size)
        }

        println("\n=== ANDROID BASELINE RESULTS (jsonWire=$jsonWireBytes vs binWire=$binWireBytes vs 262144 raw) ===")
        for (r in results) {
            println("${r.id} | ${r.name} | p50=${r.p50Ms}ms p95=${r.p95Ms}ms mean=${r.meanMs}ms max=${r.maxMs}ms | ${r.note}")
        }
    }
}
