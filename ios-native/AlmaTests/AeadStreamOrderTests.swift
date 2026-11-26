import CryptoKit
import XCTest
@testable import Alma

/// Strict order (`so: 1`): a frame lost on the way, as a Mac relay link that
/// dropped and resumed may lose one, fails the next frame instead of going
/// unnoticed. electron/server-go relaye2e pins the same rule.
final class AeadStreamOrderTests: XCTestCase {
    func testOpenInOrderFailsAfterALostFrame() throws {
        let key = SymmetricKey(size: .bits256)
        var tx = AeadStream(key: key)
        var rx = AeadStream(key: key)
        let a = try tx.seal(Data("a".utf8))
        _ = try tx.seal(Data("lost".utf8))
        let c = try tx.seal(Data("c".utf8))
        XCTAssertEqual(try rx.openInOrder(a), Data("a".utf8))
        XCTAssertThrowsError(try rx.openInOrder(c)) { error in
            XCTAssertTrue("\(error)".contains("expected #1, got #2"), "\(error)")
        }
        // Plain open still takes any frame, as with a Mac without strict order.
        XCTAssertEqual(try rx.open(c), Data("c".utf8))
    }

    func testOpenInOrderTakesFramesInSequence() throws {
        let key = SymmetricKey(size: .bits256)
        var tx = AeadStream(key: key)
        var rx = AeadStream(key: key)
        for i in 0..<5 {
            XCTAssertEqual(try rx.openInOrder(try tx.seal(Data([UInt8(i)]))), Data([UInt8(i)]))
        }
        // A replayed frame is out of order too.
        let again = try tx.seal(Data("x".utf8))
        XCTAssertNoThrow(try rx.openInOrder(again))
        XCTAssertThrowsError(try rx.openInOrder(again))
    }
}
