package me.yetone.alma.artifacts

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Test

/** The Browser tab's recent pages (Discord: EC), matched as on iOS and the desktop. */
class BrowserHistoryTest {
    private fun fresh(): Pair<BrowserHistory, () -> JsonValue?> {
        var saved: JsonValue? = null
        return BrowserHistory(load = { null }, store = { saved = it }) to { saved }
    }

    @Test
    fun matches() {
        val (h, _) = fresh()
        h.note("https://github.com/", "GitHub")
        h.note("https://news.ycombinator.com/", "Hacker News")
        h.note("http://localhost:5173/", "Vite App")
        h.note("https://www.google.com/", "Google")
        h.note("https://github.com/yetone/alma/pulls", "Pull requests")
        assertEquals("https://github.com/yetone/alma/pulls", h.matches("https://www.google.com/", "https://www.google.com/").first().url)
        assertEquals(5, h.matches("", "").size)
        assertEquals(listOf("https://www.google.com/"), h.matches("goo", "").map { it.url })
        assertEquals(listOf("https://github.com/yetone/alma/pulls", "https://github.com/"), h.matches("git", "").map { it.url })
        assertEquals(listOf("https://news.ycombinator.com/"), h.matches("hacker", "").map { it.url })
        assertEquals(listOf("https://github.com/yetone/alma/pulls"), h.matches("github.com", "").map { it.url })
    }

    @Test
    fun noteKeepsTitleDropsNonWebAndPersists() {
        val (h, saved) = fresh()
        h.note("https://a.example/", "A")
        h.note("https://b.example/", "")
        h.note("about:blank", "")
        h.note("https://a.example/", "")
        assertEquals(listOf("https://a.example/", "https://b.example/"), h.visits.map { it.url })
        assertEquals("A", h.visits.first().title)
        repeat(BrowserHistory.MAX + 5) { h.note("https://x.example/$it", "") }
        assertEquals(BrowserHistory.MAX, h.visits.size)
        h.forget(h.visits[0].url)
        assertEquals(BrowserHistory.MAX - 1, h.visits.size)
        // What was saved reads back the same.
        val again = BrowserHistory(load = saved, store = {})
        assertEquals(h.visits.take(BrowserHistory.SHOWN).map { it.url }, again.matches("", "").map { it.url })
    }
}
