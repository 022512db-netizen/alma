package me.yetone.alma.chat

/**
 * When a reply stuck behind a lost delta may be refetched. A refetch that
 * does not clear the gap must not come back every 3 s for the rest of the
 * turn (Discord: the phone saturated the link through a long turn): each
 * further one for the same message waits twice as long, up to a minute.
 */
class GapResync(private val now: () -> Long = System::currentTimeMillis) {
    private val last = HashMap<String, Long>()
    private val tries = HashMap<String, Int>()

    fun due(id: String): Boolean {
        val t = now()
        val n = tries[id] ?: 0
        val wait = if (n == 0) 0L else minOf(MAX_MS, BASE_MS shl minOf(n - 1, 5))
        val prev = last[id]
        if (prev != null && t - prev < wait) return false
        last[id] = t
        tries[id] = n + 1
        if (last.size > 32) last.keys.firstOrNull { it != id }?.let { last.remove(it); tries.remove(it) }
        return true
    }

    fun reset(id: String) {
        last.remove(id)
        tries.remove(id)
    }

    fun resetAll() {
        last.clear()
        tries.clear()
    }

    fun count(id: String): Int = tries[id] ?: 0

    companion object {
        const val DEBOUNCE_MS = 300L
        const val BASE_MS = 3_000L
        const val MAX_MS = 60_000L
    }
}
