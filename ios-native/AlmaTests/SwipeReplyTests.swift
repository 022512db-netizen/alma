import XCTest
@testable import Alma

final class SwipeReplyTests: XCTestCase {
    // MARK: - Edge-Back Exclusion

    func testEdgeBackZoneExcludesLeftBezel() {
        XCTAssertTrue(SwipeReplyMetrics.isInEdgeBackZone(startX: 0))
        XCTAssertTrue(SwipeReplyMetrics.isInEdgeBackZone(startX: 12))
        XCTAssertTrue(SwipeReplyMetrics.isInEdgeBackZone(startX: SwipeReplyMetrics.edgeExclusion - 0.1))
        XCTAssertFalse(SwipeReplyMetrics.isInEdgeBackZone(startX: SwipeReplyMetrics.edgeExclusion))
        XCTAssertFalse(SwipeReplyMetrics.isInEdgeBackZone(startX: 80))
        XCTAssertTrue(SwipeReplyMetrics.isInEdgeBackZone(startX: 35, edgeInset: 40))
        XCTAssertFalse(SwipeReplyMetrics.isInEdgeBackZone(startX: 40, edgeInset: 40))
    }

    // MARK: - Horizontal vs Vertical Gating

    func testLockDecisionGating() {
        // Sub-slop movement stays undecided.
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 5, dy: 2), .undecided)
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 0, dy: 8), .undecided)

        // Clear rightward intent locks horizontal.
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 16, dy: 0), .lockHorizontal)
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 20, dy: 10), .lockHorizontal)
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 20, dy: -10), .lockHorizontal)

        // Vertical scroll (up or down) or 45-degree diagonal rejects so vertical scroll wins.
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 0, dy: 16), .reject)
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 0, dy: -16), .reject)
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 14, dy: 14), .reject)
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: 14, dy: -12), .reject)

        // Leftward swipe rejects immediately past slop.
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: -14, dy: 0), .reject)
        XCTAssertEqual(SwipeReplyMetrics.evaluateLock(dx: -18, dy: 3), .reject)
    }

    func testShouldBeginPanRequiresRightwardDominance() {
        XCTAssertTrue(SwipeReplyMetrics.shouldBeginPan(dx: 14, dy: 0))
        XCTAssertTrue(SwipeReplyMetrics.shouldBeginPan(dx: 20, dy: 10))
        XCTAssertFalse(SwipeReplyMetrics.shouldBeginPan(dx: 10, dy: 10))
        XCTAssertFalse(SwipeReplyMetrics.shouldBeginPan(dx: 0, dy: 20))
        XCTAssertFalse(SwipeReplyMetrics.shouldBeginPan(dx: -20, dy: 0))
    }

    // MARK: - Rubber-Band Physics & Progress

    func testVisualOffsetLinearThenRubberBandedAndBounded() {
        XCTAssertEqual(SwipeReplyMetrics.visualOffset(rawTranslation: -25), 0)
        XCTAssertEqual(SwipeReplyMetrics.visualOffset(rawTranslation: 0), 0)
        XCTAssertEqual(SwipeReplyMetrics.visualOffset(rawTranslation: 24), 24, accuracy: 0.001)
        XCTAssertEqual(
            SwipeReplyMetrics.visualOffset(rawTranslation: SwipeReplyMetrics.triggerThreshold),
            SwipeReplyMetrics.triggerThreshold,
            accuracy: 0.001
        )

        let over1 = SwipeReplyMetrics.visualOffset(rawTranslation: 80)
        let over2 = SwipeReplyMetrics.visualOffset(rawTranslation: 200)
        let huge = SwipeReplyMetrics.visualOffset(rawTranslation: 5_000)

        XCTAssertGreaterThan(over1, SwipeReplyMetrics.triggerThreshold)
        XCTAssertGreaterThan(over2, over1)
        XCTAssertLessThan(over1, 80)
        XCTAssertLessThan(over2, SwipeReplyMetrics.maxTranslation)
        XCTAssertLessThan(huge, SwipeReplyMetrics.maxTranslation)
        XCTAssertGreaterThan(huge, SwipeReplyMetrics.maxTranslation - 0.2)
    }

    func testProgressClampsToUnitInterval() {
        XCTAssertEqual(SwipeReplyMetrics.progress(rawTranslation: -10), 0)
        XCTAssertEqual(SwipeReplyMetrics.progress(rawTranslation: 0), 0)
        XCTAssertEqual(
            SwipeReplyMetrics.progress(rawTranslation: SwipeReplyMetrics.triggerThreshold / 2),
            0.5,
            accuracy: 0.001
        )
        XCTAssertEqual(SwipeReplyMetrics.progress(rawTranslation: SwipeReplyMetrics.triggerThreshold), 1)
        XCTAssertEqual(SwipeReplyMetrics.progress(rawTranslation: 200), 1)
    }

    func testBadgeGeometryAndReduceMotion() {
        // Normal bubble centers vertically regardless of touchY.
        XCTAssertEqual(SwipeReplyMetrics.badgeCenterY(touchY: 10, contentHeight: 60), 30, accuracy: 0.001)
        // Tall bubble anchors near touchY, clamped inside margins.
        XCTAssertEqual(SwipeReplyMetrics.badgeCenterY(touchY: 180, contentHeight: 400), 180, accuracy: 0.001)
        let margin = SwipeReplyMetrics.badgeSize / 2 + SwipeReplyMetrics.badgeVerticalPadding
        XCTAssertEqual(SwipeReplyMetrics.badgeCenterY(touchY: 2, contentHeight: 400), margin, accuracy: 0.001)
        XCTAssertEqual(SwipeReplyMetrics.badgeCenterY(touchY: 398, contentHeight: 400), 400 - margin, accuracy: 0.001)
        XCTAssertEqual(SwipeReplyMetrics.badgeCenterY(touchY: nil, contentHeight: 400), 200, accuracy: 0.001)

        // Badge alpha starts hidden and reaches full opacity before threshold.
        XCTAssertEqual(SwipeReplyMetrics.badgeAlpha(progress: 0), 0, accuracy: 0.001)
        XCTAssertEqual(SwipeReplyMetrics.badgeAlpha(progress: 0.05), 0, accuracy: 0.001)
        XCTAssertGreaterThan(SwipeReplyMetrics.badgeAlpha(progress: 0.4), 0.5)
        XCTAssertEqual(SwipeReplyMetrics.badgeAlpha(progress: 1.0), 1.0, accuracy: 0.001)

        // Badge scale pops on arm and stays 1.0 under Reduce Motion.
        XCTAssertLessThan(SwipeReplyMetrics.badgeScale(progress: 0.2, armed: false, reduceMotion: false), 0.7)
        XCTAssertEqual(SwipeReplyMetrics.badgeScale(progress: 1.0, armed: true, reduceMotion: false), 1.12, accuracy: 0.001)
        XCTAssertEqual(SwipeReplyMetrics.badgeScale(progress: 0.2, armed: false, reduceMotion: true), 1.0, accuracy: 0.001)
        XCTAssertEqual(SwipeReplyMetrics.badgeScale(progress: 1.0, armed: true, reduceMotion: true), 1.0, accuracy: 0.001)

        // Leading badge center X moves smoothly into the gap without overlapping the bubble.
        let cxAtTrigger = SwipeReplyMetrics.badgeCenterX(
            visualOffset: SwipeReplyMetrics.triggerThreshold,
            progress: 1.0
        )
        XCTAssertEqual(cxAtTrigger, 18, accuracy: 0.001)
        XCTAssertLessThan(cxAtTrigger + SwipeReplyMetrics.badgeSize / 2, SwipeReplyMetrics.triggerThreshold)
    }

    // MARK: - State Machine (Threshold, Haptic, Retreat / Re-arm, Cancel)

    func testStateMachineThresholdHapticAndRetreatRearm() {
        var s = SwipeReplyState()

        // Inactive updates do nothing.
        XCTAssertFalse(s.update(rawTranslation: 100))
        XCTAssertFalse(s.armed)

        s.begin()
        XCTAssertTrue(s.active)
        XCTAssertFalse(s.armed)

        // Below threshold: not armed, no haptic.
        XCTAssertFalse(s.update(rawTranslation: 30))
        XCTAssertFalse(s.armed)

        // Cross threshold: arms and fires haptic ONCE.
        XCTAssertTrue(s.update(rawTranslation: SwipeReplyMetrics.triggerThreshold))
        XCTAssertTrue(s.armed)

        // Continuing further does not re-fire haptic.
        XCTAssertFalse(s.update(rawTranslation: 80))
        XCTAssertTrue(s.armed)

        // Small jitter above disarmThreshold stays armed without re-firing.
        XCTAssertFalse(s.update(rawTranslation: SwipeReplyMetrics.disarmThreshold + 1))
        XCTAssertTrue(s.armed)

        // Dragging back below disarmThreshold disarms cleanly.
        XCTAssertFalse(s.update(rawTranslation: SwipeReplyMetrics.disarmThreshold - 1))
        XCTAssertFalse(s.armed)

        // Re-crossing threshold re-arms and fires haptic again.
        XCTAssertTrue(s.update(rawTranslation: SwipeReplyMetrics.triggerThreshold + 4))
        XCTAssertTrue(s.armed)

        // Releasing while armed triggers reply and resets state.
        XCTAssertTrue(s.end())
        XCTAssertFalse(s.active)
        XCTAssertFalse(s.armed)
        XCTAssertEqual(s.rawTranslation, 0)
    }

    func testStateMachineRetreatReleaseAndCancelDoNotTriggerReply() {
        var s = SwipeReplyState()
        s.begin()
        XCTAssertTrue(s.update(rawTranslation: 60))
        XCTAssertFalse(s.update(rawTranslation: 20))
        XCTAssertFalse(s.armed)
        XCTAssertFalse(s.end(), "releasing after sliding back below disarm threshold must not trigger reply")

        s.begin()
        XCTAssertTrue(s.update(rawTranslation: 60))
        s.cancel()
        XCTAssertFalse(s.active)
        XCTAssertFalse(s.armed)
        XCTAssertEqual(s.rawTranslation, 0)
        XCTAssertFalse(s.end(), "cancelled swipe must not trigger reply")
    }

    // MARK: - Eligibility Rules

    func testEligibilityRules() {
        // Normal assistant and user messages are eligible.
        XCTAssertTrue(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: false, isStreaming: false, isEditing: false,
            role: .assistant, replyText: "Hello from Alma"
        ))
        XCTAssertTrue(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: false, isStreaming: false, isEditing: false,
            role: .user, replyText: "Check the logs"
        ))

        // No thread.
        XCTAssertFalse(SwipeReplyMetrics.canReply(
            hasThread: false, isOptimistic: false, isStreaming: false, isEditing: false,
            role: .assistant, replyText: "Hello"
        ))
        // Optimistic (unsent) message.
        XCTAssertFalse(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: true, isStreaming: false, isEditing: false,
            role: .user, replyText: "Sending..."
        ))
        // Currently streaming assistant reply.
        XCTAssertFalse(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: false, isStreaming: true, isEditing: false,
            role: .assistant, replyText: "Half written..."
        ))
        // Editing another message.
        XCTAssertFalse(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: false, isStreaming: false, isEditing: true,
            role: .assistant, replyText: "Hello"
        ))
        // System role.
        XCTAssertFalse(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: false, isStreaming: false, isEditing: false,
            role: .system, replyText: "System note"
        ))
        // Empty / work-only / widget-only bubble with no quotable text.
        XCTAssertFalse(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: false, isStreaming: false, isEditing: false,
            role: .assistant, replyText: nil
        ))
        XCTAssertFalse(SwipeReplyMetrics.canReply(
            hasThread: true, isOptimistic: false, isStreaming: false, isEditing: false,
            role: .assistant, replyText: "   \n\t  "
        ))
    }

    // MARK: - Keyboard Focus Token on ThreadModel.beginReply

    @MainActor
    func testBeginReplyIncrementsFocusTokenEvenWhenReReplyingToSameMessage() throws {
        let app = AppModel()
        let model = ThreadModel(threadId: "t1", app: app)
        let msg = try XCTUnwrap(ChatMessage(.object([
            "id": "m1",
            "threadId": "t1",
            "message": .object([
                "role": "assistant",
                "parts": .array([.object(["type": "text", "text": "First bubble"])]),
            ]),
        ])))
        let userMsg = try XCTUnwrap(ChatMessage(.object([
            "id": "u1",
            "threadId": "t1",
            "message": .object([
                "role": "user",
                "parts": .array([.object(["type": "text", "text": "Original prompt"])]),
            ]),
        ])))

        XCTAssertEqual(model.replyFocusToken, 0)

        // First swipe-reply sets replying and bumps focus token.
        model.beginReply(msg, text: "First bubble")
        XCTAssertEqual(model.replying, ReplyTo(messageId: "m1", threadId: "t1", role: .assistant, excerpt: "First bubble"))
        XCTAssertEqual(model.replyFocusToken, 1)

        // Swiping the EXACT same message again after keyboard was dismissed still bumps focus token.
        model.beginReply(msg, text: "First bubble")
        XCTAssertEqual(model.replying, ReplyTo(messageId: "m1", threadId: "t1", role: .assistant, excerpt: "First bubble"))
        XCTAssertEqual(model.replyFocusToken, 2)

        // Swiping a second bubble of the same multi-bubble assistant message quotes that bubble and bumps focus token.
        model.beginReply(msg, text: "Second bubble")
        XCTAssertEqual(model.replying?.excerpt, "Second bubble")
        XCTAssertEqual(model.replyFocusToken, 3)

        // Cancelling reply clears replying without bumping focus token.
        model.cancelReply()
        XCTAssertNil(model.replying)
        XCTAssertEqual(model.replyFocusToken, 3)

        // Optimistic message cannot trigger reply or bump focus token.
        let optimistic = ChatMessage(optimisticId: "optimistic-1", threadId: "t1", text: "draft", files: [])
        model.beginReply(optimistic, text: "draft")
        XCTAssertNil(model.replying)
        XCTAssertEqual(model.replyFocusToken, 3)

        // Editing blocks beginReply and does not bump focus token.
        model.beginEdit(userMsg)
        model.beginReply(msg, text: "First bubble")
        XCTAssertNil(model.replying)
        XCTAssertEqual(model.replyFocusToken, 3)

        model.cancelEdit()
        model.beginReply(msg, text: "First bubble")
        XCTAssertNotNil(model.replying)
        XCTAssertEqual(model.replyFocusToken, 4)

        // Taking reply on send clears replying without bumping focus token.
        XCTAssertNotNil(model.takeReply())
        XCTAssertNil(model.replying)
        XCTAssertEqual(model.replyFocusToken, 4)
    }
}
