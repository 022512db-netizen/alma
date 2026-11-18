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
            // omp's own; those that open a full-screen view in its TUI are left out.
            "omp" -> listOf(
                AgentCommand("model", "Switch model for this session"),
                AgentCommand("new", "Start a new session"),
                AgentCommand("clear", "Clear the conversation context in place, keeping the session"),
                AgentCommand("compact", "Manually compact the session context"),
                AgentCommand("handoff", "Summarize the session into a handoff document and compact in place", "[focus instructions]"),
                AgentCommand("resume", "Resume a different session", "[session id]"),
                AgentCommand("retry", "Retry the last failed agent turn"),
                AgentCommand("plan", "Toggle plan mode (agent plans before executing)", "[prompt]"),
                AgentCommand("goal", "Toggle goal mode (persistent autonomous objective for this session)"),
                AgentCommand("btw", "Ask a side question", "[question]"),
                AgentCommand("queue", "Queue a message for after the agent yields", "<message>"),
                AgentCommand("fast", "Toggle fast service"),
                AgentCommand("context", "Show estimated context usage breakdown"),
                AgentCommand("usage", "Show provider usage and limits"),
                AgentCommand("todo", "View or modify the agent's todo list"),
                AgentCommand("rename", "Rename the current session (omit title to generate)", "[title]"),
                AgentCommand("export", "Export session to HTML file", "[path]"),
                AgentCommand("restart", "Restart omp with the same launch flags, resuming this session"),
                AgentCommand("quit", "Quit omp"),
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
