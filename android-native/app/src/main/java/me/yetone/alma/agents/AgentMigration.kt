package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue

/**
 * Where moving the old herdr's chats into Herdr Core stands on a computer
 * (electron/herdr/migrate.ts; ios-native AgentMigration.swift). The
 * computer's Alma does the moving and says how it goes on /ws/herdr:
 * {"type":"migrate"} for where it stands, {"type":"moved"} for each chat
 * that moved, with its old ids and new ones.
 */
data class HerdrMigration(
    /** How many chats the old herdr holds. */
    val legacy: Int = 0,
    /** "running", or Herdr Core's setup phase. */
    val core: String = "",
    /** A move ran or runs since the computer's Alma started. */
    val started: Boolean = false,
    val running: Boolean = false,
    val total: Int = 0,
    val done: Int = 0,
    val moved: Int = 0,
    val current: String = "",
    val skipped: List<Skipped> = emptyList(),
    val error: String = "",
    val finished: Boolean = false,
    /** The user asked: the computer moves each chat once it settles. */
    val auto: Boolean = false,
    /** Chats that won't move by themselves. */
    val stuck: List<Skipped> = emptyList(),
) {
    /** A chat that stayed in the old herdr, and why: "busy", "running",
     *  "unsupported" or "failed". */
    data class Skipped(val paneID: String, val title: String, val reason: String) {
        companion object {
            fun from(j: JsonValue): Skipped? {
                val pane = j["pane_id"]?.string ?: return null
                return Skipped(pane, j["title"]?.string ?: "", j["reason"]?.string ?: "failed")
            }
        }
    }

    /** Herdr Core can run on the computer. */
    val coreUsable: Boolean get() = core.isNotEmpty() && core != "unsupported"

    /** There is something to move and Herdr Core can run there. */
    val canStart: Boolean get() = !running && legacy > 0 && coreUsable

    /** How many chats will still move by themselves. */
    val waiting: Int get() = if (auto) maxOf(legacy - stuck.size, 0) else 0

    /** Every chat made it. */
    val allMoved: Boolean get() = started && finished && error.isEmpty() && legacy == 0

    /** The chats still left over: those that won't move by themselves once
     *  asked, else those the last move left. */
    val left: List<Skipped> get() = if (auto) stuck else skipped

    fun shown(closed: Boolean): Boolean {
        if (closed || !coreUsable) return false
        return running || legacy > 0 || (started && finished)
    }

    val title: String get() = when {
        running -> "Moving to Herdr Core… $done/$total"
        started && finished && error.isNotEmpty() -> "Couldn't move to Herdr Core"
        allMoved -> "Every chat is on Herdr Core"
        waiting > 0 -> "$waiting chats will move to Herdr Core"
        auto -> "${left.size} chats can't move to Herdr Core"
        started && finished -> "Moved $moved to Herdr Core"
        else -> "$legacy chats are on the old herdr"
    }

    val detail: String? get() = when {
        running -> current.ifEmpty { null }
        started && finished && error.isNotEmpty() -> error
        allMoved -> null
        waiting > 0 -> "Each moves once it has been idle for a few minutes."
        auto -> null
        started && finished && skipped.isNotEmpty() -> "${skipped.size} stayed; they can move once they're idle:"
        !started -> "Herdr Core fits each terminal to the window, and each chat reopens with its conversation. Moved chats leave the herdr TUI: in a terminal, run hc to attach to them."
        else -> null
    }

    /** The chats that stayed, listed under the title. */
    val showsLeft: Boolean get() = !running && !allMoved && (finished || auto) && left.isNotEmpty()

    /** The button: start, or move what is left. */
    val button: String? get() = when {
        auto || !canStart -> null
        started -> "Move the rest"
        else -> "Move to Herdr Core"
    }

    /** The same, as a move just asked for. */
    fun begun(): HerdrMigration = copy(started = true, running = true, done = 0, moved = 0, total = legacy, skipped = emptyList(), error = "", finished = false)

    companion object {
        fun from(j: JsonValue): HerdrMigration {
            val st = j["state"]?.takeIf { it is JsonValue.Obj }
            val base = HerdrMigration(
                legacy = j["legacy"]?.int ?: 0,
                core = j["core"]?.string ?: "",
                auto = j["auto"]?.bool ?: false,
                stuck = j["stuck"]?.array?.mapNotNull { Skipped.from(it) } ?: emptyList(),
            )
            if (st == null) return base
            return base.copy(
                started = true,
                running = st["running"]?.bool ?: false,
                total = st["total"]?.int ?: 0,
                done = st["done"]?.int ?: 0,
                moved = st["moved"]?.int ?: 0,
                current = st["current"]?.string ?: "",
                error = st["error"]?.string ?: "",
                finished = st["finished_at"]?.double != null,
                skipped = st["skipped"]?.array?.mapNotNull { Skipped.from(it) } ?: emptyList(),
            )
        }

        fun why(reason: String): String = when (reason) {
            "busy" -> "at work"
            "running" -> "running a program"
            "unsupported" -> "can't reopen its session"
            else -> "didn't move"
        }
    }
}

/** A chat that moved into Herdr Core: its old ids and its new ones. */
data class HerdrMoved(
    val fromPane: String, val fromTab: String, val fromWorkspace: String,
    val toPane: String, val toTab: String, val toWorkspace: String,
) {
    companion object {
        fun from(j: JsonValue): HerdrMoved? {
            val o = j["moved"] ?: return null
            val from = o["from_pane"]?.string?.takeIf { it.isNotEmpty() } ?: return null
            val to = o["to_pane"]?.string?.takeIf { it.isNotEmpty() } ?: return null
            return HerdrMoved(
                from, o["from_tab"]?.string ?: "", o["from_workspace"]?.string ?: "",
                to, o["to_tab"]?.string ?: "", o["to_workspace"]?.string ?: "",
            )
        }
    }
}
