import UIKit
import XCTest

/// An opened Duo held upright stands the list's bar down the rail at the
/// right edge, and the chats' cards (Projects, GTD) end short of it. Their
/// right ends came out cut off flat at the rail, the rounded corners gone,
/// and the rows' separators ran on past the card into the rail (Discord:
/// yetone, "被裁了"). Each card's right end must sit a gutter inside the
/// rail's edge and nothing of the list may draw in the rail beside the
/// cards. Run on an iPhone Duo simulator; shots go to DESIGN_SHOTS_DIR.
final class DuoListCardEdgeUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ image: XCUIScreenshot, _ name: String) {
        let a = XCTAttachment(screenshot: image)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? image.pngRepresentation.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testCardsEndInsideTheRail() throws {
        XCUIDevice.shared.orientation = .portrait
        for layout in ["gtd", "projects", "recents"] {
            let app = XCUIApplication()
            app.launchEnvironment = [
                "ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_DUO": "1",
                "ALMA_DEV_THREADS_BOTS": "1", "ALMA_DEV_THREADS_LAYOUT": layout,
                "ALMA_DEV_THREADS_UNSEEN": "c4,c6", "ALMA_DEV_THREADS_PERSONAL": "1",
            ]
            app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark"]
            app.launch()
            defer { app.terminate() }
            let show = app.buttons["Show Sidebar"].firstMatch
            if show.waitForExistence(timeout: 15) {
                sleep(1)
                show.tap()
            }
            sleep(3)
            let image = XCUIScreen.main.screenshot()
            shot(image, "duo-list-\(layout)")
            let window = app.windows.firstMatch.frame
            // The rail's buttons stand right of the list: the leftmost one's
            // edge is where the rail starts.
            let railButtons = app.buttons.allElementsBoundByIndex.filter {
                $0.exists && $0.frame.minX >= window.maxX - 90 && $0.frame.minY > 100 && $0.frame.width > 10 && $0.frame.maxX <= window.maxX + 1
            }
            let railEdge = try XCTUnwrap(railButtons.map { $0.frame.minX }.min(), "\(layout): no buttons down the rail")
            let cells = app.cells.allElementsBoundByIndex.filter {
                $0.exists && $0.frame.width > 40 && $0.frame.minY > 0 && $0.frame.minX < window.midX
            }
            print("DUOLIST \(layout) window=\(window) rail=\(railEdge) cells=\(cells.prefix(12).map { "\($0.frame)" })")
            // Recents is a plain list: its cells span the column and the
            // rows inside keep to the safe area. The card layouts' cells
            // are the cards themselves.
            guard layout != "recents" else { continue }
            XCTAssertFalse(cells.isEmpty, "\(layout): no rows")
            for c in cells {
                XCTAssertLessThanOrEqual(c.frame.maxX, railEdge - 8, "\(layout): a row runs under the rail: \(c.frame)")
            }
        }
    }
}
