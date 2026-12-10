// search-collapse-video.swift — judges a simulator recording of
// ThreadsSearchCollapseUITests: a slow, steady drag up the chat list with
// its search field showing. The field goes on the way, and the rows must
// follow the finger the whole time: every frame moves them about as far as
// the one before, none jumps (the lurch of X: @Alex540545947, "向上滑动搜索框
// 会消失卡顿"), and no frame is held much past the display's 60Hz.
//
//   swiftc -O search-collapse-video.swift -o judge
//   judge <video.mp4> <marks> <recording-start-epoch>
//
// The marks carry the screen's size and the list's frame in points, and
// the drag's start and lift (Mac epoch). Each frame's rows are read as a
// luma profile down a strip of the list (between the band and the foot)
// and the frame-to-frame shift is the offset that best lines the two
// profiles up. Exit status 0 when it passes, 1 when it fails, 2 on bad input.
import AVFoundation
import Foundation

func fail(_ s: String) -> Never { FileHandle.standardError.write((s + "\n").data(using: .utf8)!); exit(2) }

let args = CommandLine.arguments
guard args.count >= 4, let start = Double(args[3]) else { fail("usage: search-collapse-video <video> <marks> <recording-start-epoch>") }

var screen = CGSize.zero, list = CGRect.null
var drag: Double?, lift: Double?
guard let log = try? String(contentsOfFile: args[2], encoding: .utf8) else { fail("can't read \(args[2])") }
for line in log.split(separator: "\n") {
    guard let r = line.range(of: "COLLAPSEMARK ") else { continue }
    let f = line[r.upperBound...].split(separator: " ")
    let n = f.dropFirst().compactMap { Double($0) }
    switch f.first {
    case "screen" where n.count >= 2: screen = CGSize(width: n[0], height: n[1])
    case "list" where n.count >= 4: list = CGRect(x: n[0], y: n[1], width: n[2] - n[0], height: n[3] - n[1])
    case "drag" where n.count >= 1: drag = n[n.count - 1] - start
    case "lift" where n.count >= 1: lift = n[n.count - 1] - start
    default: break
    }
}
guard screen.width > 0, !list.isNull, let drag, let lift else { fail("no COLLAPSEMARK screen/list/drag/lift lines in \(args[2])") }

let asset = AVURLAsset(url: URL(fileURLWithPath: args[1]))
guard let track = asset.tracks(withMediaType: .video).first else { fail("no video track in \(args[1])") }
let s = Double(min(track.naturalSize.width, track.naturalSize.height)) / Double(screen.width)

// The strip: the middle of the list's width, from well under the band
// (switch + field, ~100pt) to well over the foot's toolbar.
let x0 = Int(((list.minX + list.width * 0.08) * s).rounded()), x1 = Int(((list.minX + list.width * 0.92) * s).rounded())
let y0 = Int(((list.minY + 170) * s).rounded()), y1 = Int(((list.maxY - 120) * s).rounded())
guard y1 - y0 > 200 else { fail("strip too short: \(y0)…\(y1)") }

struct Frame { let t: Double; let profile: [Double] }
var frames: [Frame] = []
guard let reader = try? AVAssetReader(asset: asset) else { fail("can't read \(args[1])") }
let out = AVAssetReaderTrackOutput(track: track, outputSettings: [kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA])
reader.add(out)
reader.startReading()
while let sample = out.copyNextSampleBuffer() {
    let t = CMTimeGetSeconds(CMSampleBufferGetPresentationTimeStamp(sample))
    guard t >= drag - 0.2, t <= lift + 0.6, let px = CMSampleBufferGetImageBuffer(sample) else { continue }
    CVPixelBufferLockBaseAddress(px, .readOnly)
    let w = CVPixelBufferGetWidth(px), h = CVPixelBufferGetHeight(px), bpr = CVPixelBufferGetBytesPerRow(px)
    let base = CVPixelBufferGetBaseAddress(px)!.assumingMemoryBound(to: UInt8.self)
    var p = [Double](repeating: 0, count: y1 - y0)
    for y in y0..<min(y1, h) {
        var sum = 0.0
        let row = base + y * bpr
        for x in stride(from: max(0, x0), to: min(x1, w), by: 2) {
            let q = row + x * 4
            sum += 0.114 * Double(q[0]) + 0.587 * Double(q[1]) + 0.299 * Double(q[2])
        }
        p[y - y0] = sum
    }
    CVPixelBufferUnlockBaseAddress(px, .readOnly)
    let n = Double((min(x1, w) - max(0, x0)) / 2)
    frames.append(Frame(t: t, profile: p.map { $0 / n }))
}
guard frames.count > 10 else { fail("only \(frames.count) frames in the drag window") }

/// Mean |a(y) - b(y + k)| over where both are; the shift of b against a.
func cost(_ a: [Double], _ b: [Double], _ k: Int) -> Double {
    var sum = 0.0, n = 0
    let lo = max(0, -k), hi = min(a.count, b.count - k)
    if hi - lo < a.count / 3 { return .infinity }
    for y in stride(from: lo, to: hi, by: 1) { sum += abs(a[y] - b[y + k]); n += 1 }
    return sum / Double(n)
}

/// How far the rows moved up (points) from a to b: content at y in a sits
/// at y - d in b.
func shift(_ a: [Double], _ b: [Double]) -> (Double, Double) {
    let maxK = Int(120 * s)
    var best = 0, bestC = Double.infinity
    for k in -maxK...Int(20 * s) {
        let c = cost(a, b, k)
        if c < bestC { bestC = c; best = k }
    }
    return (-Double(best) / s, bestC)
}

// Distinct frames only: the recorder re-emits a frame unchanged.
var distinct: [Frame] = []
for f in frames {
    if let last = distinct.last, cost(last.profile, f.profile, 0) < 0.15 { continue }
    distinct.append(f)
}

var moves: [(t: Double, dt: Double, d: Double)] = []
for i in 1..<distinct.count {
    let a = distinct[i - 1], b = distinct[i]
    let (d, _) = shift(a.profile, b.profile)
    moves.append((b.t, b.t - a.t, d))
}
let during = moves.filter { $0.t > drag + 0.35 && $0.t < lift }
guard during.count > 5 else { fail("only \(during.count) moving frames during the drag") }
let speeds = during.map { $0.d / max($0.dt, 1.0 / 120) }.sorted()
let median = speeds[speeds.count / 2]
print(String(format: "frames %d distinct %d; drag %.2f…%.2fs; median speed %.0f pt/s", frames.count, distinct.count, drag, lift, median))
var bad = 0
for m in moves {
    let v = m.d / max(m.dt, 1.0 / 120)
    let expected = median * m.dt
    let flag = m.t > drag + 0.35 && m.t < lift && abs(m.d - expected) > max(8, abs(expected))
    if flag { bad += 1 }
    print(String(format: "  t %.3f dt %4.0fms dy %7.2fpt v %6.0f%@", m.t, m.dt * 1000, m.d, v, flag ? "  <- jump" : ""))
}
let long = during.filter { $0.dt > 0.050 }.count
print("jumps: \(bad); frames held >50ms during the drag: \(long)")
exit(bad == 0 ? 0 : 1)
