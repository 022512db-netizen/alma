// Coyote-time guard and stopping-patience state machine for the morphing
// Stop ↔ Send button in ComposerView (mirrors desktop ux1_stop.go and iOS
// StopSendGuard.swift).
//
//   - Tapping Stop enters `stopping` immediately (zero-frame feedback,
//     suppresses duplicate taps) for up to [STOP_PATIENCE_MS] (10s), after
//     which Stop is offered again (liveness).
//   - When generation ends (either after Stop or naturally), touch taps on
//     the newly-morphed Send slot are ignored briefly ([STOP_GUARD_MS] 450ms /
//     [NATURAL_END_GUARD_MS] 350ms) so a finger already in flight toward Stop
//     cannot accidentally send a draft. Deliberate hardware Enter is never
//     blocked.

package me.yetone.alma.chat

class StopSendGuard {
    companion object {
        const val STOP_PATIENCE_MS = 10_000L
        const val STOP_GUARD_MS = 450L
        const val NATURAL_END_GUARD_MS = 350L
    }

    var stoppedAtMs: Long? = null; private set
    var endedAtMs: Long? = null; private set
    var endedByStop: Boolean = false; private set

    /** Whether a Stop request is currently in flight within patience. */
    fun isStopping(isGenerating: Boolean, nowMs: Long = System.currentTimeMillis()): Boolean {
        if (!isGenerating) return false
        val at = stoppedAtMs ?: return false
        return nowMs - at < STOP_PATIENCE_MS
    }

    /** Record a Stop tap; returns false if already stopping within patience. */
    fun beginStop(isGenerating: Boolean, nowMs: Long = System.currentTimeMillis()): Boolean {
        if (!isGenerating || isStopping(true, nowMs)) return false
        stoppedAtMs = nowMs
        endedAtMs = null
        endedByStop = false
        return true
    }

    /** Notify the guard of a `model.isGenerating` transition. */
    fun generationChanged(wasGenerating: Boolean, isGenerating: Boolean, nowMs: Long = System.currentTimeMillis()) {
        if (isGenerating) {
            endedAtMs = null
            endedByStop = false
            return
        }
        if (wasGenerating) {
            endedAtMs = nowMs
            endedByStop = stoppedAtMs != null
            stoppedAtMs = null
        }
    }

    /** Whether a touch tap on the morphing Send button should be swallowed by coyote time. */
    fun isTapGuarded(isGenerating: Boolean, nowMs: Long = System.currentTimeMillis()): Boolean {
        if (isGenerating) return false
        val ended = endedAtMs ?: return false
        val window = if (endedByStop) STOP_GUARD_MS else NATURAL_END_GUARD_MS
        return nowMs - ended < window
    }

    /** Remaining ms until the current coyote guard expires (null if none). */
    fun remainingGuardMs(isGenerating: Boolean, nowMs: Long = System.currentTimeMillis()): Long? {
        if (isGenerating) return null
        val ended = endedAtMs ?: return null
        val window = if (endedByStop) STOP_GUARD_MS else NATURAL_END_GUARD_MS
        val rem = window - (nowMs - ended)
        return if (rem > 0L) rem else null
    }

    fun reset() {
        stoppedAtMs = null
        endedAtMs = null
        endedByStop = false
    }
}
