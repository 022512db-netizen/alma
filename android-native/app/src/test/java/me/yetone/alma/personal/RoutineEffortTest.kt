package me.yetone.alma.personal

import me.yetone.alma.chat.ModelInfo
import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

class RoutineEffortTest {
    @Test fun parsesModelAndReasoningEffortFromPayload() {
        val withEffort = Routine.from(
            JsonValue.parse(
                """{"id":"j1","name":"Digest","scheduleType":"cron","schedule":"0 9 * * *","enabled":true,"runCount":2,"payload":{"agentTurn":"Summarize","model":"openai:gpt-5","reasoningEffort":"high"}}""",
            )!!,
        )!!
        assertEquals("openai:gpt-5", withEffort.model)
        assertEquals("high", withEffort.reasoningEffort)

        val blank = Routine.from(
            JsonValue.parse(
                """{"id":"j2","name":"Auto","scheduleType":"every","schedule":"1h","enabled":true,"runCount":0,"payload":{"agentTurn":"Check","model":" ","reasoningEffort":""}}""",
            )!!,
        )!!
        assertNull(blank.model)
        assertNull(blank.reasoningEffort)
    }

    @Test fun effortOptionsRespectModelLevelsOrFallBackToCanonical() {
        val models = listOf(
            ModelInfo("deepseek", "DeepSeek", "deepseek-v4", "DeepSeek V4", reasoning = true, vision = false, reasoningLevels = listOf("low", "high", "max")),
        )
        val deepseekRoutine = Routine(
            id = "j1", name = "DS", kind = Routine.Kind.Cron, schedule = "0 9 * * *",
            enabled = true, prompt = "go", timezone = null, lastRunAt = null, lastRunResult = null, runCount = 0,
            model = "deepseek:deepseek-v4", reasoningEffort = "high",
        )
        assertEquals(listOf("off", "low", "high", "max"), routineEffortOptions(deepseekRoutine, models))

        val unlistedEffort = deepseekRoutine.copy(reasoningEffort = "xhigh")
        assertEquals(listOf("off", "low", "high", "max", "xhigh"), routineEffortOptions(unlistedEffort, models))

        val autoModelRoutine = deepseekRoutine.copy(model = null, reasoningEffort = null)
        assertEquals(ROUTINE_EFFORT_LEVELS, routineEffortOptions(autoModelRoutine, models))
    }
}
