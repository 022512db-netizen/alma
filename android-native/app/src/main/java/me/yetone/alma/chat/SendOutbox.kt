// Sent messages the Mac has not acknowledged yet, per thread. Kept in
// preferences so they survive the app being killed while the link is down;
// the chat restores them as unsent bubbles with Retry. Attachments are not kept.

package me.yetone.alma.chat

import me.yetone.alma.support.Defaults
import me.yetone.alma.support.Iso
import me.yetone.alma.support.JsonValue
import java.time.Instant

object SendOutbox {
    data class Entry(val id: String, val text: String, val at: Instant)

    private const val KEY = "chat.outbox"
    private const val MAX_AGE_S = 7L * 24 * 3600

    fun entries(threadId: String): List<Entry> {
        val cutoff = Instant.now().minusSeconds(MAX_AGE_S)
        return (load()[threadId] ?: emptyList()).filter { it.at.isAfter(cutoff) }
    }

    fun put(threadId: String, id: String, text: String) {
        if (text.isBlank()) return
        val all = load().toMutableMap()
        val list = (all[threadId] ?: emptyList()).filter { it.id != id } + Entry(id, text, Instant.now())
        all[threadId] = list
        store(all)
    }

    fun remove(threadId: String, id: String) {
        val all = load().toMutableMap()
        val list = all[threadId] ?: return
        if (list.none { it.id == id }) return
        val next = list.filter { it.id != id }
        if (next.isEmpty()) all.remove(threadId) else all[threadId] = next
        store(all)
    }

    private fun load(): Map<String, List<Entry>> {
        val obj = Defaults.json(KEY)?.obj ?: return emptyMap()
        return obj.mapValues { (_, v) ->
            v.array?.mapNotNull { e ->
                val id = e["id"]?.string ?: return@mapNotNull null
                Entry(id, e["text"]?.string ?: "", Iso.parse(e["at"]?.string) ?: Instant.now())
            } ?: emptyList()
        }
    }

    private fun store(all: Map<String, List<Entry>>) {
        Defaults.setJson(KEY, JsonValue.Obj(all.mapValues { (_, l) ->
            JsonValue.Arr(l.map { JsonValue.of("id" to it.id, "text" to it.text, "at" to Iso.format(it.at)) })
        }))
    }
}
