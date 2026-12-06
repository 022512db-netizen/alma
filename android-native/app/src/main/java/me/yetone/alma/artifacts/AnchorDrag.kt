package me.yetone.alma.artifacts

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEvent

/**
 * One finger held still on the picture, a second one dragging: the left
 * button held while the second finger moves, as a thumb holds a trackpad's
 * click while a finger drags (iOS: AnchorDrag.swift). Touch drags from
 * where the second finger landed; the trackpad drags from the pointer.
 *
 * The first finger has to have settled (down a moment, still) before the
 * second comes: two fingers landing together, or the first one moving, are
 * a pinch or a scroll as before. While the first stays down the second may
 * lift and come back to carry the drag on (`MoverBack`); the first lifting
 * ends it.
 *
 * Fed touches by id (places in dp, times in ms); the steps it returns are
 * what the surface acts on.
 */
class AnchorDrag {
    sealed class Step {
        /** The second finger moved off where it landed (`at`): the button goes down… */
        data class Start(val at: Offset) : Step()
        /** …the second finger is here… */
        data class Move(val at: Offset) : Step()
        /** …lifted here, the first still down… */
        data class MoverUp(val at: Offset) : Step()
        /** …a finger back down here, carrying the drag on… */
        data class MoverBack(val at: Offset) : Step()
        /** …the first finger lifted: the drag is over… */
        data object AnchorUp : Step()
        /** …and every finger is off the glass. */
        data object Done : Step()
    }

    enum class Verdict { Pending, Dragging, Failed }

    var verdict = Verdict.Pending
        private set
    private var anchorId: Long? = null
    private var anchorAt = Offset.Zero
    private var anchorTime = 0L
    private var moverId: Long? = null
    private var moverAt = Offset.Zero
    private var anchorGone = false
    private val down = mutableSetOf<Long>()

    /** No finger of the gesture is on the glass. */
    val allUp: Boolean get() = down.isEmpty()

    fun began(id: Long, at: Offset, time: Long): List<Step> {
        down += id
        return when (verdict) {
            Verdict.Failed -> emptyList()
            Verdict.Pending -> {
                if (anchorId == null) {
                    anchorId = id; anchorAt = at; anchorTime = time
                } else if (moverId != null || time - anchorTime < SETTLE_MS) {
                    // A third finger, or the second too soon after the first: not ours.
                    verdict = Verdict.Failed
                } else {
                    moverId = id; moverAt = at
                }
                emptyList()
            }
            Verdict.Dragging -> {
                if (anchorGone || moverId != null) return emptyList()
                moverId = id; moverAt = at
                listOf(Step.MoverBack(at))
            }
        }
    }

    fun moved(id: Long, to: Offset): List<Step> = when (verdict) {
        Verdict.Failed -> emptyList()
        Verdict.Pending -> when {
            id == anchorId && (to - anchorAt).getDistance() > ANCHOR_SLOP -> { verdict = Verdict.Failed; emptyList() }
            id == moverId && (to - moverAt).getDistance() > MOVER_SLOP -> { verdict = Verdict.Dragging; listOf(Step.Start(moverAt), Step.Move(to)) }
            else -> emptyList()
        }
        Verdict.Dragging -> if (id == moverId) listOf(Step.Move(to)) else emptyList()
    }

    fun ended(id: Long, at: Offset): List<Step> {
        down -= id
        return when (verdict) {
            Verdict.Failed -> emptyList()
            // A finger lifted before anything dragged: a tap, a hold or a
            // two-finger tap, never this.
            Verdict.Pending -> { verdict = Verdict.Failed; emptyList() }
            Verdict.Dragging -> buildList {
                if (id == anchorId && !anchorGone) {
                    anchorGone = true
                    moverId = null
                    add(Step.AnchorUp)
                } else if (id == moverId) {
                    moverId = null
                    add(Step.MoverUp(at))
                }
                if (down.isEmpty()) add(Step.Done)
            }
        }
    }

    /** Every finger's news in a pointer event (dp places via `at`). */
    fun feed(event: PointerEvent, at: (Offset) -> Offset): List<Step> = buildList {
        for (c in event.changes) {
            val id = c.id.value
            when {
                c.pressed && !c.previousPressed -> addAll(began(id, at(c.position), c.uptimeMillis))
                !c.pressed && c.previousPressed -> addAll(ended(id, at(c.position)))
                c.pressed && c.position != c.previousPosition -> addAll(moved(id, at(c.position)))
            }
        }
    }

    companion object {
        /** How long the first finger is down, still, before a second one
         *  counts as dragging rather than the other half of a pinch. */
        const val SETTLE_MS = 200L
        /** How far the held finger may wander (dp). */
        const val ANCHOR_SLOP = 10f
        /** How far the second finger moves before the button goes down (dp). */
        const val MOVER_SLOP = 8f
    }
}
