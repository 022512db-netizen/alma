package me.yetone.alma.support

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** A reply's compose links open on the phone as on the desktop (Discord: Been). */
class ComposeLinkTest {
    @Test fun newChatWithWordsStaged() {
        val c = ComposeLink.parse("alma://compose?thread=new&text=%E7%A0%94%E7%A9%B6%20NVDA%0A%E7%AC%AC%E4%BA%8C%E8%A1%8C%20%26%20more")!!
        assertEquals(ComposeLink.Target.New, c.target)
        assertEquals("研究 NVDA\n第二行 & more", c.text)
    }

    @Test fun targets() {
        assertEquals(ComposeLink.Target.Here, ComposeLink.parse("alma://compose?text=hi")?.target)
        assertEquals(ComposeLink.Target.Thread("abc123"), ComposeLink.parse("alma://compose?thread=abc123&text=hi")?.target)
        assertEquals(ComposeLink(ComposeLink.Target.New, ""), ComposeLink.parse("alma://thread/new"))
    }

    @Test fun plusIsASpaceAsOnTheDesktop() {
        assertEquals("a b+c", ComposeLink.parse("alma://compose?thread=new&text=a+b%2Bc")?.text)
    }

    @Test fun otherLinksAreNotCompose() {
        assertNull(ComposeLink.parse("alma://thread/abc123"))
        assertNull(ComposeLink.parse("alma://settings/general"))
        assertNull(ComposeLink.parse("https://compose.example.com/?text=x"))
        assertNull(ComposeLink.parse("alma://compose?text=" + "x".repeat(4097)))
    }
}
