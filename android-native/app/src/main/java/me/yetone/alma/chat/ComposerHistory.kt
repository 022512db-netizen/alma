// A shell's history for a message box, as on the desktop (Up and Down
// there, composer_history.go): here a quick swipe up on the field brings
// back the last message sent, another the one before, a swipe down goes
// back towards the newest and then to the empty field. It only acts while
// the field is empty or still shows the message it brought back, so a
// message being written is never replaced. The Alma chat and the agents'
// chat keep one history each, across their threads and panes.

package me.yetone.alma.chat

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.dp
import me.yetone.alma.support.DefaultsKeyValue
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.KeyValue
import me.yetone.alma.support.toJson
import kotlinx.coroutines.launch
import kotlin.math.abs

class ComposerHistory(private val key: String, private val store: () -> KeyValue = { DefaultsKeyValue }) {
    private var items: MutableList<String>? = null
    private data class Nav(val pos: Int, val shown: String)
    private val nav = HashMap<String, Nav>()

    private fun loaded(): MutableList<String> = items ?: run {
        val list = runCatching {
            store().get(key)?.let { JsonValue.parse(it) }?.array?.mapNotNull { it.string }
        }.getOrNull().orEmpty().toMutableList()
        items = list
        list
    }

    val entries: List<String> get() = loaded().toList()

    /** Records a message that was sent from [box]. */
    fun add(box: String, text: String) {
        val list = loaded()
        nav.remove(box)
        val t = text.trim()
        if (t.isEmpty() || list.lastOrNull() == t) return
        list.add(t)
        while (list.size > MAX) list.removeAt(0)
        runCatching { store().set(key, JsonValue.Arr(list.map { it.toJson() }).text) }
    }

    /** A swipe on [box] holding [text]: the text to put there, or null
     *  when the swipe is left alone. [older]: up, towards the first. */
    fun step(box: String, older: Boolean, text: String): String? {
        val list = loaded()
        val n = nav[box]?.takeIf { it.shown == text && it.pos < list.size }
        if (n == null) nav.remove(box)
        if (older) {
            if (n == null && text.isNotEmpty() || list.isEmpty()) return null
            val pos = if (n == null) list.size - 1 else n.pos - 1
            if (pos < 0) return null // the oldest: stay
            return show(box, pos, list)
        }
        n ?: return null
        if (n.pos + 1 >= list.size) {
            nav.remove(box)
            return ""
        }
        return show(box, n.pos + 1, list)
    }

    private fun show(box: String, pos: Int, list: List<String>): String {
        val s = list[pos]
        nav[box] = Nav(pos, s)
        return s
    }

    companion object {
        const val MAX = 200
        val alma = ComposerHistory("composer.history")
        val agents = ComposerHistory("agent.composer.history")

        /** Whether a press that moved [dx], [dy] px over [ms] was a swipe
         *  meant for the history, and which way (true: up). Quick and
         *  mostly vertical, so a drag to select, a long press or a
         *  sideways move stays the text's. */
        fun swipe(dx: Float, dy: Float, ms: Long, minPx: Float): Boolean? {
            if (ms > SWIPE_MS || abs(dy) < minPx || abs(dy) < 1.5f * abs(dx)) return null
            return dy < 0
        }

        const val SWIPE_MS = 500L
        const val SWIPE_MIN_DP = 24
    }
}

/**
 * Watches the field's presses on the Initial pass and consumes nothing
 * while the finger is down, so the caret, selection, the field's scroll and
 * a hold to talk all keep their touches; a quick vertical swipe calls
 * [onSwipe] (true: up) once the finger lifts. That lift is the swipe's: it
 * is consumed, and [onSwipe] runs after the event has gone through, or the
 * field would take it as a tap and put back its old text with the caret
 * where the finger left (seen on the emulator: the second swipe undone).
 */
fun Modifier.historySwipe(onSwipe: (up: Boolean) -> Unit): Modifier = composed {
    val swiped by rememberUpdatedState(onSwipe)
    val scope = rememberCoroutineScope()
    Modifier.pointerInput(Unit) {
        val minPx = ComposerHistory.SWIPE_MIN_DP.dp.toPx()
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            while (true) {
                val e = awaitPointerEvent(PointerEventPass.Initial)
                if (e.changes.size > 1) return@awaitEachGesture
                val c = e.changes.firstOrNull { it.id == down.id } ?: return@awaitEachGesture
                if (c.pressed) continue
                val d = c.position - down.position
                val up = ComposerHistory.swipe(d.x, d.y, c.uptimeMillis - down.uptimeMillis, minPx) ?: return@awaitEachGesture
                c.consume()
                scope.launch { swiped(up) }
                return@awaitEachGesture
            }
        }
    }
}
