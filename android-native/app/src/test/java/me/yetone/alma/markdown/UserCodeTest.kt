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

    @Test fun fenceIsABlockOfItsOwn() {
        assertEquals(listOf(UserCode.Part.Fence("line 0\nline 1\nline 2")), UserCode.parts("```\nline 0\nline 1\nline 2\n```"))
        assertEquals(
            listOf(UserCode.Part.Text("run:"), UserCode.Part.Fence("ls"), UserCode.Part.Text("`x` done")),
            UserCode.parts("run:\n```sh\nls\n```\n`x` done"),
        )
        assertEquals(listOf(UserCode.Part.Text("no fence, `x`")), UserCode.parts("no fence, `x`"))
        assertEquals(listOf(UserCode.Part.Fence("half")), UserCode.parts("```\nhalf"))
    }

    @Test fun windowsLineEnds() {
        assertEquals(
            listOf(
                UserCode.Part.Text("Sent from Windows:"),
                UserCode.Part.Fence("GET /api/threads/<id>\nDELETE /api/messages/<id>"),
                UserCode.Part.Text("`x` done"),
            ),
            UserCode.parts("Sent from Windows:\r\n```\r\nGET /api/threads/<id>\r\nDELETE /api/messages/<id>\r\n```\r\n`x` done"),
        )
        assertEquals(listOf(r("a\n", false), r("b", true), r("\nc", false)), UserCode.runs("a\r\n`b`\rc"))
    }
}
