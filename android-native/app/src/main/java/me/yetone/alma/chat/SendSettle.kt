// What a thread snapshot without a send the Mac has not echoed yet means
// for it (ThreadModel.settleUnacked), and the composer's guard against a
// keyboard putting a sent message back. Port of Chat/SendSettle.swift and
// SentEcho (Chat/ComposerDrafts.swift).

package me.yetone.alma.chat

sealed interface SendSettle {
    /** Nothing to do: the watch already armed goes on. */
    data object Keep : SendSettle
    /** Fetch again after this long. */
    data class Recheck(val afterMs: Long) : SendSettle
    /** Stop fetching for it; its echo, or a later snapshot, acknowledges it. */
    data object StopWatching : SendSettle
    /** The Mac never got it: send it again (same optimistic id). */
    data object Resend : SendSettle

    companion object {
        /** How long the Mac has to store a send before a snapshot without it
         *  counts: the reconnect after a foreground fetches at once, and the
         *  row (a photo, a long thread) can take a second or two to appear. */
        const val GRACE_MS = 5_000L
        /** How long a send waits for its echo before the thread is fetched. */
        const val WATCH_MS = 15_000L
        /** Fetches while the link stays up, about a minute in all. */
        const val MAX_CHECKS = 4

        /** [writtenAtMs]: when the frame was written; [requestedAtMs]: when
         *  the snapshot was asked for (both epoch ms); [linkUp]: the socket
         *  the frame went out on is still the one up, so the frame reached
         *  the Mac; [checks]: earlier snapshots without it, the link up. */
        fun decide(writtenAtMs: Long, requestedAtMs: Long, nowMs: Long, linkUp: Boolean, checks: Int): SendSettle {
            val provable = writtenAtMs + GRACE_MS
            if (requestedAtMs < provable) return if (linkUp) Keep else Recheck(maxOf(500L, provable - nowMs))
            if (linkUp) return if (checks + 1 < MAX_CHECKS) Recheck(WATCH_MS) else StopWatching
            return Resend
        }
    }
}

/**
 * What was just sent, against an input method that puts it back in the
 * field once it has been cleared (a voice keyboard holding its words as
 * composing text commits them again). The guard was armed for 1.5 s only,
 * and a commit that lands later, as it can while the app is busy back from
 * the background, would have left a sent message in the field (Discord:
 * pseudoyu saw one stay; not reproduced). It now stays armed until the
 * first edit after the send, for at most [WINDOW_MS].
 */
data class SentEcho(val text: String, val atMs: Long) {
    enum class Verdict {
        /** The field going empty (the send itself): stay armed. */
        Ignore,
        /** The sent words came back whole: clear the field. */
        Drop,
        /** Anything else is the reader typing: stop watching. */
        Disarm,
    }

    fun judge(new: String, nowMs: Long): Verdict {
        if (new.isEmpty()) return Verdict.Ignore
        if (nowMs - atMs >= WINDOW_MS) return Verdict.Disarm
        return if (new.trim() == text) Verdict.Drop else Verdict.Disarm
    }

    companion object {
        const val WINDOW_MS = 30_000L
    }
}
