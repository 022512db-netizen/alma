// Unsent composer text per computer and thread. The composer is rebuilt every
// time a chat is pushed, so without this a half-written message vanished as
// soon as the reader went back to the thread list. Kept in Defaults so it
// also survives the app being closed; attachments are not kept. Keyed by the
// computer (PairingScoped): a composer torn down by a switch saves under the
// computer it was writing to, not the one now on screen.
// Port of Chat/ComposerDrafts.swift.

package me.yetone.alma.chat

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.KeyValue
import me.yetone.alma.support.PairingScoped

object ComposerDrafts {
    private const val FLUSH_DEBOUNCE_MS = 350L
    private val lock = Any()
    private val ioScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var cachedStore: KeyValue? = null
    private val cache = HashMap<String?, HashMap<String, String>>()
    private val dirty = HashSet<String?>()
    private var flushJob: Job? = null

    private fun ensureStoreLocked() {
        val current = PairingScoped.store
        if (cachedStore !== current) {
            flushJob?.cancel()
            flushJob = null
            cache.clear()
            dirty.clear()
            cachedStore = current
        }
    }

    private fun mapLocked(pairingId: String?): HashMap<String, String> {
        ensureStoreLocked()
        return cache.getOrPut(pairingId) {
            val parsed = PairingScoped.get(PairingScoped.DRAFTS, pairingId)?.let { JsonValue.parse(it) }?.obj
            HashMap<String, String>().apply {
                parsed?.forEach { (k, v) -> v.string?.let { put(k, it) } }
            }
        }
    }

    /** The draft in wire form (`@label` references materialized). */
    fun load(pairingId: String?, threadId: String): String? = synchronized(lock) {
        mapLocked(pairingId)[threadId]
    }

    /** Whether [threadId] holds a non-empty unsent draft (information scent). */
    fun hasDraft(pairingId: String?, threadId: String): Boolean = !load(pairingId, threadId).isNullOrBlank()

    fun draftThreadIds(pairingId: String?): Set<String> = synchronized(lock) {
        val out = HashSet<String>()
        for ((k, v) in mapLocked(pairingId)) if (v.isNotBlank()) out.add(k)
        out
    }

    fun save(pairingId: String?, threadId: String, text: String) {
        synchronized(lock) {
            val map = mapLocked(pairingId)
            if (text.trim().isEmpty()) {
                if (map.remove(threadId) == null) return
            } else {
                if (map[threadId] == text) return
                map[threadId] = text
            }
            dirty.add(pairingId)
            flushJob?.cancel()
            flushJob = ioScope.launch {
                delay(FLUSH_DEBOUNCE_MS)
                persistDirty()
            }
        }
    }

    /** Immediately writes any pending debounced drafts to storage. */
    fun flush() {
        synchronized(lock) {
            flushJob?.cancel()
            flushJob = null
        }
        persistDirty()
    }

    /** Drops cached drafts when [PairingScoped] mutates or forgets a pairing directly. */
    internal fun invalidate(pairingId: String? = null) {
        synchronized(lock) {
            if (pairingId == null) {
                flushJob?.cancel()
                flushJob = null
                cache.clear()
                dirty.clear()
            } else {
                cache.remove(pairingId)
                dirty.remove(pairingId)
            }
        }
    }

    private fun persistDirty() {
        val snapshots: List<Pair<String?, Map<String, String>>>
        val store: KeyValue
        synchronized(lock) {
            ensureStoreLocked()
            if (dirty.isEmpty()) return
            store = cachedStore ?: PairingScoped.store
            snapshots = dirty.map { pid -> pid to HashMap(cache[pid] ?: emptyMap()) }
            dirty.clear()
        }
        for ((pid, map) in snapshots) {
            val encoded = if (map.isEmpty()) null else JsonValue.Obj(map.mapValues { JsonValue.Str(it.value) }).text
            store.set(PairingScoped.key(PairingScoped.DRAFTS, pid), encoded)
        }
    }
}
