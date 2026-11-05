import XCTest
@testable import Alma

/// The personal "she's thinking" bubble paces itself like a person, not a
/// spinner: brisk, then slower, with pauses; and her muttering never repeats
/// itself back to back.
final class PersonalTypingTests: XCTestCase {
    private func speed(at t: Double) -> Double {
        let dt = 0.05
        return (PersonalTypingClock.pose(at: t + dt).orbTime - PersonalTypingClock.pose(at: t).orbTime) / dt
    }

    func testStartsBriskAndSlowsDown() {
        let early = speed(at: 0.5)
        XCTAssertEqual(early, OrbSolving.speed, accuracy: 0.2)
        // Somewhere a minute in, outside a hold, she's under 60% of that.
        let late = (0..<200).map { speed(at: 60 + Double($0) * 0.1) }.max()!
        XCTAssertLessThan(late, early * 0.6)
        XCTAssertGreaterThan(late, 0)
    }

    func testHoldsStillNowAndThenButNeverRunsBackward() {
        var last = PersonalTypingClock.pose(at: 0).orbTime
        var stalls = 0
        var t = 0.0
        while t < 90 {
            t += 1.0 / 30
            let now = PersonalTypingClock.pose(at: t).orbTime
            XCTAssertGreaterThanOrEqual(now, last - 1e-9)
            if now - last < 1e-9 { stalls += 1 }
            last = now
        }
        XCTAssertGreaterThan(stalls, 30, "a pause every few seconds")
        // No pauses while she's just starting.
        for t in stride(from: 0.0, to: PersonalTypingClock.firstHold, by: 0.1) {
            XCTAssertGreaterThan(speed(at: t), 0)
        }
    }

    func testHoldsAreIrregular() {
        let h = PersonalTypingClock.holds(until: 60)
        XCTAssertGreaterThan(h.count, 5)
        let gaps = zip(h.dropFirst(), h).map { $0.start - $1.start }
        XCTAssertGreaterThan(Set(gaps.map { ($0 * 10).rounded() }).count, 2)
    }

    func testLeansOnlyDuringAHoldAndBreathes() {
        XCTAssertEqual(PersonalTypingClock.pose(at: 1).lean, 0)
        let h = PersonalTypingClock.holds(until: 20)[0]
        XCTAssertGreaterThan(abs(PersonalTypingClock.pose(at: (h.start + h.end) / 2).lean), 0.05)
        let breaths = stride(from: 0.0, to: 4, by: 0.05).map { PersonalTypingClock.pose(at: $0).breath }
        XCTAssertGreaterThan(breaths.max()! - breaths.min()!, 0.05)
    }

    func testMurmursFollowTheLanguage() {
        XCTAssertEqual(PersonalMurmurs.language(["zh-Hans-CN"]), .zh)
        XCTAssertEqual(PersonalMurmurs.language(["ja-JP"]), .ja)
        XCTAssertEqual(PersonalMurmurs.language(["en-US", "zh-Hans"]), .en)
        XCTAssertEqual(PersonalMurmurs.language([]), .en)
    }

    func testMurmursNeverRepeatBackToBack() {
        for lang in [PersonalMurmurs.Language.en, .zh, .ja] {
            var bag = PersonalMurmurs.Bag(language: lang)
            var prev: String?
            for i in 0..<200 {
                let line = bag.next(late: i > 40 && i % 7 != 0)
                XCTAssertNotEqual(line, prev)
                XCTAssertLessThanOrEqual(line.count, 16, "short, not a sentence")
                prev = line
            }
        }
    }
}
