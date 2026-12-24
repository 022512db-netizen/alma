package me.yetone.alma.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalView
import kotlinx.coroutines.delay
import me.yetone.alma.design.Ambient
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.beatFrame
import me.yetone.alma.markdown.Growth
import me.yetone.alma.markdown.WritingClock
import me.yetone.alma.support.Haptics

/**
 * A streamed reply's words flow out at a steady pace instead of landing in
 * the chunks the network hands them over in: a provider (or a cloud server
 * reached over the relay) often delivers a whole paragraph at once, and the
 * thinking orb then gave way to a block of text dropped in whole (Discord:
 * fan). The pace rises with the backlog and holds until the text has
 * caught up, so a chunk clears in about [catchUp] at an even speed
 * rather than slowing down as it ends. Its letters fade in as they come
 * (markdown/ComingUp.kt).
 */
object TextPace {
    /** Characters a second at least, so a trickle still reads as writing. */
    const val MIN_CPS = 45.0
    /** A short backlog is cleared within about this long; a long one takes
     *  longer, or its lines come several at a time and read as dropped in. */
    const val CATCH_UP_S = 0.6
    /** And never longer than this. */
    const val CATCH_UP_MAX_S = 2.4
    /** The pace gets up to speed over about this long. */
    private const val EASE_S = 0.12
    /** The tap a reply's first words land with. Not [Haptics.Impact.Soft]:
     *  that is the faintest one there is, and nobody felt it. */
    val LANDED = Haptics.Impact.Medium

    /** How long a backlog of [n] characters takes to write out. */
    fun catchUp(n: Int): Double = minOf(CATCH_UP_MAX_S, CATCH_UP_S + n / 900.0)

    /** 30 steps a second ([Ambient.Fade]): each step lays the markdown out again. */
    const val STEP_MS = 33L

    /** One reveal's speed: it only rises while there is a backlog. */
    class Pacer {
        var cps = MIN_CPS
            private set
        private var at = MIN_CPS
        /** What the last step was short of a whole character. */
        private var rest = 0.0

        fun next(shown: Int, target: Int, dtS: Double): Int {
            if (shown >= target) { cps = MIN_CPS; at = MIN_CPS; rest = 0.0; return target }
            cps = maxOf(cps, (target - shown) / catchUp(target - shown))
            at += (cps - at) * (1 - kotlin.math.exp(-dtS / EASE_S))
            val due = at * dtS + rest
            val n = maxOf(1, due.toInt())
            rest = maxOf(0.0, due - n)
            return minOf(target, shown + n)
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

    /**
     * Lists that follow their end ([PinOnStep]). The words go on being
     * written out after the last of them arrived, so such a list follows
     * the writing as well as the stream: with the stream alone the last
     * lines of a reply that came at once ended under the composer.
     */
    private val followers = ArrayList<() -> Unit>()

    /** Main thread only, as [stepped] is. */
    fun follow(onStep: () -> Unit): () -> Unit {
        followers += onStep
        return { followers -= onStep }
    }

    /**
     * A reveal on screen wrote its next words: called in the frame that
     * draws them, before the page is laid out.
     */
    fun stepped() { for (i in followers.indices) followers.getOrNull(i)?.invoke() }

    // Replies whose first words have been felt: one soft tap a reply, not
    // one per paragraph between its tool calls.
    private val felt = object : LinkedHashMap<String, Boolean>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Boolean>?) = size > 64
    }

    @Synchronized fun feel(reply: String): Boolean = felt.put(reply, true) == null

    // Bubbles that have come in, so one the list rebuilds (scrolled away and
    // back) doesn't pop in and tap again.
    private val landed = object : LinkedHashMap<String, Boolean>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Boolean>?) = size > 64
    }

    /** Whether the bubble [key] comes in now: true the first time only. */
    @Synchronized fun land(key: String): Boolean = landed.put(key, true) == null

    // Replies seen while they were being written. Over the relay or from a
    // cloud server the words and their "done" often come in one batch, or
    // the whole reply lands with the turn's end: a part that first shows up
    // already finished in such a reply is still written out, not dropped in
    // whole after the thinking orb went away (Discord: fan).
    private val watched = object : LinkedHashMap<String, Boolean>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Boolean>?) = size > 64
    }

    @Synchronized fun watch(reply: String) { watched[reply] = true }
    @Synchronized fun watched(reply: String): Boolean = watched[reply] == true

    // Chats showing "Thinking…" with no row of the reply yet, and since when:
    // a reply that then arrives is one the user waited for.
    private val awaiting = HashMap<String, Long>()

    /** How long after the orb went away an arriving reply still counts as awaited. */
    const val AWAIT_GRACE_MS = 5_000L

    /** [thread] shows "Thinking…" with no reply row yet. */
    @Synchronized fun await(thread: String) { awaiting[thread] = Long.MAX_VALUE }

    /** [thread] stopped showing it; a reply arriving within the grace still counts. */
    @Synchronized fun stopAwaiting(thread: String, now: Long = System.currentTimeMillis()) {
        if (awaiting.containsKey(thread)) awaiting[thread] = now
    }

    /** Whether [thread] was waiting on a reply just now; the wait ends here. */
    @Synchronized fun awaited(thread: String, now: Long = System.currentTimeMillis()): Boolean {
        val at = awaiting.remove(thread) ?: return false
        return at == Long.MAX_VALUE || now - at <= AWAIT_GRACE_MS
    }
}

/**
 * [text] as far as it has been written out. A part first seen live, or
 * first seen in a reply that was watched being written ([watchedIn]),
 * starts from nothing; one first seen finished, or with reduced motion, is
 * whole. The first words of [reply] land with a soft tap (Discord: fan).
 * [onStep] is told of every step, and whether more is waiting. [clock]
 * goes with the steps, and on until the last letters are up.
 */
@Composable
fun rememberPacedText(key: String, text: String, live: Boolean, reply: String? = null, watchedIn: String? = null, clock: WritingClock? = null, onStep: ((more: Boolean) -> Unit)? = null): String {
    val reduce = LocalReduceMotion.current
    val view = LocalView.current
    var shown by remember(key) {
        val fresh = live || (watchedIn != null && TextPace.watched(watchedIn))
        mutableIntStateOf(if (reduce) Int.MAX_VALUE else TextPace.reached(key) ?: if (fresh) 0 else Int.MAX_VALUE)
    }
    val latest by rememberUpdatedState(text)
    val step by rememberUpdatedState(onStep)
    val behind = shown < text.length
    // Counted up when the words have caught up. More can come in between the
    // step that wrote the last of them and the next frame: the page then
    // never saw it caught up, [behind] stayed true, and with that alone the
    // reply stood still from there on, past its end too.
    var caughtUp by remember(key) { mutableIntStateOf(0) }
    LaunchedEffect(key, behind, caughtUp) {
        if (!behind) {
            // The last letters go on coming up after the last step.
            val end = (clock?.peek ?: 0L).takeIf { it > 0L } ?: return@LaunchedEffect
            while (clock != null && clock.peek < end + Growth.FADE_MS) {
                beatFrame(Ambient.Fade) { t -> clock.now = t / 1_000_000 }
                delay(Ambient.Fade.restMs)
            }
            return@LaunchedEffect
        }
        val pacer = TextPace.Pacer()
        var last = 0L
        if (shown == 0 && reply != null && TextPace.feel(reply)) Haptics.impact(TextPace.LANDED)
        while (shown < latest.length) {
            // On the frames the orb and the capsule beside it are drawn on:
            // on a clock of its own most steps were one more frame of the
            // whole page between two of theirs (postmortem 436).
            beatFrame(Ambient.Fade) { t ->
                // Compose measures a change that leaves the page's own size
                // alone while it draws, and layers changed there ask for one
                // more frame: every step was drawn twice. Asked for a layout,
                // it is measured before the drawing starts.
                view.requestLayout()
                clock?.now = t / 1_000_000
                shown = pacer.next(shown, latest.length, if (last == 0L) TextPace.STEP_MS / 1e3 else (t - last) / 1e9)
                last = t
                TextPace.reach(key, shown)
                step?.invoke(shown < latest.length)
                TextPace.stepped()
                if (shown >= latest.length) caughtUp += 1
            }
            delay(Ambient.Fade.restMs)
        }
    }
    return if (shown >= text.length) text else text.substring(0, TextPace.safeCut(text, shown))
}
