package me.yetone.alma.app

/**
 * Chats whose pages closed lately, newest last, kept so that going back to
 * one (home's conversation after a look at another chat, most often) shows
 * it at once with nothing fetched: each page visit used to build a fresh
 * model and pull the chat's whole first page over the relay again
 * (Discord: 2–3 MB on every switch to home). Bounded, since each one
 * holds its conversation in memory.
 */
class WarmModels<T : Any>(private val capacity: Int = 2) {
    private val items = ArrayList<T>()

    val size: Int get() = items.size

    operator fun contains(m: T): Boolean = items.any { it === m }

    /** [m] closed: it is the newest. Returns the ones that no longer fit. */
    fun add(m: T): List<T> {
        remove(m)
        items.add(m)
        if (items.size <= capacity) return emptyList()
        val out = items.subList(0, items.size - capacity).toList()
        repeat(out.size) { items.removeAt(0) }
        return out
    }

    /** [m] is on a page again, or gone. */
    fun remove(m: T): Boolean = items.removeAll { it === m }

    fun removeIf(p: (T) -> Boolean) { items.removeAll(p) }

    fun clear() = items.clear()
}
