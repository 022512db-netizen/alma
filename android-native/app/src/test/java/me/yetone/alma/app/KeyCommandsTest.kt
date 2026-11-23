package me.yetone.alma.app

import android.view.KeyEvent
import me.yetone.alma.chat.ChatThread
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** iOS KeyCommands: Ctrl (or Meta) with N, K, F and 1–9; the chats they
 *  count are the list as it reads. */
class KeyCommandsTest {
    private fun key(code: Int, ctrl: Boolean = true, meta: Boolean = false, shift: Boolean = false, alt: Boolean = false) =
        KeyCommands.command(code, ctrl, meta, shift, alt)

    @Test fun theKeysAndWhatTheyAskFor() {
        assertEquals(KeyRequest.Command.NewChat, key(KeyEvent.KEYCODE_N))
        assertEquals(KeyRequest.Command.Palette, key(KeyEvent.KEYCODE_K))
        assertEquals(KeyRequest.Command.Search, key(KeyEvent.KEYCODE_F))
        assertEquals(KeyRequest.Command.Open(0), key(KeyEvent.KEYCODE_1))
        assertEquals(KeyRequest.Command.Open(8), key(KeyEvent.KEYCODE_9))
        // Meta (a Chromebook's Search/launcher key, a Mac keyboard's ⌘) too.
        assertEquals(KeyRequest.Command.Palette, key(KeyEvent.KEYCODE_K, ctrl = false, meta = true))
    }

    @Test fun plainKeysAndOtherChordsAreLeftAlone() {
        assertNull(key(KeyEvent.KEYCODE_K, ctrl = false))
        assertNull(key(KeyEvent.KEYCODE_N, shift = true))
        assertNull(key(KeyEvent.KEYCODE_F, alt = true))
        assertNull(key(KeyEvent.KEYCODE_0))
        assertNull(key(KeyEvent.KEYCODE_A))
    }

    @Test fun theSameKeyTwiceIsHeardTwice() {
        assertNotEquals(KeyRequest(KeyRequest.Command.Palette), KeyRequest(KeyRequest.Command.Palette))
    }

    private fun t(id: String, background: Boolean = false, pin: Int? = null) = ChatThread.from(JsonValue.of(
        "id" to id, "title" to "Chat $id", "createdAt" to "2027-01-15T08:00:00Z", "updatedAt" to "2027-01-15T08:00:00Z",
        "metadata" to (if (background) mapOf("personalRun" to "run-1") else emptyMap<String, Any?>()),
        *(if (pin != null) arrayOf("sidebarPinSlot" to pin) else emptyArray()),
    ))!!

    @Test fun recentChatsLeaveOutAlmaAndHerBackgroundRuns() {
        val list = listOf(t("a"), t("alma"), t("run", background = true), t("b"), t("pinned-run", background = true, pin = 1))
        assertEquals(listOf("a", "b", "pinned-run"), KeyCommands.recentChats(list, "alma") { false }.map { it.id })
        // A favorited background run stays on the list, so it keeps its number.
        assertEquals(listOf("a", "run", "b", "pinned-run"), KeyCommands.recentChats(list, "alma") { it.id == "run" }.map { it.id })
    }
}
