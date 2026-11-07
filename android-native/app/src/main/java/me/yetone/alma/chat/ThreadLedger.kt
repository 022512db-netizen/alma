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

    // Fetches. A thread's GET can take seconds over the relay (a long
    // thread is megabytes), and several can be in flight at once: a
    // resync, a version switch, an unacknowledged send's check. Whichever
    // landed last used to win, so an older snapshot could undo a newer one.

    /** One server fetch: its place in line and when it was requested. */
    data class FetchTicket(val seq: Long, val requestedAt: Instant)

    private var fetchSeq = 0L
    private var appliedSeq = 0L

    /** Call before the request goes out; [FetchTicket.requestedAt] is the recency fence. */
    fun beginFetch(now: Instant = Instant.now()) = FetchTicket(++fetchSeq, now)

    /** What a landed fetch makes of the list, or null when it is stale. */
    data class Applied(val messages: List<ChatMessage>, val activePath: List<String>, val dropped: List<String>)

    /**
     * Fold a landed fetch into [prev], the live list. A fetch that started
     * before one that already applied is stale and changes nothing. The
     * rest reconcile (never replace), and the list takes the server's
     * [snapshotPath] order, kept as the path along with [livePath] ids the
     * snapshot is too old to know.
     */
    fun applyFetch(ticket: FetchTicket, prev: List<ChatMessage>, snapshot: List<ChatMessage>, snapshotPath: List<String>, livePath: List<String>): Applied? {
        if (ticket.seq <= appliedSeq) return null
        appliedSeq = ticket.seq
        val r = reconcile(prev, snapshot, ticket.requestedAt)
        // A server without paths: the snapshot's own order, as before.
        if (snapshotPath.isEmpty()) return Applied(r.messages, snapshotPath, r.dropped)
        val ids = r.messages.map { it.id }.toHashSet()
        val known = snapshotPath.toHashSet()
        val path = snapshotPath + livePath.filter { it !in known && it in ids }
        return Applied(orderedByPath(r.messages, path), path, r.dropped)
    }

    /** Whether a fetch requested at [requestedAt] may stand in for [id]'s content. */
    fun snapshotIsCurrent(id: String, requestedAt: Instant) = liveWrites[id]?.isAfter(requestedAt) != true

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

        /**
         * The server's active path decides the order of the messages on it;
         * the rest (optimistic bubbles, live rows the path does not list
         * yet) follow, in the order they came. An empty path changes nothing.
         */
        fun orderedByPath(list: List<ChatMessage>, path: List<String>): List<ChatMessage> {
            if (path.isEmpty() || list.size < 2) return list
            val rank = HashMap<String, Int>(path.size * 2)
            path.forEachIndexed { i, id -> rank.putIfAbsent(id, i) }
            val (onPath, extras) = list.partition { it.id in rank }
            val ordered = onPath.sortedBy { rank[it.id]!! } + extras
            for (i in list.indices) if (ordered[i].id != list[i].id) return ordered
            return list
        }
    }
}
