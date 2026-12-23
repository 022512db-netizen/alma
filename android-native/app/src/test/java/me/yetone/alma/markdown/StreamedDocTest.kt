package me.yetone.alma.markdown

import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.node.BulletList
import org.commonmark.node.Heading
import org.commonmark.node.Node
import org.commonmark.node.Paragraph
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class StreamedDocTest {
    private val reply = """
# 结论

先说结论：归档失败是因为 `vendor/Frameworks` 里只有旧的 slice，**目标升级**之后链接器就跳过了它。See [the log](https://example.com/log "log").

1. **重新编译**：对每个 slice 跑一遍 `xcodebuild`。
2. **检查依赖**：`otool -L` 看一下。
   - 旧路径
   - *新路径*
3. 最后清一次缓存。

- [x] build
- [ ] ship

> 注意：第一次会慢一些，
> 大约多两分钟。

| Step | Time |
| --- | ---: |
| build | 41 s |
| tests | ~~3 m~~ 2 m |

Setext line
===

    indented code

<div>raw <b>html</b></div>

---

The archive passes again; 其它的 target 本来就没问题 ![pic](https://example.com/a.png).
""".trim()

    private fun children(n: Node): List<Node> = generateSequence(n.firstChild) { it.next }.toList()

    /** What the page draws from [n]: every node, its own words, its children. */
    private fun dump(n: Node, depth: Int = 0): String = buildString {
        append("  ".repeat(depth)).append(n.toString()).append('\n')
        for (c in children(n)) {
            assertSame("a moved node knows its parent", n, c.parent)
            append(dump(c, depth + 1))
        }
    }

    @Test fun everyStepIsTheParseOfItsText() {
        val doc = StreamedDoc()
        for (n in 1..reply.length step 3) {
            val text = reply.take(n)
            assertEquals(dump(MarkdownParse.parse(text)), dump(doc.next(text)))
        }
        assertEquals(dump(MarkdownParse.parse(reply)), dump(doc.next(reply)))
    }

    @Test fun whatStandsKeepsItsNodes() {
        val doc = StreamedDoc()
        val before = children(doc.next("# Title\n\nFirst paragraph.\n\nSecond, being wri"))
        val after = children(doc.next("# Title\n\nFirst paragraph.\n\nSecond, being written.\n\nThird"))
        assertTrue(after[0] is Heading)
        assertSame(before[0], after[0])
        assertSame(before[1], after[1])
        assertNotSame(before[2], after[2])
        assertEquals(4, after.size)
    }

    @Test fun aGrowingListKeepsItsItems() {
        val doc = StreamedDoc()
        val list = children(doc.next("- one\n- two\n- thr"))[0]
        val items = children(list)
        val grown = children(doc.next("- one\n- two\n- three\n- four"))[0]
        assertTrue(grown is BulletList)
        // The list is a new one, or the page would not look into it.
        assertNotSame(list, grown)
        assertSame(items[0], children(grown)[0])
        assertSame(items[1], children(grown)[1])
        assertNotSame(items[2], children(grown)[2])
        assertEquals(4, children(grown).size)
    }

    /** An expanded table is shown from the node it was opened with. */
    @Test fun aGrowingTableLeavesTheOldOneWhole() {
        val doc = StreamedDoc()
        val old = children(doc.next("| a | b |\n| --- | --- |\n| 1 | 2 |"))[0]
        assertTrue(old is TableBlock)
        val was = dump(old)
        val grown = children(doc.next("| a | b |\n| --- | --- |\n| 1 | 2 |\n| 3 | 4 |"))[0]
        assertNotSame(old, grown)
        assertEquals(was, dump(old))
    }

    /** A link's address written at the end changes a paragraph far above it. */
    @Test fun aLaterReferenceChangesWhatItNames() {
        val doc = StreamedDoc()
        val before = children(doc.next("See [the log][1].\n\nOther.\n\n[1]: "))
        val text = "See [the log][1].\n\nOther.\n\n[1]: https://example.com"
        val after = children(doc.next(text))
        assertTrue(before[0] is Paragraph)
        assertNotSame(before[0], after[0])
        assertSame(before[1], after[1])
        assertEquals(dump(MarkdownParse.parse(text)), dump(after[0].parent))
    }

    @Test fun theLastParseIsGivenAwayOnce() {
        val doc = StreamedDoc()
        val last = doc.next("All of it.")
        assertSame(last, doc.next("All of it."))
        assertNull("another text's parse is no use", StreamedDoc().also { it.next("Half") }.finish("Half of it."))
        assertSame(last, doc.finish("All of it."))
        assertNull(doc.finish("All of it."))
        // Written on after all: the document given away stays as it was.
        val was = dump(last)
        assertNotNull(doc.next("All of it. And more.\n\nEnd"))
        assertEquals(was, dump(last))
    }
}
