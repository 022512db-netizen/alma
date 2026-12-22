package me.yetone.alma.threads

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** The computer's thread groups in the phone's lists: a group's chats
 *  gather under one heading at its newest chat, and fold (Discord: Daniel);
 *  iOS ThreadGroupRowsTests. */
class ThreadGroupRowsTest {
    private fun t(id: String, group: String? = null, lead: String? = null): ChatThread {
        val meta = buildMap<String, Any?> {
            if (group != null) put("threadGroup", mapOf("id" to group, "name" to "G $group"))
            if (lead != null) put("leadParentId", lead)
        }
        return ChatThread.from(JsonValue.of("id" to id, "updatedAt" to "2026-01-01T00:00:00Z", "createdAt" to "2026-01-01T00:00:00Z", "metadata" to meta))!!
    }

    private fun describe(rows: List<GroupedRow>) = rows.map {
        when (it) {
            is GroupedRow.Header -> "[${it.group.id} ${it.count}${if (it.collapsed) " folded" else ""}]"
            is GroupedRow.Thread -> ">".repeat(it.item.depth + it.indent) + it.item.thread.id
        }
    }

    private fun rows(threads: List<ChatThread>, folded: (String) -> Boolean = { false }, openId: String? = null): List<String> {
        val n = gatherThreadGroups(ThreadGrouping.nested(threads))
        return describe(threadGroupRows(n, threadGroupCounts(n), folded, openId))
    }

    @Test fun groupGathersAtItsNewestChat() {
        assertEquals(listOf("a", "[g 2]", ">b", ">d", "c", "[h 1]", ">e"),
            rows(listOf(t("a"), t("b", "g"), t("c"), t("d", "g"), t("e", "h"))))
    }

    @Test fun foldedGroupKeepsTheOpenChat() {
        assertEquals(listOf("[g 2 folded]", ">d", "x"), rows(listOf(t("b", "g"), t("d", "g"), t("x")), { it == "g" }, "d"))
    }

    @Test fun leadChildrenMoveWithTheirLead() {
        assertEquals(listOf("x", "[g 2]", ">y", ">l", ">>k"), rows(listOf(t("x"), t("k", lead = "l"), t("y", "g"), t("l", "g"))))
    }

    @Test fun noGroupsLeavesTheListAlone() {
        assertEquals(listOf("a", "b"), rows(listOf(t("a"), t("b")), { true }))
    }
}
