package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Find in an agent's chat: what counts as a match, and where. Mirrors
 *  iOS's AgentFindTests. */
class AgentFindTest {
    private fun item(id: String, kind: HerdrChatItem.Kind, text: String) =
        HerdrChatItem(id, kind, text, emptyList(), null, false)

    @Test fun rangesIgnoreCaseAccentsAndQuoteStyle() {
        assertEquals(listOf(2 until 7, 16 until 21), AgentFind.ranges("slice", "A Slice, then a SLICE."))
        assertEquals("a straight quote finds a curly one", 1, AgentFind.ranges("don't", "I don’t know").size)
        assertEquals("and the other way round", 1, AgentFind.ranges("“x”", "say \"x\"").size)
        assertEquals(listOf(3 until 7), AgentFind.ranges("cafe", "un café"))
        // A decomposed accent goes with its letter.
        assertEquals(listOf(3 until 8), AgentFind.ranges("cafe", "un café!"))
        assertEquals(listOf(0 until 4), AgentFind.ranges("CAFÉ", "cafe"))
        assertEquals("matches don't overlap", 2, AgentFind.ranges("aa", "aaaa").size)
        assertTrue(AgentFind.ranges("", "text").isEmpty())
        // UTF-16, as the text is laid out.
        assertEquals(listOf(2 until 3), AgentFind.ranges("b", "😀b"))
    }

    @Test fun hitsAreWhatTheRowsShow() {
        val items = listOf(
            item("u1", HerdrChatItem.Kind.User, "Fix the **build**"),
            item("t1", HerdrChatItem.Kind.Tool, "build"),
            item("th", HerdrChatItem.Kind.Thinking, "the build again"),
            item("a1", HerdrChatItem.Kind.Assistant, "The **build** passes.\n\nOne more build, then done."),
            item("u2", HerdrChatItem.Kind.User, "> The build passes.\n\nAnd the tests?"),
        )
        val cites = HerdrQuote.cites(items, "p")
        val hits = AgentFind.hits("build", items, cites, AgentFind.ShownCache())
        // Steps and thinking aren't searched; the quote on u2 is its card.
        assertEquals(listOf("u1", "a1", "a1"), hits.map { it.item })
        assertEquals("a reply's paragraph, as drawn, without its markup", "The build passes.", hits[1].line)
        assertEquals("One more build, then done.", hits[2].line)
        assertEquals(0, hits[2].occ)
        assertTrue(hits[1].depth < hits[2].depth)
        assertTrue(AgentFind.hits("  ", items, cites, AgentFind.ShownCache()).isEmpty())
    }

    @Test fun paragraphMatchesItsLine() {
        assertTrue(AgentFind.isLine("One more build.", "One more build.\n"))
        assertTrue("a list item's marker", AgentFind.isLine("• One more build.", "One more build."))
        assertFalse(AgentFind.isLine("One more build.", "Another build."))
    }

    @Test fun markerMarksTheCurrentMatchStronger() {
        val hit = AgentFindHit("a1", "ship it, then ship it again", 1, 0.0)
        val marks = AgentFind.marker(AgentFindMark("ship", hit), dark = false)
            .marks(me.yetone.alma.markdown.MarkText("ship it, then ship it again"))
        assertEquals(listOf(0 to 4, 14 to 18), marks.map { it.start to it.end })
        assertEquals(AgentFind.allColor(false), marks[0].color)
        assertEquals(AgentFind.currentColor(false), marks[1].color)
        // Another paragraph of the row: every match, none current.
        val other = AgentFind.marker(AgentFindMark("ship", hit), dark = false).marks(me.yetone.alma.markdown.MarkText("We ship."))
        assertEquals(listOf(AgentFind.allColor(false)), other.map { it.color })
    }
}
