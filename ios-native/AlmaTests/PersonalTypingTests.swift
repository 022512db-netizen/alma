import XCTest
@testable import Alma

/// The personal "she's thinking" bubble paces itself like a person, not a
/// spinner: livelier, then calmer, with pauses to think; and her muttering never repeats
/// itself back to back.
final class PersonalTypingTests: XCTestCase {
    private func poses(_ from: Double, _ to: Double) -> [PersonalTypingClock.Pose] {
        stride(from: from, to: to, by: 1.0 / 30).map { PersonalTypingClock.pose(at: $0) }
    }

    func testLivelierAtFirstAndSettles() {
        // How far her eyes wander per second, before the first hold and long after.
        func drift(_ from: Double, _ to: Double) -> Double {
            let p = poses(from, to).filter { $0.hmm == 0 }.map(\.lookX)
            return zip(p.dropFirst(), p).map { abs($0 - $1) }.reduce(0, +) / (to - from)
        }
        XCTAssertGreaterThan(drift(0, 5), 0.1)
        XCTAssertGreaterThan(drift(60, 90), 0)
        XCTAssertGreaterThan(drift(0, 5), drift(60, 90) * 1.5)
    }

    func testStopsToThinkNowAndThen() {
        // Nothing but work while she's getting going.
        XCTAssertTrue(poses(0, PersonalTypingClock.firstHold).allSatisfy { $0.hmm == 0 && $0.lean == 0 })
        for h in PersonalTypingClock.holds(until: 40) {
            let mid = PersonalTypingClock.pose(at: (h.start + h.end) / 2)
            XCTAssertGreaterThan(mid.hmm, 0.95, "a flat, thinking mouth")
            XCTAssertLessThan(mid.lookY, -0.6, "eyes up")
            XCTAssertGreaterThan(abs(mid.lookX), 0.8, "off to one side")
            XCTAssertGreaterThan(abs(mid.lean), 0.05, "head tilted")
            XCTAssertLessThan(abs(mid.lean), 0.12, "only a little")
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
        XCTAssertGreaterThan(breaths.max()! - breaths.min()!, 0.015)
        XCTAssertLessThan(breaths.max()! - breaths.min()!, 0.04, "barely: no bobbing")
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

    func testHerPortraitIsBundled() {
        let dir = Bundle.main.url(forResource: "Mascot", withExtension: nil)
        XCTAssertNotNil(dir)
        for name in ["base", "eye-L-white", "eye-L-iris", "eye-L-lid", "eye-R-white", "eye-R-iris", "eye-R-lid"] {
            XCTAssertNotNil(dir.flatMap { UIImage(contentsOfFile: $0.appendingPathComponent("\(name).png").path) }, name)
        }
    }
}
