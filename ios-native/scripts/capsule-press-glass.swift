// capsule-press-glass.swift — judges a simulator recording of
// HeaderCapsuleShotsUITests.testHerdrHeaderPressedGlass: held down, the
// title capsule must still be glass and answer the press as the bar's
// glass circle does.
//
//   swiftc -O capsule-press-glass.swift -o press-judge
//   press-judge <video.mp4> <marks> <recording-start-epoch> <png-dir> [flat]
//
// The marks are the test's RIMMARK lines: the screen and the capsule's and
// circle's frames in points, and when each was pressed and let go. Frames
// are taken at rest and mid-press (0.9s in), and both elements must pass the
// same two rules:
//
// - at rest, glass, read as HeaderCapsuleShotsUITests' glass check reads it
//   (down a band of columns through its middle, at its top and bottom edge:
//   `rim`, the brightest row over the glass 4–8px further in, and `lift`,
//   over the row 2px further out; rim ≥ 2 and lift ≥ 15 at both edges);
// - held, the glass answers as Liquid Glass does: it swells past its frame
//   (`swell`, the mean luma change in the band 0.5–3pt outside its top and
//   bottom edge, the smaller of the two, ≥ 2) and lights (`light`, the
//   change in its body's mean luma, ≥ 5). The rim rule doesn't hold
//   pressed: the swollen glass runs past the band it reads.
//
// A highlight reads only over something darker: a circle on a white strip
// (the Duo's rail, light) shows its edge as a faint grey line, so there its
// rest reading is reported, not judged.
//
// Measured on iPhone 17 Pro, iOS 27.2: the system glass circle and the
// capsule swell 4.3–94 and light 9.7–63; flat material pressed (a scale)
// swells ≤ 0.1 and lights ≤ 1.2. `flat` expects the capsule to fail (the
// check's control).
//
// Exit status 0 when every check passes, 1 when one fails, 2 on bad input.
import AVFoundation
import CoreImage
import Foundation
import ImageIO
import UniformTypeIdentifiers

func fail(_ s: String) -> Never { FileHandle.standardError.write((s + "\n").data(using: .utf8)!); exit(2) }

let args = CommandLine.arguments
guard args.count >= 5, let start = Double(args[3]) else { fail("usage: press-judge <video> <marks> <start-epoch> <png-dir> [flat]") }
let pngDir = args[4]
let flat = args.count > 5 && args[5] == "flat"

var screen = CGSize.zero
var rects: [String: CGRect] = [:]
var times: [String: Double] = [:]
guard let log = try? String(contentsOfFile: args[2], encoding: .utf8) else { fail("can't read \(args[2])") }
for line in log.split(separator: "\n") {
    guard let r = line.range(of: "RIMMARK ") else { continue }
    let f = line[r.upperBound...].split(separator: " ")
    guard let what = f.first.map(String.init) else { continue }
    let n = f.dropFirst().compactMap { Double($0) }
    switch what {
    case "screen" where n.count >= 2: screen = CGSize(width: n[0], height: n[1])
    case "cap", "circle":
        if n.count >= 4 { rects[what] = CGRect(x: n[0], y: n[1], width: n[2] - n[0], height: n[3] - n[1]) }
    default: if let t = n.last { times[what] = t - start }
    }
}
guard screen.width > 0, let cap = rects["cap"], let circle = rects["circle"],
      let rest = times["rest"], let capDown = times["capdown"], let circleDown = times["circledown"]
else { fail("missing RIMMARK screen/cap/circle/rest/capdown/circledown in \(args[2])") }

let asset = AVURLAsset(url: URL(fileURLWithPath: args[1]))
let generator = AVAssetImageGenerator(asset: asset)
generator.requestedTimeToleranceBefore = .zero
generator.requestedTimeToleranceAfter = .zero

struct Pixels {
    let data: [UInt8], width: Int, height: Int, scale: CGFloat
    init(_ cg: CGImage, points: CGSize) {
        width = cg.width; height = cg.height
        scale = CGFloat(min(width, height)) / min(points.width, points.height)
        var bytes = [UInt8](repeating: 0, count: width * height * 4)
        let ctx = CGContext(data: &bytes, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
                            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
        ctx.draw(cg, in: CGRect(x: 0, y: 0, width: width, height: height))
        data = bytes
    }
    func luma(_ x: Int, _ y: Int) -> Double {
        let x = min(max(0, x), width - 1), y = min(max(0, y), height - 1)
        let i = (y * width + x) * 4
        return 0.299 * Double(data[i]) + 0.587 * Double(data[i + 1]) + 0.114 * Double(data[i + 2])
    }
}

struct Edge { let rim: Double, lift: Double }
func reading(_ px: Pixels, _ r: CGRect, half: CGFloat) -> (top: Edge, bottom: Edge) {
    let s = px.scale
    let xs = Array(Int(((r.midX - half) * s).rounded())...Int(((r.midX + half) * s).rounded()))
    func row(_ y: Int) -> Double { xs.map { px.luma($0, y) }.reduce(0, +) / Double(max(1, xs.count)) }
    func edge(from: CGFloat, to: CGFloat, inward: Int) -> Edge {
        let ys = Array(Int((from * s).rounded())..<Int((to * s).rounded()))
        let k = ys.max { row($0) < row($1) } ?? 0
        let body = (4...8).map { row(k + inward * $0) }
        return Edge(rim: row(k) - body.reduce(0, +) / Double(body.count), lift: row(k) - row(k - inward * 2))
    }
    return (edge(from: r.midY - 30, to: r.midY - 12, inward: 1), edge(from: r.midY + 12, to: r.midY + 30, inward: -1))
}
func isGlass(_ g: (top: Edge, bottom: Edge)) -> Bool { [g.top, g.bottom].allSatisfy { $0.rim >= 2 && $0.lift >= 15 } }
func text(_ g: (top: Edge, bottom: Edge)) -> String {
    "top rim \(Int(g.top.rim)) lift \(Int(g.top.lift)); bottom rim \(Int(g.bottom.rim)) lift \(Int(g.bottom.lift))"
}
/// Mean luma over a band of columns through `r`'s middle, rows y0..<y1 (pt).
func band(_ px: Pixels, _ r: CGRect, half: CGFloat, _ y0: CGFloat, _ y1: CGFloat, against: Pixels? = nil) -> Double {
    let s = px.scale
    var sum = 0.0, n = 0
    for y in Int(y0 * s)..<Int(y1 * s) { for x in Int((r.midX - half) * s)...Int((r.midX + half) * s) {
        sum += against.map { abs(px.luma(x, y) - $0.luma(x, y)) } ?? px.luma(x, y); n += 1
    } }
    return sum / Double(max(1, n))
}
func frame(_ t: Double, _ name: String) -> Pixels {
    guard let cg = try? generator.copyCGImage(at: CMTime(seconds: t, preferredTimescale: 600), actualTime: nil) else { fail("no frame at \(t)s") }
    let url = URL(fileURLWithPath: pngDir).appendingPathComponent("\(name).png")
    if let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil) {
        CGImageDestinationAddImage(dest, cg, nil); CGImageDestinationFinalize(dest)
    }
    // Upright, as the marks are: a landscape screen recorded portrait.
    return Pixels(cg, points: screen)
}

let restPx = frame(rest + 0.5, "rest")
var ok = true
for (what, r, down) in [("capsule", cap, capDown), ("circle", circle, circleDown)] {
    let half = what == "capsule" ? r.width / 4 : 3
    let pressed = frame(down + 0.9, "\(what)-pressed")
    let atRest = reading(restPx, r, half: half)
    let swell = min(band(pressed, r, half: half, r.minY - 3, r.minY - 0.5, against: restPx),
                    band(pressed, r, half: half, r.maxY + 0.5, r.maxY + 3, against: restPx))
    let light = abs(band(pressed, r, half: half, r.minY + 8, r.maxY - 8) - band(restPx, r, half: half, r.minY + 8, r.maxY - 8))
    let answers = swell >= 2 && light >= 5
    // A highlight reads only over something darker: on a white strip (the
    // Duo's rail, light) the system's own glass shows its edge as a faint
    // grey line, so there the circle's rest reading is not judged. The
    // capsule is never excused.
    let white = min(band(restPx, r, half: half, r.midY - 31, r.midY - 29), band(restPx, r, half: half, r.midY + 29, r.midY + 31)) >= 250
    print("PRESS \(what) rest: \(text(atRest)) glass \(isGlass(atRest))\(white ? " (white backdrop)" : "")")
    print("PRESS \(what) pressed: swell \(String(format: "%.1f", swell)) light \(String(format: "%.1f", light)) answers \(answers)")
    if !(flat && what == "capsule") {
        if !isGlass(atRest) && !(what == "circle" && white) { print("PRESS FAIL: the \(what) isn't glass at rest"); ok = false }
        if !answers { print("PRESS FAIL: the \(what)'s glass didn't answer the press"); ok = false }
    } else if isGlass(atRest) || answers {
        print("PRESS FAIL: flat material passed as glass"); ok = false
    }
}
// The moment of the press, frame by frame: every frame the recording holds
// (simctl writes one per screen update, up to the display's rate) from just
// before each touch-down to 1.2s after. `onset` is the first frame that
// differs from rest at all (body or edge band moved by ≥ 1 luma); within
// `onsetFrames` frames of it the glass must already swell and light past
// the same thresholds as above, for the capsule and the circle alike. A
// scale on flat material changes the first frame too, but never swells or
// lights: the control fails here as well. The frames around each onset are
// saved as a 400% filmstrip (<what>-onset-strip.png).
let onsetFrames = 3
func frames(from t0: Double, to t1: Double) -> [(Double, CGImage)] {
    guard let track = asset.tracks(withMediaType: .video).first,
          let reader = try? AVAssetReader(asset: asset) else { fail("can't read the video") }
    reader.timeRange = CMTimeRange(start: CMTime(seconds: max(0, t0), preferredTimescale: 600),
                                   end: CMTime(seconds: t1, preferredTimescale: 600))
    let out = AVAssetReaderTrackOutput(track: track, outputSettings: [kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA])
    reader.add(out); reader.startReading()
    let ci = CIContext()
    var all: [(Double, CGImage)] = []
    while let sb = out.copyNextSampleBuffer() {
        guard let pb = CMSampleBufferGetImageBuffer(sb),
              let cg = ci.createCGImage(CIImage(cvPixelBuffer: pb), from: CGRect(x: 0, y: 0, width: CVPixelBufferGetWidth(pb), height: CVPixelBufferGetHeight(pb)))
        else { continue }
        all.append((CMSampleBufferGetPresentationTimeStamp(sb).seconds, cg))
    }
    return all
}
func savePNG(_ cg: CGImage, _ name: String) {
    let url = URL(fileURLWithPath: pngDir).appendingPathComponent("\(name).png")
    if let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil) {
        CGImageDestinationAddImage(dest, cg, nil); CGImageDestinationFinalize(dest)
    }
}
for (what, r, down) in [("capsule", cap, capDown), ("circle", circle, circleDown)] {
    let half = what == "capsule" ? r.width / 4 : 3
    let fs = frames(from: down - 0.15, to: down + 1.2)
    guard fs.count > 2 else { print("ONSET FAIL: the \(what)'s press has \(fs.count) frames"); ok = false; continue }
    let span = fs.last!.0 - fs.first!.0
    var rows: [(t: Double, moved: Double, swell: Double, light: Double)] = []
    for (t, cg) in fs {
        let px = Pixels(cg, points: screen)
        let swell = min(band(px, r, half: half, r.minY - 3, r.minY - 0.5, against: restPx),
                        band(px, r, half: half, r.maxY + 0.5, r.maxY + 3, against: restPx))
        let body = band(px, r, half: half, r.minY + 8, r.maxY - 8, against: restPx)
        let light = abs(band(px, r, half: half, r.minY + 8, r.maxY - 8) - band(restPx, r, half: half, r.minY + 8, r.maxY - 8))
        rows.append((t, max(swell, body), swell, light))
    }
    print(String(format: "ONSET %@ frames %d over %.2fs (%.0f fps)", what, fs.count, span, Double(fs.count - 1) / max(span, 0.001)))
    guard let i0 = rows.firstIndex(where: { $0.moved >= 1 }) else {
        print("ONSET FAIL: the \(what) never moved under the press"); ok = false; continue
    }
    let window = rows[i0..<min(rows.count, i0 + onsetFrames + 1)]
    let hit = window.firstIndex { $0.swell >= 2 && $0.light >= 5 }
    for k in max(0, i0 - 1)..<min(rows.count, i0 + 8) {
        let x = rows[k]
        print(String(format: "ONSET %@ f%+d t=%+.3fs swell %.1f light %.1f%@", what, k - i0, x.t - rows[i0].t, x.swell, x.light,
                     x.swell >= 2 && x.light >= 5 ? " answers" : ""))
    }
    // 400% filmstrip: the element and 6pt around it, frames onset-1 … onset+5.
    let s = CGFloat(fs[0].1.width) / screen.width
    let crop = CGRect(x: (r.minX - 6) * s, y: (r.minY - 6) * s, width: (r.width + 12) * s, height: (r.height + 12) * s).integral
    let picks = Array(max(0, i0 - 1)..<min(fs.count, i0 + 6))
    let zoom = 4.0 / s
    let cw = Int(crop.width * zoom), ch = Int(crop.height * zoom)
    if let ctx = CGContext(data: nil, width: cw, height: ch * picks.count + 4 * (picks.count - 1), bitsPerComponent: 8, bytesPerRow: 0,
                           space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) {
        ctx.interpolationQuality = .none
        ctx.setFillColor(CGColor(red: 1, green: 0, blue: 0.5, alpha: 1)); ctx.fill(CGRect(x: 0, y: 0, width: cw, height: ctx.height))
        for (n, k) in picks.enumerated() {
            if let piece = fs[k].1.cropping(to: crop) {
                ctx.draw(piece, in: CGRect(x: 0, y: ctx.height - (n + 1) * ch - n * 4, width: cw, height: ch))
            }
        }
        if let img = ctx.makeImage() { savePNG(img, "\(what)-onset-strip") }
    }
    let first = hit.map { String(format: "answers %d frame(s) after onset (%.0fms)", $0 - i0, (rows[$0].t - rows[i0].t) * 1000) } ?? "doesn't answer within \(onsetFrames) frames"
    print("ONSET \(what): \(first)")
    if !(flat && what == "capsule") {
        if hit == nil { print("ONSET FAIL: the \(what)'s glass didn't swell and light at the moment of the press"); ok = false }
    } else if hit != nil {
        print("ONSET FAIL: flat material answered as glass"); ok = false
    }
}
print(ok ? "PRESS PASS" : "PRESS FAIL")
exit(ok ? 0 : 1)
