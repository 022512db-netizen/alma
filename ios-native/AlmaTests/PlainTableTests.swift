import MarkdownUI
import SwiftUI
import UIKit
import XCTest
@testable import Alma

/// Tables of text are drawn without MarkdownUI (PM-435), and look the same.
@MainActor
final class PlainTableTests: XCTestCase {
    private static let tables: [(String, String)] = [
        ("text", "| Step | Host | Time | Result |\n| --- | :-: | ---: | --- |\n| build | mac2 | 41.2 s | **ok** |\n| unit tests | mac1 | 3 m 12 s | 2 failed, `ThreadCacheTests` |\n| upload | HQ | 58 s | `VALID` |"),
        ("styles", "| *a* | **b** | ~~c~~ |\n| --- | --- | --- |\n| ***both*** | **`code`** | plain *it* **bo** `x` ~~gone~~ |\n| 1. one | - two<br>2 | # three |\n| a \\* b | a_b_c | x < y & z |"),
        ("links", "| what | where |\n| --- | --- |\n| [mail](mailto:hi@alma.now) | see `Row.swift` |\n| `https://alma.now/a` | `localhost:3000` is **up** |\n| **[chat](alma://thread/1)** | *`http://127.0.0.1:8788/x`* |"),
        ("pipes", "| a \\| b | `c \\| d` |\n| --- | --- |\n| 中文与 English 混排 | **加粗：**后面的字 |\n| | empty |"),
        ("narrow", "| A |\n| --- |\n| 1 |"),
    ]

    private func shot(_ markdown: String, size: DynamicTypeSize, plain: Bool, dark: Bool = false) -> UIImage {
        let table = Markdown(MarkdownCache.content(markdown, store: false))
            // Inside the theme: set round it, the theme's own table wins.
            .markdownBlockStyle(\.table) { cfg in
                if plain, let table = PlainTable.read(cfg.content.renderMarkdown(), typeSize: size).table {
                    PlainTableView(table: table)
                } else {
                    cfg.label
                        .markdownTableBorderStyle(.init(.insideHorizontalBorders, color: Theme.Surface.separator))
                        .markdownTableBackgroundStyle(.clear)
                }
            }
            .markdownTheme(.alma(size))
            .fixedSize()
            .environment(\.dynamicTypeSize, size)
            .environment(\.colorScheme, dark ? .dark : .light)
        let host = UIHostingController(rootView: table)
        host.safeAreaRegions = []
        host.overrideUserInterfaceStyle = dark ? .dark : .light
        host.view.backgroundColor = dark ? .black : .white
        let fit = host.sizeThatFits(in: CGSize(width: 4000, height: 4000))
        let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        let window = scene.map(UIWindow.init(windowScene:)) ?? UIWindow()
        window.frame = CGRect(origin: .zero, size: fit)
        window.rootViewController = host
        window.isHidden = false
        window.layoutIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        defer { window.isHidden = true }
        return UIGraphicsImageRenderer(size: fit).image { _ in host.view.drawHierarchy(in: CGRect(origin: .zero, size: fit), afterScreenUpdates: true) }
    }

    /// How many pixels are not the same, by more than a rounding error.
    private func difference(_ a: UIImage, _ b: UIImage) -> Int {
        func bytes(_ image: UIImage) -> [UInt8] {
            guard let cg = image.cgImage else { return [] }
            var out = [UInt8](repeating: 0, count: cg.width * cg.height * 4)
            let ctx = CGContext(data: &out, width: cg.width, height: cg.height, bitsPerComponent: 8, bytesPerRow: cg.width * 4,
                                space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
            ctx?.draw(cg, in: CGRect(x: 0, y: 0, width: cg.width, height: cg.height))
            return out
        }
        let x = bytes(a), y = bytes(b)
        guard x.count == y.count else { return .max }
        return stride(from: 0, to: x.count, by: 4).reduce(0) { n, i in
            n + ((0..<3).contains { abs(Int(x[i + $0]) - Int(y[i + $0])) > 3 } ? 1 : 0)
        }
    }

    private func same(_ size: DynamicTypeSize, dark: Bool = false) {
        for (name, markdown) in Self.tables {
            let rendered = MarkdownCache.content(markdown, store: false).renderMarkdown()
            XCTAssertNotNil(PlainTable.read(rendered, typeSize: size).table, "\(name) is text: \(rendered)")
            let library = shot(markdown, size: size, plain: false, dark: dark), plain = shot(markdown, size: size, plain: true, dark: dark)
            XCTAssertEqual(library.size, plain.size, "\(name) at \(size)")
            let off = difference(library, plain)
            XCTAssertEqual(off, 0, "\(name) at \(size): pixels that differ")
            if off != 0 {
                for (image, kind) in [(library, "library"), (plain, "plain")] {
                    let shot = XCTAttachment(image: image)
                    shot.name = "\(name)-\(size)-\(kind)"
                    shot.lifetime = .keepAlways
                    add(shot)
                }
            }
        }
    }

    func testTextTablesLookAsMarkdownUIDrawsThem() { same(.large) }
    func testAndInTheDark() { same(.large, dark: true) }
    func testAndAtOtherTextSizes() { for size in [DynamicTypeSize.xSmall, .medium, .xLarge, .accessibility1] { same(size) } }

    func testTablesWithMoreThanTextAreLeftToMarkdownUI() {
        for cell in ["![a](https://alma.now/a.png)", "$x^2$", "https://alma.now", "[docs](https://alma.now/docs)", "see [`Row.swift`](https://alma.now/r)", "see [**all** of it](mailto:hi@alma.now)"] {
            let rendered = MarkdownCache.content("| a |\n| --- |\n| \(cell) |", store: false).renderMarkdown()
            XCTAssertNil(PlainTable.read(rendered, typeSize: .large).table, rendered)
        }
    }
}
