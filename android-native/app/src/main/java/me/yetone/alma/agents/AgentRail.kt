package me.yetone.alma.agents

import me.yetone.alma.chat.TurnRailMark

/** The rail's ticks for a herdr chat: every message sent in the session,
 *  not just those on the loaded page, merged as iOS does. */
object AgentRail {
    /** The list row of each message by id: its group's, or its place among
     *  those being sent, after the row that loads earlier ones. */
    fun rows(groups: List<AgentChatGroup>, sending: List<HerdrChatItem>, hasOlder: Boolean): Map<String, Int> {
        val first = if (hasOlder) 1 else 0
        val out = HashMap<String, Int>((groups.size + sending.size) * 2)
        groups.forEachIndexed { i, g -> out.putIfAbsent(g.id, first + i) }
        sending.forEachIndexed { i, s -> out.putIfAbsent(s.id, first + groups.size + i) }
        return out
    }

    /**
     * [turns] is the computer's list of the session's messages (null: not
     * known). A loaded message it doesn't list yet (it came after the list
     * was read, or is still being sent) goes in right after the nearest
     * loaded message before it that is listed, or before the next one that
     * is, or at the end. When none of the loaded messages is in the list
     * (another session's, or ids that don't match) only the loaded ones count.
     */
    fun marks(turns: List<HerdrChatTurn>?, items: List<HerdrChatItem>, sending: List<HerdrChatItem>): List<TurnRailMark> {
        val listed = items.mapTo(HashSet()) { it.id }
        val read = items.filter { it.kind == HerdrChatItem.Kind.User }
        val loaded = read + sending.filter { it.kind == HerdrChatItem.Kind.User && it.id !in listed }
        val loadedMarks = loaded.map { TurnRailMark.of(it.id, AgentQueued.display(it.text.orEmpty())) }
        if (turns == null) return loadedMarks
        val known = turns.mapTo(HashSet()) { it.id }
        if (read.isNotEmpty() && read.none { it.id in known }) return loadedMarks

        val out = ArrayList<TurnRailMark>(turns.size + 4)
        val seen = HashSet<String>()
        for (t in turns) if (seen.add(t.id)) out += TurnRailMark.of(t.id, AgentQueued.display(t.text))
        val at = HashMap<String, Int>(out.size)
        out.forEachIndexed { i, m -> at[m.id] = i }
        // Where the next unlisted message goes; null: before the next listed one.
        var cursor: Int? = null
        val pending = ArrayList<TurnRailMark>()
        for (m in loadedMarks) {
            val i = at[m.id]
            if (i != null) {
                var pos = i
                if (pending.isNotEmpty()) {
                    out.addAll(pos, pending)
                    pos += pending.size
                    pending.clear()
                    reindex(out, at)
                }
                cursor = pos + 1
            } else if (seen.add(m.id)) {
                val c = cursor
                if (c == null) pending += m
                else {
                    out.add(c, m)
                    cursor = c + 1
                    reindex(out, at)
                }
            }
        }
        out += pending
        return out
    }

    private fun reindex(out: List<TurnRailMark>, at: HashMap<String, Int>) {
        at.clear()
        out.forEachIndexed { i, m -> at[m.id] = i }
    }
}
