// A slash command the agent takes: a built-in one, or the user's own
// (GET /api/herdr/commands). Port of AgentCommand in Agents/AgentPaneView.swift.

package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue

data class AgentCommand(val name: String, val description: String, val hint: String? = null) {
    companion object {
        fun from(json: JsonValue): AgentCommand? {
            val name = json["name"]?.string ?: return null
            return AgentCommand(name, json["description"]?.string ?: "", json["hint"]?.string)
        }

        /** The agent's own commands people reach for most. */
        fun builtIn(agent: String?): List<AgentCommand> = when (agent) {
            "claude" -> listOf(
                AgentCommand("compact", "Summarize the conversation to free up context"),
                AgentCommand("clear", "Start a new conversation"),
                AgentCommand("model", "Choose the model"),
                AgentCommand("review", "Review a pull request"),
                AgentCommand("context", "Show how much context is used"),
                AgentCommand("resume", "Resume an earlier conversation"),
            )
            "codex" -> listOf(
                AgentCommand("compact", "Summarize the conversation to free up context"),
                AgentCommand("new", "Start a new conversation"),
                AgentCommand("model", "Choose the model"),
                AgentCommand("review", "Review the current changes"),
            )
            else -> emptyList()
        }

        /** Names starting with what was typed first, then names containing it. */
        fun matching(query: String, all: List<AgentCommand>): List<AgentCommand> {
            val q = query.lowercase()
            if (q.isEmpty()) return all
            val starts = all.filter { it.name.lowercase().startsWith(q) }
            val contains = all.filter { !it.name.lowercase().startsWith(q) && it.name.lowercase().contains(q) }
            return starts + contains
        }

        /** What follows a leading "/" while the command name is being typed. */
        fun slashQuery(text: String): String? {
            if (!text.startsWith("/") || text.any { it.isWhitespace() }) return null
            return text.drop(1)
        }
    }
}
