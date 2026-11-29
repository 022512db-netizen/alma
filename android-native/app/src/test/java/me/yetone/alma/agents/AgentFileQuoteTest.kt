package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

/** A passage of a file in an agent's folder, picked in its Files preview:
 *  the lines it covers, Quote as the desktop's dock sends it, and Add as
 *  Reference's tile. Mirrors iOS's AgentFileQuoteTests. */
class AgentFileQuoteTest {
    private val notes = "# Release notes\n\nRun the hard labor skill before shipping a build.\n\nKeep the changelog short.\n"

    private fun lines(s: String): Pair<Int, Int> {
        val at = notes.indexOf(s)
        return AgentFileQuote.lines(notes, at, at + s.length)
    }

    @Test fun lines() {
        assertEquals(3 to 3, lines("Run the hard labor"))
        // A trailing line break is not the next line.
        assertEquals(5 to 5, lines("Keep the changelog short.\n"))
        assertEquals(3 to 5, lines("build.\n\nKeep"))
        assertEquals(1 to 1, lines("# Release"))
    }

    @Test fun quoteReadsAsTheDesktopSendsIt() {
        val q = AgentFileQuote(AgentFileQuote.Kind.Quote, "NOTES.md", 3, 3, "Run the hard labor skill before shipping a build.")
        val quote = q.agentQuote("p3")
        assertEquals("p3", quote.cite.threadId)
        // A file's passage has no message to jump to.
        assertEquals("", quote.cite.messageId)
        assertEquals(
            "> Run the hard labor skill before shipping a build.\n>\n> — NOTES.md:3\n\nWhy before shipping?",
            HerdrQuote.compose(quote.text, "Why before shipping?"),
        )
    }

    @Test fun referenceTile() {
        val one = AgentFileQuote(AgentFileQuote.Kind.Reference, "docs/NOTES.md", 5, 5, "Keep the changelog short.")
        assertEquals("docs/NOTES.md:5", one.place)
        assertEquals("NOTES.md L5", one.tileName)
        val span = AgentFileQuote(AgentFileQuote.Kind.Reference, "SKILL.md", 158, 160, "…")
        assertEquals("SKILL.md:158-160", span.place)
        assertEquals("SKILL.md L158-160", span.tileName)
    }

    /** Add to Chat in the Files list: "@path " as the desktop dock's
     *  Mention in chat puts it in the Herdr composer. */
    @Test fun mention() {
        assertEquals("src/", AgentFileQuote.mention("src", isDirectory = true).path)
        assertEquals("README.md", AgentFileQuote.mention("README.md", isDirectory = false).path)
        assertEquals(AgentFileQuote.Kind.Mention, AgentFileQuote.mention("README.md", isDirectory = false).kind)
        assertEquals("@README.md ", AgentFileQuote.mentioning("README.md", ""))
        assertEquals("look at @README.md ", AgentFileQuote.mentioning("README.md", "look at"))
        assertEquals("look at @src/ ", AgentFileQuote.mentioning("src/", "look at "))
        assertEquals("a\n@\"My Notes.md\" ", AgentFileQuote.mentioning("My Notes.md", "a\n"))
    }
}
