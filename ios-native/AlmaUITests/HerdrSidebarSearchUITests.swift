import UIKit
import XCTest

/// herdr's list beside a page: the search field at its foot shows whole,
/// its capsule's lower part not cut off. On an opened Duo the list slides
/// between the chats and herdr in a pager, and the pager's clip ended at
/// the safe area, above the field sunk into the home indicator's band
/// (Discord: yetone, "这里被裁切了"). An iPad simulator stands in for the
/// Duo (ALMA_DEV_DUO); the plain iPad split view is checked as well. Shots
/// go to DESIGN_SHOTS_DIR when it is set.
final class HerdrSidebarSearchUITests: XCTestCase {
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

    /// The mean brightness (0…255) of a band of points across `rect`.
    private func brightness(_ shot: UIImage, _ rect: CGRect) -> Double {
        // Upright: a landscape screenshot's pixels lie portrait, turned by
        // its orientation.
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
        var sum = 0.0
        for i in stride(from: 0, to: px.count, by: 4) { sum += (Double(px[i]) + Double(px[i + 1]) + Double(px[i + 2])) / 3 }
        return sum / Double(max(1, w * h))
    }

    private func check(_ orientation: UIDeviceOrientation, duo: Bool, _ name: String) throws {
        XCUIDevice.shared.orientation = orientation
        let app = XCUIApplication()
        var env = [
            "ALMA_DEV_SCREEN": "board", "ALMA_DEV_BOARD_REAL": "1",
            "ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_HERDR_MANY": "1",
        ]
        if duo {
            env["ALMA_DEV_DUO"] = "1"
            env["ALMA_DEV_BOARD_HOME"] = "chats"
        } else {
            env["ALMA_DEV_BOARD_HOME"] = "1"
        }
        app.launchEnvironment = env
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-appearance", "dark"]
        app.launch()
        if duo {
            let show = app.buttons["Show Sidebar"].firstMatch
            if show.waitForExistence(timeout: 20) {
                sleep(1)
                show.tap()
                sleep(1)
            }
            let herdr = (app.sideTab("herdr").exists ? app.sideTab("herdr") : nil) ?? app.buttons.matching(NSPredicate(format: "label == %@", "Agents")).allElementsBoundByIndex.first { $0.isHittable }
            try XCTUnwrap(herdr, "\(name): no herdr button in the list's bar").tap()
        }
        XCTAssertTrue(app.textFields.firstMatch.waitForExistence(timeout: 30), "\(name): no search field")
        sleep(3)
        // herdr's field, at the foot of the list on show.
        let window = app.windows.firstMatch.frame
        let fields = app.textFields.allElementsBoundByIndex.filter { $0.exists && $0.isHittable && window.contains(CGPoint(x: $0.frame.midX, y: $0.frame.midY)) }
        let search = try XCTUnwrap(fields.max { $0.frame.maxY < $1.frame.maxY }, "\(name): no search field in herdr's list")
        let image = XCUIScreen.main.screenshot()
        shot(image, "herdr-sidebar-search-\(name)")
        // The capsule around the text field: 44pt tall, its text centred.
        // Its glass is even from the middle down to the rounded foot; cut
        // off, the foot's last points are the column behind it instead.
        // Sampled right of the words, clear of the placeholder.
        let f = search.frame
        let capsuleBottom = f.midY + 22
        let x = f.midX, w = max(20, f.maxX - 16 - f.midX)
        let middle = brightness(image.image, CGRect(x: x, y: f.midY - 2, width: w, height: 4))
        let foot = brightness(image.image, CGRect(x: x, y: capsuleBottom - 3, width: w, height: 2))
        print("HERDRSEARCH \(name) field=\(f) middle=\(middle) foot=\(foot) screen=\(image.image.size)")
        XCTAssertLessThan(abs(middle - foot), 10, "\(name): the capsule's foot isn't its glass, cut off")
        app.terminate()
    }

    func testDuoLandscape() throws { try check(.landscapeLeft, duo: true, "duo-landscape") }
    func testDuoPortrait() throws { try check(.portrait, duo: true, "duo-portrait") }
    func testIPadLandscape() throws { try check(.landscapeLeft, duo: false, "ipad-landscape") }
}
