// capsule-press-feel.swift — judges a simulator recording of
// HeaderCapsuleShotsUITests.testTitleCapsulePressFeel: a title capsule held
// 300ms and let go must answer the press as a whole, about as much as it
// did when it was a SwiftUI Menu's label in the bar (febcf87e7), and its
// menu must rise from it.
//
//   swiftc -O capsule-press-feel.swift -o feel-judge
//   feel-judge <video.mp4> <marks> <recording-start-epoch> <dark|light> [png-dir]
//
// The marks are the test's RIMMARK lines: the screen and the capsule's frame
// in points, and when each press went down, came up and its menu was closed.
// Each press is read frame by frame (AVAssetReader, on the recording's own
// timestamps) against the frames at rest before it, over the whole capsule
// (the stadium inside its frame):
//
// - onset: the first frame whose mean |Δ| over the capsule is ≥ 1;
// - press: the largest mean |Δ| over the capsule from the onset to 140ms on,
//   which must be within ±30% of the old capsule's (`base`, below);
// - lift: the area under the capsule, where the menu stands, must change
//   (mean luma ≥ 3) after the press — the menu rose.
//
// Measured on iPhone 17 Pro, iOS 27.2, the herdr title, two presses a look:
// febcf87e7 (a Menu's label, the system's press) 9.3 and 11.0 in dark, 10.5
// and 12.3 in light; interactive glass (ae6e19c53) 35.3 in dark, 33.7 in
// light — a flash four times as strong, read as stiff.
//
// The numbers hold for that runtime: iOS 26.3's glass is darker (the dark
// capsule's mean luma 72 at rest, not 95) and the same dim reads 6.7 there.
// capsule-press-check.sh takes SIM; give it an iOS 27.2 iPhone 17 Pro.
//
// Exit status 0 when every press passes, 1 when one fails, 2 on bad input.
import AVFoundation
import CoreImage
import Foundation
import ImageIO
import UniformTypeIdentifiers

func fail(_ s: String) -> Never { FileHandle.standardError.write((s + "\n").data(using: .utf8)!); exit(2) }

let args = CommandLine.arguments
guard args.count >= 5, let start = Double(args[3]), ["dark", "light"].contains(args[4]) else {
    fail("usage: capsule-press-feel <video> <marks> <recording-start-epoch> <dark|light> [png-dir]")
}
let base: Double = args[4] == "dark" ? (9.3 + 11.0) / 2 : (10.5 + 12.3) / 2
let range = (base * 0.7)...(base * 1.3)
let pngDir = args.count > 5 ? args[5] : nil

var screen = CGSize.zero, cap = CGRect.null, times: [String: Double] = [:]
guard let marks = try? String(contentsOfFile: args[2], encoding: .utf8) else { fail("no marks at \(args[2])") }
for line in marks.split(separator: "\n") {
    guard let r = line.range(of: "RIMMARK ") else { continue }
    let p = line[r.upperBound...].split(separator: " ").map(String.init)
    let n = p.dropFirst().compactMap(Double.init)
    switch p[0] {
    case "screen" where n.count >= 2: screen = CGSize(width: n[0], height: n[1])
    case "cap" where n.count >= 4: cap = CGRect(x: n[0], y: n[1], width: n[2] - n[0], height: n[3] - n[1])
    default: if let e = n.last { times[p[0]] = e - start }
    }
}
guard screen.width > 0, !cap.isNull, times["down0"] != nil else { fail("no RIMMARK screen/cap/down0 lines in \(args[2])") }

struct Frame { let t: Double; let whole: [Double]; let under: Double; let image: CGImage? }

let asset = AVURLAsset(url: URL(fileURLWithPath: args[1]))
guard let track = asset.tracks(withMediaType: .video).first else { fail("no video track in \(args[1])") }

/// The capsule's pixels (window points × the recording's scale), the
/// stadium inside its frame, and the band under it where the menu opens.
func read(from: Double, to: Double, keep: Set<Int> = []) -> [Frame] {
    guard let reader = try? AVAssetReader(asset: asset) else { fail("can't read \(args[1])") }
    reader.timeRange = CMTimeRange(start: CMTime(seconds: max(0, from), preferredTimescale: 600),
                                   end: CMTime(seconds: to, preferredTimescale: 600))
    let out = AVAssetReaderTrackOutput(track: track, outputSettings: [kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA])
    reader.add(out)
    reader.startReading()
    var frames: [Frame] = []
    while let sb = out.copyNextSampleBuffer() {
        guard let pb = CMSampleBufferGetImageBuffer(sb) else { continue }
        CVPixelBufferLockBaseAddress(pb, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(pb, .readOnly) }
        let w = CVPixelBufferGetWidth(pb), h = CVPixelBufferGetHeight(pb), bpr = CVPixelBufferGetBytesPerRow(pb)
        let s = Double(w) / screen.width
        let px = CVPixelBufferGetBaseAddress(pb)!.assumingMemoryBound(to: UInt8.self)
        func luma(_ x: Int, _ y: Int) -> Double {
            let p = px + y * bpr + x * 4
            return 0.299 * Double(p[2]) + 0.587 * Double(p[1]) + 0.114 * Double(p[0])
        }
        let r = cap.height / 2, cy = cap.midY
        var whole: [Double] = []
        for y in Int(cap.minY * s)..<min(h, Int(cap.maxY * s)) {
            for x in Int(cap.minX * s)..<min(w, Int(cap.maxX * s)) {
                let X = (Double(x) + 0.5) / s, Y = (Double(y) + 0.5) / s
                let sx = min(max(X, cap.minX + r), cap.maxX - r)
                if hypot(X - sx, Y - cy) <= r { whole.append(luma(x, y)) }
            }
        }
        var sum = 0.0, n = 0
        let band = CGRect(x: cap.minX - 40, y: cap.maxY + 16, width: cap.width + 80, height: 150)
        for y in stride(from: Int(band.minY * s), to: min(h, Int(band.maxY * s)), by: 2) {
            for x in stride(from: max(0, Int(band.minX * s)), to: min(w, Int(band.maxX * s)), by: 2) { sum += luma(x, y); n += 1 }
        }
        var image: CGImage?
        if keep.contains(frames.count) {
            let ci = CIImage(cvPixelBuffer: pb)
            image = CIContext().createCGImage(ci, from: ci.extent)
        }
        frames.append(Frame(t: CMSampleBufferGetPresentationTimeStamp(sb).seconds, whole: whole, under: sum / Double(max(1, n)), image: image))
    }
    return frames
}

func save(_ image: CGImage, _ path: String) {
    guard let d = CGImageDestinationCreateWithURL(URL(fileURLWithPath: path) as CFURL, UTType.png.identifier as CFString, 1, nil) else { return }
    CGImageDestinationAddImage(d, image, nil)
    CGImageDestinationFinalize(d)
}

var status: Int32 = 0
var n = 0
while let down = times["down\(n)"], let up = times["up\(n)"], let close = times["close\(n)"] {
    let frames = read(from: down - 0.3, to: close)
    let rest = frames.filter { $0.t < down - 0.18 }
    guard !rest.isEmpty, let count = rest.first?.whole.count, count > 0 else { fail("press \(n): no frames at rest") }
    var ref = [Double](repeating: 0, count: count)
    for f in rest { for i in 0..<count { ref[i] += f.whole[i] / Double(rest.count) } }
    let under0 = rest.map(\.under).reduce(0, +) / Double(rest.count)
    let delta = frames.map { f in zip(f.whole, ref).map { abs($0 - $1) }.reduce(0, +) / Double(count) }
    guard let on = frames.indices.first(where: { delta[$0] >= 1 && frames[$0].t > down - 0.1 }) else {
        print("press \(n): FAIL the capsule never changed under the finger")
        status = 1; n += 1; continue
    }
    let t0 = frames[on].t
    let press = frames.indices.filter { frames[$0].t >= t0 && frames[$0].t <= t0 + 0.14 }
    let peak = press.map { delta[$0] }.max() ?? 0
    let lift = frames.firstIndex { $0.t > t0 && abs($0.under - under0) >= 3 }
    let ms = { (t: Double) in String(format: "%.0fms", (t - down) * 1000) }
    let okPress = range.contains(peak), okLift = lift != nil
    print(String(format: "press %d: onset %@, |Δ| over the whole capsule %.1f (old %.1f, %.1f–%.1f) %@; menu rose at %@ %@ (up %@)",
                 n, ms(t0), peak, base, range.lowerBound, range.upperBound, okPress ? "ok" : "FAIL",
                 lift.map { ms(frames[$0].t) } ?? "never", okLift ? "ok" : "FAIL", ms(up)))
    if !(okPress && okLift) { status = 1 }
    if let pngDir {
        // At rest, mid-press, at the peak, and as the menu rises.
        let at = { (t: Double) in frames.indices.min { abs(frames[$0].t - t) < abs(frames[$1].t - t) }! }
        let peakAt = press.max { delta[$0] < delta[$1] } ?? on
        let picks = [("rest", at(down - 0.2)), ("onset", on), ("peak", peakAt), ("lift", lift.map { at(frames[$0].t + 0.15) } ?? at(up + 0.3))]
        let full = read(from: down - 0.3, to: close, keep: Set(picks.map(\.1)))
        for (what, i) in picks where i < full.count {
            if let im = full[i].image { save(im, "\(pngDir)/press\(n)-\(what).png") }
        }
    }
    n += 1
}
guard n > 0 else { fail("no presses in the marks") }
print(status == 0 ? "FEEL PASS" : "FEEL FAIL")
exit(status)
