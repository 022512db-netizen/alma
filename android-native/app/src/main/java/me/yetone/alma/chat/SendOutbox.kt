// Sent messages the computer has not acknowledged yet, per computer and
// thread. Kept in preferences so they survive the app being killed while the
// link is down; the chat restores them as unsent bubbles with Retry.
// Attachments are not kept.
//
// Per computer (PairingScoped): a message written for one computer is only
// ever restored, or resent, while that computer is on screen. One left
// behind by switching computers is `held`: it never failed, the phone just
// went elsewhere, so coming back sends it on its own.

package me.yetone.alma.chat

import me.yetone.alma.support.Iso
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.PairingScoped
import java.time.Instant

object SendOutbox {
    data class Entry(val id: String, val text: String, val at: Instant, val held: Boolean = false)

    private const val MAX_AGE_S = 7L * 24 * 3600

    fun entries(pairingId: String?, threadId: String, now: Instant = Instant.now()): List<Entry> {
        val cutoff = now.minusSeconds(MAX_AGE_S)
        return (load(pairingId)[threadId] ?: emptyList()).filter { it.at.isAfter(cutoff) }
    }

    fun put(pairingId: String?, threadId: String, id: String, text: String, held: Boolean = false, at: Instant = Instant.now()) {
        if (text.isBlank()) return
        val all = load(pairingId).toMutableMap()
        val list = (all[threadId] ?: emptyList()).filter { it.id != id } + Entry(id, text, at, held)
        all[threadId] = list
        store(pairingId, all)
    }

    /** Marks [id] as left behind by a switch (see the header). */
    fun hold(pairingId: String?, threadId: String, id: String, text: String) {
        val existing = load(pairingId)[threadId]?.firstOrNull { it.id == id }
        put(pairingId, threadId, id, text, held = true, at = existing?.at ?: Instant.now())
    }

    fun remove(pairingId: String?, threadId: String, id: String) {
        val all = load(pairingId).toMutableMap()
        val list = all[threadId] ?: return
        if (list.none { it.id == id }) return
        val next = list.filter { it.id != id }
        if (next.isEmpty()) all.remove(threadId) else all[threadId] = next
        store(pairingId, all)
    }

    /** Threads holding messages a switch left behind for this computer. */
    fun heldThreadIds(pairingId: String?): Set<String> = load(pairingId).filterValues { l -> l.any { it.held } }.keys

    private fun load(pairingId: String?): Map<String, List<Entry>> {
        val raw = PairingScoped.get(PairingScoped.OUTBOX, pairingId) ?: return emptyMap()
        val obj = JsonValue.parse(raw)?.obj ?: return emptyMap()
        return obj.mapValues { (_, v) ->
            v.array?.mapNotNull { e ->
                val id = e["id"]?.string ?: return@mapNotNull null
                Entry(id, e["text"]?.string ?: "", Iso.parse(e["at"]?.string) ?: Instant.now(), e["held"]?.bool == true)
            } ?: emptyList()
        }
    }

    private fun store(pairingId: String?, all: Map<String, List<Entry>>) {
        val v = if (all.isEmpty()) null else JsonValue.Obj(all.mapValues { (_, l) ->
            JsonValue.Arr(l.map {
                if (it.held) JsonValue.of("id" to it.id, "text" to it.text, "at" to Iso.format(it.at), "held" to true)
                else JsonValue.of("id" to it.id, "text" to it.text, "at" to Iso.format(it.at))
            })
        }).text
        PairingScoped.set(PairingScoped.OUTBOX, pairingId, v)
    }
}
