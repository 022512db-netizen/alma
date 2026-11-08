// Topology deltas on /ws/herdr?delta=1 (electron/herdr/snapshotDelta.ts),
// the port of ios-native/Alma/Agents/HerdrSnapshotDelta.swift: after one
// whole snapshot the Mac sends only the list entries and top-level fields
// that changed, numbered by seq. A busy Mac's snapshot is ~170 KB and changes
// several times a minute, usually in one pane; through the relay the phone
// got all of it every time. A delta that doesn't fit what is held here makes
// the socket redial for a whole snapshot.

package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue

object HerdrSnapshotDelta {
    /** The lists sent entry by entry, and the field naming each entry. */
    val lists: Map<String, String> = mapOf(
        "workspaces" to "workspace_id",
        "tabs" to "tab_id",
        "panes" to "pane_id",
        "layouts" to "tab_id",
        "agents" to "pane_id",
    )

    /** [prev] with the delta message [d] applied; null when it doesn't fit. */
    fun apply(d: JsonValue, prev: JsonValue): JsonValue? {
        val before = prev.obj ?: return null
        val next = LinkedHashMap(before)
        d["unset"]?.let { u -> for (k in strings(u) ?: return null) next.remove(k) }
        d["set"]?.let { s -> next.putAll(s.obj ?: return null) }
        val deltas = d["lists"]
        if (deltas != null) {
            for ((key, ld) in deltas.obj ?: return null) {
                val idKey = lists[key] ?: return null
                val items = before[key]?.array ?: return null
                val ids = ids(items, idKey) ?: return null
                val byId = HashMap<String, JsonValue>(items.size * 2)
                ids.forEachIndexed { i, id -> byId[id] = items[i] }
                ld["remove"]?.let { r -> for (id in strings(r) ?: return null) byId.remove(id) }
                ld["upsert"]?.let { u ->
                    for (item in u.array ?: return null) {
                        val id = item[idKey]?.string ?: return null
                        byId[id] = item
                    }
                }
                val order = ld["order"]?.let { strings(it) ?: return null } ?: ids.filter { it in byId }
                // Every entry placed exactly once: a new one needs an order naming it.
                if (order.size != byId.size || order.toSet().size != order.size) return null
                next[key] = JsonValue.Arr(order.map { byId[it] ?: return null })
            }
        }
        return JsonValue.Obj(next)
    }

    /** Ids of a list in order; null when an entry has none or one repeats. */
    private fun ids(items: List<JsonValue>, key: String): List<String>? {
        val seen = HashSet<String>()
        return items.map { item ->
            val id = item[key]?.string ?: return null
            if (!seen.add(id)) return null
            id
        }
    }

    private fun strings(v: JsonValue): List<String>? = v.array?.map { it.string ?: return null }
}
