import XCTest

/// Real touch-flick regression for long herdr agent sessions on iOS 27:
/// scrolling down across a tall heterogeneous markdown reply in `olderGroups`
/// must not trap the reader in a sawtooth snap-back loop, and jumping from
/// `olderGroups` back to the last turn must realize the lazy live tail.
final class HerdrScrollStabilityUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    func testDownwardFlickPastTallOlderReplyAndRailJumpToLiveTail() throws {
        let fixturePath = "/tmp/alma-herdr-scroll-stability-\(UUID().uuidString).json"
        try Self.writeSyntheticFixture(to: fixturePath)
        defer { try? FileManager.default.removeItem(atPath: fixturePath) }

        let app = XCUIApplication()
        // The split view shows herdr only where it was seen before or picked:
        // on a new simulator the app stays on Alma's own list.
        app.launchArguments += ["-chat.water", "NO", "-phone.use", "both"]
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "herdr",
            "ALMA_DEV_NO_SAFE_MODE": "1",
            "ALMA_DEV_HERDR_OPEN": "p4",
            "ALMA_DEV_HERDR_SPLIT": "1",
            "ALMA_DEV_HERDR_CHAT_FILE": fixturePath,
            "ALMA_DEV_LOAD_OLDER": "1",
            "ALMA_DEV_BUBBLES": "1",
        ]
        app.launch()

        let scroll = app.collectionViews["agentChatList"]
        XCTAssertTrue(scroll.waitForExistence(timeout: 30), "no transcript scroll view")

        let rail = app.descendants(matching: .any).matching(identifier: "turnRail").firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 30), "no turn rail")

        // Wait for ALMA_DEV_LOAD_OLDER=1 (5s delay + 3s load) to prepend all 445 older items (8 turns total).
        let loadedAll = XCTNSPredicateExpectation(
            predicate: NSPredicate(format: "value ENDSWITH %@", "/ 8"),
            object: rail
        )
        XCTAssertEqual(XCTWaiter().wait(for: [loadedAll], timeout: 20), .completed, "expected 8 turns after loading older page, got \(rail.value as? String ?? "nil")")
        sleep(1)

        // Jump to tick #6 (u233, immediately below the tall markdown reply m232).
        rail.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 5.0 / 7.0)).press(forDuration: 0.5)
        let reachedMid = XCTNSPredicateExpectation(
            predicate: NSPredicate(format: "value IN %@", ["5 / 8", "6 / 8", "7 / 8"]),
            object: rail
        )
        XCTAssertEqual(XCTWaiter().wait(for: [reachedMid], timeout: 6), .completed, "rail jump to middle turn failed: \(rail.value as? String ?? "nil")")
        sleep(1)

        // Pull slowly up into the tail of the tall reply m232 (matching the screen recording setup).
        for _ in 0..<2 {
            scroll.swipeDown(velocity: .slow)
            usleep(600_000)
        }

        // Three fast downward flicks must move well past m232 instead of snapping back onto it.
        let sentinel = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "SENTINEL_TALL_END")).firstMatch
        for _ in 0..<3 {
            scroll.swipeUp(velocity: .fast)
            sleep(1)
        }
        let stillVisible = sentinel.exists && sentinel.isHittable && scroll.frame.intersects(sentinel.frame)
        XCTAssertFalse(stillVisible, "tall reply m232 remained trapped on screen after 3 fast downward flicks (rail=\(rail.value as? String ?? "nil"))")

        // Jump all the way up to turn 1 (unmounting liveTail), then jump back down to turn 8 inside liveTail.
        rail.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.04)).press(forDuration: 0.5)
        let reachedTop = XCTNSPredicateExpectation(
            predicate: NSPredicate(format: "value == %@", "1 / 8"),
            object: rail
        )
        XCTAssertEqual(XCTWaiter().wait(for: [reachedTop], timeout: 6), .completed, "rail jump to turn 1 failed: \(rail.value as? String ?? "nil")")
        sleep(1)

        rail.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.96)).press(forDuration: 0.5)
        let reachedTail = XCTNSPredicateExpectation(
            predicate: NSPredicate(format: "value == %@", "8 / 8"),
            object: rail
        )
        XCTAssertEqual(XCTWaiter().wait(for: [reachedTail], timeout: 6), .completed, "rail jump into unmounted liveTail failed: \(rail.value as? String ?? "nil")")
    }

    private static func writeSyntheticFixture(to path: String) throws {
        var tallLines: [String] = [
            "## 第一部分：状态同步与布局排查",
            "这一段是用于验证长回复滚动稳定性的合成文本，包含多级列表、引用块、行内代码与链接。",
        ]
        for i in 1...18 {
            tallLines.append("\(i). 检查阶段 `stage_\(i)` 中的 `contentOffset`、`contentSize` 与 `layoutPass_\(i)`，确认 [文档 \(i)](https://example.com/doc/\(i)) 的约束一致。")
            tallLines.append("   - 子项 `sub_\(i)_a`：当下方折叠工具行进入视口时，上方未测量行的估算高度不应推动当前可见文本发生回弹。")
            tallLines.append("   - 子项 `sub_\(i)_b`：对比单层懒加载与嵌套容器在连续快速滑动与后台追加时的坐标变化。")
        }
        tallLines.append("## 第二部分：边界条件清单")
        tallLines.append("> 单层懒加载容器内，已挂载长消息的纵向坐标在下方新行进入时应保持不动。")
        for i in 1...10 {
            tallLines.append("- 验证条目 `case_\(i)`：覆盖 `loadOlder`、`railJump`、`liveTail` 与短会话顶部对齐，保证 `tok_\(i)` 正常换行。")
        }
        tallLines.append("SENTINEL_TALL_END")
        let tallText = tallLines.joined(separator: "\n")

        let turns: Set<Int> = [3, 40, 42, 110, 199, 233, 271, 490]
        func makeItem(_ i: Int) -> [String: Any] {
            if i == 232 {
                return ["id": "m232", "kind": "assistant", "text": tallText]
            }
            if turns.contains(i) {
                return ["id": "u\(i)", "kind": "user", "text": "Turn #\(i): check synthetic scroll stability across section \(i)."]
            }
            if i % 3 == 0 {
                return [
                    "id": "m\(i)",
                    "kind": "tool",
                    "tool": ["name": "Bash", "summary": "check step \(i)", "done": true],
                ]
            }
            let count = 4 + (i * 29) % 45
            return ["id": "m\(i)", "kind": "assistant", "text": "Row \(i): " + String(repeating: "合成回复片段 ", count: count)]
        }

        let olderItems = (0..<445).map(makeItem)
        let latestItems = (445..<505).map(makeItem)
        let payload: [String: Any] = [
            "latest": [
                "page": ["items": latestItems, "start": 445, "end": 505],
                "session_id": "s-p4",
            ],
            "445": [
                "page": ["items": olderItems, "start": 0, "end": 445],
                "session_id": "s-p4",
            ],
        ]
        let data = try JSONSerialization.data(withJSONObject: payload)
        try data.write(to: URL(fileURLWithPath: path))
    }
}
