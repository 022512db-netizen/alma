package me.yetone.alma.chat

/** How fast the running reply is coming in, for the Working capsule
 *  (Discord: ɴᴇᴋᴏ). The server counts tokens only when a step ends, so while
 *  it streams this estimates them from the text and thinking that arrive: a
 *  CJK character is about one token, other text about four characters to
 *  one. The rate is over the last few seconds; with nothing streamed in that
 *  time (a tool running, waiting on the model) there is none, and the
 *  capsule shows only the elapsed time. Port of Chat/StreamSpeed.swift. */
class StreamSpeed {
    private val at = ArrayDeque<Long>()
    private val tokens = ArrayDeque<Double>()
    /** When the current burst of text began: a rate is never taken over time
     *  before the first token of it. */
    private var burstStart = -1L

    @Synchronized
    fun note(text: String, now: Long = System.currentTimeMillis()) {
        val n = tokens(text)
        if (n <= 0.0) return
        if (at.isNotEmpty() && now - at.last() > WINDOW_MS) reset()
        if (burstStart < 0) burstStart = now
        at.addLast(now)
        tokens.addLast(n)
        while (at.isNotEmpty() && at.first() < now - WINDOW_MS) {
            at.removeFirst()
            tokens.removeFirst()
        }
    }

    @Synchronized
    fun reset() {
        at.clear()
        tokens.clear()
        burstStart = -1L
    }

    /** Tokens a second at [now]; null when nothing came in the last window,
     *  or the burst is too young to say. */
    @Synchronized
    fun rate(now: Long = System.currentTimeMillis()): Double? {
        if (burstStart < 0 || at.isEmpty() || now - at.last() > WINDOW_MS) return null
        val from = maxOf(burstStart, now - WINDOW_MS)
        val span = (now - from) / 1000.0
        if (span < 0.5) return null
        var sum = 0.0
        for (i in at.indices) if (at[i] >= from) sum += tokens[i]
        return sum / span
    }

    companion object {
        const val WINDOW_MS = 3_000L

        fun tokens(text: String): Double {
            var n = 0.0
            var i = 0
            while (i < text.length) {
                val c = text.codePointAt(i)
                n += when (c) {
                    in 0x3040..0x30FF, in 0x3400..0x4DBF, in 0x4E00..0x9FFF, in 0xAC00..0xD7AF, in 0xF900..0xFAFF, in 0x20000..0x2FFFF -> 1.0
                    else -> 0.25
                }
                i += Character.charCount(c)
            }
            return n
        }
    }
}
