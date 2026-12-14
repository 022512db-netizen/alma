package me.yetone.alma.agents

import me.yetone.alma.support.L10n

/** A lead's finished children fold into one row under it ("N finished"),
 *  so a lead that started many agents (a swarm's workers, a lead's threads,
 *  `hc run --bg` helpers) does not fill the list with them once they are
 *  done (X: C2hhh1992761). Nothing is closed or archived: the tab stays,
 *  the lead can still send it more (postmortem/356), and a child that works
 *  again unfolds by itself. The desktop's hdsKidDone / hdsKidsShown. */
object AgentKidFold {
    /** Fewer finished children than this stay rows of their own: one fold
     *  row in place of one row would save nothing. */
    const val MIN = 2

    /** Whether a child is an agent another started that has finished: not
     *  at work, not asking, and not the chat open. One a person opened
     *  beside another (no lead listing it, no parent pane) never is. */
    fun done(kid: HerdrTab, snapshot: HerdrSnapshot, under: Map<String, String>, openTab: String?): Boolean {
        val panes = snapshot.panes(kid)
        if (under[kid.id] == null && panes.none { it.parentPaneID != null }) return false
        if (kid.id == openTab) return false
        return panes.none { it.agentStatus == AgentStatus.Blocked || (it.agent != null && it.agentStatus == AgentStatus.Working) }
    }

    /** Whether a same-tab child agent pane is finished and eligible to fold. */
    fun donePane(pane: HerdrPane, under: Map<String, String>, openRoute: String?): Boolean {
        val worker = under[pane.tabID] != null
        if (!worker && pane.parentPaneID == null) return false
        if (openRoute != null && openRoute == AgentRoute.pane(pane.id)) return false
        return pane.agentStatus != AgentStatus.Blocked && pane.agentStatus != AgentStatus.Working
    }

    /** The children drawn as rows, and how many finished ones fold under
     *  the lead (0 when none do). open: the fold is open. */
    fun <T> shown(kids: List<T>, done: (T) -> Boolean, open: Boolean): Pair<List<T>, Int> {
        val finished = kids.map(done)
        val folded = finished.count { it }
        if (folded < MIN) return kids to 0
        if (open) return kids to folded
        return kids.filterIndexed { i, _ -> !finished[i] } to folded
    }

    /** The tab a route opens: a pane's or a tab's page. */
    fun openTab(route: String?, snapshot: HerdrSnapshot): String? = when {
        route == null -> null
        route.startsWith(AgentRoute.PANE_PREFIX) -> snapshot.pane(route.removePrefix(AgentRoute.PANE_PREFIX))?.tabID
        route.startsWith(AgentRoute.TAB_PREFIX) -> route.removePrefix(AgentRoute.TAB_PREFIX)
        else -> null
    }

    /** The fold row's words. Spelled out here rather than a "%lld finished"
     *  table entry, whose pattern would also take "Reply finished". */
    fun label(n: Int, zh: Boolean = L10n.chinese): String = if (zh) "$n 个已完成" else "$n finished"
}
