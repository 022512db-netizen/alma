package me.yetone.alma.support

import kotlin.math.pow

/**
 * How long a poll waits after an answer that changed nothing: its usual
 * wait at first, then longer, up to [cap]. Something that changed (or a
 * kick) starts it over, so a chat that is being worked on reads as fast as
 * before and one left open on the table stops asking every 2 s
 * (X: @Neil5173, a phone that got hot). iOS: PollBackoff.
 */
class PollBackoff(private val base: Long, private val cap: Long) {
    private var quiet = 0

    /** The wait (ms) after an answer; [changed]: it brought something new. */
    fun next(changed: Boolean): Long {
        quiet = if (changed) 0 else quiet + 1
        // Two quiet answers at the usual pace, then half as long again each time.
        return minOf(cap, (base * 1.5.pow(maxOf(0, quiet - 2))).toLong())
    }

    fun reset() { quiet = 0 }
}
