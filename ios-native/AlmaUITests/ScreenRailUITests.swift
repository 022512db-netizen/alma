import XCTest

/// A folded iPhone Duo's outer display keeps the system's status in a
/// column down the right edge (stood in for by ALMA_DEV_SCREEN_SIDE_BAR):
/// the full page's controls go down that column as Yosei's do (recording,
/// 2026-12-07 05:39), the picture keeps clear of it, and the app in front
/// opens into a column of apps. Shots go to DESIGN_SHOTS_DIR when it is set.
@MainActor
final class ScreenRailUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func save(_ name: String) {
        add(XCTAttachment(screenshot: XCUIScreen.main.screenshot()))
        guard let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        try? XCUIScreen.main.screenshot().pngRepresentation
            .write(to: URL(fileURLWithPath: dir).appendingPathComponent("rail-\(name).png"))
    }

    private func launch(side: Int?, duo: Bool = false, manyApps: Bool = false, lightBg: Bool = false, trackpad: Bool = true) -> XCUIApplication {
        XCUIDevice.shared.orientation = .portrait
        let app = XCUIApplication()
        var env = ["ALMA_DEV_NO_SAFE_MODE": "1", "ALMA_DEV_SCREEN_FULL": "1", "ALMA_DEV_SCREEN_WINDOWS": "window",
                   "ALMA_DEV_SCREEN_PHONE_DISPLAY": "1", "ALMA_DEV_SCREEN_MOUSE": trackpad ? "cursor" : "touch"]
        if let side { env["ALMA_DEV_SCREEN_SIDE_BAR"] = "\(side)" }
        if duo { env["ALMA_DEV_DUO"] = "1" }
        if manyApps { env["ALMA_DEV_SCREEN_MANY_APPS"] = "1" }
        if lightBg {
            env["ALMA_DEV_SCREEN_LIGHT_BG"] = "1"
            env["ALMA_DEV_SCREEN_WINDOWS"] = "desktop"
        }
        app.launchEnvironment = env
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-screen.fitPhone", "YES",
                                "-screen.mouseHintSeen", "YES", "-screen.touchHintSeen", "YES"]
        if !trackpad { app.launchArguments += ["-screen.trackpad", "NO"] }
        app.launch()
        XCTAssertTrue(app.otherElements["screen.stage"].firstMatch.waitForExistence(timeout: 30), "no stage")
        sleep(3)
        return app
    }

    func testTheRailGoesDownTheSideColumn() {
        let app = launch(side: 76)
        let rail = app.otherElements["screen.rail"].firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 10), "no rail beside the picture")
        save("rest")
        let w = app.windows.firstMatch.frame
        let r = rail.frame
        XCTAssertGreaterThanOrEqual(r.minX, w.maxX - 76 - 0.5, "the rail \(r) is not in the side column of \(w)")
        XCTAssertGreaterThan(r.minY, w.midY - r.height, "the rail \(r) runs up into the status at the column's top")
        let stage = app.otherElements["screen.stage"].firstMatch.frame
        XCTAssertLessThanOrEqual(stage.maxX, w.maxX - 76 + 1, "the picture \(stage) runs under the column of \(w)")
        // The rail's app button is the window orb's: no orb over the picture
        // as well (2026-12-07, "这两个是不是重复了？").
        XCTAssertFalse(app.descendants(matching: .any)["screen.windowOrb"].exists, "the window orb doubles the rail's app")
        // The bar's own keyboard button is the rail's: no corner button.
        XCTAssertFalse(app.buttons["screen.keyboardButton"].exists, "the corner keyboard button is still there")
        XCTAssertFalse(app.buttons["screen.floatingClose"].exists, "the corner Close doubles the rail's")

        // The app in front opens into a column of apps.
        let apps = rail.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Apps'")).firstMatch
        XCTAssertTrue(apps.waitForExistence(timeout: 10), "no app in front on the rail")
        apps.tap()
        sleep(1)
        save("apps")
        XCTAssertTrue(rail.buttons["Close"].firstMatch.waitForExistence(timeout: 3), "the apps did not open")
        rail.buttons["Close"].firstMatch.tap()
        sleep(1)

        // The keyboard button brings the keys and the keyboard.
        let kb = app.buttons["screen.rail.keyboard"].firstMatch
        XCTAssertTrue(kb.exists, "no keyboard on the rail")
        kb.tap()
        sleep(2)
        save("keys")
        XCTAssertTrue(app.otherElements["screen.keysBar"].firstMatch.exists, "the rail's keyboard brought no keys")
        // With the keyboard up, the rail has stepped aside and the keyboard
        // spans the full screen width, so the keys bar uses the full width too.
        let barUp = app.otherElements["screen.keysBar"].firstMatch.frame
        XCTAssertGreaterThanOrEqual(barUp.maxX, w.maxX - 16, "the keys bar \(barUp) leaves wasted space on the right of \(w)")
        XCTAssertLessThanOrEqual(barUp.maxX, w.maxX + 1, "the keys bar \(barUp) runs past \(w)")
        // The row over the keyboard has the rail's buttons; the rail steps
        // aside rather than stand half under the keyboard.
        XCTAssertFalse(app.otherElements["screen.rail"].firstMatch.exists, "the rail stays under the keyboard")

        // More is the session: Disconnect is how the page is left.
        let more = app.buttons["screen.more"].firstMatch
        if app.buttons["screen.keyboardToggle"].exists {
            app.buttons["screen.keyboardToggle"].firstMatch.tap()
            sleep(1)
        }
        XCTAssertTrue(rail.waitForExistence(timeout: 3), "the rail did not come back with the keyboard down")
        save("keys-down")
        // Keyboard down: the rail is back, so the keys bar ends right beside
        // the picture (no overlap with the rail, and no double inset).
        let barDown = app.otherElements["screen.keysBar"].firstMatch.frame
        XCTAssertLessThanOrEqual(barDown.maxX, stage.maxX + 1, "the keys bar \(barDown) runs under the rail right of \(stage)")
        XCTAssertGreaterThanOrEqual(barDown.maxX, stage.maxX - 16, "the keys bar \(barDown) is double-inset left of \(stage)")
        XCTAssertTrue(more.waitForExistence(timeout: 3), "no More on the rail")
        more.tap()
        XCTAssertTrue(app.buttons["screen.session.disconnect"].firstMatch.waitForExistence(timeout: 3), "no Disconnect in the session")
        save("more")
        app.terminate()
    }

    /// The session sheet (Yosei's): its sections, and a game's keys over
    /// the picture once Games is on Keys; Disconnect leaves the page.
    /// 12 apps and the column's buttons run taller than a folded Duo's
    /// screen: the column scrolls inside the rail's room, and every button
    /// in sight can be tapped (2026-12-07: the top app was off the screen).
    func testTheOpenAppsStayOnScreen() {
        let app = launch(side: 76, manyApps: true)
        let rail = app.otherElements["screen.rail"].firstMatch
        XCTAssertTrue(rail.waitForExistence(timeout: 10), "no rail")
        let apps = rail.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Apps'")).firstMatch
        XCTAssertTrue(apps.waitForExistence(timeout: 10), "no app in front on the rail")
        apps.tap()
        sleep(1)
        save("apps-many")
        let w = app.windows.firstMatch.frame
        let r = rail.frame
        XCTAssertGreaterThanOrEqual(r.minY, w.minY, "the open rail \(r) runs off the top of \(w)")
        XCTAssertLessThanOrEqual(r.maxY, w.maxY, "the open rail \(r) runs off the bottom of \(w)")
        let close = rail.buttons["Close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 3), "the apps did not open")
        XCTAssertTrue(close.isHittable, "Close is out of reach")
        let first = rail.buttons["Safari"].firstMatch
        XCTAssertTrue(first.exists && first.isHittable, "the app in front is out of reach at the column's top")
        XCTAssertGreaterThanOrEqual(first.frame.minY, w.minY, "the first app \(first.frame) is above the screen")
        // The last one scrolls into reach.
        // (the rail keeps 12 of the 13 apps)
        let column = rail.buttons.matching(identifier: "screen.rail.app")
        XCTAssertEqual(column.count, 12, "the column does not hold 12 apps")
        let last = column.element(boundBy: column.count - 1)
        for _ in 0..<4 where !last.isHittable { rail.swipeUp() }
        XCTAssertTrue(last.isHittable, "the last app never scrolls into reach")
        save("apps-many-scrolled")
        last.tap()
        sleep(1)
        XCTAssertFalse(close.exists, "picking an app did not close the column")
    }

    func testTheSessionSheet() {
        let app = launch(side: nil)
        let more = app.buttons["screen.more"].firstMatch
        // Flat, the bar waits behind its handle.
        func openMore() {
            if !more.isHittable, ScreenFill.handle(app).exists { ScreenFill.handle(app).tap(); sleep(1) }
            XCTAssertTrue(more.waitForExistence(timeout: 10), "no More")
            more.tap()
        }
        openMore()
        let done = app.buttons["screen.session.done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 5), "no session sheet")
        save("session")
        for id in ["screen.session.computer", "screen.session.settings", "screen.session.disconnect", "screen.session.touch"] {
            XCTAssertTrue(app.descendants(matching: .any)[id].firstMatch.exists, "no \(id) in the session")
        }
        let games = app.descendants(matching: .any)["screen.session.games"].firstMatch
        for _ in 0..<6 where !games.isHittable { app.swipeUp() }
        save("session-bottom")
        let keys = games.buttons["Keys"].firstMatch
        XCTAssertTrue(keys.waitForExistence(timeout: 3), "no Keys in Games")
        keys.tap()
        done.tap()
        sleep(1)
        let pad = app.descendants(matching: .any)["screen.game.dpad"].firstMatch
        XCTAssertTrue(pad.waitForExistence(timeout: 5), "Keys brought no game pad")
        save("game-keys")
        // Back off, then Disconnect.
        openMore()
        XCTAssertTrue(done.waitForExistence(timeout: 5))
        for _ in 0..<6 where !games.isHittable { app.swipeUp() }
        games.buttons["Off"].firstMatch.tap()
        for _ in 0..<6 where !app.buttons["screen.session.disconnect"].firstMatch.isHittable { app.swipeDown() }
        app.buttons["screen.session.disconnect"].firstMatch.tap()
        sleep(2)
        XCTAssertFalse(app.otherElements["screen.stage"].firstMatch.exists && app.buttons["screen.more"].firstMatch.isHittable,
                       "Disconnect left the page up")
        app.terminate()
    }

    /// Leaving is one tap at the rail's head (Discord: EC).
    func testTheRailLeavesInOneTap() {
        let app = launch(side: 76)
        let close = app.buttons["screen.rail.close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10), "no close at the rail's head")
        XCTAssertTrue(close.isHittable, "the rail's close is out of reach")
        let stage = app.otherElements["screen.stage"].firstMatch.frame
        XCTAssertGreaterThanOrEqual(close.frame.minX, stage.maxX - 0.5, "the close \(close.frame) is not in the column right of \(stage)")
        save("close")
        close.tap()
        XCTAssertTrue(app.staticTexts["screen.left"].firstMatch.waitForExistence(timeout: 5), "the close left the page up")
        app.terminate()
    }

    /// A Duo opened out upright keeps no status column, and had no rail:
    /// no way off the page, no keys (photo, 2026-12-10 20:52). The rail
    /// gets a column of its own there, and the picture keeps clear of it.
    func testTheOpenDuoUprightHasItsOwnColumn() {
        let app = launch(side: nil, duo: true)
        let close = app.buttons["screen.rail.close"].firstMatch
        XCTAssertTrue(close.waitForExistence(timeout: 10), "no rail on the Duo opened out")
        XCTAssertTrue(close.isHittable, "the rail's close is out of reach")
        let stage = app.otherElements["screen.stage"].firstMatch.frame
        XCTAssertGreaterThanOrEqual(close.frame.minX, stage.maxX - 0.5, "the close \(close.frame) is over the picture \(stage)")
        let w = app.windows.firstMatch.frame
        XCTAssertLessThanOrEqual(close.frame.maxX, w.maxX, "the rail runs off the screen")
        XCTAssertFalse(app.buttons["screen.floatingClose"].firstMatch.exists, "a corner close beside the rail's")
        save("duo-open")

        // Keyboard up hides the rail and lets the keys bar span the full width
        // above the keyboard; keyboard down brings the rail back and keeps the
        // keys bar left of the rail without double-insetting.
        let kb = app.buttons["screen.rail.keyboard"].firstMatch
        XCTAssertTrue(kb.waitForExistence(timeout: 5), "no keyboard on the Duo rail")
        kb.tap()
        sleep(2)
        save("duo-open-keys")
        let barUp = app.otherElements["screen.keysBar"].firstMatch
        XCTAssertTrue(barUp.waitForExistence(timeout: 3), "no keys bar after tapping keyboard on Duo rail")
        XCTAssertGreaterThanOrEqual(barUp.frame.maxX, w.maxX - 16, "keys bar \(barUp.frame) leaves wasted space on the right of \(w)")
        XCTAssertLessThanOrEqual(barUp.frame.maxX, w.maxX + 1, "keys bar \(barUp.frame) runs past \(w)")
        if app.buttons["screen.keyboardToggle"].exists {
            app.buttons["screen.keyboardToggle"].firstMatch.tap()
            sleep(1)
        }
        XCTAssertTrue(close.waitForExistence(timeout: 3), "rail did not return after hiding keyboard")
        save("duo-open-keys-down")
        let barDown = app.otherElements["screen.keysBar"].firstMatch.frame
        XCTAssertLessThanOrEqual(barDown.maxX, stage.maxX + 1, "keys bar \(barDown) runs under the Duo rail right of \(stage)")
        XCTAssertGreaterThanOrEqual(barDown.maxX, stage.maxX - 16, "keys bar \(barDown) is double-inset left of \(stage)")

        close.tap()
        XCTAssertTrue(app.staticTexts["screen.left"].firstMatch.waitForExistence(timeout: 5), "the close left the page up")
        app.terminate()
    }

    /// Without the column (any phone upright), no rail: the bar as it was.
    func testNoRailWithoutTheColumn() {
        let app = launch(side: nil)
        XCTAssertFalse(app.otherElements["screen.rail"].firstMatch.exists, "a rail with no side column")
        XCTAssertTrue(ScreenFill.handle(app).exists || ScreenFill.isFull(app), "not the full page")
        save("none")
        app.terminate()
    }

    /// Over a bright light-mode Mac desktop, the Session popover must keep a
    /// dark backing rather than washing out to mid-grey Liquid Glass (#8B8C8C)
    /// where secondary text (#8B8B94) becomes unreadable.
    func testSessionPopoverStaysDarkOverLightDesktop() {
        let app = launch(side: 76, lightBg: true)
        let more = app.buttons["screen.more"].firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 10), "no More")
        more.tap()
        let done = app.buttons["screen.session.done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 5), "no session sheet")
        sleep(1)
        save("session-light")

        let shot = XCUIScreen.main.screenshot().image
        let session = app.descendants(matching: .any)["screen.session"].firstMatch.frame
        XCTAssertFalse(session.isEmpty, "empty session popover frame")
        if let cg = shot.cgImage {
            let sx = CGFloat(cg.width) / shot.size.width
            let sy = CGFloat(cg.height) / shot.size.height
            let luma: (CGRect) -> Double = { rect in
                let px = CGRect(x: rect.minX * sx, y: rect.minY * sy, width: max(1, rect.width * sx), height: max(1, rect.height * sy))
                    .integral.intersection(CGRect(x: 0, y: 0, width: cg.width, height: cg.height))
                guard let crop = cg.cropping(to: px), let data = crop.dataProvider?.data,
                      let ptr = CFDataGetBytePtr(data) else { return -1 }
                let bpp = max(4, crop.bitsPerPixel / 8)
                let bpr = crop.bytesPerRow
                var sum = 0.0, count = 0
                for y in stride(from: 0, to: crop.height, by: 2) {
                    for x in stride(from: 0, to: crop.width, by: 2) {
                        let o = y * bpr + x * bpp
                        let r = Double(ptr[o]) / 255.0
                        let g = Double(ptr[o + 1]) / 255.0
                        let b = Double(ptr[o + 2]) / 255.0
                        sum += 0.2126 * r + 0.7152 * g + 0.0722 * b
                        count += 1
                    }
                }
                return count > 0 ? sum / Double(count) : -1
            }
            let bgLuma = luma(CGRect(x: 16, y: max(12, session.minY * 0.45), width: 48, height: 32))
            let popLuma = luma(CGRect(x: session.midX - 60, y: session.midY - 60, width: 120, height: 120))
            XCTAssertGreaterThan(bgLuma, 0.75, "expected bright stand-in desktop behind popover, got \(bgLuma)")
            XCTAssertLessThan(popLuma, 0.30, "session popover washed out over light desktop: luma=\(popLuma)")
        }

        app.buttons["screen.session.settings"].firstMatch.tap()
        sleep(1)
        save("session-settings-light")
        app.terminate()
    }

    /// Median luma in `rect`: measures the glass backing without bright foreground glyphs skewing the average.
    private func medianLuma(_ shot: UIImage, in rect: CGRect) -> Double {
        guard let cg = shot.cgImage else { return -1 }
        let sx = CGFloat(cg.width) / shot.size.width
        let sy = CGFloat(cg.height) / shot.size.height
        let px = CGRect(x: rect.minX * sx, y: rect.minY * sy, width: max(1, rect.width * sx), height: max(1, rect.height * sy))
            .integral.intersection(CGRect(x: 0, y: 0, width: cg.width, height: cg.height))
        guard let crop = cg.cropping(to: px), let data = crop.dataProvider?.data,
              let ptr = CFDataGetBytePtr(data) else { return -1 }
        let bpp = max(4, crop.bitsPerPixel / 8)
        let bpr = crop.bytesPerRow
        var samples: [Double] = []
        samples.reserveCapacity((crop.height / 2) * (crop.width / 2))
        for y in stride(from: 0, to: crop.height, by: 2) {
            for x in stride(from: 0, to: crop.width, by: 2) {
                let o = y * bpr + x * bpp
                let r = Double(ptr[o]) / 255.0
                let g = Double(ptr[o + 1]) / 255.0
                let b = Double(ptr[o + 2]) / 255.0
                samples.append(0.2126 * r + 0.7152 * g + 0.0722 * b)
            }
        }
        guard !samples.isEmpty else { return -1 }
        samples.sort()
        return samples[samples.count / 2]
    }

    /// Over a bright light-mode Mac desktop, quickGlass game overlays (the
    /// D-pad, arrows toggle, Z/X/Space buttons, and "Connect a game controller"
    /// pill) must stay dark frosted glass rather than washing out to #C8C8C8.
    func testGameOverlaysStayDarkOverLightDesktop() {
        let app = launch(side: 76, lightBg: true, trackpad: false)
        let selectGame: (String) -> Void = { title in
            let more = app.buttons["screen.more"].firstMatch
            XCTAssertTrue(more.waitForExistence(timeout: 10), "no More")
            more.tap()
            let done = app.buttons["screen.session.done"].firstMatch
            XCTAssertTrue(done.waitForExistence(timeout: 5), "no session sheet")
            let games = app.descendants(matching: .any)["screen.session.games"].firstMatch
            for _ in 0..<6 where !games.isHittable { app.swipeUp() }
            let choice = games.buttons[title].firstMatch
            XCTAssertTrue(choice.waitForExistence(timeout: 3), "no \(title) in Games")
            choice.tap()
            done.tap()
            sleep(1)
        }

        selectGame("Keys")
        let dpad = app.descendants(matching: .any)["screen.game.dpad"].firstMatch
        XCTAssertTrue(dpad.waitForExistence(timeout: 5), "no game pad")
        save("game-keys-light")
        let keysShot = XCUIScreen.main.screenshot().image
        let bgLuma = medianLuma(keysShot, in: CGRect(x: 16, y: 80, width: 64, height: 36))
        XCTAssertGreaterThan(bgLuma, 0.75, "expected bright desktop, got \(bgLuma)")
        let bottomBg = medianLuma(keysShot, in: CGRect(x: 155, y: 800, width: 32, height: 32))
        XCTAssertGreaterThan(bottomBg, 0.75, "expected bright desktop behind game overlays, got \(bottomBg)")
        for id in ["screen.game.arrows", "screen.game.dpad", "screen.game.z", "screen.game.x", "screen.game.space"] {
            let f = app.descendants(matching: .any)[id].firstMatch.frame
            XCTAssertFalse(f.isEmpty, "empty frame for \(id)")
            let inset = f.insetBy(dx: f.width * 0.22, dy: f.height * 0.22)
            let l = medianLuma(keysShot, in: inset)
            XCTAssertLessThan(l, 0.40, "\(id) frame=\(f) washed out over light desktop: luma=\(l)")
        }

        selectGame("Controller")
        // iOS 26 Simulator can auto-attach a synthetic MFi/Gamepad controller,
        // hiding the "Connect a game controller" chip (`connected == nil`).
        // ScreenGameControllerChip shares `.quickGlass()` with the pad above;
        // still assert its luminance whenever no controller is attached.
        let chip = app.descendants(matching: .any)["screen.game.controller"].firstMatch
        if chip.waitForExistence(timeout: 3) {
            save("game-controller-light")
            let ctrlShot = XCUIScreen.main.screenshot().image
            let cf = chip.frame
            XCTAssertFalse(cf.isEmpty, "empty frame for controller chip")
            let cl = medianLuma(ctrlShot, in: cf.insetBy(dx: 8, dy: 6))
            XCTAssertLessThan(cl, 0.40, "controller chip frame=\(cf) washed out over light desktop: luma=\(cl)")
        }

        selectGame("Off")
        app.terminate()
    }
}
