import XCTest
@testable import Alma

/// What the phone shows of a computer, which decides the page it opens on
/// and whether Open at Launch is offered (Discord: royce).
final class PhoneUseShownTests: XCTestCase {
    private func settings(alma: Bool, herdr: Bool) -> AppSettings {
        AppSettings(.object(["general": .object(["almaEnabled": .bool(alma), "herdrEnabled": .bool(herdr)])]))
    }

    func testPhoneChoiceWins() {
        let both = settings(alma: true, herdr: true)
        XCTAssertEqual(PhoneUse.alma.shown(both, herdrAvailable: nil), .alma)
        XCTAssertEqual(PhoneUse.herdr.shown(both, herdrAvailable: true), .herdr)
        XCTAssertEqual(PhoneUse.both.shown(settings(alma: true, herdr: false), herdrAvailable: true), .both)
    }

    func testComputerSetting() {
        XCTAssertEqual(PhoneUse.computer.shown(settings(alma: false, herdr: true), herdrAvailable: true), .herdr)
        XCTAssertEqual(PhoneUse.computer.shown(settings(alma: true, herdr: false), herdrAvailable: nil), .alma)
        XCTAssertEqual(PhoneUse.computer.shown(settings(alma: true, herdr: true), herdrAvailable: true), .both)
    }

    func testHerdrOnlyNeedsHerdr() {
        XCTAssertNil(PhoneUse.herdr.shown(settings(alma: true, herdr: true), herdrAvailable: nil))
        XCTAssertEqual(PhoneUse.herdr.shown(settings(alma: true, herdr: true), herdrAvailable: false), .alma)
    }
}
