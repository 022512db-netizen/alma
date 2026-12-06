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

        private val zh: Boolean get() = me.yetone.alma.support.L10n.chinese

        /** The descriptions in Chinese when the phone is, as iOS has them
         *  (zh-Hans.lproj/Localizable.strings). */
        private val zhWords = mapOf(
            "Summarize the conversation to free up context" to "压缩对话，腾出上下文",
            "Start a new conversation" to "开始新对话",
            "Choose the model" to "选择模型",
            "Review a pull request" to "审查 Pull Request",
            "Show how much context is used" to "查看上下文用量",
            "Resume an earlier conversation" to "继续之前的对话",
            "Review the current changes" to "审查当前改动",
            "Switch model for this session" to "切换本会话的模型",
            "Start a new session" to "开始新会话",
            "Clear the conversation context in place, keeping the session" to "清空对话上下文，保留会话",
            "Manually compact the session context" to "手动压缩会话上下文",
            "Summarize the session into a handoff document and compact in place" to "把会话总结成交接文档并就地压缩",
            "Resume a different session" to "切换到另一个会话",
            "Retry the last failed agent turn" to "重试上一轮失败的回合",
            "Toggle plan mode (agent plans before executing)" to "切换计划模式（先计划再执行）",
            "Toggle goal mode (persistent autonomous objective for this session)" to "切换目标模式（为本会话设定持续的自主目标）",
            "Ask a side question" to "问一个旁支问题",
            "Queue a message for after the agent yields" to "排一条消息，等 agent 停下后发送",
            "Toggle fast service" to "切换快速服务",
            "Show estimated context usage breakdown" to "查看上下文用量明细",
            "Show provider usage and limits" to "查看服务商用量和额度",
            "View or modify the agent's todo list" to "查看或修改 agent 的待办",
            "Rename the current session (omit title to generate)" to "重命名当前会话（不填标题则自动生成）",
            "Export session to HTML file" to "把会话导出为 HTML 文件",
            "Restart omp with the same launch flags, resuming this session" to "用相同参数重启 omp 并继续本会话",
            "Quit omp" to "退出 omp",
            "Select model" to "选择模型",
            "Set thinking level" to "设置思考强度",
            "Create a new fork from a previous user message" to "从之前的一条消息分叉出新会话",
            "Duplicate the current session at the current position" to "在当前位置复制本会话",
            "Show session info and stats" to "查看会话信息和统计",
            "Set session display name" to "设置会话名称",
            "Export the session" to "导出会话",
            "Reload extensions, skills, prompts and themes" to "重新加载扩展、技能、提示词和主题",
            "Quit pi" to "退出 pi",
        )

        private fun w(en: String): String = if (zh) zhWords[en] ?: en else en

        /** The agent's own commands people reach for most. */
        fun builtIn(agent: String?): List<AgentCommand> = when (agent) {
            "claude" -> listOf(
                AgentCommand("compact", w("Summarize the conversation to free up context")),
                AgentCommand("clear", w("Start a new conversation")),
                AgentCommand("model", w("Choose the model")),
                AgentCommand("review", w("Review a pull request")),
                AgentCommand("context", w("Show how much context is used")),
                AgentCommand("resume", w("Resume an earlier conversation")),
            )
            "codex" -> listOf(
                AgentCommand("compact", w("Summarize the conversation to free up context")),
                AgentCommand("new", w("Start a new conversation")),
                AgentCommand("model", w("Choose the model")),
                AgentCommand("review", w("Review the current changes")),
            )
            // pi's own (Discord: -。-); those that open a full-screen view in its TUI are left out.
            "pi" -> listOf(
                AgentCommand("model", w("Select model"), "<provider/model>"),
                AgentCommand("thinking", w("Set thinking level"), "<level>"),
                AgentCommand("new", w("Start a new session")),
                AgentCommand("resume", w("Resume a different session")),
                AgentCommand("compact", w("Manually compact the session context")),
                AgentCommand("fork", w("Create a new fork from a previous user message")),
                AgentCommand("clone", w("Duplicate the current session at the current position")),
                AgentCommand("session", w("Show session info and stats")),
                AgentCommand("name", w("Set session display name"), "<name>"),
                AgentCommand("export", w("Export the session"), "[path]"),
                AgentCommand("reload", w("Reload extensions, skills, prompts and themes")),
                AgentCommand("quit", w("Quit pi")),
            )
            // omp's own; those that open a full-screen view in its TUI are left out.
            "omp" -> listOf(
                AgentCommand("model", w("Switch model for this session")),
                AgentCommand("new", w("Start a new session")),
                AgentCommand("clear", w("Clear the conversation context in place, keeping the session")),
                AgentCommand("compact", w("Manually compact the session context")),
                AgentCommand("handoff", w("Summarize the session into a handoff document and compact in place"), "[focus instructions]"),
                AgentCommand("resume", w("Resume a different session"), "[session id]"),
                AgentCommand("retry", w("Retry the last failed agent turn")),
                AgentCommand("plan", w("Toggle plan mode (agent plans before executing)"), "[prompt]"),
                AgentCommand("goal", w("Toggle goal mode (persistent autonomous objective for this session)")),
                AgentCommand("btw", w("Ask a side question"), "[question]"),
                AgentCommand("queue", w("Queue a message for after the agent yields"), "<message>"),
                AgentCommand("fast", w("Toggle fast service")),
                AgentCommand("context", w("Show estimated context usage breakdown")),
                AgentCommand("usage", w("Show provider usage and limits")),
                AgentCommand("todo", w("View or modify the agent's todo list")),
                AgentCommand("rename", w("Rename the current session (omit title to generate)"), "[title]"),
                AgentCommand("export", w("Export session to HTML file"), "[path]"),
                AgentCommand("restart", w("Restart omp with the same launch flags, resuming this session")),
                AgentCommand("quit", w("Quit omp")),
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
