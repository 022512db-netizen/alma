import XCTest
@testable import Alma

/// The messenger layout a bot room and a bot DM draw in (BotIMStream): who
/// wrote each bubble, which bubbles group, and where a time goes.
@MainActor
final class BotIMStreamTests: XCTestCase {
    /// A message `second` seconds past 15:00 on 2026-12-21 (or past `hour`),
    /// in the reader's own timezone so the day boundaries the layout reads
    /// hold.
    private func message(
        _ id: String,
        _ second: Double,
        role: String = "assistant",
        botId: String? = nil,
        botName: String? = nil,
        text: String = "hello",
        day: Int = 21,
        hour: Int = 15,
        parts: [JSONValue]? = nil
    ) -> ChatMessage {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone.current
        var comps = DateComponents()
        comps.year = 2026
        comps.month = 12
        comps.day = day
        comps.hour = hour
        comps.minute = 0
        comps.second = Int(second)
        let at = cal.date(from: comps)!
        var meta: [String: JSONValue] = [:]
        if let botId { meta["botAuthor"] = ["botId": .string(botId), "slug": .string(botId), "name": .string(botName ?? botId)] }
        let payload: [String: JSONValue] = [
            "id": .string(id),
            "threadId": .string("th_room"),
            "message": [
                "role": .string(role),
                "parts": .array(parts ?? [["type": "text", "text": .string(text)]]),
            ],
            "metadata": .object(meta),
            "createdAt": .string(ISO8601DateFormatter().string(from: at)),
        ]
        return ChatMessage(.object(payload))!
    }

    private func text(_ s: String) -> [String: JSONValue] { ["type": "text", "text": .string(s)] }

    /// One of the JSON fixtures below, parsed.
    private func json(_ text: String) -> JSONValue { JSONValue.parse(text)! }

    /// Two bots in a room, one after the other, then you: three groups.
    func testGroupsBySenderAndNeverSplitsBetweenBots() {
        let rows = BotIMLayout.rows(for: [
            message("a1", 0, botId: "dev", text: "one"),
            message("a2", 30, botId: "dev", text: "two"),
            message("b1", 40, botId: "pm", text: "three"),
            message("u1", 50, role: "user", text: "four"),
        ], kind: .room)

        XCTAssertEqual(rows.map(\.messageId), ["a1", "a2", "b1", "u1"])
        // The first bubble of the transcript carries its time; no other gap
        // here is five minutes, so no other bubble does.
        XCTAssertNotNil(rows[0].stamp)
        XCTAssertNil(rows[1].stamp)
        XCTAssertNil(rows[2].stamp)
        XCTAssertNil(rows[3].stamp)

        // Two from the same bot: one group, 4pt apart, only its head shows
        // the face and name and only its tail takes the tight corner.
        XCTAssertTrue(rows[0].groupHead)
        XCTAssertFalse(rows[0].groupTail)
        XCTAssertFalse(rows[1].groupHead)
        XCTAssertTrue(rows[1].groupTail)
        XCTAssertEqual(rows[1].gap, BotIMLayout.inGroupGap)

        // Another bot, and then you: new groups, 16pt apart.
        XCTAssertTrue(rows[2].groupHead)
        XCTAssertTrue(rows[2].groupTail)
        XCTAssertEqual(rows[2].gap, BotIMLayout.betweenGroupsGap)
        XCTAssertTrue(rows[3].groupHead)
        XCTAssertEqual(rows[3].gap, BotIMLayout.betweenGroupsGap)
        XCTAssertEqual(rows[3].side, .mine)
        XCTAssertNil(rows[3].author)
        XCTAssertEqual(rows[0].author?.botId, "dev")
    }

    /// A pause of more than five minutes — or a new day — marks the time;
    /// a shorter pause does not.
    func testTimeSeparatorOnlyAfterAPauseOrANewDay() {
        // Four minutes after the first, then five minutes and a second after
        // that one: only the second pause is marked.
        let paused = BotIMLayout.rows(for: [
            message("a", 0, botId: "dev"),
            message("b", 4 * 60, botId: "dev"),
            message("c", 4 * 60 + 5 * 60 + 1, botId: "dev"),
        ], kind: .room)
        XCTAssertNil(paused[1].stamp)
        XCTAssertNotNil(paused[2].stamp)

        // Same sender, still two groups: the pause broke them.
        XCTAssertTrue(paused[1].groupHead)
        XCTAssertEqual(paused[1].gap, BotIMLayout.betweenGroupsGap)
        XCTAssertTrue(paused[2].groupHead)
        XCTAssertEqual(paused[2].gap, BotIMLayout.betweenGroupsGap)

        let midnight = BotIMLayout.rows(for: [
            message("a", 0, botId: "dev", day: 21, hour: 23),
            message("b", 60, botId: "dev", day: 22, hour: 0),
        ], kind: .room)
        XCTAssertNotNil(midnight[0].stamp)
        XCTAssertNotNil(midnight[1].stamp)
        XCTAssertTrue(midnight[1].groupHead)

        // A minute apart, but a new day: the time is marked and the group
        // starts over.
        let acrossMidnight = BotIMLayout.rows(for: [
            message("a", 3570, botId: "dev", day: 21, hour: 23),
            message("b", 30, botId: "dev", day: 22, hour: 0),
        ], kind: .room)
        XCTAssertNotNil(acrossMidnight[1].stamp)
        XCTAssertTrue(acrossMidnight[1].groupHead)
        XCTAssertEqual(acrossMidnight[1].gap, BotIMLayout.betweenGroupsGap)
    }

    /// A turn of only thinking and tool calls says nothing in a messenger:
    /// no row, and it neither breaks a group nor holds a time.
    func testToolOnlyTurnsDrawNoRow() {
        let rows = BotIMLayout.rows(for: [
            message("a1", 0, botId: "dev", text: "working on it"),
            message("t1", 20, botId: "dev", parts: [
                ["type": "reasoning", "text": .string("let me think")],
                ["type": "tool-bash", "state": "done", "toolName": "bash"],
            ]),
            message("a2", 40, botId: "dev", text: "done"),
        ], kind: .room)

        XCTAssertEqual(rows.map(\.messageId), ["a1", "a2"])
        // Still one group, 4pt apart, since the tool turn is not a bubble.
        XCTAssertEqual(rows[1].gap, BotIMLayout.inGroupGap)
        XCTAssertFalse(rows[0].groupTail)
    }

    /// A picture and nothing else is a bubble; a room draws it with the face.
    func testImageOnlyMessageDrawsARow() {
        let rows = BotIMLayout.rows(for: [
            message("p1", 0, botId: "dev", parts: [
                ["type": "file", "mediaType": "image/png", "url": "data:image/png;base64,AAAA"],
            ]),
        ], kind: .room)
        XCTAssertEqual(rows.map(\.messageId), ["p1"])
        XCTAssertEqual(rows[0].author?.botId, "dev")
    }

    /// A bot's 1:1 has no faces to say which side a bubble is on: its own
    /// bubbles tighten the right corner instead of the left.
    func testCornersBySideAndKind() {
        let roomOther = BotIMLayout.corners(side: .theirs, kind: .room, groupTail: true)
        XCTAssertEqual(roomOther.bottomLeading, 4)
        XCTAssertEqual(roomOther.bottomTrailing, 14)
        XCTAssertEqual(roomOther.topLeading, 14)
        XCTAssertEqual(roomOther.topTrailing, 14)

        let roomMine = BotIMLayout.corners(side: .mine, kind: .room, groupTail: true)
        XCTAssertEqual(roomMine.bottomTrailing, 4)
        XCTAssertEqual(roomMine.bottomLeading, 14)

        let dmOther = BotIMLayout.corners(side: .theirs, kind: .dm, groupTail: true)
        XCTAssertEqual(dmOther.bottomTrailing, 4)
        XCTAssertEqual(dmOther.bottomLeading, 14)

        // A bubble that continues its group repeats no tail corner.
        let continued = BotIMLayout.corners(side: .theirs, kind: .room, groupTail: false)
        XCTAssertEqual(continued, BotIMLayout.Corners())
    }

    /// The capsule's queue: members behind the speaker, in order, never the
    /// speaker itself and never someone twice.
    func testQueuedSpeakersComeFromTheRoomMembers() {
        let room = BotRoom(json(#"""
        {
          "threadId": "th_room_42",
          "members": [
            {"botId": "alma", "slug": "alma", "name": "Alma", "color": "#6366f1", "role": "lead"},
            {"botId": "bot_dev", "slug": "dev", "name": "Dev", "avatar": "🛠️", "color": "#10b981", "role": "member"}
          ],
          "runtime": {"speakingBotId": "bot_dev", "queuedBotIds": ["alma", "bot_dev", "alma", "ghost"]}
        }
        """#))!
        XCTAssertEqual(room.queuedBotIds, ["alma", "bot_dev", "alma", "ghost"])

        let model = BotsModel()
        let speaking = BotAuthorMeta(botId: "bot_dev", slug: "dev", name: "Dev", avatar: "🛠️", color: "#10b981")
        let queued = model.queuedSpeakers(room: room, behind: speaking)
        // The speaker is never in its own queue, "alma" appears once, and a
        // bot that is no longer a member is dropped.
        XCTAssertEqual(queued.map(\.botId), ["alma"])
        XCTAssertEqual(queued.first?.name, "Alma")
        XCTAssertTrue(model.queuedSpeakers(room: nil, behind: speaking).isEmpty)
    }

    /// Only a room and a bot's own chat draw as a messenger: not Alma's
    /// conversation, and not an ordinary chat.
    func testImKindCoversRoomsAndBotDMsOnly() {
        let model = BotsModel()
        let bot = BotProfile(json(#"""
        {"id": "writer", "slug": "writer", "name": "Writer", "enabled": true, "dmThreadId": "th_dm"}
        """#))!
        let alma = BotProfile(json(#"{"id": "alma", "slug": "alma", "name": "Alma", "isDefault": true, "dmThreadId": "th_main"}"#))!
        let room = BotRoom(json(#"{"threadId": "th_room", "members": []}"#))!
        model.devSeed([bot, alma], rooms: [room])

        XCTAssertEqual(model.imKind(for: "th_room"), .room)
        XCTAssertEqual(model.imKind(for: "th_dm"), .dm)
        // Alma's own conversation stays an Alma chat.
        XCTAssertNil(model.imKind(for: "th_main"))
        XCTAssertNil(model.imKind(for: "th_plain"))
    }
}
