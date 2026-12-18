package me.yetone.alma.personal

import java.io.File
import me.yetone.alma.support.L10n
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Every "Delete Bot" confirmation (the list's swipe and long-press menu, and
 * the bot's own page) reads in Chinese too (X: @AXmake110).
 */
class BotDeleteStringsTest {
    private val table = L10n.Table().apply {
        for (f in listOf("zh-Hans.strings", "zh-Hans.android.strings")) {
            load(File("src/main/assets/l10n/$f").readText())
        }
    }

    @Test fun deleteConfirmationIsTranslated() {
        assertEquals("删除“Writer”？", table.lookup("Delete “Writer”?"))
        assertEquals("它会退出所在的房间和群聊。与它的私聊仍保留在你的对话中。", table.lookup(BOT_DELETE_MESSAGE))
        assertEquals("删除机器人", table.lookup("Delete Bot"))
        assertEquals("打开私聊", table.lookup("Open 1:1 Chat"))
    }
}
