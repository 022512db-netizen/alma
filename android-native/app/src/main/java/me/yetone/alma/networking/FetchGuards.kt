// Guards between the app and the computer for reads of one thread. Port of
// ios-native/Alma/Networking/FetchGuards.swift. pseudoyu's iPhone sent
// GET /api/threads/:id 325,000 times in a day over the relay (about 10 GB,
// 2,777 in one minute); whatever loop asks, one thread's page may not go out
// more than a few times in a row.

package me.yetone.alma.networking

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlin.math.min

/**
 * Spaces out the starts of page fetches for one thread. A few in a row go
 * at once (opening a chat, a redial's resync, a notification's refetch);
 * past that, each waits longer than the one before, up to [MAX_GAP_MS],
 * until the thread has been left alone for [QUIET_MS]. It only delays: a
 * fetch still starts after it was asked for, so its snapshot stays newer
 * than the `requestedAt` the ledger holds it to.
 */
class FetchPacer {
    companion object {
        const val FREE = 6
        const val QUIET_MS = 2_000L
        const val FIRST_GAP_MS = 500L
        const val MAX_GAP_MS = 8_000L

        /** The wait before a fetch may start after [streak] quick ones. */
        fun gap(streak: Int): Long =
            if (streak < FREE) 0 else min(MAX_GAP_MS, FIRST_GAP_MS shl min(streak - FREE, 10))
    }

    private class Entry(var last: Long, var streak: Int)
    private val entries = HashMap<String, Entry>()

    /**
     * Zero: the fetch for [key] starts now, and counts. Otherwise how long
     * (ms) to wait before asking again; nothing is claimed, so a caller
     * cancelled meanwhile holds no one up.
     */
    @Synchronized fun claim(key: String, now: Long): Long {
        if (entries.size > 256) entries.entries.removeAll { now - it.value.last >= QUIET_MS + MAX_GAP_MS }
        val e = entries[key]
        if (e == null || now - e.last >= QUIET_MS + gap(e.streak)) {
            entries[key] = Entry(now, 1)
            return 0
        }
        val wait = e.last + gap(e.streak) - now
        if (wait > 0) return wait
        e.last = now
        e.streak += 1
        return 0
    }

    /** Whether [key] is being held back now (for the log). */
    @Synchronized fun throttling(key: String): Boolean = (entries[key]?.streak ?: 0) >= FREE
}

/**
 * "Is this thread still on the computer?", asked by home whenever the list
 * moves. One question per thread at a time, and a definite answer (there,
 * or 404) holds for [ttlMs]; a failed ask (no link) holds nothing.
 */
class ThreadProbes(private val ttlMs: Long = TTL_MS) {
    companion object { const val TTL_MS = 30_000L }

    private sealed interface Slot {
        class Asking(val answer: CompletableDeferred<Boolean?>) : Slot
        class Known(val value: Boolean, val at: Long) : Slot
    }
    private val slots = HashMap<String, Slot>()

    /** True: there. False: the computer said 404. Null: no answer. */
    suspend fun exists(id: String, now: () -> Long = System::currentTimeMillis, ask: suspend () -> Boolean?): Boolean? {
        val mine = CompletableDeferred<Boolean?>()
        val joined: CompletableDeferred<Boolean?>? = synchronized(slots) {
            when (val s = slots[id]) {
                is Slot.Known -> if (now() - s.at < ttlMs) return s.value
                is Slot.Asking -> return@synchronized s.answer
                null -> {}
            }
            slots[id] = Slot.Asking(mine)
            null
        }
        if (joined != null) return joined.await()
        var v: Boolean? = null
        try {
            v = ask()
        } finally {
            synchronized(slots) {
                // Forgotten meanwhile: what this ask saw may be out of date.
                val s = slots[id]
                if (s is Slot.Asking && s.answer === mine) {
                    if (v != null) slots[id] = Slot.Known(v, now()) else slots.remove(id)
                }
            }
            mine.complete(v)
        }
        return v
    }

    /** Something said otherwise (the thread came or went): ask again next time. */
    fun forget(id: String) { synchronized(slots) { slots.remove(id) } }
}

/** Rethrown, never read as "no answer". */
internal fun Throwable.rethrowIfCancelled() { if (this is CancellationException) throw this }
