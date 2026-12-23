package me.yetone.alma.markdown

import org.commonmark.ext.gfm.strikethrough.Strikethrough
import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.ext.gfm.tables.TableBody
import org.commonmark.ext.gfm.tables.TableCell
import org.commonmark.ext.gfm.tables.TableHead
import org.commonmark.ext.gfm.tables.TableRow
import org.commonmark.ext.task.list.items.TaskListItemMarker
import org.commonmark.node.BlockQuote
import org.commonmark.node.BulletList
import org.commonmark.node.Code
import org.commonmark.node.Document
import org.commonmark.node.Emphasis
import org.commonmark.node.FencedCodeBlock
import org.commonmark.node.HardLineBreak
import org.commonmark.node.Heading
import org.commonmark.node.HtmlBlock
import org.commonmark.node.HtmlInline
import org.commonmark.node.Image
import org.commonmark.node.IndentedCodeBlock
import org.commonmark.node.Link
import org.commonmark.node.ListItem
import org.commonmark.node.Node
import org.commonmark.node.OrderedList
import org.commonmark.node.Paragraph
import org.commonmark.node.SoftLineBreak
import org.commonmark.node.StrongEmphasis
import org.commonmark.node.Text
import org.commonmark.node.ThematicBreak

/**
 * A prose block's document while it is being written out, some thirty times
 * a second. Each step parses the block again, which is quick; but a parse
 * makes every node anew, and a paragraph, list item or quote given a new
 * node is composed and laid out again though not a letter of it changed. So
 * whatever the last step already had keeps its node, and only what grew is
 * new to the page.
 *
 * Nodes move from the last document into the next, so a document handed out
 * by [next] is good until the following call. [finish] gives the last one
 * away for keeps.
 */
internal class StreamedDoc(private val parse: (String) -> Node = MarkdownParse::parse) {
    private var text: String? = null
    private var doc: Node? = null

    /** The document of [text], keeping the nodes that still say the same. */
    fun next(text: String): Node {
        doc?.let { if (text == this.text) return it }
        val made = parse(text)
        doc?.let { keepSame(it, made) }
        this.text = text
        doc = made
        return made
    }

    /** The last document if it is [text]'s, no longer held here: nothing
     *  moves its nodes again, so it may be cached. */
    fun finish(text: String): Node? {
        val last = doc?.takeIf { text == this.text }
        this.text = null
        doc = null
        return last
    }

    private fun keepSame(old: Node, new: Node) {
        var o = old.firstChild
        var n = new.firstChild
        while (o != null && n != null) {
            val nextOld = o.next
            val nextNew = n.next
            if (same(o, n)) {
                n.insertBefore(o)
                n.unlink()
            } else if (o.javaClass == n.javaClass && (n is BulletList || n is OrderedList || n is ListItem || n is BlockQuote)) {
                // Not into a table: a changed one is drawn whole, and an
                // expanded table still holds the old one.
                keepSame(o, n)
            }
            o = nextOld
            n = nextNew
        }
    }

    companion object {
        /** Whether [a] and [b] draw the same, all the way down. A node of a
         *  kind not known here is taken for changed. */
        fun same(a: Node, b: Node): Boolean {
            if (a.javaClass != b.javaClass || !sameItself(a, b)) return false
            var x = a.firstChild
            var y = b.firstChild
            while (x != null && y != null) {
                if (!same(x, y)) return false
                x = x.next
                y = y.next
            }
            return x == null && y == null
        }

        private fun sameItself(a: Node, b: Node): Boolean = when (a) {
            is Text -> a.literal == (b as Text).literal
            is Code -> a.literal == (b as Code).literal
            is HtmlInline -> a.literal == (b as HtmlInline).literal
            is HtmlBlock -> a.literal == (b as HtmlBlock).literal
            is IndentedCodeBlock -> a.literal == (b as IndentedCodeBlock).literal
            is FencedCodeBlock -> (b as FencedCodeBlock).let { a.info == it.info && a.fenceCharacter == it.fenceCharacter && a.literal == it.literal }
            is Link -> (b as Link).let { a.destination == it.destination && a.title == it.title }
            is Image -> (b as Image).let { a.destination == it.destination && a.title == it.title }
            is Heading -> a.level == (b as Heading).level
            is OrderedList -> a.markerStartNumber == (b as OrderedList).markerStartNumber
            is TaskListItemMarker -> a.isChecked == (b as TaskListItemMarker).isChecked
            is TableCell -> (b as TableCell).let { a.isHeader == it.isHeader && a.alignment == it.alignment }
            is Document, is Paragraph, is BulletList, is ListItem, is BlockQuote, is ThematicBreak,
            is Emphasis, is StrongEmphasis, is Strikethrough, is SoftLineBreak, is HardLineBreak,
            is TableBlock, is TableHead, is TableBody, is TableRow -> true
            else -> false
        }
    }
}
