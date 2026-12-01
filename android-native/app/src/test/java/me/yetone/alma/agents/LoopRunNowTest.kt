package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** An open /loop card's Run now sends the loop's task, never `/loop …` again. */
class LoopRunNowTest {
    @Test fun taskWithoutTheInterval() {
        assertEquals("/babysit-prs", SlashCommand.parse("/loop 5m /babysit-prs")?.runNow)
        assertEquals("check the deploy", SlashCommand.parse("/loop 2h check the deploy")?.runNow)
        assertEquals("追踪一下所有的赞助邮件\n\n当然，下线之前要先跟我说一声。", SlashCommand.parse("/loop 追踪一下所有的赞助邮件\n\n当然，下线之前要先跟我说一声。")?.runNow)
    }

    @Test fun onlyLoopsWithATask() {
        assertNull(SlashCommand.parse("/loop")?.runNow)
        assertNull(SlashCommand.parse("/loop 10m")?.runNow)
        assertNull(SlashCommand.parse("/review the diff")?.runNow)
    }
}
