package me.yetone.alma.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import kotlinx.coroutines.delay
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.support.Haptics

/**
 * A streamed reply's words flow out at a steady pace instead of landing in
 * the chunks the network hands them over in: a provider (or a cloud server
 * reached over the relay) often delivers a whole paragraph at once, and the
 * thinking orb then gave way to a block of text dropped in whole (Discord:
 * fan). The pace rises with the backlog and holds until the text has
 * caught up, so a chunk clears in about [CATCH_UP_S] at an even speed
 * rather than slowing down as it ends.
 */
object TextPace {
    /** Characters a second at least, so a trickle still reads as writing. */
    const val MIN_CPS = 45.0
    /** A backlog is cleared within about this long. */
    const val CATCH_UP_S = 0.6
    /** At most ~30 steps a second: each step lays the markdown out again. */
    const val STEP_MS = 33L

    /** One reveal's speed: it only rises while there is a backlog. */
    class Pacer {
        var cps = MIN_CPS
            private set

        fun next(shown: Int, target: Int, dtS: Double): Int {
            if (shown >= target) { cps = MIN_CPS; return target }
            cps = maxOf(cps, (target - shown) / CATCH_UP_S)
            return minOf(target, shown + maxOf(1, (cps * dtS).toInt()))
        }
    }

    /** [n] moved off the middle of a surrogate pair. */
    fun safeCut(s: String, n: Int): Int {
        var k = n.coerceIn(0, s.length)
        if (k in 1 until s.length && Character.isLowSurrogate(s[k]) && Character.isHighSurrogate(s[k - 1])) k--
        return k
    }

    // How far each part had got, so a row the list rebuilds mid-stream
    // (scrolled away and back) carries on instead of writing it out again.
    private val reached = object : LinkedHashMap<String, Int>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Int>?) = size > 64
    }

    @Synchronized fun reached(key: String): Int? = reached[key]
    @Synchronized fun reach(key: String, n: Int) { reached[key] = n }

    // Replies whose first words have been felt: one soft tap a reply, not
    // one per paragraph between its tool calls.
    private val felt = object : LinkedHashMap<String, Boolean>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Boolean>?) = size > 64
    }

    @Synchronized fun feel(reply: String): Boolean = felt.put(reply, true) == null
}

/**
 * [text] as far as it has been written out. A part first seen live starts
 * from nothing; one first seen finished, or with reduced motion, is whole.
 * The first words of [reply] land with a soft tap (Discord: fan).
 */
@Composable
fun rememberPacedText(key: String, text: String, live: Boolean, reply: String? = null): String {
    val reduce = LocalReduceMotion.current
    var shown by remember(key) {
        mutableIntStateOf(if (reduce) Int.MAX_VALUE else TextPace.reached(key) ?: if (live) 0 else Int.MAX_VALUE)
    }
    val latest by rememberUpdatedState(text)
    val behind = shown < text.length
    LaunchedEffect(key, behind) {
        if (!behind) return@LaunchedEffect
        val pacer = TextPace.Pacer()
        var last = System.nanoTime()
        if (shown == 0 && reply != null && TextPace.feel(reply)) Haptics.impact(Haptics.Impact.Soft)
        while (shown < latest.length) {
            delay(TextPace.STEP_MS)
            val now = System.nanoTime()
            shown = pacer.next(shown, latest.length, (now - last) / 1e9)
            last = now
            TextPace.reach(key, shown)
        }
    }
    return if (shown >= text.length) text else text.substring(0, TextPace.safeCut(text, shown))
}
