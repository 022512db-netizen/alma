// An agent's AskUserQuestion in its chat: the questions and what was
// chosen, drawn as Alma's own chat draws one (AnsweredQuestionCard), on a
// line of its own rather than folded into the steps around it. Port of
// Agents/AgentAsk.swift (the desktop's hdc_ask.go).

package me.yetone.alma.agents

import me.yetone.alma.chat.Part
import me.yetone.alma.chat.PartKind
import me.yetone.alma.chat.questionToolNames
import me.yetone.alma.support.JsonValue

val HerdrToolCall.isAsk: Boolean get() = name in questionToolNames

/** The call as Alma's chat holds a question; null when it has no
 *  questions, or its result reads as none of Claude Code's answers (it
 *  stays an ordinary tool card then). */
val HerdrToolCall.askPart: Part?
    get() {
        if (!isAsk) return null
        val questions = input["questions"]?.array
        if (questions.isNullOrEmpty()) return null
        val base = Part(
            kind = PartKind.Tool,
            toolName = "AskUserQuestion",
            toolCallId = "herdr:$id",
            input = JsonValue.Obj(input),
            state = "input-available",
        )
        val result = (result ?: "").trim()
        if (isError) return base.copy(state = "output-error", errorText = result)
        // No result yet: still waiting on the person, whatever herdr says.
        if (result.isEmpty()) return base
        val texts = questions.mapNotNull { it["question"]?.string ?: it.string }
        val answers = askAnswers(result, texts)
        if (answers.isEmpty() && !result.startsWith("The user did not answer")) return null
        return base.copy(
            state = "output-available",
            output = JsonValue.Obj(mapOf("answers" to JsonValue.Obj(answers.mapValues { JsonValue.Str(it.value) }))),
        )
    }

/** Claude Code's answers read back out of the text the call got:
 *  `"<question>"="<answer>"`, some with a preview or notes after, joined by
 *  ", " inside a sentence ("Your questions have been answered: … . You can
 *  now continue …"). */
fun askAnswers(result: String, questions: List<String>): Map<String, String> {
    val out = linkedMapOf<String, String>()
    var at = 0
    questions.forEachIndexed { i, q ->
        val k = result.indexOf("\"$q\"=\"", at)
        if (k < 0) return@forEachIndexed
        val start = k + q.length + 4
        var end = -1
        fun take(sep: String) {
            val j = result.indexOf(sep, start)
            if (j >= 0 && (end < 0 || j < end)) end = j
        }
        take("\" selected preview:")
        take("\" notes: ")
        for (next in questions.drop(i + 1)) take("\", \"$next\"=")
        for (tail in listOf("\". You can now continue", "\". Read the answers", "\". They also wrote", "\". Call ")) take(tail)
        if (end < 0) end = result.lastIndexOf('"').takeIf { it >= start } ?: -1
        if (end < 0) return@forEachIndexed
        out[q] = result.substring(start, end)
        at = end
    }
    return out
}
