// Port of src/lib/threadStateLedger.ts (via Chat/ThreadLedger.swift). The
// invariant: a snapshot may only remove a message it can prove is outdated
// (tombstoned, or fetched after the message's last live write). Everything
// else is merge-only.

package me.yetone.alma.chat

import java.time.Instant

class ThreadLedger {
    private val liveWrites = HashMap<String, Instant>()
    private val tombstones = HashMap<String, Instant>()
    private val pathDropped = HashMap<String, Instant>()

    fun markLiveWrite(id: String, now: Instant = Instant.now()) {
        liveWrites[id] = now
        pathDropped.remove(id)
        trim(liveWrites)
    }

    fun addTombstone(id: String, now: Instant = Instant.now()) {
        tombstones[id] = now
        trim(tombstones)
    }

    fun markPathDropped(id: String, now: Instant = Instant.now()) {
        pathDropped[id] = now
        trim(pathDropped)
    }

    fun isTombstoned(id: String) = tombstones.containsKey(id)
    fun lastLiveWrite(id: String): Instant? = liveWrites[id]

    private fun trim(map: HashMap<String, Instant>) {
        if (map.size <= BOUND) return
        map.entries.sortedBy { it.value }.take(map.size - BOUND).map { it.key }.forEach { map.remove(it) }
    }

    /** Merge a live message into the list; same precedence as mergeMessageIntoThread(). */
    fun merge(incoming: ChatMessage, list: MutableList<ChatMessage>) {
        var m = incoming
        fun keepSlot(i: Int) {
            if (m.metadata.slotId == null) m = m.copy(metadata = m.metadata.withSlot(list[i].metadata.slotId))
        }
        var i = list.indexOfFirst { it.id == m.id }
        if (i >= 0) { keepSlot(i); list[i] = m; return }
        val opt = m.metadata.optimisticId
        if (opt != null) {
            i = list.indexOfFirst { it.id == opt && it.isOptimistic }
            if (i >= 0) { keepSlot(i); list[i] = m; return }
        }
        val depth = m.metadata.depth
        if (depth != null) {
            i = list.indexOfFirst { it.isOptimistic && it.metadata.depth == depth && it.role == m.role }
            if (i >= 0) { keepSlot(i); list[i] = m; return }
        }
        val slot = m.metadata.slotId
        if (slot != null) {
            i = list.indexOfFirst { it.slotId == slot && it.id != m.id }
            if (i >= 0) {
                for (d in list.subList(i, list.size)) markPathDropped(d.id)
                while (list.size > i) list.removeAt(list.size - 1)
                list.add(m)
                return
            }
        }
        list.add(m)
    }

    data class Reconciled(val messages: List<ChatMessage>, val dropped: List<String>)

    /** Reconcile a server snapshot requested at [requestedAt] against the live list. */
    fun reconcile(prev: List<ChatMessage>?, snapshot: List<ChatMessage>, requestedAt: Instant): Reconciled {
        if (prev == null) return Reconciled(snapshot.filter { !isTombstoned(it.id) }, emptyList())
        val prevById = prev.associateBy { it.id }
        val base = mutableListOf<ChatMessage>()
        for (s in snapshot) {
            if (isTombstoned(s.id)) continue
            val live = prevById[s.id]
            if (live != null) {
                var chosen = if (liveWrites[s.id]?.isAfter(requestedAt) == true) live else s
                live.metadata.slotId?.let { chosen = chosen.copy(metadata = chosen.metadata.withSlot(it)) }
                base.add(chosen)
            } else {
                base.add(s)
            }
        }
        val dropped = mutableListOf<String>()
        val baseIds = base.map { it.id }.toHashSet()
        val baseOptimistic = base.mapNotNull { it.metadata.optimisticId }.toHashSet()
        val baseSlots = base.map { it.slotId }.toHashSet()
        for (p in prev) {
            if (p.id in baseIds || isTombstoned(p.id)) continue
            if (p.isOptimistic) {
                if (p.id in baseOptimistic || p.slotId in baseSlots) continue
                merge(p, base)
                continue
            }
            if (liveWrites[p.id]?.isAfter(requestedAt) == true) {
                merge(p, base)
            } else {
                dropped.add(p.id)
                markPathDropped(p.id)
            }
        }
        return Reconciled(base, dropped)
    }

    companion object {
        private const val BOUND = 1000
    }
}
