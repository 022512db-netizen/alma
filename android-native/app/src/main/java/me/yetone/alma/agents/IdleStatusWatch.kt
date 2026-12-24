package me.yetone.alma.agents

/**
 * How long a terminal is still read once herdr calls its agent done: a
 * moment, as herdr says so while PreCompact hooks run; then as long as a
 * spinner's counters move. It used to stop after a minute whatever the
 * screen showed, so a longer compaction lost the Stop button (Discord:
 * Blues). A screen that stands still is a dead one.
 */
class IdleStatusWatch(start: Long) {
    private var liveAt = start
    private var movedAt = start
    private var last: AgentStatusLine? = null

    /** [line] was read at [now] (null: no running spinner): read on? */
    fun goesOn(line: AgentStatusLine?, now: Long): Boolean {
        if (line == null) return now - liveAt <= GRACE_MS
        liveAt = now
        if (line != last) {
            last = line
            movedAt = now
        }
        return now - movedAt <= STILL_MS
    }

    companion object {
        const val GRACE_MS = 2_500L
        const val STILL_MS = 60_000L
    }
}
