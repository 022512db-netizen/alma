package me.yetone.alma.support

/**
 * A small least-recently-used cache, safe across threads. A long chat's rows
 * leave the composition as they scroll away and come back with nothing
 * remembered; parses kept here (iOS's MarkdownCache, 8747e9e2) spare
 * re-parsing every reply on every pass of a scroll.
 */
class Lru<K : Any, V : Any>(private val max: Int) {
    private val map = object : LinkedHashMap<K, V>(max, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<K, V>?) = size > max
    }

    fun get(key: K): V? = synchronized(map) { map[key] }

    fun getOrPut(key: K, make: () -> V): V {
        synchronized(map) { map[key]?.let { return it } }
        val v = make()
        synchronized(map) { map[key] = v }
        return v
    }
}
