// capsule-rim-video.swift — judges a simulator recording of
// HeaderCapsuleShotsUITests' menu tests: the title capsule must keep its rim
// (a bright line at the glass's top and bottom edge) at rest and in every
// frame it holds still after its menu closes.
//
//   swiftc -O capsule-rim-video.swift -o judge
//   judge <video.mp4> <test-log> <recording-start-epoch> [<png-dir>]
//
// The test log carries the test's RIMMARK lines: the screen's size and the
// capsule's button frame in points, and when it rested, opened and closed
// the menu (each line ends in the Mac's epoch). Run by
// capsule-rim-check.sh. XCUITest can't sample a 1s transient itself: a screenshot takes
// about a second, and every tap waits for the app to go idle. The recording
// (`simctl io recordVideo`, variable frame rate) has every frame the screen
// showed; it is sampled at 60Hz on its own timestamps.
//
// Exit status 0 when every check passes, 1 when one fails, 2 on bad input.
import AVFoundation
import CoreImage
import Foundation

func fail(_ s: String) -> Never { FileHandle.standardError.write((s + "\n").data(using: .utf8)!); exit(2) }

let args = CommandLine.arguments
guard args.count >= 4, let start = Double(args[3]) else { fail("usage: capsule-rim-video <video> <test-log> <recording-start-epoch> [png-dir]") }
let pngDir = args.count > 4 ? args[4] : nil

// MARK: marks

var screen = CGSize.zero, cap = CGRect.null
var rest: Double?, end: Double?
var opens: [Double] = [], closes: [Double] = []
guard let log = try? String(contentsOfFile: args[2], encoding: .utf8) else { fail("can't read \(args[2])") }
for line in log.split(separator: "\n") {
    guard let r = line.range(of: "RIMMARK ") else { continue }
    let f = line[r.upperBound...].split(separator: " ")
    let n = f.dropFirst().compactMap { Double($0) }
    switch f.first {
    case "screen" where n.count >= 2: screen = CGSize(width: n[0], height: n[1])
    case "cap" where n.count >= 4: cap = CGRect(x: n[0], y: n[1], width: n[2] - n[0], height: n[3] - n[1])
    case "rest" where n.count >= 1: rest = n[n.count - 1] - start
    case "open" where n.count >= 1: opens.append(n[n.count - 1] - start)
    case "close" where n.count >= 1: closes.append(n[n.count - 1] - start)
    case "end" where n.count >= 1: end = n[n.count - 1] - start
    default: break
    }
}
guard screen.width > 0, !cap.isNull, let rest, !opens.isEmpty, !closes.isEmpty else { fail("no RIMMARK screen/cap/rest/open/close lines in \(args[2])") }
let landscape = screen.width > screen.height

// MARK: frames

let asset = AVURLAsset(url: URL(fileURLWithPath: args[1]))
guard let track = asset.tracks(withMediaType: .video).first else { fail("no video track in \(args[1])") }
let videoSize = track.naturalSize
let s = min(videoSize.width, videoSize.height) / min(screen.width, screen.height)
let S = Int(s.rounded())

/// A way to read the interface's pixel (x, y) from the video's buffer:
/// the recording is in the device's portrait; a landscape interface is
/// turned one way or the other, tried both and kept the one whose rest
/// shows the rim.
typealias Map = (Int, Int, Int, Int) -> (Int, Int)  // (x, y, bufW, bufH) -> (bx, by)
let maps: [(String, Map)] = landscape
    ? [("ccw", { x, y, w, _ in (w - 1 - y, x) }), ("cw", { x, y, _, h in (y, h - 1 - x) })]
    : [("portrait", { x, y, _, _ in (x, y) })]

let top = Int((cap.minY * s).rounded()), bottom = Int((cap.maxY * s).rounded())
let rowLo = top - 6 * S, rowHi = bottom + 6 * S  // rows kept per frame
let quarter = cap.width / 4
let cols = Array(stride(from: Int(((cap.minX + quarter) * s).rounded()), to: Int(((cap.maxX - quarter) * s).rounded()), by: 3))

struct Frame { let t: Double; var rows: [[Double]] }  // rows[map][y - rowLo]
var frames: [Frame] = []

func readFrames(export: [Int: String] = [:]) {
    guard let reader = try? AVAssetReader(asset: asset) else { fail("can't read \(args[1])") }
    let out = AVAssetReaderTrackOutput(track: track, outputSettings: [kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA])
    reader.add(out)
    reader.startReading()
    var index = 0
    let ci = CIContext()
    while let sb = out.copyNextSampleBuffer() {
        defer { index += 1 }
        guard let pb = CMSampleBufferGetImageBuffer(sb) else { continue }
        if !export.isEmpty {
            if let path = export[index] {
                var image = CIImage(cvPixelBuffer: pb)
                if landscape { image = image.oriented(.left) }
                try? ci.writePNGRepresentation(of: image, to: URL(fileURLWithPath: path), format: .RGBA8, colorSpace: CGColorSpace(name: CGColorSpace.sRGB)!)
            }
            continue
        }
        CVPixelBufferLockBaseAddress(pb, .readOnly)
        let w = CVPixelBufferGetWidth(pb), h = CVPixelBufferGetHeight(pb), bpr = CVPixelBufferGetBytesPerRow(pb)
        let base = CVPixelBufferGetBaseAddress(pb)!.assumingMemoryBound(to: UInt8.self)
        var rows: [[Double]] = []
        for (_, map) in maps {
            var r: [Double] = []
            r.reserveCapacity(rowHi - rowLo)
            for y in rowLo..<rowHi {
                var sum = 0.0
                for x in cols {
                    let (bx, by) = map(x, y, w, h)
                    let p = base + min(max(by, 0), h - 1) * bpr + min(max(bx, 0), w - 1) * 4
                    sum += 0.114 * Double(p[0]) + 0.587 * Double(p[1]) + 0.299 * Double(p[2])
                }
                r.append(sum / Double(cols.count))
            }
            rows.append(r)
        }
        CVPixelBufferUnlockBaseAddress(pb, .readOnly)
        frames.append(Frame(t: CMSampleBufferGetPresentationTimeStamp(sb).seconds, rows: rows))
    }
}
readFrames()
guard frames.count > 10 else { fail("only \(frames.count) frames in \(args[1])") }

/// The frame on screen at t: the last one shown at or before it.
func at(_ t: Double) -> Int {
    var lo = 0, hi = frames.count - 1
    if t < frames[0].t { return 0 }
    while lo < hi { let m = (lo + hi + 1) / 2; if frames[m].t <= t { lo = m } else { hi = m - 1 } }
    return lo
}

// MARK: the rim

/// One edge, read from 6pt outside the button's edge to 7pt inside it.
/// The rim is the brightest row in the first 9pt: brighter by 10 than the
/// glass 4–8px further in and by 6 than 2px further out. A glass cut flat
/// at a clip shows no such line (its body runs up to the cut), and a shadow
/// or hairline outside the glass is darker than the rim, not brighter.
func edge(_ r: [Double], topSide: Bool) -> (ok: Bool, why: String) {
    let ys = topSide ? Array((top - 6 * S)..<(top + 7 * S)) : Array(stride(from: bottom + 6 * S - 1, to: bottom - 7 * S - 1, by: -1))
    let p = ys.map { r[$0 - rowLo] }
    let search = p.prefix(9 * S)
    let k = search.indices.max { search[$0] < search[$1] }!
    let inner = p[(k + 4)..<min(p.count, k + 9)]
    let rim = p[k] - inner.reduce(0, +) / Double(inner.count)
    let lift = p[k] - p[max(0, k - 2)]
    let ok = rim >= 10 && lift >= 6
    return (ok, String(format: "%@ edge at %.1fpt: rim %+.0f over the glass, %+.0f over outside", topSide ? "top" : "bottom", Double(ys[k]) / s, rim, lift))
}

func judge(_ f: Frame, _ m: Int) -> [String] {
    [edge(f.rows[m], topSide: true), edge(f.rows[m], topSide: false)].filter { !$0.ok }.map(\.why)
}

func motion(_ t: Double, _ m: Int) -> Double {
    let a = frames[at(t - 0.1)].rows[m], b = frames[at(t)].rows[m], c = frames[at(t + 0.1)].rows[m]
    let edges = Array(0..<(9 * S)) + Array((a.count - 9 * S)..<a.count)
    return edges.map { max(abs(a[$0] - b[$0]), abs(c[$0] - b[$0])) }.max()!
}

/// The rows around both edges match those 100ms before and after (within
/// 5 of 255; the close's morph moves them by 8 and more): the capsule holds
/// still, not mid-morph.
func still(_ t: Double, _ m: Int) -> Bool {
    let a = frames[at(t - 0.1)].rows[m], b = frames[at(t)].rows[m], c = frames[at(t + 0.1)].rows[m]
    let edges = Array(0..<(9 * S)) + Array((a.count - 9 * S)..<a.count)
    return edges.allSatisfy { abs(a[$0] - b[$0]) < 5 && abs(c[$0] - b[$0]) < 5 }
}

let step = 1.0 / 60
let last = min(end ?? .infinity, frames.last!.t)

// Rest: every sample from the rest mark until just before the first open.
let restEnd = opens[0] - 0.3
guard restEnd - rest >= 0.5 else { fail("rest window too short (\(restEnd - rest)s)") }
let restTimes = Array(stride(from: rest, to: restEnd, by: step))
let m = maps.indices.max { a, b in
    restTimes.filter { judge(frames[at($0)], a).isEmpty }.count < restTimes.filter { judge(frames[at($0)], b).isEmpty }.count
}!
var failures: [(t: Double, what: String)] = []
var report: [String] = []
let restBad = restTimes.compactMap { t -> (Double, String)? in
    let why = judge(frames[at(t)], m); return why.isEmpty ? nil : (t, "rest +\(String(format: "%.2f", t - rest))s: " + why.joined(separator: "; "))
}
failures += restBad.map { (t: $0.0, what: $0.1) }
report.append("rest: \(restTimes.count - restBad.count)/\(restTimes.count) samples keep the rim (\(String(format: "%.1f", restEnd - rest))s, \(maps[m].0))")

// After each close: wait for the close's motion, then every sample in which
// the capsule holds still must keep the rim, at least 1s of them.
for (i, c) in closes.enumerated() {
    let stop = min(c + 4.0, last, opens.first { $0 > c }.map { $0 - 0.3 } ?? .infinity)
    let times = Array(stride(from: c, to: stop, by: step))
    guard let moved = times.firstIndex(where: { $0 < c + 3.0 && !still($0, m) }) else {
        failures.append((c, "close \(i + 1): no motion within 3s of the close tap — the menu didn't close?"))
        continue
    }
    var checked = 0
    if ProcessInfo.processInfo.environment["RIM_DEBUG"] != nil {
        for t in times[moved...] {
            let f = frames[at(t)]
            print(String(format: "dbg +%.2f f=%.3f still=%@ d=%.1f ", t - c, f.t, still(t, m) ? "y" : "n", motion(t, m)) + (judge(f, m).isEmpty ? "ok" : judge(f, m).joined(separator: "; ")))
        }
    }
    for t in times[moved...] where still(t, m) {
        checked += 1
        let why = judge(frames[at(t)], m)
        if !why.isEmpty { failures.append((t, "close \(i + 1) +\(String(format: "%.2f", t - c))s: " + why.joined(separator: "; "))) }
    }
    let seconds = Double(checked) * step
    report.append("close \(i + 1): motion at +\(String(format: "%.2f", times[moved] - c))s, \(checked) still samples (\(String(format: "%.1f", seconds))s) checked")
    if seconds < 1.0 { failures.append((c, "close \(i + 1): only \(String(format: "%.1f", seconds))s of still capsule after the close — too little to judge")) }
}

report.forEach { print("RIM " + $0) }
if failures.isEmpty {
    print("RIM PASS: \(frames.count) frames, the rim held at rest and after every close")
    exit(0)
}
// Print the first few failures per stretch, and save their frames.
var shown = 0, export: [Int: String] = [:]
for f in failures where shown < 12 {
    shown += 1
    let i = at(f.t)
    if let pngDir {
        let path = "\(pngDir)/rim-fail-\(String(format: "%06.3f", frames[i].t)).png"
        export[i] = path
        print("RIM FAIL \(f.what) [video \(String(format: "%.3f", frames[i].t))s → \(path)]")
    } else {
        print("RIM FAIL \(f.what) [video \(String(format: "%.3f", frames[i].t))s]")
    }
}
if failures.count > shown { print("RIM FAIL … \(failures.count - shown) more") }
if !export.isEmpty { readFrames(export: export) }
exit(1)
