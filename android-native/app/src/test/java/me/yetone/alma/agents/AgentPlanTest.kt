package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The plan's pill and the edit waiting for approval, as data. Mirrors
 *  iOS's HerdrChatDesignTests. */
class AgentPlanTest {
    private fun tool(id: String, name: String, vararg input: Pair<String, Any?>, done: Boolean = true) =
        HerdrChatItem(
            id, HerdrChatItem.Kind.Tool, null, emptyList(),
            HerdrToolCall("k$id", name, null, input.associate { it.first to JsonValue.wrap(it.second) }, null, emptyList(), false, done),
            false,
        )

    @Test fun planIsTheLatestTodoWrite() {
        val items = listOf(
            tool("1", "TodoWrite", "todos" to listOf(mapOf("content" to "old", "status" to "pending"))),
            tool("2", "Bash", "command" to "ls"),
            tool(
                "3", "TodoWrite",
                "todos" to listOf(
                    mapOf("content" to "Reproduce", "status" to "completed"),
                    mapOf("content" to "Fix", "status" to "in_progress"),
                    mapOf("content" to "Test", "status" to "pending"),
                ),
            ),
            tool("4", "Read", "file_path" to "/a"),
        )
        val plan = AgentPlan.latest(items)
        assertEquals(listOf("Reproduce", "Fix", "Test"), plan?.steps?.map { it.text })
        assertEquals(1, plan?.done)
        assertEquals("Fix", plan?.current?.text)
    }

    @Test fun planReadsCodexUpdatePlan() {
        val items = listOf(tool("1", "update_plan", "plan" to listOf(mapOf("step" to "A", "status" to "completed"), mapOf("step" to "B", "status" to "completed"))))
        val plan = AgentPlan.latest(items)
        assertEquals(2, plan?.done)
        assertEquals(2, plan?.steps?.size)
        assertNull(plan?.current)
    }

    @Test fun noPlanWithoutATodoTool() {
        assertNull(AgentPlan.latest(listOf(tool("1", "Bash", "command" to "ls"))))
    }

    @Test fun planReadsAgyUpdateStepsAndSkipsInFlightEmptyOrError() {
        val errored = HerdrChatItem(
            "e1", HerdrChatItem.Kind.Tool, null, emptyList(),
            HerdrToolCall("ke1", "TodoWrite", null, mapOf("todos" to JsonValue.wrap(emptyList<Any>())), null, emptyList(), true, true),
            false,
        )
        val items = listOf(
            tool(
                "1", "update_steps",
                "steps" to listOf(
                    mapOf("title" to "Inspect", "status" to "done"),
                    mapOf("title" to "Implement", "status" to "in_progress", "activeForm" to "Implementing"),
                ),
            ),
            tool("2", "TodoWrite", "todos" to emptyList<Any>(), done = false),
            errored,
        )
        val plan = AgentPlan.latest(items)
        assertNotNull(plan)
        assertEquals(listOf("Inspect", "Implement"), plan?.steps?.map { it.text })
        assertEquals(1, plan?.done)
        assertEquals("Implementing", plan?.current?.activeForm)
        assertFalse(plan?.allDone ?: true)

        val donePlan = AgentPlan(listOf(AgentPlan.Step("Inspect", "completed"), AgentPlan.Step("Implement", "completed")))
        assertTrue(donePlan.allDone)
        assertNotEquals(plan?.signature, donePlan.signature)

        val clearedItems = items + tool("3", "TodoWrite", "todos" to emptyList<Any>(), done = true)
        val extracted = AgentPlan.extract(clearedItems)
        assertNotNull(extracted)
        assertTrue(extracted!!.isEmpty())
        assertNull(AgentPlan.latest(clearedItems))
    }

    @Test fun pendingEditIsTheLastFileChange() {
        val calls = listOf("Bash", "Edit", "Read", "Write", "Grep").mapIndexedNotNull { i, n -> tool("$i", n, done = false).tool }
        assertEquals("Write", PendingEdit.of(calls)?.name)
        assertNull(PendingEdit.of(calls.filter { it.name == "Bash" }))
    }
}
