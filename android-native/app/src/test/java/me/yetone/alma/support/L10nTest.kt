package me.yetone.alma.support

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.io.File

class L10nTest {
    private fun table() = L10n.Table().apply {
        for (f in listOf("zh-Hans.strings", "zh-Hans.android.strings")) load(File("src/main/assets/l10n/$f").readText())
    }

    @Test fun exactKeys() {
        val t = table()
        assertEquals("外观", t.lookup("Appearance"))
        assertEquals("跟随系统", t.lookup("System"))
        assertEquals("语言", t.lookup("Language"))
    }

    @Test fun interpolatedStringsMatchTheirSlots() {
        val t = table()
        assertEquals("3 个对话", t.lookup("3 chats"))
        assertEquals("5 行未改动", t.lookup("5 unchanged lines"))
        assertEquals("运行了 4 条命令", t.lookup("ran 4 commands"))
        assertEquals("运行了 1 条命令", t.lookup("ran 1 command"))
        assertEquals("正在控制 Safari：Docs", t.lookup("Controlling Safari: Docs"))
        assertEquals("展开全部（29 行）", t.lookup("Show all 29 lines"))
    }

    @Test fun curlyApostrophesMatchStraightKeys() {
        val t = table()
        assertEquals(t.lookup("Couldn't open the link on the computer"), t.lookup("Couldn’t open the link on the computer"))
    }

    @Test fun slotOnlyKeysDoNotSwallowEverything() {
        val t = table()
        assertNull(t.lookup("my project · main"))
        assertNull(t.lookup("Some thread title nobody translated"))
    }
}
