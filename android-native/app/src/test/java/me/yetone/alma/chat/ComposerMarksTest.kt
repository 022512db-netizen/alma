package me.yetone.alma.chat

import me.yetone.alma.agents.AgentCommand
import org.junit.Assert.assertEquals
import org.junit.Test

/** Links, commands and mentions drawn as one piece in the composers (Discord: lxcontract, ɴᴇᴋᴏ). */
class ComposerMarksTest {
    private fun links(text: String) = ComposerMarks.links(text).map { text.substring(it.start, it.host) to text.substring(it.host, it.end) }

    private fun shown(text: String, pieces: List<ComposerMarks.Mark> = emptyList()): Pair<String, List<String>> {
        val s = ComposerMarks.shown(text, pieces)
        // The edits, applied as the field applies them, give the shown text.
        val b = StringBuilder(text)
        for (e in s.edits.asReversed()) b.replace(e.start, e.end, e.with)
        assertEquals(s.text, b.toString())
        return s.text to s.marks.map { s.text.substring(it.host, it.end) }
    }

    @Test fun aLinkLosesItsSchemeAndTheSentencesPunctuation() {
        assertEquals(listOf("https://" to "github.com/a/b"), links("看下 https://github.com/a/b。"))
        assertEquals(listOf("http://" to "localhost:3000/x"), links("(http://localhost:3000/x)"))
        assertEquals(listOf("https://" to "a.dev", "https://" to "b.dev/c"), links("https://a.dev, https://b.dev/c."))
    }

    @Test fun whatIsNoLinkYetStaysAsTyped() {
        assertEquals(emptyList<Any>(), links("https://"))
        assertEquals(emptyList<Any>(), links("https://exam"))
        assertEquals(emptyList<Any>(), links("https://example.c"))
        assertEquals(emptyList<Any>(), links("[docs](https://example.com)"))
        assertEquals(emptyList<Any>(), links("```\ncurl https://example.com\n```"))
        assertEquals(1, links("```\nx\n``` https://example.com").size)
    }

    @Test fun anAgentsCommandAndMentionsAreOnlyOnesItHas() {
        val cmds = listOf(AgentCommand("compact", ""), AgentCommand("git:commit", ""))
        val skills = listOf(AgentCommand("pdf", ""))
        fun pieces(t: String, sigil: Char? = '$') = ComposerMarks.agentPieces(t, cmds, sigil, skills).map { t.substring(it.start, it.end) }
        assertEquals(listOf("/compact"), pieces("/compact"))
        assertEquals(listOf("/git:commit"), pieces("/git:commit now"))
        assertEquals(emptyList<String>(), pieces("/usr/bin is a path"))
        assertEquals(emptyList<String>(), pieces("run /compact"))
        assertEquals(listOf("\$pdf"), pieces("use \$pdf. It costs \$5"))
        assertEquals(emptyList<String>(), pieces("a\$pdf \$pdfs"))
        assertEquals(listOf("@agent-pdf"), pieces("ask @agent-pdf: now", '@'))
        assertEquals(emptyList<String>(), pieces("ask @pdf", null))
    }

    @Test fun aChatsPicksAreItsReferencesAndSkills() {
        val refs = listOf(ComposerReferenceToken("foo", "alma://thread/1", "thread"), ComposerReferenceToken("foo bar", "alma://thread/2", "thread"))
        val t = "<pdf> read @foo bar and @foo, not @food or <div>"
        assertEquals(setOf("<pdf>", "@foo bar", "@foo"), ComposerMarks.chatPieces(t, refs, setOf("pdf")).map { t.substring(it.start, it.end) }.toSet())
    }

    @Test fun theShownTextKeepsEveryOtherCharacter() {
        val r = ComposerMarks.ICON_ROOM
        assertEquals("看 ${r}a.dev/x 吧" to listOf("a.dev/x"), shown("看 https://a.dev/x 吧"))
        val t = "<pdf> see https://a.dev and @foo"
        val pieces = ComposerMarks.chatPieces(t, listOf(ComposerReferenceToken("foo", "alma://thread/1", "thread")), setOf("pdf"))
        assertEquals("/pdf see ${r}a.dev and @foo" to listOf("/pdf", "a.dev", "@foo"), shown(t, pieces))
        assertEquals("plain" to emptyList<String>(), shown("plain"))
    }
}
