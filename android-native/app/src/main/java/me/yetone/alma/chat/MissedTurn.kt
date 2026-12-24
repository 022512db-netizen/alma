package me.yetone.alma.chat

/**
 * A reply still comes in on a page that says nothing runs: the page took the
 * turn for over, or never heard it begin, and showed Send where Stop belongs
 * until the turn ended (Discord: Blues, after a compaction). It then asks the
 * computer, whose answer sets the flag. What trails a turn's real end does
 * not ask, and an answer that changes nothing is asked for less and less.
 */
class MissedTurn(private val now: () -> Long = System::currentTimeMillis) {
    private val ask = GapResync(now)
    private var ranAt: Long? = null

    /** Output came in while the page's flag was [generating]: ask now? */
    fun due(generating: Boolean): Boolean {
        val t = now()
        if (generating) {
            ranAt = t
            ask.resetAll()
            return false
        }
        return ranAt.let { it == null || t - it >= SETTLE_MS } && ask.due(KEY)
    }

    companion object {
        const val SETTLE_MS = 3_000L
        private const val KEY = "turn"

        /** The deltas only a running turn sends; metadata and a tool's late
         *  output also come after its end. */
        val OUTPUT = setOf("text_append", "part_add", "tool_input_append")
    }
}
