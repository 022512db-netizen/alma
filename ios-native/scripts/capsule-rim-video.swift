// capsule-rim-video.swift — judges a simulator recording of
// HeaderCapsuleShotsUITests' menu tests: the title capsule must keep its rim
// (a bright line at the glass's top and bottom edge) in every frame, from
// rest through each open and close of its menu to the end.
//
//   swiftc -O capsule-rim-video.swift -o judge
//   judge <video.mp4> <test-log> <recording-start-epoch> [<png-dir>]
//
// The test log carries the test's RIMMARK lines: the screen's size and the
// capsule's frame in points, and when it rested, opened and closed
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

/// One edge, read from 6pt outside the capsule's edge to 7pt inside it.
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

let step = 1.0 / 60
guard let finish = end, finish <= frames.last!.t + 0.05 else { fail("no RIMMARK end, or the recording stops before it") }
let last = finish

// Pick the way a landscape recording is turned by the rest before the
// first open (the capsule at rest shows its rim either way it is read).
let restEnd = opens[0] - 0.3
guard restEnd - rest >= 0.5 else { fail("rest window too short (\(restEnd - rest)s)") }
let restTimes = Array(stride(from: rest, to: restEnd, by: step))
let m = maps.indices.max { a, b in
    restTimes.filter { judge(frames[at($0)], a).isEmpty }.count < restTimes.filter { judge(frames[at($0)], b).isEmpty }.count
}!

// Every sample from the rest mark to the end: at rest, pressed, while the
// menu comes up, stands open, goes, and after. Nothing is excused — the
// capsule is never the label of a system menu, so nothing ever cuts it.
var failures: [(t: Double, what: String)] = []
var report: [String] = []
var stretches: [(String, Double, Double)] = [("rest", rest, opens[0])]
for (i, o) in opens.enumerated() {
    let c = closes.first { $0 > o } ?? last
    let next = opens.first { $0 > c } ?? last
    stretches.append(("open \(i + 1)", o, c))
    stretches.append(("close \(i + 1)", c, next))
}
for (what, from, to) in stretches where to > from {
    let times = Array(stride(from: from, to: min(to, last), by: step))
    var bad = 0
    for t in times {
        let why = judge(frames[at(t)], m)
        guard !why.isEmpty else { continue }
        bad += 1
        failures.append((t, "\(what) +\(String(format: "%.2f", t - from))s: " + why.joined(separator: "; ")))
    }
    report.append("\(what): \(times.count - bad)/\(times.count) samples keep the rim (\(String(format: "%.1f", to - from))s, \(maps[m].0))")
}

report.forEach { print("RIM " + $0) }
if failures.isEmpty {
    print("RIM PASS: \(frames.count) frames, the rim held in every sample from rest to end")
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
