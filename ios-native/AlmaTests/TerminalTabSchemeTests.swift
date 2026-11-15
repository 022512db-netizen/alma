import SwiftTerm
import UIKit
import XCTest
@testable import Alma

/// The Terminal tab paints the colour scheme chosen in Settings, and a new
/// choice repaints the open terminal.
@MainActor
final class TerminalTabSchemeTests: XCTestCase {
    private var saved: String?

    override func setUp() { saved = UserDefaults.standard.string(forKey: TerminalScheme.defaultsKey) }
    override func tearDown() { UserDefaults.standard.set(saved, forKey: TerminalScheme.defaultsKey) }

    private func pixels(_ view: UIView) -> (w: Int, h: Int, px: [UInt8]) {
        let fmt = UIGraphicsImageRendererFormat()
        fmt.scale = 1
        let img = UIGraphicsImageRenderer(bounds: view.bounds, format: fmt).image { _ in
            view.drawHierarchy(in: view.bounds, afterScreenUpdates: true)
        }.cgImage!
        let w = img.width, h = img.height
        var px = [UInt8](repeating: 0, count: w * h * 4)
        let ctx = CGContext(data: &px, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
        ctx.draw(img, in: CGRect(x: 0, y: 0, width: w, height: h))
        return (w, h, px)
    }

    private func rgb(_ hex: UInt32) -> (Int, Int, Int) { (Int(hex >> 16 & 0xff), Int(hex >> 8 & 0xff), Int(hex & 0xff)) }

    private func near(_ p: (Int, Int, Int), _ q: (Int, Int, Int), _ tol: Int = 6) -> Bool {
        abs(p.0 - q.0) <= tol && abs(p.1 - q.1) <= tol && abs(p.2 - q.2) <= tol
    }

    private func check(_ host: TerminalHostView, _ scheme: TerminalScheme, file: StaticString = #filePath, line: UInt = #line) {
        host.setNeedsLayout(); host.layoutIfNeeded()
        host.terminal.setNeedsDisplay(); host.terminal.layoutIfNeeded()
        let (w, h, px) = pixels(host)
        func at(_ x: Int, _ y: Int) -> (Int, Int, Int) { let i = (y * w + x) * 4; return (Int(px[i]), Int(px[i + 1]), Int(px[i + 2])) }
        // Background: inside the grid, below the one line of text.
        let bg = at(w / 2, h * 3 / 4)
        XCTAssertTrue(near(bg, rgb(scheme.background)), "background \(bg) vs \(rgb(scheme.background)) for \(scheme.id)", file: file, line: line)
        // Some pixel of the first row is the scheme's ANSI red.
        let rowH = 30
        var found = false
        for y in 8..<min(h, 8 + rowH) { for x in 8..<min(w, 200) where near(at(x, y), rgb(scheme.ansi[1]), 24) { found = true } }
        XCTAssertTrue(found, "no \(scheme.id) red in the first row", file: file, line: line)
    }

    func testTerminalTabPaintsTheChosenScheme() throws {
        let a = try XCTUnwrap(TerminalScheme.darkSchemes.first { $0.id != "onedark" })
        let b = try XCTUnwrap(TerminalScheme.lightSchemes.first)
        TerminalScheme.choice = .scheme(a.id)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 300))
        window.overrideUserInterfaceStyle = .dark
        let host = TerminalHostView(cols: 40, rows: 10)
        host.frame = window.bounds
        window.addSubview(host)
        window.isHidden = false
        host.terminal.mirrorFeed("\u{1B}[31m██████████\u{1B}[0m")
        check(host, a)
        TerminalScheme.choice = .scheme(b.id)
        host.terminal.mirrorFeed(" ")
        check(host, b)
    }
}
