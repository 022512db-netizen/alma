// The Remote Browser's page moves under the finger on the phone itself.
//
// A scroll goes to the computer's Chrome and comes back as a frame a round
// trip later (the relay, Chrome, the JPEG); a page that only moved when that
// frame came felt stuck to the finger by a rubber band. So the phone shifts
// the frame it has by the scrolls the computer has not shown yet, and the
// frames catch up behind: each says the last numbered scroll it shows and
// where the page was scrolled to (electron/chrome-live-scroll.ts).
//
// Where a frame disagrees with what was shown (a scroll the page could not
// take, a page that moved on its own), the difference eases away instead of
// jumping. At the page's ends the shift stretches like a rubber band while
// the finger pulls, and settles back once it stops. (iOS: BrowserPageScroll.swift.)

package me.yetone.alma.artifacts

import android.os.Handler
import android.os.Looper
import android.view.Choreographer
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.setValue
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min

class BrowserPageScroll(
    /** Runs `block` after `ms` on the main thread. */
    private val schedule: (ms: Long, block: () -> Unit) -> Unit = { ms, block -> mainHandler.postDelayed(block, ms) },
    /** Calls back on the next display frame with its time (ns). */
    private val nextFrame: ((Long) -> Unit) -> Unit = { cb -> Choreographer.getInstance().postFrameCallback { cb(it) } },
) {
    /** The computer numbers its frames' scrolls (an older one does not, and
     *  then nothing moves until its frame comes, as before). */
    var tagged = false
        private set
    private var nextId = 0
    private val pending = ArrayList<Pair<Int, Float>>()
    private var applied = 0
    /** The document's scroll offset in the frame on screen (DIP), when known. */
    private var frameY: Float? = null
    /** How far the document scrolls (DIP), when known. */
    private var maxY: Float? = null
    /** The frame's height (DIP): how far a rubber band stretches. */
    var viewHeight = 0f
    /** A frame that disagreed with what was shown, easing away (DIP). */
    private var correction = 0f
    /** The finger (or its flick) is moving the page: the ends stretch. */
    private var active = false
    private var settleToken = 0
    private var ticking = false
    private var lastTick = 0L

    /** How far up the frame on screen is moved (DIP of the frame; negative
     *  moves it down). Compose state: a draw that reads it redraws as it changes. */
    var offset by mutableFloatStateOf(0f)
        private set

    // MARK: - From the phone

    /** A scroll the phone is about to send: its number for the computer. */
    fun send(dy: Float): Int {
        nextId += 1
        if (tagged) pending.add(nextId to dy)
        active = true
        val token = ++settleToken
        schedule(80) { if (token == settleToken) settle() }
        publish()
        return nextId
    }

    // MARK: - From the computer

    /** A frame is on screen now; `scrolled` and `sy` came with it. */
    fun frameShown(scrolled: Int?, sy: Float?) {
        if (scrolled == null) {
            // An older computer: its frames are the page as it is.
            tagged = false
            frameY = null
            correction = 0f
            publish()
            return
        }
        val before = visibleTop
        tagged = true
        val fy = frameY
        val moved = sy != null && fy != null && abs(sy - fy) > 0.01f
        take(scrolled)
        if (sy != null) {
            frameY = sy
            maxY?.let { if (sy > it) maxY = sy }
        }
        // The document moved: keep what is on screen where it was, and ease
        // whatever the frame disagrees with. (An inner scroller's frame shows
        // its own move; shifting it back would show that move twice.)
        if (moved && before != null) ease(before)
        publish()
    }

    /** Scrolls the computer took without a new frame (the page's end). */
    fun scrolled(id: Int) {
        if (!tagged) return
        val before = visibleTop
        take(id)
        if (before != null) ease(before)
        publish()
    }

    fun extent(m: Float) {
        val before = visibleTop
        maxY = max(m, frameY ?: 0f)
        if (before != null) ease(before)
        publish()
    }

    /** Another tab, a new connection: nothing carries over. */
    fun reset() {
        pending.clear()
        frameY = null
        maxY = null
        correction = 0f
        tagged = false
        ticking = false
        publish()
    }

    // MARK: - Shown

    private fun publish() {
        val o = if (tagged) shift + correction else 0f
        if (o != offset) offset = o
    }

    /** The shift the unshown scrolls make, held to the page's ends. */
    private val shift: Float
        get() {
            var residual = 0f
            for (p in pending) residual += p.second
            val y = frameY ?: return residual
            val m = maxY ?: return residual
            val top = y + residual
            val held = when {
                top < 0 -> if (active) -rubber(-top) else 0f
                top > m -> if (active) m + rubber(top - m) else m
                else -> top
            }
            return held - y
        }

    /** The document offset at the screen's top, when it is known. */
    private val visibleTop: Float?
        get() {
            val y = frameY ?: return null
            return if (tagged) y + shift + correction else null
        }

    /** UIScrollView's: the further it is pulled, the less it gives. */
    private fun rubber(x: Float): Float {
        val d = max(viewHeight, 1f)
        return (1 - 1 / (x * 0.55f / d + 1)) * d
    }

    private fun take(id: Int) {
        applied = max(applied, id)
        pending.removeAll { it.first <= applied }
    }

    /** The finger has stopped: an end pulled past settles back. */
    private fun settle() {
        val before = visibleTop
        active = false
        if (before != null) ease(before)
        publish()
    }

    /** Keeps the screen's top at `before` for now and eases it to where it belongs. */
    private fun ease(before: Float) {
        val y = frameY ?: return
        correction = before - (y + shift)
        if (abs(correction) < 0.5f) {
            correction = 0f
            return
        }
        if (ticking) return
        ticking = true
        lastTick = 0L
        nextFrame(::tick)
    }

    private fun tick(now: Long) {
        if (!ticking) return
        val dt = if (lastTick == 0L) 1f / 60 else min(max((now - lastTick) / 1e9f, 0f), 0.05f)
        lastTick = now
        // Most of it gone in about 150ms.
        correction *= exp(-dt / 0.06f)
        if (abs(correction) < 0.3f) {
            correction = 0f
            ticking = false
        }
        publish()
        if (ticking) nextFrame(::tick)
    }

    private companion object {
        val mainHandler by lazy { Handler(Looper.getMainLooper()) }
    }
}
