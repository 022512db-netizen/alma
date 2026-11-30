package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.L10n
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test
import java.io.File

/** The files an agent's `alma send` calls sent: server-go/internal/herdr/sent_test.go's table, read on the phone. */
class HerdrSentTest {
    @Test fun sentFiles() {
        for ((cmd, want) in listOf(
            """alma send file "/tmp/a b.pdf" "cap"""" to listOf("/tmp/a b.pdf"),
            """alma send photo /tmp/x.png && alma send file '/tmp/y.zip'""" to listOf("/tmp/x.png", "/tmp/y.zip"),
            // The computer expands ~ itself.
            """~/.local/bin/alma send file ~/Downloads/r.pdf""" to listOf("~/Downloads/r.pdf"),
            """alma send file relative.pdf""" to emptyList(),
            """echo alma send file /tmp/a.pdf""" to emptyList(),
            """alma send text hello""" to emptyList(),
            """alma send file --chat c1 /tmp/a.pdf""" to listOf("/tmp/a.pdf"),
            // Further cases of the same reading.
            """cd /x && alma send file "/Users/me/out/报告 (v2).pdf" "the report"""" to listOf("/Users/me/out/报告 (v2).pdf"),
            """alma send file /tmp/a.pdf; /opt/bin/alma send video /tmp//b/../c.mp4""" to listOf("/tmp/a.pdf", "/tmp/c.mp4"),
            "alma send image /tmp/a\\ b.png\nalma send doc --text 'hi there' /tmp/d.docx" to listOf("/tmp/a b.png", "/tmp/d.docx"),
            """alma send file "/tmp/q\"uote.pdf"""" to listOf("/tmp/q\"uote.pdf"),
            """git log | alma send file /tmp/log.txt""" to listOf("/tmp/log.txt"),
            """xalma send file /tmp/a.pdf""" to emptyList(),
            """alma send file""" to emptyList(),
        )) {
            assertEquals(cmd, want, HerdrSent.files(cmd))
        }
    }

    @Test fun widget() {
        assertEquals(
            listOf(HerdrSent.Sent("/tmp/w/sales.html", true, "Q3 sales"), HerdrSent.Sent("/tmp/r.pdf")),
            HerdrSent.sends("alma send widget \"/tmp/w/sales.html\" Q3 sales && alma send file /tmp/r.pdf"),
        )
        assertEquals(listOf("/tmp/w/chart.html"), HerdrSent.files("alma send widget '/tmp/w/chart.html'"))
    }

    @Test fun shellWords() {
        assertEquals(listOf("a", "&&", "b c", "|", "d", ";", "e", "||", "f", "&", "g"), HerdrSent.shellWords("""a&&"b c"|d;e || f & g"""))
        assertEquals(listOf("one", "two"), HerdrSent.shellWords("one \\\ntwo"))
        assertEquals(listOf("""a\b""", "c\$d"), HerdrSent.shellWords("""'a\b' "c\${'$'}d""""))
    }

    private fun tool(cmd: String, done: Boolean = true, isError: Boolean = false, name: String = "Bash") =
        HerdrToolCall("t", name, null, mapOf("command" to JsonValue.Str(cmd)), null, emptyList(), isError, done)

    @Test fun onlyFinishedSuccessfulShellCalls() {
        assertEquals(listOf("/tmp/a.pdf"), HerdrSent.files(tool("alma send file /tmp/a.pdf")))
        assertEquals(emptyList<String>(), HerdrSent.files(tool("alma send file /tmp/a.pdf", done = false)))
        assertEquals(emptyList<String>(), HerdrSent.files(tool("alma send file /tmp/a.pdf", isError = true)))
        assertEquals(emptyList<String>(), HerdrSent.files(tool("alma send file /tmp/a.pdf", name = "exec_command")))
    }

    @Test fun routeAndCard() {
        assertEquals("/api/herdr/sent?pane=p%201&path=/Users/me/a%20b.pdf", HerdrSent.url("p 1", "/Users/me/a b.pdf"))
        assertEquals("/api/herdr/sent?pane=p1&path=~/Downloads/r.pdf", HerdrSent.url("p1", "~/Downloads/r.pdf"))
        assertEquals("报告 (v2).pdf", HerdrSent.name("/Users/me/out/报告 (v2).pdf"))
        assertEquals(true, HerdrSent.isImage("/tmp/x.PNG"))
        assertEquals(false, HerdrSent.isImage("/tmp/x.pdf"))
        assertEquals("Update Alma on your computer to do this from here.", HerdrSent.failure(404, "Route not found"))
        assertEquals("No longer on the computer", HerdrSent.failure(404, null))
        assertEquals("Too large to open here", HerdrSent.failure(413, null))
        val t = L10n.Table().apply {
            for (f in listOf("zh-Hans.strings", "zh-Hans.android.strings")) load(File("src/main/assets/l10n/$f").readText())
        }
        for (s in listOf(404 to null, 404 to "Route not found", 413 to null, 500 to null).map { HerdrSent.failure(it.first, it.second) }) {
            assertNotNull("untranslated: $s", t.lookup(s))
        }
    }
}
