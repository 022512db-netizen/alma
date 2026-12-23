package me.yetone.alma.design

import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEvent
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.PointerInputModifierNode
import androidx.compose.ui.node.currentValueOf
import androidx.compose.ui.node.CompositionLocalConsumerModifierNode
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Runs [ready] when a finger comes to rest on the element, before it lifts:
 * a tap holds the glass for 60–120 ms, long enough to have what it opens
 * read and laid out by the time it lands. A finger that sets off to scroll
 * moves past the slop first and asks for nothing.
 *
 * It watches the raw touches and takes none of them. `interactionSource`
 * can't tell: in a scrolling list Compose holds a press back 100 ms, so a
 * quick tap's press comes together with its release.
 */
fun Modifier.beforeTap(ready: () -> Unit): Modifier = this then BeforeTapElement(ready)

/** Whether a finger has come to rest, told touch by touch (pure, for tests). */
internal class Resting(private val slop: Float) {
    private var from: Offset? = null

    /** A finger is down and has stayed where it landed. */
    val waiting: Boolean get() = from != null

    fun down(at: Offset) { from = at }

    /** False once the finger has set off. */
    fun move(to: Offset): Boolean {
        val f = from ?: return false
        if ((to - f).getDistance() <= slop) return true
        from = null
        return false
    }

    /** Taken: at rest long enough, or lifted where it landed. */
    fun take(): Boolean {
        val rested = from != null
        from = null
        return rested
    }

    fun cancel() { from = null }
}

private const val REST_MS = 24L

private data class BeforeTapElement(val ready: () -> Unit) : ModifierNodeElement<BeforeTapNode>() {
    override fun create() = BeforeTapNode(ready)
    override fun update(node: BeforeTapNode) { node.ready = ready }
    override fun InspectorInfo.inspectableProperties() { name = "beforeTap" }
}

private class BeforeTapNode(var ready: () -> Unit) : Modifier.Node(), PointerInputModifierNode, CompositionLocalConsumerModifierNode {
    private var finger: Resting? = null
    private var rest: Job? = null

    override fun onPointerEvent(pointerEvent: PointerEvent, pass: PointerEventPass, bounds: IntSize) {
        if (pass != PointerEventPass.Initial) return
        val touch = pointerEvent.changes.firstOrNull() ?: return
        when (pointerEvent.type) {
            PointerEventType.Press -> {
                // A second finger is no tap.
                if (pointerEvent.changes.size > 1) return stop()
                val f = finger ?: Resting(currentValueOf(LocalViewConfiguration).touchSlop).also { finger = it }
                f.down(touch.position)
                rest?.cancel()
                rest = coroutineScope.launch {
                    delay(REST_MS)
                    if (f.take()) ready()
                }
            }
            PointerEventType.Move -> if (finger?.waiting == true && finger?.move(touch.position) == false) stop()
            PointerEventType.Release -> {
                val rested = finger?.take() == true
                stop()
                if (rested) ready()
            }
        }
    }

    override fun onCancelPointerInput() = stop()

    override fun onDetach() = stop()

    private fun stop() {
        finger?.cancel()
        rest?.cancel()
        rest = null
    }
}
