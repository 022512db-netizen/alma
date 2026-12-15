package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ReferenceScopeTest {
    private val kinds = listOf(
        ReferenceKindInfo(
            kind = "agent",
            label = "Subagent",
            prefixes = listOf("agent", "subagent", "sub", "a", "子代理", "子agent", "サブエージェント", "субагент"),
            order = 40,
            scope = "global",
            available = true,
        ),
        ReferenceKindInfo(
            kind = "task",
            label = "Task",
            prefixes = listOf("task", "run", "子任务"),
            order = 45,
            scope = "global",
            available = true,
        ),
        ReferenceKindInfo(
            kind = "file",
            label = "File",
            prefixes = listOf("file", "f", "文件"),
            order = 10,
            scope = "project",
            available = true,
        ),
    )

    @Test fun subagentPrefixesAndFullWidthColon() {
        val s1 = ReferenceScope("subagent:Explore", kinds)
        assertEquals("agent", s1.kind?.kind)
        assertEquals("Explore", s1.text)
        assertTrue(s1.matchingKinds.isEmpty())

        val s2 = ReferenceScope("子代理：coder", kinds)
        assertEquals("agent", s2.kind?.kind)
        assertEquals("coder", s2.text)

        val s3 = ReferenceScope("task:run1", kinds)
        assertEquals("task", s3.kind?.kind)
        assertEquals("run1", s3.text)
    }

    @Test fun matchingKindsWithoutColon() {
        val sub = ReferenceScope("sub", kinds)
        assertNull(sub.kind)
        assertEquals("sub", sub.text)
        assertEquals(listOf("agent"), sub.matchingKinds.map { it.kind })

        val zh = ReferenceScope("子代", kinds)
        assertEquals(listOf("agent"), zh.matchingKinds.map { it.kind })

        val ordinary = ReferenceScope("alice", kinds)
        assertNull(ordinary.kind)
        assertTrue(ordinary.matchingKinds.isEmpty())
    }

    @Test fun emailDoesNotTriggerAt() {
        assertNull(ComposerTrigger.detect("send to alice@example.com"))
        assertEquals(ComposerTrigger.At("Explore", 4), ComposerTrigger.detect("ask @Explore"))
    }
}
