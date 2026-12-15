package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

class SwipeReplyTest {
    private fun message(
        id: String,
        role: MessageRole = MessageRole.Assistant,
        text: String = "Hello from Alma",
    ) = ChatMessage(
        id = id,
        threadId = "t1",
        role = role,
        parts = listOf(Part.from(JsonValue.of("type" to "text", "text" to text))),
        metadata = MessageMetadata(JsonValue.Obj(emptyMap())),
        createdAt = Instant.EPOCH,
    )

    // MARK: Right-edge & TurnRail exclusion

    @Test fun rightEdgeAndTurnRailExclusion() {
        val width = 412f

        // Default right-edge bezel exclusion (28dp)
        assertTrue(SwipeReplyMetrics.isInRightEdgeZone(width, width))
        assertTrue(SwipeReplyMetrics.isInRightEdgeZone(width - SwipeReplyMetrics.EDGE_EXCLUSION_DP + 0.1f, width))
        assertFalse(SwipeReplyMetrics.isInRightEdgeZone(width - SwipeReplyMetrics.EDGE_EXCLUSION_DP, width))
        assertFalse(SwipeReplyMetrics.isInRightEdgeZone(200f, width))
        assertFalse(SwipeReplyMetrics.isInRightEdgeZone(200f, 0f))

        // Left side is not blocked by right-edge exclusion (LTR is rejected by direction gating)
        assertFalse(SwipeReplyMetrics.isInRightEdgeZone(10f, width))

        // TurnRail widens trailing exclusion to cover TurnRail touch width (30dp)
        val noRailRight = SwipeReplyMetrics.rightEdgeInset(hasTurnRail = false)
        val railRight = SwipeReplyMetrics.rightEdgeInset(hasTurnRail = true)
        assertEquals(SwipeReplyMetrics.EDGE_EXCLUSION_DP, noRailRight, 0.001f)
        assertEquals(maxOf(SwipeReplyMetrics.EDGE_EXCLUSION_DP, SwipeReplyMetrics.TURN_RAIL_EXCLUSION_DP), railRight, 0.001f)
        assertTrue(railRight >= 30f)
        assertTrue(SwipeReplyMetrics.isInRightEdgeZone(width - 29f, width, edgeInset = railRight))
        assertFalse(SwipeReplyMetrics.isInRightEdgeZone(width - 29f, width, edgeInset = noRailRight))
        assertFalse(SwipeReplyMetrics.isInRightEdgeZone(width - railRight, width, edgeInset = railRight))

        // System gesture inset larger than default/TurnRail is respected
        assertTrue(SwipeReplyMetrics.isInRightEdgeZone(width - 32f, width, edgeInset = 36f))
        assertFalse(SwipeReplyMetrics.isInRightEdgeZone(width - 36f, width, edgeInset = 36f))
    }

    // MARK: Horizontal vs vertical gating (right-to-left only)

    @Test fun lockDecisionGatingRightToLeftOnly() {
        // Sub-slop movement stays undecided (and exact negative slop stays undecided so inner scrollers claim first).
        assertEquals(SwipeReplyMetrics.LockDecision.Undecided, SwipeReplyMetrics.evaluateLock(5f, 2f))
        assertEquals(SwipeReplyMetrics.LockDecision.Undecided, SwipeReplyMetrics.evaluateLock(-5f, 2f))
        assertEquals(SwipeReplyMetrics.LockDecision.Undecided, SwipeReplyMetrics.evaluateLock(0f, 8f))
        assertEquals(SwipeReplyMetrics.LockDecision.Undecided, SwipeReplyMetrics.evaluateLock(-SwipeReplyMetrics.ACTIVATION_SLOP_DP, 0f))

        // Clear right-to-left intent locks horizontal.
        assertEquals(SwipeReplyMetrics.LockDecision.LockHorizontal, SwipeReplyMetrics.evaluateLock(-16f, 0f))
        assertEquals(SwipeReplyMetrics.LockDecision.LockHorizontal, SwipeReplyMetrics.evaluateLock(-20f, 10f))
        assertEquals(SwipeReplyMetrics.LockDecision.LockHorizontal, SwipeReplyMetrics.evaluateLock(-20f, -10f))

        // Left-to-right swipe ALWAYS rejects at/past slop so system back / NavStack pop / sidebar gestures stay untouched.
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(SwipeReplyMetrics.ACTIVATION_SLOP_DP, 0f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(16f, 0f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(20f, 10f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(20f, -10f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(80f, 0f))

        // Vertical scroll (up or down) or 45-degree diagonal rejects so LazyColumn scroll wins.
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(0f, 16f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(0f, -16f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(-14f, 14f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(-14f, -13f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(14f, 14f))
    }

    // MARK: Rubber-band physics & progress (right-to-left only)

    @Test fun visualOffsetLinearThenRubberBandedLeftwardAndZeroForRightward() {
        // Positive (left-to-right) and zero produce zero offset.
        assertEquals(0f, SwipeReplyMetrics.visualOffset(0f), 0.001f)
        assertEquals(0f, SwipeReplyMetrics.visualOffset(25f), 0.001f)
        assertEquals(0f, SwipeReplyMetrics.visualOffset(100f), 0.001f)

        // Negative (right-to-left): 1:1 linear down to -TRIGGER_THRESHOLD_DP, then rubber-banded toward -MAX_TRANSLATION_DP.
        assertEquals(-24f, SwipeReplyMetrics.visualOffset(-24f), 0.001f)
        assertEquals(
            -SwipeReplyMetrics.TRIGGER_THRESHOLD_DP,
            SwipeReplyMetrics.visualOffset(-SwipeReplyMetrics.TRIGGER_THRESHOLD_DP),
            0.001f,
        )

        val over1 = SwipeReplyMetrics.visualOffset(-80f)
        val over2 = SwipeReplyMetrics.visualOffset(-200f)
        val huge = SwipeReplyMetrics.visualOffset(-5_000f)

        assertTrue(over1 < -SwipeReplyMetrics.TRIGGER_THRESHOLD_DP)
        assertTrue(over2 < over1)
        assertTrue(over1 > -80f)
        assertTrue(over2 > -SwipeReplyMetrics.MAX_TRANSLATION_DP)
        assertTrue(huge > -SwipeReplyMetrics.MAX_TRANSLATION_DP)
        assertTrue(huge < -SwipeReplyMetrics.MAX_TRANSLATION_DP + 0.2f)
    }

    @Test fun progressClampsToUnitIntervalForLeftwardAndZeroForRightward() {
        assertEquals(0f, SwipeReplyMetrics.progress(100f), 0.001f)
        assertEquals(0f, SwipeReplyMetrics.progress(10f), 0.001f)
        assertEquals(0f, SwipeReplyMetrics.progress(0f), 0.001f)
        assertEquals(0.5f, SwipeReplyMetrics.progress(-SwipeReplyMetrics.TRIGGER_THRESHOLD_DP / 2f), 0.001f)
        assertEquals(1f, SwipeReplyMetrics.progress(-SwipeReplyMetrics.TRIGGER_THRESHOLD_DP), 0.001f)
        assertEquals(1f, SwipeReplyMetrics.progress(-200f), 0.001f)
    }

    @Test fun trailingBadgeGeometryAndReduceMotion() {
        // Normal bubble centers vertically regardless of touchY.
        assertEquals(30f, SwipeReplyMetrics.badgeCenterY(10f, 60f), 0.001f)
        // Tall bubble anchors near touchY, clamped inside margins.
        assertEquals(180f, SwipeReplyMetrics.badgeCenterY(180f, 400f), 0.001f)
        val margin = SwipeReplyMetrics.BADGE_SIZE_DP / 2f + SwipeReplyMetrics.BADGE_VERTICAL_PADDING_DP
        assertEquals(margin, SwipeReplyMetrics.badgeCenterY(2f, 400f), 0.001f)
        assertEquals(400f - margin, SwipeReplyMetrics.badgeCenterY(398f, 400f), 0.001f)
        assertEquals(200f, SwipeReplyMetrics.badgeCenterY(null, 400f), 0.001f)

        // Badge alpha starts hidden and reaches full opacity before threshold.
        assertEquals(0f, SwipeReplyMetrics.badgeAlpha(0f), 0.001f)
        assertEquals(0f, SwipeReplyMetrics.badgeAlpha(0.05f), 0.001f)
        assertTrue(SwipeReplyMetrics.badgeAlpha(0.4f) > 0.5f)
        assertEquals(1f, SwipeReplyMetrics.badgeAlpha(1f), 0.001f)

        // Badge scale pops on arm and stays 1.0 under Reduce Motion.
        assertTrue(SwipeReplyMetrics.badgeScale(0.2f, armed = false, reduceMotion = false) < 0.7f)
        assertEquals(1.12f, SwipeReplyMetrics.badgeScale(1f, armed = true, reduceMotion = false), 0.001f)
        assertEquals(1f, SwipeReplyMetrics.badgeScale(0.2f, armed = false, reduceMotion = true), 0.001f)
        assertEquals(1f, SwipeReplyMetrics.badgeScale(1f, armed = true, reduceMotion = true), 0.001f)

        // Trailing badge center X moves cleanly into the right gap without overlapping the bubble.
        val rowWidth = 360f
        val trailingCx = SwipeReplyMetrics.badgeCenterX(-SwipeReplyMetrics.TRIGGER_THRESHOLD_DP, 1f, rowWidth)
        assertEquals(rowWidth - 18f, trailingCx, 0.001f)
        assertTrue(trailingCx - SwipeReplyMetrics.BADGE_SIZE_DP / 2f > rowWidth - SwipeReplyMetrics.TRIGGER_THRESHOLD_DP)

        // Over-pull gently nudges the trailing badge deeper into the widened gap.
        val insetOver = SwipeReplyMetrics.badgeCenterInset(-64f, 1f)
        assertTrue(insetOver > 18f)
    }

    // MARK: State machine (right-to-left triggers, left-to-right never triggers)

    @Test fun stateMachineLeftSwipeThresholdHapticAndRetreatRearm() {
        val s = SwipeReplyState()

        // Inactive updates do nothing.
        assertFalse(s.update(-100f))
        assertFalse(s.armed)

        s.begin()
        assertTrue(s.active)
        assertFalse(s.armed)

        // Below threshold: negative visualOffset, not armed, no haptic.
        assertFalse(s.update(-30f))
        assertFalse(s.armed)
        assertEquals(-30f, s.visualOffset, 0.001f)
        assertEquals(30f / SwipeReplyMetrics.TRIGGER_THRESHOLD_DP, s.progress, 0.001f)

        // Cross negative threshold: arms and fires haptic ONCE.
        assertTrue(s.update(-SwipeReplyMetrics.TRIGGER_THRESHOLD_DP))
        assertTrue(s.armed)
        assertEquals(-SwipeReplyMetrics.TRIGGER_THRESHOLD_DP, s.visualOffset, 0.001f)

        // Continuing further left does not re-fire haptic, visualOffset rubber-bands negatively.
        assertFalse(s.update(-80f))
        assertTrue(s.armed)
        assertTrue(s.visualOffset < -SwipeReplyMetrics.TRIGGER_THRESHOLD_DP)
        assertTrue(s.visualOffset > -SwipeReplyMetrics.MAX_TRANSLATION_DP)

        // Small jitter above disarm magnitude stays armed without re-firing.
        assertFalse(s.update(-(SwipeReplyMetrics.DISARM_THRESHOLD_DP + 1f)))
        assertTrue(s.armed)

        // Dragging back toward zero below disarm magnitude disarms cleanly.
        assertFalse(s.update(-(SwipeReplyMetrics.DISARM_THRESHOLD_DP - 1f)))
        assertFalse(s.armed)

        // Overshooting past zero into positive clamps to 0 and NEVER arms.
        assertFalse(s.update(80f))
        assertEquals(0f, s.rawTranslation, 0.001f)
        assertEquals(0f, s.visualOffset, 0.001f)
        assertEquals(0f, s.progress, 0.001f)
        assertFalse(s.armed)

        // Re-crossing negative threshold re-arms and fires haptic again.
        assertTrue(s.update(-(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP + 4f)))
        assertTrue(s.armed)

        // Releasing while armed triggers reply and resets state.
        assertTrue(s.end())
        assertFalse(s.active)
        assertFalse(s.armed)
        assertEquals(0f, s.rawTranslation, 0.001f)
    }

    @Test fun stateMachineLeftToRightSwipeNeverTriggersReply() {
        val s = SwipeReplyState()
        s.begin()
        assertFalse(s.update(30f))
        assertFalse(s.update(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP))
        assertFalse(s.update(120f))
        assertEquals(0f, s.rawTranslation, 0.001f)
        assertEquals(0f, s.visualOffset, 0.001f)
        assertEquals(0f, s.progress, 0.001f)
        assertFalse(s.armed)
        assertFalse("left-to-right swipe must NEVER trigger reply", s.end())
    }

    @Test fun stateMachineRetreatReleaseAndCancelDoNotTriggerReply() {
        val s = SwipeReplyState()
        s.begin()
        assertTrue(s.update(-60f))
        assertFalse(s.update(-20f))
        assertFalse(s.armed)
        assertFalse("releasing after retreating below disarm must not trigger reply", s.end())

        s.begin()
        assertTrue(s.update(-60f))
        s.cancel()
        assertFalse(s.active)
        assertFalse(s.armed)
        assertEquals(0f, s.rawTranslation, 0.001f)
        assertFalse("cancelled swipe must not trigger reply", s.end())
    }

    // MARK: Eligibility rules

    @Test fun eligibilityRules() {
        assertTrue(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = false, isStreaming = false, isEditing = false,
                role = MessageRole.Assistant, replyText = "Hello from Alma",
            ),
        )
        assertTrue(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = false, isStreaming = false, isEditing = false,
                role = MessageRole.User, replyText = "Check the logs",
            ),
        )
        assertFalse(
            SwipeReplyMetrics.canReply(
                hasThread = false, isOptimistic = false, isStreaming = false, isEditing = false,
                role = MessageRole.Assistant, replyText = "Hello",
            ),
        )
        assertFalse(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = true, isStreaming = false, isEditing = false,
                role = MessageRole.User, replyText = "Sending...",
            ),
        )
        assertFalse(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = false, isStreaming = true, isEditing = false,
                role = MessageRole.Assistant, replyText = "Half written...",
            ),
        )
        assertFalse(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = false, isStreaming = false, isEditing = true,
                role = MessageRole.Assistant, replyText = "Hello",
            ),
        )
        assertFalse(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = false, isStreaming = false, isEditing = false,
                role = MessageRole.System, replyText = "System note",
            ),
        )
        assertFalse(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = false, isStreaming = false, isEditing = false,
                role = MessageRole.Assistant, replyText = null,
            ),
        )
        assertFalse(
            SwipeReplyMetrics.canReply(
                hasThread = true, isOptimistic = false, isStreaming = false, isEditing = false,
                role = MessageRole.Assistant, replyText = "   \n\t  ",
            ),
        )
    }

    // MARK: ReplySelection keyboard focus token

    @Test fun replySelectionIncrementsFocusTokenEvenWhenReReplyingToSameMessage() {
        val m1 = message("m1", MessageRole.Assistant, "First bubble")
        val optimistic = message("optimistic-1", MessageRole.User, "draft")

        var sel = ThreadModel.ReplySelection()
        assertNull(sel.replying)
        assertEquals(0, sel.focusToken)

        // First swipe-reply sets replying and bumps focus token.
        sel = sel.begin(m1, "First bubble", isEditing = false)
        assertEquals(ReplyTo("m1", "t1", MessageRole.Assistant, "First bubble"), sel.replying)
        assertEquals(1, sel.focusToken)

        // Re-replying to the exact same message (after keyboard dismissed) still bumps focus token.
        sel = sel.begin(m1, "First bubble", isEditing = false)
        assertEquals(ReplyTo("m1", "t1", MessageRole.Assistant, "First bubble"), sel.replying)
        assertEquals(2, sel.focusToken)

        // Swiping a second bubble of the same multi-bubble assistant message updates excerpt and bumps token.
        sel = sel.begin(m1, "Second bubble", isEditing = false)
        assertEquals("Second bubble", sel.replying?.excerpt)
        assertEquals(3, sel.focusToken)

        // Cancelling clears replying without bumping focus token.
        sel = sel.cancel()
        assertNull(sel.replying)
        assertEquals(3, sel.focusToken)

        // Optimistic message is rejected and does not bump focus token.
        sel = sel.begin(optimistic, "draft", isEditing = false)
        assertNull(sel.replying)
        assertEquals(3, sel.focusToken)

        // Active edit blocks beginReply and does not bump focus token.
        sel = sel.begin(m1, "First bubble", isEditing = true)
        assertNull(sel.replying)
        assertEquals(3, sel.focusToken)

        // Deleting matching message clears replying without bumping focus token.
        sel = sel.begin(m1, "First bubble", isEditing = false)
        assertNotNull(sel.replying)
        assertEquals(4, sel.focusToken)
        sel = sel.clearIfMatches("m1")
        assertNull(sel.replying)
        assertEquals(4, sel.focusToken)
    }
}
