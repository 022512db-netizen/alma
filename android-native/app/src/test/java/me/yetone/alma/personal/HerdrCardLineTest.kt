package me.yetone.alma.personal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** `alma herdr card --pane P` prints the line with no verb, for a chat that may be busy (port of HerdrCardLineTests.swift). */
class HerdrCardLineTest {
    @Test fun cardOnlyLineIsACard() {
        val out = listOf(
            "✅ Herdr chat: w2:p7J [claude] in \"alma\" — Fix login timeout",
            "Status: working — Editing auth.ts",
            "\u001B[32m✅ Herdr chat:\u001B[0m w2:p7J [claude] in \"alma\" — Fix login timeout",
        ).joinToString("\n")
        assertEquals(listOf(HerdrChatMade("w2:p7J", "claude", "alma", reused = true, shown = true)), HerdrChatMade.parse(out))
        val remote = HerdrChatMade.parse("✅ Herdr chat: w1:p3 [codex] in \"game\" on \"Home PC\" (0123456789abcdef) — Bake")
        assertEquals("w1:p3", remote.single().paneID)
        assertTrue(remote.single().shown)
        assertEquals(emptyList<HerdrChatMade>(), HerdrChatMade.parse("Herdr chat · alma · 2m ago — fix it"))
    }

    @Test fun newAndSendLinesStayAsTheyWere() {
        assertEquals(listOf(HerdrChatMade("w2:p31", "claude", "alma", reused = false)), HerdrChatMade.parse("✅ Herdr chat started: w2:p31 [claude] in \"alma\""))
        assertEquals(listOf(HerdrChatMade("w1:p2", "pi", "Eragon_s", reused = true)), HerdrChatMade.parse("Herdr chat continued: w1:p2 [pi] in \"Eragon_s\""))
    }
}
