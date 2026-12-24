// The reply being written is drawn by ProseLayout and changes over to
// MarkdownUI in place once it stands: the two must put every line, and
// every letter, in the same spot. This draws both and compares them.

@testable import Alma
import MarkdownUI
import SwiftUI
import XCTest

@MainActor
final class ProseParityTests: XCTestCase {
    static let blocks: [(String, String)] = [
        ("zh", "流畅的关键不是某一个技巧，而是每一帧到底做了多少事。把一行字排好以后就不再动它，新的文字到达时只处理最后一两行，滚动和逐字显示都只是移动已经画好的图层。"),
        ("en", "We also checked what happens when the network stalls. The text that has arrived keeps flowing at an even pace and then waits; when the next chunk lands it speeds up a little, never enough to look like a jump."),
        ("mixed", "在 iOS 27 上用 TextKit 2 排版，SwiftUI 的 `Text` 和它是同一个引擎；**加粗的中文** and *italic words* 混在一起，~~划掉的~~ 也一样。"),
        ("styles", "**Bold with `code` inside** and ***both at once***, then *italic `code`*, plain `let x = 1` and ~~struck **bold**~~ end."),
        ("breaks", "First line  \nsecond line<br>  third line\nsoft wrapped line that goes on for a while so it has to wrap once more"),
        ("codewrap", "Run `xcodebuild test -project Alma.xcodeproj -scheme Alma -destination platform=iOS` first, 然后看 `~/Library/Developer/Xcode/DerivedData` 里的结果。"),
        ("mailto", "Write to <mailto:hi@example.com> or `localhost:8788` for more."),
        ("h1", "# 一级标题 Heading one that is long enough to wrap onto a second line"),
        ("h2", "## 二级标题 with `code` and *italic*"),
        ("h3", "### Third heading\nand a paragraph right after it"),
        ("h4", "#### Fourth heading"),
        ("ul", "- **解析**：只解析还在写的那一段，前面的结果直接复用\n- plain item that is long enough to need two lines on a phone of any width at all\n- 三"),
        ("ol", "1. First\n2. Second item, longer, so that it wraps onto the next line of the list here\n3. 第三"),
        ("ol99", "98. ninety eight\n99. ninety nine\n100. one hundred, which is a wider number"),
        ("nested", "- one\n  - two deep, and long enough that it wraps to another line in the narrower column\n    - three deep\n      - four deep\n  - back\n- end"),
        ("mixedlist", "1. step\n   - detail `a`\n   - detail **b**\n2. step"),
        ("loose", "- first paragraph\n\n  second paragraph of the same item\n\n- next item"),
        ("quote", "> 滚动时掉一帧，人会觉得卡；文字晚出来一帧，没有人看得出来。\n>\n> Second paragraph, with `code` and **bold**."),
        ("quotelist", "> Before\n>\n> - one\n> - two"),
        ("paralist", "Text right before a list:\n- one\n- two"),
        ("emoji", "Done ✅ 👩‍👩‍👧‍👦 and 🇯🇵 — 1️⃣ ok，日本語の文章も「かぎ括弧」で。"),
        ("ko", "한국어 문장은 단어 사이에서 줄이 바뀌어야 합니다. 긴 문장을 써서 두 줄 이상이 되도록 합니다."),
        ("ar", "هذه فقرة عربية طويلة بما يكفي لتلتف على سطرين أو أكثر في عرض الهاتف، مع كلمة English في الوسط."),
        ("th", "ภาษาไทยไม่มีช่องว่างระหว่างคำ จึงต้องตัดบรรทัดตามพจนานุกรม และมีสระบนล่างที่สูงกว่าปกติ"),
        ("long", String(repeating: "一段很长的文字，用来看很多行以后位置会不会慢慢错开。Many lines, no drift. ", count: 8)),
    ]

    private var window: UIWindow!

    override func setUp() async throws {
        let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        window = UIWindow(windowScene: try XCTUnwrap(scene))
        window.windowLevel = .alert + 1
        window.rootViewController = UIViewController()
        window.isHidden = false
    }

    override func tearDown() async throws { window.isHidden = true; window = nil }

    private struct Theirs: View {
        let block: String
        let width: CGFloat
        @Environment(\.dynamicTypeSize) private var typeSize
        var body: some View {
            Markdown(MarkdownCache.content(block))
                .markdownTheme(.alma(typeSize))
                .markdownImageProvider(AlmaImageProvider(fontSize: typeSize.markdownBody))
                .markdownInlineImageProvider(AlmaInlineImageProvider(fontSize: typeSize.markdownBody))
                .frame(width: width, alignment: .leading)
                .frame(maxHeight: .infinity, alignment: .top)
        }
    }

    private func bitmap(_ view: UIView, _ size: CGSize) -> [UInt8] {
        let w = Int(size.width * 3), h = Int(size.height * 3)
        let f = UIGraphicsImageRendererFormat()
        f.scale = 3
        f.opaque = true
        let image = UIGraphicsImageRenderer(size: size, format: f).image { _ in
            _ = view.drawHierarchy(in: CGRect(origin: .zero, size: size), afterScreenUpdates: true)
        }
        var out = [UInt8](repeating: 0, count: w * h)
        let c = CGContext(data: &out, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w, space: CGColorSpaceCreateDeviceGray(), bitmapInfo: 0)!
        c.draw(image.cgImage!, in: CGRect(x: 0, y: 0, width: w, height: h))
        if let to = ProcessInfo.processInfo.environment["ALMA_PARITY_OUT"], let name = view.accessibilityIdentifier {
            try? image.pngData()?.write(to: URL(fileURLWithPath: to).appending(path: "\(name).png"))
        }
        return out
    }

    func testEveryLineStandsWhereMarkdownUIPutsIt() throws {
        var off: [String] = [], report = ""
        var native = 0
        for (size, name) in [(DynamicTypeSize.large, "L"), (.small, "S"), (.xxLarge, "XXL")] {
            for width: CGFloat in [361, 300.5] {
                for dark in [false, true] where !(dark && width != 361) {
                    let style: UIUserInterfaceStyle = dark ? .dark : .light
                    window.overrideUserInterfaceStyle = style
                    for (key, block) in Self.blocks {
                        let id = "\(key)-\(name)-\(Int(width))\(dark ? "-dark" : "")"
                        let metrics = ProseMetrics.of(size.markdownBody, size)
                        guard let doc = ProseDoc.make(MarkdownCache.rewritten(block), size: size.markdownBody, metrics: metrics) else {
                            off.append("\(id): not drawn by us")
                            continue
                        }
                        native += 1
                        let host = UIHostingController(rootView: Theirs(block: block, width: width).environment(\.dynamicTypeSize, size))
                        host.safeAreaRegions = []
                        host.view.backgroundColor = .systemBackground
                        // MarkdownUI learns its margins from the first pass.
                        let root = window.rootViewController!.view!
                        host.view.frame = CGRect(x: 0, y: 0, width: width, height: 900)
                        root.addSubview(host.view)
                        window.layoutIfNeeded()
                        RunLoop.main.run(until: Date().addingTimeInterval(0.02))
                        let theirs = host.sizeThatFits(in: CGSize(width: width, height: 0))
                        let layout = ProseLayout(doc, width: width, metrics: metrics, scale: 3)
                        report += "\(id) theirs \(theirs.height) ours \(layout.height)"
                        if abs(theirs.height - layout.height) > 0.34 { off.append("\(id): height \(layout.height), MarkdownUI \(theirs.height)") }
                        let box = CGSize(width: width, height: max(theirs.height, layout.height).rounded(.up))
                        host.view.frame = CGRect(origin: .zero, size: box)
                        host.view.accessibilityIdentifier = id + "-a"
                        let ours = UIView(frame: CGRect(origin: .zero, size: box))
                        ours.backgroundColor = .systemBackground
                        ours.accessibilityIdentifier = id + "-b"
                        let view = ProseUIView(frame: ours.bounds)
                        ours.addSubview(view)
                        root.addSubview(ours)
                        view.show(layout, ProseInk(front: Double(doc.units)))
                        window.layoutIfNeeded()
                        let a = bitmap(host.view, box), b = bitmap(ours, box)
                        host.view.removeFromSuperview()
                        ours.removeFromSuperview()
                        var ink = 0, apart = 0, worst = 0, firstRow = -1
                        let row = Int(box.width * 3), ground = Int(dark ? 0 : 255)
                        for i in a.indices {
                            let d = abs(Int(a[i]) - Int(b[i]))
                            if abs(Int(a[i]) - ground) > 60 { ink += 1 }
                            if d > 60 { apart += 1; if firstRow < 0 { firstRow = i / row } }
                            worst = max(worst, d)
                        }
                        let share = Double(apart) / Double(max(1, ink))
                        report += " apart \(String(format: "%.4f", share)) worst \(worst) row \(firstRow) baselines"
                        for l in layout.lines { report += String(format: " %.3f/%.3f", (l.box.minY + l.fragment.glyphOrigin.y) * 3, l.box.minY * 3) }
                        report += "\n"
                        // A strikethrough stands a part of a pixel lower than Text's.
                        if share > (block.contains("~~") ? 0.02 : 0.01) { off.append("\(id): \(Int(share * 100))% of the ink is elsewhere, from row \(firstRow)") }
                    }
                }
            }
        }
        if let to = ProcessInfo.processInfo.environment["ALMA_PARITY_OUT"] {
            try report.write(toFile: to + "/report.txt", atomically: true, encoding: .utf8)
        }
        XCTAssertGreaterThan(native, 100)
        XCTAssert(off.isEmpty, "\(off.count) apart:\n" + off.joined(separator: "\n"))
    }

    func testWhatWeDoNotDrawIsLeftToMarkdownUI() {
        let m = ProseMetrics.of(17, .large)
        for block in ["| a | b |\n|---|---|\n| 1 | 2 |", "- [ ] task", "![x](https://a.b/c.png)", "- item\n\n  ```\n  code\n  ```", "---", "[a](https://example.com)"] {
            XCTAssertNil(ProseDoc.make(MarkdownCache.rewritten(block), size: 17, metrics: m), block)
        }
    }

    func testTheRowIsAsHighAsTheLineTheFrontIsOn() throws {
        let m = ProseMetrics.of(17, .large)
        let doc = try XCTUnwrap(ProseDoc.make(Self.blocks[0].1, size: 17, metrics: m))
        let l = ProseLayout(doc, width: 361, metrics: m, scale: 3)
        XCTAssertGreaterThan(l.lines.count, 2)
        XCTAssertEqual(l.height(at: 0), 0)
        XCTAssertEqual(l.height(at: 1), l.lines[0].bottom)
        XCTAssertEqual(l.height(at: Double(l.lines[1].start)), l.lines[0].bottom)
        XCTAssertEqual(l.height(at: Double(l.lines[1].start) + 0.5), l.lines[1].bottom)
        XCTAssertEqual(l.height(at: Double(doc.units)), l.height)
    }
}
