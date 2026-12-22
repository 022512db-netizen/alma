import UIKit
import XCTest

/// An opened Duo held upright stands the list's bar down the rail at the
/// right edge. The list column slides between the chats and herdr in a
/// pager, and the pager's clip ended at the page's edge, so every button
/// the bar put in the rail was cut away: the rail showed the clock and
/// nothing else (Discord: yetone, "右边这个侧边栏所有的功能按钮都看不到了").
/// Each side's rail buttons have to draw: a glyph is light on the dark
/// rail. Run on an iPhone Duo simulator; shots go to DESIGN_SHOTS_DIR.
final class DuoRailButtonsUITests: XCTestCase {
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

    /// The brightest point's brightness (0…255) inside `rect`.
    private func peak(_ shot: UIImage, _ rect: CGRect) -> Double {
        let format = UIGraphicsImageRendererFormat()
        format.scale = shot.scale
        let image = UIGraphicsImageRenderer(size: shot.size, format: format).image { _ in shot.draw(at: .zero) }
        guard let cg = image.cgImage else { return 0 }
        let scale = CGFloat(cg.width) / image.size.width
        let r = CGRect(x: rect.minX * scale, y: rect.minY * scale, width: rect.width * scale, height: rect.height * scale).integral
        guard let crop = cg.cropping(to: r) else { return 0 }
        let w = crop.width, h = crop.height
        var px = [UInt8](repeating: 0, count: w * h * 4)
        let ctx = CGContext(data: &px, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        ctx?.draw(crop, in: CGRect(x: 0, y: 0, width: w, height: h))
        var best = 0.0
        for i in stride(from: 0, to: px.count, by: 4) { best = max(best, (Double(px[i]) + Double(px[i + 1]) + Double(px[i + 2])) / 3) }
        return best
    }

    /// Every button standing in the rail (right of `edge`) draws its glyph.
    private func checkRail(_ app: XCUIApplication, _ name: String) throws {
        sleep(2)
        let window = app.windows.firstMatch.frame
        let edge = window.maxX - 90
        let inRail = app.buttons.allElementsBoundByIndex.filter {
            $0.exists && $0.frame.minX >= edge && $0.frame.maxX <= window.maxX + 1 && $0.frame.width > 10 && $0.frame.minY > 0
        }
        let image = XCUIScreen.main.screenshot()
        shot(image, "duo-rail-\(name)")
        print("DUORAIL \(name) buttons=\(inRail.map { "\($0.label)@\($0.frame)" })")
        XCTAssertFalse(inRail.isEmpty, "\(name): no buttons in the rail")
        for b in inRail {
            let lit = peak(image.image, b.frame.insetBy(dx: 4, dy: 4))
            print("DUORAIL \(name) \(b.label) peak=\(lit)")
            XCTAssertGreaterThan(lit, 140, "\(name): \(b.label) in the rail doesn't draw (cut away)")
        }
    }

    func testRailButtonsShowOnBothSides() throws {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        app.launchEnvironment = [
            "ALMA_DEV_SCREEN": "board", "ALMA_DEV_BOARD_REAL": "1",
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_MANY": "1",
            "ALMA_DEV_DUO": "1", "ALMA_DEV_BOARD_HOME": "chats",
        ]
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark"]
        app.launch()
        let show = app.buttons["Show Sidebar"].firstMatch
        if show.waitForExistence(timeout: 20) {
            sleep(1)
            show.tap()
            sleep(1)
        }
        try checkRail(app, "alma")
        let herdr = (app.sideTab("herdr").exists ? app.sideTab("herdr") : nil) ?? app.buttons.matching(NSPredicate(format: "label == %@", "Agents")).allElementsBoundByIndex.first { $0.isHittable }
        try XCTUnwrap(herdr, "no herdr button in the list's bar").tap()
        XCTAssertTrue(app.textFields.firstMatch.waitForExistence(timeout: 30))
        try checkRail(app, "herdr")
        app.terminate()
    }
}
