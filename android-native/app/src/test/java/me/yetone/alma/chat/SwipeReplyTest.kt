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

    // MARK: Edge-back exclusion

    @Test fun edgeBackZoneExcludesLeftBezel() {
        assertTrue(SwipeReplyMetrics.isInEdgeBackZone(0f))
        assertTrue(SwipeReplyMetrics.isInEdgeBackZone(12f))
        assertTrue(SwipeReplyMetrics.isInEdgeBackZone(SwipeReplyMetrics.EDGE_EXCLUSION_DP - 0.1f))
        assertFalse(SwipeReplyMetrics.isInEdgeBackZone(SwipeReplyMetrics.EDGE_EXCLUSION_DP))
        assertFalse(SwipeReplyMetrics.isInEdgeBackZone(80f))
        assertTrue(SwipeReplyMetrics.isInEdgeBackZone(35f, edgeInset = 40f))
        assertFalse(SwipeReplyMetrics.isInEdgeBackZone(40f, edgeInset = 40f))
    }

    // MARK: Horizontal vs vertical gating

    @Test fun lockDecisionGating() {
        // Sub-slop movement stays undecided.
        assertEquals(SwipeReplyMetrics.LockDecision.Undecided, SwipeReplyMetrics.evaluateLock(5f, 2f))
        assertEquals(SwipeReplyMetrics.LockDecision.Undecided, SwipeReplyMetrics.evaluateLock(0f, 8f))

        // Clear rightward intent locks horizontal.
        assertEquals(SwipeReplyMetrics.LockDecision.LockHorizontal, SwipeReplyMetrics.evaluateLock(16f, 0f))
        assertEquals(SwipeReplyMetrics.LockDecision.LockHorizontal, SwipeReplyMetrics.evaluateLock(20f, 10f))
        assertEquals(SwipeReplyMetrics.LockDecision.LockHorizontal, SwipeReplyMetrics.evaluateLock(20f, -10f))

        // Vertical scroll (up or down) or 45-degree diagonal rejects so LazyColumn scroll wins.
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(0f, 16f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(0f, -16f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(14f, 14f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(14f, -12f))

        // Leftward swipe rejects immediately past slop.
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(-14f, 0f))
        assertEquals(SwipeReplyMetrics.LockDecision.Reject, SwipeReplyMetrics.evaluateLock(-18f, 3f))
    }

    // MARK: Rubber-band physics & progress

    @Test fun visualOffsetLinearThenRubberBandedAndBounded() {
        assertEquals(0f, SwipeReplyMetrics.visualOffset(-25f), 0.001f)
        assertEquals(0f, SwipeReplyMetrics.visualOffset(0f), 0.001f)
        assertEquals(24f, SwipeReplyMetrics.visualOffset(24f), 0.001f)
        assertEquals(
            SwipeReplyMetrics.TRIGGER_THRESHOLD_DP,
            SwipeReplyMetrics.visualOffset(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP),
            0.001f,
        )

        val over1 = SwipeReplyMetrics.visualOffset(80f)
        val over2 = SwipeReplyMetrics.visualOffset(200f)
        val huge = SwipeReplyMetrics.visualOffset(5_000f)

        assertTrue(over1 > SwipeReplyMetrics.TRIGGER_THRESHOLD_DP)
        assertTrue(over2 > over1)
        assertTrue(over1 < 80f)
        assertTrue(over2 < SwipeReplyMetrics.MAX_TRANSLATION_DP)
        assertTrue(huge < SwipeReplyMetrics.MAX_TRANSLATION_DP)
        assertTrue(huge > SwipeReplyMetrics.MAX_TRANSLATION_DP - 0.2f)
    }

    @Test fun progressClampsToUnitInterval() {
        assertEquals(0f, SwipeReplyMetrics.progress(-10f), 0.001f)
        assertEquals(0f, SwipeReplyMetrics.progress(0f), 0.001f)
        assertEquals(0.5f, SwipeReplyMetrics.progress(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP / 2f), 0.001f)
        assertEquals(1f, SwipeReplyMetrics.progress(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP), 0.001f)
        assertEquals(1f, SwipeReplyMetrics.progress(200f), 0.001f)
    }

    @Test fun badgeGeometryAndReduceMotion() {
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

        // Leading badge center X moves smoothly into the gap without overlapping the bubble.
        val cxAtTrigger = SwipeReplyMetrics.badgeCenterX(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP, 1f)
        assertEquals(18f, cxAtTrigger, 0.001f)
        assertTrue(cxAtTrigger + SwipeReplyMetrics.BADGE_SIZE_DP / 2f < SwipeReplyMetrics.TRIGGER_THRESHOLD_DP)
    }

    // MARK: State machine (threshold, haptic, retreat / re-arm, cancel)

    @Test fun stateMachineThresholdHapticAndRetreatRearm() {
        val s = SwipeReplyState()

        // Inactive updates do nothing.
        assertFalse(s.update(100f))
        assertFalse(s.armed)

        s.begin()
        assertTrue(s.active)
        assertFalse(s.armed)

        // Below threshold: not armed, no haptic.
        assertFalse(s.update(30f))
        assertFalse(s.armed)

        // Cross threshold: arms and fires haptic ONCE.
        assertTrue(s.update(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP))
        assertTrue(s.armed)

        // Continuing further does not re-fire haptic.
        assertFalse(s.update(80f))
        assertTrue(s.armed)

        // Small jitter above disarm threshold stays armed without re-firing.
        assertFalse(s.update(SwipeReplyMetrics.DISARM_THRESHOLD_DP + 1f))
        assertTrue(s.armed)

        // Dragging back below disarm threshold disarms cleanly.
        assertFalse(s.update(SwipeReplyMetrics.DISARM_THRESHOLD_DP - 1f))
        assertFalse(s.armed)

        // Re-crossing threshold re-arms and fires haptic again.
        assertTrue(s.update(SwipeReplyMetrics.TRIGGER_THRESHOLD_DP + 4f))
        assertTrue(s.armed)

        // Releasing while armed triggers reply and resets state.
        assertTrue(s.end())
        assertFalse(s.active)
        assertFalse(s.armed)
        assertEquals(0f, s.rawTranslation, 0.001f)
    }

    @Test fun stateMachineRetreatReleaseAndCancelDoNotTriggerReply() {
        val s = SwipeReplyState()
        s.begin()
        assertTrue(s.update(60f))
        assertFalse(s.update(20f))
        assertFalse(s.armed)
        assertFalse("releasing after retreating below disarm must not trigger reply", s.end())

        s.begin()
        assertTrue(s.update(60f))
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
