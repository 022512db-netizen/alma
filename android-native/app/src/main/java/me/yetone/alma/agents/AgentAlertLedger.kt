// Which agents to announce, per computer (X: @Orz_C). The phone keeps a
// link to every paired computer, and each one's snapshot used to overwrite
// one shared "already announced" set, so every snapshot from one computer
// announced every waiting agent of the others again; and the notifications
// were keyed by the pane id alone, which every computer's herdr numbers from
// t1, so one computer's settled pane took another's notification down.
// Kept apart from AgentNotifications (which needs Android) for tests.

package me.yetone.alma.agents

/** The panes that needed the user at each computer's last live snapshot. */
class AgentAlertLedger {
    private val seen = HashMap<String, Set<String>>()

    /**
     * [computer]'s snapshot has [waiting] (pane ids, in order) needing the
     * user: the ones that weren't at its last snapshot, less [skip] (another
     * computer's copy of a terminal its own computer announces). A
     * computer's first snapshot only primes it: those were there before.
     */
    fun fresh(computer: String, waiting: List<String>, skip: Set<String> = emptySet()): List<String> {
        val before = seen[computer]
        seen[computer] = waiting.toSet()
        if (before == null) return emptyList()
        return waiting.filter { it !in before && it !in skip }
    }
}

/** One agent notification up in the shade: whose pane, and its mesh key. */
data class AgentAlertPosted(val computer: String, val pane: String, val mesh: String?)

object AgentAlertKeys {
    /** A computer as the notifications know it: its push key (what a push's
     *  `mac` says), else its pairing. */
    fun computer(mac: String?, pairingId: String?): String =
        mac?.takeIf { it.isNotEmpty() } ?: pairingId?.let { "p:$it" } ?: ""

    /** The notification's tag: by the terminal where it is known, so a meshed
     *  computer's copy and its own computer's replace each other; else by
     *  computer and pane. */
    fun tag(computer: String, pane: String, mesh: String?): String =
        if (!mesh.isNullOrEmpty()) "herdr:mesh:$mesh" else "herdr:$computer/$pane"

    /** The panes' terminals as mesh keys. [ownOnly]: only the ones their
     *  computer serves itself, whose state is its own word (a copy's may lag). */
    fun mesh(panes: Collection<HerdrPane>, ownOnly: Boolean = true): Set<String> =
        panes.mapNotNull { p -> p.meshKey?.takeIf { it.second || !ownOnly }?.first }.toSet()

    /** The tags among [posted] that [computer]'s [panes] settle: its own
     *  notifications of them, and any of their terminals' ([mesh]). */
    fun settled(posted: Map<String, AgentAlertPosted>, computer: String, panes: Set<String>, mesh: Set<String>): List<String> =
        posted.filter { (_, p) -> (p.computer == computer && p.pane in panes) || (p.mesh != null && p.mesh in mesh) }.keys.toList()

    /** The panes of the computer listed under [scope] that are a copy of a
     *  terminal its own computer serves (AgentFleet.mirrored), by that
     *  computer's own ids. */
    fun mirroredIn(mirrored: Set<String>, scope: String?): Set<String> =
        mirrored.filter { HerdrScope.scopeOf(it) == scope }.map { HerdrScope.local(it) }.toSet()
}
