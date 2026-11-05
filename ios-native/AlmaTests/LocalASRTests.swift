import XCTest
@testable import Alma

/// What the on-device engines do to the words they hear.
final class LocalASRTests: XCTestCase {
    func testFireRedCapitalsAreLowerCasedButAcronymsKept() {
        XCTAssertEqual(OfflineASR.lowercasingShouts("昨天是 MONDAY TODAY IS礼拜二"), "昨天是 monday today is礼拜二")
        XCTAssertEqual(OfflineASR.lowercasingShouts("讨论一下 PR的事情"), "讨论一下 PR的事情")
        XCTAssertEqual(OfflineASR.lowercasingShouts("加了 E S是一般现在时"), "加了 E S是一般现在时", "spelled-out letters stay")
        XCTAssertEqual(OfflineASR.lowercasingShouts("用 iPhone 打开 API"), "用 iPhone 打开 API", "mixed case is left alone")
        XCTAssertEqual(OfflineASR.lowercasingShouts("THE DAY AFTER TOMORROW是星期三"), "the day after tomorrow是星期三")
        XCTAssertEqual(OfflineASR.lowercasingShouts("看 DAY 一下"), "看 DAY 一下", "a short word alone may be an acronym")
        XCTAssertEqual(OfflineASR.lowercasingShouts(""), "")
    }

    func testEveryOnDeviceEngineNamesItsModels() {
        XCTAssertEqual(DictationEngine.streaming.models, [.paraformer, .punctuation])
        XCTAssertEqual(DictationEngine.fireRed.models, [.fireRed, .punctuation])
        XCTAssertEqual(DictationEngine.senseVoice.models, [.senseVoice])
        XCTAssertTrue(DictationEngine.apple.models.isEmpty)
        XCTAssertEqual(ASRModel.senseVoice.folder, "SenseVoice/int8-2024-07-17", "existing downloads stay where they are")
    }
}
