// ALMA_DEV_CHAT_PLAY=1 (with ALMA_DEV_SCREEN=chat): the dev chat takes a turn
// a few seconds after it opens, through the events a computer sends: it
// thinks, searches, reads, runs a command, then its whole answer lands with
// the turn's end, as over the relay. `dm` makes the chat a bot's DM; `her`
// makes it Alma's own conversation, her answer streaming in before the end;
// `compact` compacts the conversation first, and nothing else. For
// looking at the reply notification's steps and at how an answer appears.

package me.yetone.alma.app

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import kotlinx.coroutines.delay
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.JsonValue
import java.time.Instant

/** The thread the dev chat shows: the dev computer's Writer when it plays a DM. */
internal fun devChatThreadId(): String = if (DevFlags.env("ALMA_DEV_CHAT_PLAY") == "dm") "t-writer" else "c2"

private const val ANSWER = "Two things changed. Gradle moved to 9.2, which drops the old variant API, so the signing step now reads its key from the new block.\n\n" +
    "The tests pass with both. " +
    "The archive step still stops on the SQLite framework: it has no slice for the new deployment target, and rebuilding it once fixes that for good. I can do it now if you like."

@Composable
internal fun DevChatPlay(app: AppModel) {
    val how = DevFlags.env("ALMA_DEV_CHAT_PLAY") ?: return
    LaunchedEffect(Unit) {
        val id = devChatThreadId()
        if (how == "dm") {
            app.devUseBackend(me.yetone.alma.personal.DevBotBackend())
            app.bots.refresh(app.api)
        }
        fun send(type: String, vararg data: Pair<String, Any?>) = app.handleForTesting(ThreadEvent.local(type, JsonValue.of("threadId" to id, *data)))
        fun row(type: String, mid: String, role: String, parts: List<Map<String, Any?>>) = send(
            type, "id" to mid, "createdAt" to Instant.now().toString(), "message" to mapOf("role" to role, "parts" to parts),
        )
        fun tool(call: String, name: String, input: Map<String, String>, done: Boolean) = mapOf(
            "type" to "tool-$name", "toolCallId" to call, "state" to if (done) "output-available" else "input-available", "input" to input,
        ) + if (done) mapOf("output" to "ok") else emptyMap()
        delay(5_000)
        row("message_added", "pu", "user", listOf(mapOf("type" to "text", "text" to "What changed in the build since Friday?")))
        if (how == "compact") {
            send("context_compaction_started", "messageCount" to 40)
            delay(12_000)
            send("context_compacted", "success" to true, "originalTokens" to 180_000, "compactedTokens" to 12_000)
        }
        send("thread_generating", "id" to id, "isGenerating" to true)
        delay(3_000)
        if (how == "compact") return@LaunchedEffect
        val steps = listOf(
            Triple("p1", "WebSearch", mapOf("query" to "gradle 9 release notes")),
            Triple("p2", "Read", mapOf("file_path" to "/Users/dev/app/build.gradle.kts")),
            Triple("p3", "Bash", mapOf("command" to "./gradlew test", "description" to "Run the unit tests")),
        )
        row("message_added", "pa", "assistant", emptyList())
        for (i in steps.indices) {
            row("message_updated", "pa", "assistant", steps.take(i + 1).mapIndexed { k, s -> tool(s.first, s.second, s.third, done = k < i) })
            delay(4_000)
        }
        val worked = steps.map { tool(it.first, it.second, it.third, done = true) }
        row("message_updated", "pa", "assistant", worked)
        delay(3_000)
        if (how == "her") for (n in 1..12) {
            row("message_updated", "pa", "assistant", worked + mapOf("type" to "text", "state" to "streaming", "text" to ANSWER.take(n * 24)))
            delay(250)
        }
        row("message_updated", "pa", "assistant", worked + mapOf(
            "type" to "text", "state" to "done",
            "text" to ANSWER,
        ))
        send("thread_generating", "id" to id, "isGenerating" to false)
    }
}
