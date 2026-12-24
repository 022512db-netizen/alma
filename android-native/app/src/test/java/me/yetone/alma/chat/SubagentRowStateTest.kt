package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

class SubagentRowStateTest {
    private fun call(state: String, output: JsonValue, errorText: String? = null) =
        SubagentCall(Part(kind = PartKind.Tool, toolName = "Task", toolCallId = "c1", state = state, output = output, errorText = errorText))

    private val background = call("output-available", JsonValue.of("status" to "running", "taskId" to "t1"))
    private val foreground = call("output-available", JsonValue.of("result" to "done"))

    @Test fun aFinishedBackgroundAgentStopsSpinning() {
        assertEquals(SubagentRowState.Done, subagentRowState(background, false, SubagentTaskStatus("completed", "ok", null), false))
        assertEquals(SubagentRowState.Failed, subagentRowState(background, true, SubagentTaskStatus("failed", null, "x"), false))
        assertEquals(SubagentRowState.Stopped, subagentRowState(background, false, SubagentTaskStatus("cancelled", null, null), false))
    }

    @Test fun aBackgroundAgentRunsUntilTheRegistrySaysOtherwise() {
        assertEquals(SubagentRowState.Running, subagentRowState(background, false, null, false))
        assertEquals(SubagentRowState.Running, subagentRowState(background, false, SubagentTaskStatus("running", null, null), false))
        assertEquals(SubagentRowState.Stopped, subagentRowState(background, false, null, true))
    }

    @Test fun foregroundCallsKeepTheirOwnState() {
        assertEquals(SubagentRowState.Done, subagentRowState(foreground, true, null, false))
        assertEquals(SubagentRowState.Running, subagentRowState(call("input-available", JsonValue.Null), true, null, false))
        assertEquals(SubagentRowState.Stopped, subagentRowState(call("input-available", JsonValue.Null), false, null, false))
        assertEquals(SubagentRowState.Interrupted, subagentRowState(call("output-error", JsonValue.Null, "Interrupted (app restarted)"), false, null, false))
    }

    /** The Task call answers fine while its agent failed (Discord: watsonldac). */
    @Test fun aFailedAgentIsNotDone() {
        val failed = call("output-available", JsonValue.of("status" to "failed", "taskId" to "t1", "error" to "no model"))
        assertEquals(SubagentRowState.Failed, subagentRowState(failed, false, null, false))
        assertEquals(SubagentRowState.Failed, subagentRowState(failed, true, null, false))
        val stopped = call("output-available", JsonValue.of("status" to "failed", "taskId" to "t1", "error" to "Generation stopped"))
        assertEquals(SubagentRowState.Stopped, subagentRowState(stopped, false, null, false))
    }

    @Test fun onlyUnsettledBackgroundAgentsArePolled() {
        val other = call("output-available", JsonValue.of("status" to "running", "task_id" to "t2"))
        val calls = listOf(background, foreground, other, background)
        assertEquals(listOf("t1", "t2"), subagentTasksToPoll(calls, emptyMap(), emptySet()))
        assertEquals(listOf("t2"), subagentTasksToPoll(calls, mapOf("t1" to SubagentTaskStatus("completed", null, null)), emptySet()))
        assertEquals(listOf("t1"), subagentTasksToPoll(calls, mapOf("t1" to SubagentTaskStatus("running", null, null)), setOf("t2")))
    }

    @Test fun stoppedAndInterruptedCallsCanResume() {
        val stoppedByErrorText = call("output-error", JsonValue.Null, "Generation stopped")
        assertEquals(true, stoppedByErrorText.stopped)
        assertEquals(false, stoppedByErrorText.interrupted)
        assertEquals(true, stoppedByErrorText.canResume)

        val stoppedByOutput = call("output-available", JsonValue.of("error" to "Generation stopped", "taskId" to "t1"))
        assertEquals(true, stoppedByOutput.stopped)
        assertEquals(true, stoppedByOutput.canResume)

        val restarted = call("output-error", JsonValue.Null, "Interrupted (app restarted)")
        assertEquals(true, restarted.interrupted)
        assertEquals(true, restarted.canResume)

        val normalError = call("output-error", JsonValue.Null, "network timeout")
        assertEquals(false, normalError.canResume)
    }

    @Test fun asyncLaunchAndInitialRunningAvoidPrematureDone() {
        val asyncFlag = SubagentCall(
            Part(
                kind = PartKind.Tool,
                toolName = "Task",
                toolCallId = "c2",
                state = "output-available",
                output = JsonValue.Str("launched"),
                raw = JsonValue.of("asyncAgentLaunched" to true),
            )
        )
        assertEquals(true, asyncFlag.isAsyncLaunch)
        assertEquals(SubagentRowState.Running, subagentRowState(asyncFlag, true, null, false))
        assertEquals(SubagentRowState.Done, subagentRowState(asyncFlag, false, null, false))
        assertEquals(true, asyncFlag.initialRunning(true))
        assertEquals(false, asyncFlag.initialRunning(false))

        val asyncBlocks = call(
            "output-available",
            JsonValue.Arr(listOf(JsonValue.of("type" to "text", "text" to "Async agent launched successfully.")))
        )
        assertEquals(true, asyncBlocks.isAsyncLaunch)
        assertEquals(SubagentRowState.Running, subagentRowState(asyncBlocks, true, null, false))

        val asyncStatus = call("output-available", JsonValue.of("status" to "async_launched", "agentId" to "a1"))
        assertEquals(true, asyncStatus.isBackground)
        assertEquals(true, asyncStatus.isAsyncLaunch)
        assertEquals(SubagentRowState.Running, subagentRowState(asyncStatus, true, null, false))
        assertEquals(SubagentRowState.Done, subagentRowState(asyncStatus, false, null, false))
        assertEquals(emptyList<String>(), subagentTasksToPoll(listOf(asyncStatus), emptyMap(), emptySet()))

        // Native background task with taskId is immediately running before model poll settles.
        assertEquals(true, background.initialRunning(false))
        assertEquals(true, background.isActiveInTurn)

        // Completed output containing "Async agent launched" text is NOT treated as async launch.
        val done = call("output-available", JsonValue.of("status" to "completed", "result" to "Async agent launched successfully."))
        assertEquals(false, done.isAsyncLaunch)
        assertEquals(SubagentRowState.Done, subagentRowState(done, true, null, false))
    }
}
