package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** A quote in an agent's chat goes as a markdown blockquote on top of the
 *  message (the desktop sends the same), and is read back from that text.
 *  Mirrors iOS's HerdrQuoteTests and the cite parts of CiteTests. */
class HerdrQuoteTest {
    private fun item(id: String, kind: HerdrChatItem.Kind, text: String) =
        HerdrChatItem(id, kind, text, emptyList(), null, false)

    private val A = HerdrChatItem.Kind.Assistant
    private val U = HerdrChatItem.Kind.User

    @Test fun composeWritesABlockquoteThenTheMessage() {
        assertEquals("> only an iOS 15 slice\n\nWhy?", HerdrQuote.compose("only an iOS 15 slice", "Why?"))
        // Each line quoted, an empty one as a bare ">", the edges trimmed.
        assertEquals("> first\n>\n> second\n\nok", HerdrQuote.compose("\n first\n\nsecond  \n", "  ok \n"))
        assertEquals("> just this", HerdrQuote.compose("just this", ""))
    }

    @Test fun splitReadsItBack() {
        val sent = HerdrQuote.compose("first\n\nsecond", "Why?\n> not a quote")
        val s = HerdrQuote.split(sent)
        assertEquals("first\n\nsecond", s?.first)
        assertEquals("Why?\n> not a quote", s?.second)
        // ">" with no space, CRLF, a quote alone.
        assertEquals("a\nb", HerdrQuote.split(">a\r\n>b\r\n\r\nc")?.first)
        assertEquals("", HerdrQuote.split("> alone")?.second)
        // Not a quote: text first, or an empty one.
        assertNull(HerdrQuote.split("Hi\n> later"))
        assertNull(HerdrQuote.split(">\n>\n\nHi"))
    }

    @Test fun quoteFindsItsSourceFromTheTextAlone() {
        val items = listOf(
            item("a1", A, "The vendored **SQLite** framework only has an iOS 15 slice, so the linker skips it."),
            item("u1", U, "Thanks."),
            item("a2", A, "Rebuilt, and `project.yml` points at it."),
            item("u2", U, "> only has an iOS 15 slice, so the linker\n\nWhy?"),
            item("u3", U, "> project.yml points at it\n\nGood."),
            item("u4", U, "> something nobody wrote\n\nHm?"),
            item("u5", U, "No quote here."),
            // Quoting a message that comes later is no source.
            item("u6", U, "> later words\n\nx"),
            item("a3", A, "later words"),
        )
        val cites = HerdrQuote.cites(items, "p1")
        assertEquals(setOf("u2", "u3", "u4", "u6"), cites.keys)
        // Markdown read as shown: the bold is plain text, the context its paragraph.
        assertEquals("a1", cites["u2"]?.first()?.messageId)
        assertEquals("The vendored SQLite framework ", cites["u2"]?.first()?.prefix)
        assertEquals(" skips it.", cites["u2"]?.first()?.suffix)
        assertEquals("p1", cites["u2"]?.first()?.threadId)
        assertEquals("a2", cites["u3"]?.first()?.messageId)
        assertEquals("no source: a plain card, no jump", "", cites["u4"]?.first()?.messageId)
        assertEquals("something nobody wrote", cites["u4"]?.first()?.text)
        assertEquals("", cites["u6"]?.first()?.messageId)
        // The latest earlier answer holding it wins.
        val twice = listOf(item("a1", A, "We run it again."), item("a2", A, "Then run it again."), item("u1", U, "> run it again\n\nok"))
        assertEquals("a2", HerdrQuote.cites(twice, "p1")["u1"]?.first()?.messageId)
    }

    /** Several quotes (X: @9Xiaorun80689): consecutive blockquotes in the
     *  order added, as the desktop sends them; read back a card each. */
    @Test fun severalQuotes() {
        assertEquals("> first point\n\n> second\n> point\n\nwhat about both?",
            HerdrQuote.compose(listOf("first point", "second\npoint"), " what about both? "))
        assertEquals("> a\n\n> b", HerdrQuote.compose(listOf("a", "b"), ""))
        assertEquals(HerdrQuote.compose("a", "x"), HerdrQuote.compose(listOf("a"), "x"))
        val s = HerdrQuote.splitAll("> first point\n\n> second\n> point\n\nwhat about both?\n\n> not a quote")
        assertEquals(listOf("first point", "second\npoint"), s?.first)
        assertEquals("what about both?\n\n> not a quote", s?.second)
        assertEquals("", HerdrQuote.splitAll("> a\n\n> b")?.second)
        assertNull(HerdrQuote.splitAll("Hi\n\n> later"))

        val items = listOf(
            item("a1", A, "The vendored SQLite framework only has an iOS 15 slice.\n\nRebuilt, and the linker is happy."),
            item("u1", U, HerdrQuote.compose(listOf("only has an iOS 15 slice", "the linker is happy"), "Both?")),
        )
        val cites = HerdrQuote.cites(items, "p1")["u1"]
        assertEquals(listOf("a1", "a1"), cites?.map { it.messageId })
        assertEquals(listOf("only has an iOS 15 slice", "the linker is happy"), cites?.map { it.text })

        val one = AgentQuote(Cite("a1", "p1", "x"), "x")
        val two = AgentQuote(Cite("a1", "p1", "y"), "y")
        val quotes = HerdrQuote.add(one, HerdrQuote.add(two, HerdrQuote.add(one, emptyList())))
        assertEquals("a second Quote adds a card; the same passage once", listOf("x", "y"), quotes.map { it.text })
    }

    /** What the composer sends reads back as the cite it showed. */
    @Test fun roundTrip() {
        val answer = item("a1", A, "Ship it. Then test, and ship it again.")
        val shown = HerdrQuote.shown(answer.text!!)
        val at = shown.lastIndexOf("ship it")
        val picked = Cite.quoting("ship it", shown, at, at + 7, messageId = "a1", threadId = "p1")!!
        val sent = item("u1", U, HerdrQuote.compose(picked.text, "Both?"))
        val back = HerdrQuote.cites(listOf(answer, sent), "p1")["u1"]?.first()
        assertEquals("a1", back?.messageId)
        assertEquals("ship it", back?.text)
        assertTrue(back!!.isMarkable(HerdrQuote.shown(answer.text!!)))
    }

    /** The desktop's TestCtContextTrim cases. */
    @Test fun contextTrim() {
        val cases = listOf(
            listOf("short", "Run ", " now.", "Run", "now."),
            listOf("none", "", "", "", ""),
            listOf(
                "words", "The quick brown fox jumps over the lazy dog and keeps running ",
                " because the farmer opened the gate wide this morning",
                "…over the lazy dog and keeps running ", " because the farmer opened the gate wide…",
            ),
            listOf("space", "one\n\ntwo   ", "\tthree", "one two", "three"),
            listOf("cjk", "险".repeat(10) + "令".repeat(40), "", "…" + "令".repeat(40), ""),
        )
        for ((name, before, after, pre, suf) in cases) {
            var p = Cite.prefix(before)
            var s = Cite.suffix(after)
            if (name == "short" || name == "space") {
                p = p.trim(' ', '\t')
                s = s.trim(' ', '\t')
            }
            assertEquals(name, pre, p)
            assertEquals(name, suf, s)
        }
        val long = "a".repeat(200) + " "
        val p = Cite.prefix(long)
        assertTrue(p.length <= Cite.CONTEXT_CHARS + 1)
        assertTrue(p.startsWith("…a"))
        assertTrue(Cite.suffix(" $long").endsWith("a…"))
    }

    @Test fun quotingFindsTheContextInItsParagraph() {
        val shown = "Heading\nThree commits touched it. The one that matters raised the iOS deployment target to 17.0 and moved archiving to the macOS 15 runner. The other two only renamed jobs.\nNext"
        val c = Cite.quoting(" deployment target to 17.0\n", shown, messageId = "a0", threadId = "t1")!!
        assertEquals("deployment target to 17.0", c.text)
        assertEquals("…it. The one that matters raised the iOS ", c.prefix)
        assertEquals(" and moved archiving to the macOS 15…", c.suffix)
        // Not found again: no context, still a cite.
        val lost = Cite.quoting("elsewhere", shown, messageId = "a0", threadId = "t1")!!
        assertEquals("", lost.prefix + lost.suffix)
        assertNull(Cite.quoting("  ", shown, messageId = "a0", threadId = "t1"))
        // A whole short paragraph: no context, no ellipses.
        val whole = Cite.quoting("Next", shown, messageId = "a0", threadId = "t1")!!
        assertEquals("", whole.prefix + whole.suffix)
    }

    /** A passage that shows more than once takes its context from the
     *  occurrence the reader selected, not the first. */
    @Test fun quotingTakesTheSelectedOccurrence() {
        val shown = "ship it. Then test, and ship it again."
        val second = shown.lastIndexOf("ship it")
        val c = Cite.quoting("ship it", shown, second, second + 7, messageId = "a0", threadId = "t1")!!
        assertEquals("ship it. Then test, and ", c.prefix)
        assertEquals(" again.", c.suffix)
        // The selection still holds the whitespace the passage was trimmed of.
        assertEquals(" again.", Cite.quoting(" ship it ", shown, second - 1, second + 8, messageId = "a0", threadId = "t1")?.suffix)
        // No selection: the first.
        assertEquals("", Cite.quoting("ship it", shown, messageId = "a0", threadId = "t1")?.prefix)
        // A stale range (off the text): the first, no crash.
        assertEquals("", Cite.quoting("ship it", shown, 500, 503, messageId = "a0", threadId = "t1")?.prefix)
    }

    /** The jump marks the passage itself in its source, at the occurrence
     *  its context names, in UTF-16 offsets of the text as rendered. */
    @Test fun markRangeFindsThePassageItsContextNames() {
        val shown = "ship it. Then test, and ship it again."
        val second = shown.lastIndexOf("ship it")
        val c = Cite.quoting("ship it", shown, second, second + 7, messageId = "a0", threadId = "t1")!!
        assertEquals(second until second + 7, c.markRange(shown))
        val first = Cite.quoting("ship it", shown, messageId = "a0", threadId = "t1")!!
        assertEquals(0 until 7, first.markRange(shown))

        // Whitespace in the paragraph is read as the cite flattened it;
        // offsets are UTF-16, past an emoji.
        val para = "🚀 raised the iOS\ndeployment  target to 17.0 and moved"
        val cite = Cite("a0", "t1", "iOS deployment target to 17.0", prefix = "…raised the ")
        val r = cite.markRange(para)!!
        assertEquals("iOS\ndeployment  target to 17.0", para.substring(r.first, r.last + 1))

        // A passage over two paragraphs marks its line in each.
        val two = Cite("a0", "t1", "the end.\nNext begins")
        assertEquals(8 until 16, two.markRange("This is the end."))
        assertEquals(0 until 11, two.markRange("Next begins here."))

        // Not there: null, and the jump lights the row instead.
        assertNull(cite.markRange("something else"))
        assertFalse(cite.isMarkable("something else\nentirely"))
        assertTrue(cite.isMarkable("intro\n" + para.replace("\n", " ")))
    }
}
