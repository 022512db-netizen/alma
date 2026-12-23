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

    @Test fun pluginCommandStrings() {
        val t = table()
        assertEquals("插件", t.lookup("Plugins"))
        assertEquals("正在电脑上运行 Refresh Quotas…", t.lookup("Running Refresh Quotas on your computer…"))
        assertEquals("已在电脑上运行 codex.login", t.lookup("Ran codex.login on your computer"))
    }

    @Test fun botsAndRoomsStrings() {
        val t = table()
        assertEquals("机器人与房间", t.lookup("Bots & Rooms"))
        assertEquals("个人机器人与房间", t.lookup("Personal Bots & Rooms"))
        assertEquals("协作房间", t.lookup("Collaborative Bot Rooms"))
        assertEquals("被 @ 时回复", t.lookup("On @mention"))
        assertEquals("2 个机器人 · 1 个房间", t.lookup("2 bots · 1 rooms"))
        assertEquals("Alma 正在回复…", t.lookup("Alma is replying…"))
        assertEquals("Designer 正在思考", t.lookup("Designer is thinking"))
        assertEquals("Designer 和 Product Manager 正在思考", t.lookup("Designer and Product Manager are thinking"))
        assertEquals("Designer 和其他 3 位正在思考", t.lookup("Designer and 3 more are thinking"))
        assertEquals("任务（2/5）", t.lookup("Tasks (2/5)"))
        assertEquals("目标看板 · 设置共同目标", t.lookup("Goal Board · Set a shared objective"))
        assertEquals("头像", t.lookup("Avatar"))
        assertEquals("几何", t.lookup("Geometric"))
        assertEquals("表情符号", t.lookup("Emoji"))
        assertEquals("随机", t.lookup("Randomize"))
        assertEquals("鹅卵石", t.lookup("Pebble"))
        assertEquals("好奇", t.lookup("Curious"))
    }
}
