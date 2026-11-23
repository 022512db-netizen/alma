import XCTest
@testable import Alma

final class ComposerPrefsTests: XCTestCase {
    func testSendPutsTheOnScreenKeyboardAway() {
        XCTAssertTrue(ComposerPrefs.dismissesKeyboard(keep: false, byKey: false, hardwareKeyboard: false))
    }

    func testKeepSettingHardwareKeyboardAndReturnKeepFocus() {
        XCTAssertFalse(ComposerPrefs.dismissesKeyboard(keep: true, byKey: false, hardwareKeyboard: false))
        XCTAssertFalse(ComposerPrefs.dismissesKeyboard(keep: false, byKey: true, hardwareKeyboard: false))
        XCTAssertFalse(ComposerPrefs.dismissesKeyboard(keep: false, byKey: false, hardwareKeyboard: true))
    }
}
