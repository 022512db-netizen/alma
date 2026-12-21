package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Test

/** PM-385: a reply's translate blocks are worked out once per text, not on every opening of its chat. */
class LiveProseMemoTest {
    private val reply = """
I traced the flicker to the reset broadcast.

```ts
if (!generating) onTurnDone(threadId);
```

我把闪烁的原因追到了重置广播上。
""".trim()

    private fun direct(text: String, source: String, target: String) =
        LiveChunks.blocks(text, false).filter { it.done && it.translate && LiveChunks.foreign(it.text, target, source) }.map { it.text }

    @Test fun sameAnswerAsWorkingItOut() {
        for ((source, target) in listOf(LiveLang.AUTO to "zh-Hans", LiveLang.AUTO to "en", "en" to "ja")) {
            assertEquals("$source→$target", direct(reply, source, target), LiveProseMemo.foreign(reply, source, target))
        }
        assertEquals(LiveChunks.blocks(reply, false), LiveProseMemo.blocks(reply))
    }

    @Test fun keptAcrossCalls() {
        val text = reply + "\n\nOne more line for this test."
        val first = LiveProseMemo.foreign(text, LiveLang.AUTO, "zh-Hans")
        assertSame(first, LiveProseMemo.foreign(text, LiveLang.AUTO, "zh-Hans"))
        assertSame(LiveProseMemo.blocks(text), LiveProseMemo.blocks(text))
        // Another target is worked out again, and then kept.
        val en = LiveProseMemo.foreign(text, LiveLang.AUTO, "en")
        assertEquals(direct(text, LiveLang.AUTO, "en"), en)
        assertSame(en, LiveProseMemo.foreign(text, LiveLang.AUTO, "en"))
    }
}
