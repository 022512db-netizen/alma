package me.yetone.alma.markdown

import org.junit.Assert.assertEquals
import org.junit.Test

/** Code in a message you typed reads as code in its bubble (Discord: humorce). */
class UserCodeTest {
    private fun r(text: String, code: Boolean) = UserCode.Run(text, code)

    @Test fun fenceAndInlineCode() {
        assertEquals(
            listOf(r("hello world!", true), r("\n", false), r("hello world!", true), r("\nWhat is these?", false)),
            UserCode.runs("```\nhello world!\n```\n`hello world!`\nWhat is these?"),
        )
    }

    @Test fun plainTextIsOneRun() {
        assertEquals(listOf(r("no code here", false)), UserCode.runs("no code here"))
        assertEquals(listOf(r("the (`) key", false)), UserCode.runs("the (`) key"))
    }

    @Test fun fenceKeepsItsLinesAndLanguageLineGoes() {
        assertEquals(
            listOf(r("run:\n", false), r("ls -la\ncd ~/a", true), r("\ndone", false)),
            UserCode.runs("run:\n```sh\nls -la\ncd ~/a\n```\ndone"),
        )
    }

    @Test fun unclosedFenceIsCodeToTheEnd() {
        assertEquals(listOf(r("half", true)), UserCode.runs("```\nhalf"))
    }
}
