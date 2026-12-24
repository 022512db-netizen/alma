// Codex's answer to a `/model` sent from the chat. Port of
// Agents/CodexModelSwitch.swift.

package me.yetone.alma.agents

import kotlinx.coroutines.delay

/** Codex takes `/model <id>` and `/model <id> --reasoning=<level>` as they
 *  are sent, so the chat stays where it is; bare `/model` opens its picker
 *  on the terminal. Its answer is written on its screen and never into the
 *  session, so the chat reads it there: a model it refused would otherwise
 *  look switched (X: @Tomyu_2034). */
object CodexModelSwitch {
    sealed class Answer {
        data class Changed(val words: String) : Answer()
        data class Refused(val words: String) : Answer()
    }

    private val SWITCH = Regex("""^/model\s+\S""")

    /** The command that switches at once, with what to switch to. */
    fun isSwitch(message: String): Boolean = SWITCH.containsMatchIn(message.trimStart())

    /** Codex's answers on its screen, oldest first; one that wraps is one line. */
    fun answers(screen: String): List<Answer> {
        val notes = ArrayList<String>()
        var open = false
        for (raw in screen.lineSequence()) {
            val line = raw.trim()
            if (line.startsWith("• ") || line.startsWith("■ ")) {
                notes.add(line)
                open = true
            } else if (line.isEmpty() || line.first() in "›>─╭│╰└⚠") {
                open = false
            } else if (open) {
                notes[notes.lastIndex] += " $line"
            }
        }
        return notes.mapNotNull { note ->
            val words = note.drop(2)
            when {
                note.startsWith("•") -> if (words.startsWith("Model changed to ")) Answer.Changed(words) else null
                words.startsWith("Model '") || words.startsWith("Unexpected argument") ||
                    "/model" in words || "easoning" in words -> Answer.Refused(words)
                else -> null
            }
        }
    }

    /** What Codex answered between two looks at its screen, whose first
     *  lines may have scrolled away by the second; null: nothing yet. */
    fun answer(before: String, after: String): Answer? {
        val old = answers(before)
        val new = answers(after)
        var kept = minOf(old.size, new.size)
        while (kept > 0 && old.takeLast(kept) != new.take(kept)) kept -= 1
        return new.drop(kept).lastOrNull()
    }

    /** Codex's words when it refused the command that [before] was read
     *  ahead of; null when it switched, or said nothing in a while (it may
     *  be drawing something else): nothing is claimed then. */
    suspend fun refusal(before: String, everyMs: Long = 400, looks: Int = 6, screen: suspend () -> String?): String? {
        repeat(looks) {
            delay(everyMs)
            val said = screen()?.let { answer(before, it) } ?: return@repeat
            return (said as? Answer.Refused)?.words
        }
        return null
    }
}
