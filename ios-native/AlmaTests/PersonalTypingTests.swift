import XCTest
@testable import Alma

/// The personal "she's thinking" bubble paces itself like a person, not a
/// spinner: bouncy, then calmer, with pauses to think; and her muttering never repeats
/// itself back to back.
final class PersonalTypingTests: XCTestCase {
    private func poses(_ from: Double, _ to: Double) -> [PersonalTypingClock.Pose] {
        stride(from: from, to: to, by: 1.0 / 30).map { PersonalTypingClock.pose(at: $0) }
    }

    func testHopsBouncyAtFirstAndSettles() {
        let early = poses(0, 3).map(\.hop).max()!
        let late = poses(60, 70).map(\.hop).max()!
        XCTAssertGreaterThan(early, 0.12)
        XCTAssertGreaterThan(late, 0)
        XCTAssertGreaterThan(early, late * 1.8)
        XCTAssertGreaterThan(poses(0, 3).map(\.squash).max()!, 1.05, "squashes as she lands")
    }

    func testStopsToThinkNowAndThen() {
        // Nothing but work while she's getting going.
        XCTAssertTrue(poses(0, PersonalTypingClock.firstHold).allSatisfy { $0.hmm == 0 && $0.lean == 0 })
        for h in PersonalTypingClock.holds(until: 40) {
            let mid = PersonalTypingClock.pose(at: (h.start + h.end) / 2)
            XCTAssertLessThan(mid.hop, 1e-6, "she stands still")
            XCTAssertGreaterThan(mid.hmm, 0.95, "an \"o\" mouth")
            XCTAssertLessThan(mid.lookY, -0.8, "eyes up")
            XCTAssertGreaterThan(abs(mid.lean), 0.1, "head tilted")
        }
    }

    func testBlinksNowAndThen() {
        let b = poses(0, 30).map(\.blink)
        XCTAssertGreaterThan(b.max()!, 0.9)
        XCTAssertLessThan(Double(b.filter { $0 > 0 }.count) / Double(b.count), 0.15)
        var blinks = 0, was = false
        for x in b { if x > 0, !was { blinks += 1 }; was = x > 0 }
        XCTAssertGreaterThanOrEqual(blinks, 8)
        XCTAssertLessThanOrEqual(blinks, 16)
    }

    func testHoldsAreIrregular() {
        let h = PersonalTypingClock.holds(until: 60)
        XCTAssertGreaterThan(h.count, 5)
        let gaps = zip(h.dropFirst(), h).map { $0.start - $1.start }
        XCTAssertGreaterThan(Set(gaps.map { ($0 * 10).rounded() }).count, 2)
    }

    func testBreathes() {
        let breaths = poses(0, 4).map(\.breath)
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
