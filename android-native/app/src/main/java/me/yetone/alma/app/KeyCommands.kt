// Hardware-keyboard commands (iOS KeyCommands.swift): Ctrl (or Meta) with
// N for a new chat, K for the chat palette, F to search the chats and 1–9
// for the first nine chats. The system's keyboard-shortcut list (Meta+/)
// shows them, as holding ⌘ does on an iPad.

package me.yetone.alma.app

import android.view.KeyEvent
import android.view.KeyboardShortcutGroup
import android.view.KeyboardShortcutInfo
import me.yetone.alma.chat.ChatThread
import me.yetone.alma.support.L10n
import me.yetone.alma.threads.BackgroundSessions

/** What a hardware-keyboard command asks the chat list for. Each request
 *  is new (no data-class equality), so the same key twice is heard twice. */
class KeyRequest(val command: Command) {
    sealed interface Command {
        data object NewChat : Command
        data object Palette : Command
        data object Search : Command
        /** The n-th chat in the list, from 0. */
        data class Open(val index: Int) : Command
    }
}

object KeyCommands {
    /** The command a key press is, or null: Ctrl or Meta alone with the key. */
    fun command(keyCode: Int, ctrl: Boolean, meta: Boolean, shift: Boolean, alt: Boolean): KeyRequest.Command? {
        if (!(ctrl || meta) || shift || alt) return null
        return when (keyCode) {
            KeyEvent.KEYCODE_N -> KeyRequest.Command.NewChat
            KeyEvent.KEYCODE_K -> KeyRequest.Command.Palette
            KeyEvent.KEYCODE_F -> KeyRequest.Command.Search
            in KeyEvent.KEYCODE_1..KeyEvent.KEYCODE_9 -> KeyRequest.Command.Open(keyCode - KeyEvent.KEYCODE_1)
            else -> null
        }
    }

    /** The list's own order with nothing searched: newest first, without
     *  Alma's own conversation or the chats she ran in the background. */
    fun recentChats(threads: List<ChatThread>, personalId: String?, favorited: (ChatThread) -> Boolean): List<ChatThread> =
        threads.filter { t -> t.id != personalId && !BackgroundSessions.tucked(t, favorited(t)) }

    /** For Meta+/ (the system's list of shortcuts): New Chat, then Go. */
    fun shortcutGroups(chats: List<ChatThread>, paired: Boolean): List<KeyboardShortcutGroup> {
        val ctrl = KeyEvent.META_CTRL_ON
        val file = KeyboardShortcutGroup(L10n.tr("File"), buildList {
            if (paired) add(KeyboardShortcutInfo(L10n.tr("New Chat"), KeyEvent.KEYCODE_N, ctrl))
        })
        val go = KeyboardShortcutGroup(L10n.tr("Go"), buildList {
            add(KeyboardShortcutInfo(L10n.tr("Go to Chat…"), KeyEvent.KEYCODE_K, ctrl))
            add(KeyboardShortcutInfo(L10n.tr("Search Chats"), KeyEvent.KEYCODE_F, ctrl))
            chats.take(9).forEachIndexed { i, t -> add(KeyboardShortcutInfo(t.displayTitle, KeyEvent.KEYCODE_1 + i, ctrl)) }
        })
        return listOf(file, go)
    }
}

/** The chats Ctrl+1–9 and the palette count, as the list reads. */
val AppModel.recentChats: List<ChatThread>
    get() = KeyCommands.recentChats(threads, me.yetone.alma.personal.PersonalThread.stored(pairing?.id)) { isFavorited(it) }
