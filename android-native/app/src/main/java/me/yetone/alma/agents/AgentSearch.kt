package me.yetone.alma.agents

import java.text.Normalizer

/** The agents list's search: a chat matches when every word typed is in
 *  what its row says (the title, the line under it, the agent) or in its
 *  workspace's name, ignoring case and accents. */
object AgentSearch {
    private val marks = Regex("\\p{M}+")
    private val space = Regex("\\s+")

    /** Lowercased, accents taken off ("Café" → "cafe"). */
    fun fold(s: String): String = marks.replace(Normalizer.normalize(s, Normalizer.Form.NFD), "").lowercase()

    /** The query's words, folded; none for a blank query. */
    fun terms(query: String): List<String> = query.trim().split(space).filter { it.isNotEmpty() }.map(::fold)

    /** Whether every term is somewhere in the fields. */
    fun matches(terms: List<String>, fields: List<String?>): Boolean {
        if (terms.isEmpty()) return true
        val hay = fold(fields.filterNotNull().joinToString("\n"))
        return terms.all { hay.contains(it) }
    }

    /** What a tab's row and its workspace say about it; the branch of its
     *  pull request. */
    fun fields(snapshot: HerdrSnapshot, tab: HerdrTab, pr: HerdrPR? = null): List<String?> {
        val panes = snapshot.panes(tab)
        val out = mutableListOf<String?>(tab.displayName, snapshot.workspace(tab.workspaceID)?.label)
        for (p in panes) {
            out += p.turnTitle
            out += p.title
            out += p.cwd
            out += p.agent?.let { a -> AgentKind.entries.firstOrNull { it.raw == a }?.title ?: a }
        }
        if (pr != null) out += listOf(pr.branch, pr.title, "#${pr.number}")
        return out
    }

    /** The tabs among these (in their order, each once) that match. */
    fun filter(snapshot: HerdrSnapshot, tabs: List<HerdrTab>, query: String): List<HerdrTab> {
        val t = terms(query)
        val seen = HashSet<String>()
        return tabs.filter { seen.add(it.id) && matches(t, fields(snapshot, it)) }
    }
}
