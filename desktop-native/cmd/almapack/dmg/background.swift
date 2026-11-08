// Draws the disk image window's background, background.png (660x400) and
// background@2x.png, into the current directory:
//
//	cd cmd/almapack/dmg && swift background.swift
//
// A quiet paper-white field with a soft arc from the app (180,190) to
// Applications (480,185), the icon centres dmg_dsstore.go places, under a
// line saying what to do, in English and Chinese (a background has no
// locale).
import AppKit

let w: CGFloat = 660, h: CGFloat = 400

func draw(_ scale: CGFloat, _ name: String) {
    let cs = CGColorSpace(name: CGColorSpace.sRGB)!
    let ctx = CGContext(data: nil, width: Int(w * scale), height: Int(h * scale), bitsPerComponent: 8,
                        bytesPerRow: 0, space: cs, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    ctx.scaleBy(x: scale, y: scale)
    // Finder's coordinates run down from the top.
    ctx.translateBy(x: 0, y: h)
    ctx.scaleBy(x: 1, y: -1)

    func c(_ r: CGFloat, _ g: CGFloat, _ b: CGFloat, _ a: CGFloat = 1) -> CGColor {
        CGColor(colorSpace: cs, components: [r / 255, g / 255, b / 255, a])!
    }
    let field = CGGradient(colorsSpace: cs, colors: [c(252, 251, 249), c(240, 239, 236)] as CFArray, locations: [0, 1])!
    ctx.drawLinearGradient(field, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 0, y: h), options: [])

    // A soft pool of light behind each icon.
    for p in [CGPoint(x: 180, y: 190), CGPoint(x: 480, y: 185)] {
        let glow = CGGradient(colorsSpace: cs, colors: [c(255, 255, 255, 0.95), c(255, 255, 255, 0)] as CFArray, locations: [0, 1])!
        ctx.drawRadialGradient(glow, startCenter: p, startRadius: 0, endCenter: p, endRadius: 120, options: [])
    }

    // The arc: dots growing toward Applications, then a chevron.
    let from = CGPoint(x: 268, y: 178), to = CGPoint(x: 386, y: 178), ctrl = CGPoint(x: 327, y: 156)
    func at(_ t: CGFloat) -> CGPoint {
        let u = 1 - t
        return CGPoint(x: u * u * from.x + 2 * u * t * ctrl.x + t * t * to.x,
                       y: u * u * from.y + 2 * u * t * ctrl.y + t * t * to.y)
    }
    let n = 8
    for i in 0..<n {
        let t = CGFloat(i) / CGFloat(n - 1) * 0.8
        let r = 1.6 + 1.4 * t
        ctx.setFillColor(c(28, 28, 30, 0.18 + 0.42 * t))
        let p = at(t)
        ctx.fillEllipse(in: CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r))
    }
    let tip = at(1)
    let a = atan2(to.y - ctrl.y, to.x - ctrl.x)
    let len: CGFloat = 11, spread: CGFloat = 0.62
    ctx.setStrokeColor(c(28, 28, 30, 0.62))
    ctx.setLineWidth(2.6)
    ctx.setLineCap(.round)
    ctx.setLineJoin(.round)
    ctx.move(to: CGPoint(x: tip.x - len * cos(a - spread), y: tip.y - len * sin(a - spread)))
    ctx.addLine(to: tip)
    ctx.addLine(to: CGPoint(x: tip.x - len * cos(a + spread), y: tip.y - len * sin(a + spread)))
    ctx.strokePath()

    // The hint, centred above the icons.
    NSGraphicsContext.current = NSGraphicsContext(cgContext: ctx, flipped: true)
    let centred = NSMutableParagraphStyle()
    centred.alignment = .center
    for (text, y, size, weight, alpha) in [
        ("Drag Alma to Applications to install", 62.0, 17.0, NSFont.Weight.semibold, 0.78),
        ("将 Alma 拖到 Applications，即可完成安装", 88.0, 13.0, NSFont.Weight.regular, 0.5),
    ] {
        NSString(string: text).draw(in: CGRect(x: 0, y: y, width: w, height: 24), withAttributes: [
            .font: NSFont.systemFont(ofSize: size, weight: weight),
            .foregroundColor: NSColor(srgbRed: 28 / 255, green: 28 / 255, blue: 30 / 255, alpha: alpha),
            .paragraphStyle: centred,
        ])
    }
    NSGraphicsContext.current = nil

    let rep = NSBitmapImageRep(cgImage: ctx.makeImage()!)
    rep.size = NSSize(width: w, height: h) // 72 dpi at 1x, 144 at 2x
    try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: name))
}

draw(1, "background.png")
draw(2, "background@2x.png")
