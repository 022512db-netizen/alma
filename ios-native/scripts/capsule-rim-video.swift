// capsule-rim-video.swift — judges a simulator recording of
// HeaderCapsuleShotsUITests' menu tests: the title capsule must keep its rim
// (a bright line at the glass's top and bottom edge) in every frame where it
// stands, from rest through each open and close of its menu to the end; the
// system's lift into the menu and back, and the open menu over it, are
// counted apart.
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

/// The capsule's inside, its rows 8pt in from either edge: where the title
/// and its marks are. A frame whose inside reads as at rest (correlation
/// with the rest's) shows the capsule where it stands, so a rim missing
/// there was cut. Anything else is the menu: the capsule is the label of a
/// system menu, which lifts it, morphs it into the menu and back, and
/// covers it while open; no rim can be read there, and none is excused
/// where the capsule shows.
let inside = (top + 8 * S - rowLo)..<(bottom - 8 * S - rowLo)
func correlation(_ a: ArraySlice<Double>, _ b: ArraySlice<Double>) -> Double {
    let ma = a.reduce(0, +) / Double(a.count), mb = b.reduce(0, +) / Double(b.count)
    var sab = 0.0, saa = 0.0, sbb = 0.0
    for (x, y) in zip(a, b) { sab += (x - ma) * (y - mb); saa += (x - ma) * (x - ma); sbb += (y - mb) * (y - mb) }
    return saa > 0 && sbb > 0 ? sab / (saa * sbb).squareRoot() : 0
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

// The rest's inside, sample by sample, as the reference.
var restInside = [Double](repeating: 0, count: inside.count)
for t in restTimes { for (i, v) in frames[at(t)].rows[m][inside].enumerated() { restInside[i] += v / Double(restTimes.count) } }
// Read up to 7pt up or down: a capsule drawn out of place (the bug this
// guards: the label drawn bottom-aligned in a shorter button, cut flat) is
// still the capsule.
func shows(_ f: Frame) -> Bool {
    (-7 * S...7 * S).contains { d in
        correlation(f.rows[m][(inside.lowerBound + d)..<(inside.upperBound + d)], restInside[...]) >= 0.9
    }
}

// The system's own motion around the menu: 0.6s from the tap that opens it
// (pressed, the capsule dims; let go, it lifts, swells and turns into the
// menu), and from the tap that closes it until 0.5s after the menu last
// covered the capsule (the menu shrinks back into it and it settles; the
// tap lands a few frames late, more so on the rail). The capsule is scaled
// and faded there, its rim off the rows it's read on, but whole: those
// samples are counted apart and saved to look at. A cut is a capsule
// standing still without its rim: before the first open, while the menu
// stands, and after it settles (where the 36pt button's cut showed, for
// seconds, every time).
var stretches: [(String, Double, Double)] = [("rest", rest, opens[0])]
for (i, o) in opens.enumerated() {
    let c = closes.first { $0 > o } ?? last
    let next = opens.first { $0 > c } ?? last
    stretches.append(("open \(i + 1)", o, c))
    stretches.append(("close \(i + 1)", c, next))
}
var failures: [(t: Double, what: String)] = []
var covered: [(t: Double, what: String)] = []
var lifted: [(t: Double, what: String)] = []
var report: [String] = []
for (what, from, to) in stretches where to > from {
    let times = Array(stride(from: from, to: min(to, last), by: step))
    let read = times.map { t -> (t: Double, why: [String], shows: Bool) in
        let f = frames[at(t)]
        let why = judge(f, m)
        return (t, why, why.isEmpty || shows(f))
    }
    let liftEnd: Double
    if what.hasPrefix("open") { liftEnd = from + 0.6 }
    else if what.hasPrefix("close") { liftEnd = max(from + 0.8, (read.last { !$0.shows }?.t ?? from) + 0.5) }
    else { liftEnd = from }
    var bad = 0, under = 0, lift = 0
    for r in read where !r.why.isEmpty {
        let line = "\(what) +\(String(format: "%.2f", r.t - from))s: " + r.why.joined(separator: "; ")
        if !r.shows { under += 1; covered.append((r.t, line)) }
        else if r.t < liftEnd { lift += 1; lifted.append((r.t, line)) }
        else { bad += 1; failures.append((r.t, line)) }
    }
    report.append("\(what): \(times.count - bad - under - lift)/\(times.count) samples keep the rim, \(bad) cut, \(lift) in the lift, \(under) under the menu (\(String(format: "%.1f", to - from))s, \(maps[m].0))")
}

report.forEach { print("RIM " + $0) }
// The stretches under the menu, as spans, so they can be looked at.
var spans: [(Double, Double)] = []
for c in covered { if let l = spans.last, c.t - l.1 < step * 1.5 { spans[spans.count - 1].1 = c.t } else { spans.append((c.t, c.t)) } }
for (a, b) in spans { print(String(format: "RIM under the menu: video %.3f–%.3fs", a, b)) }
// The lift's samples, saved (one in four) to look at.
var export: [Int: String] = [:]
for (k, l) in lifted.enumerated() where k % 4 == 0 {
    let i = at(l.t)
    if let pngDir { export[i] = "\(pngDir)/rim-lift-\(String(format: "%06.3f", frames[i].t)).png" }
    print("RIM lift \(l.what) [video \(String(format: "%.3f", frames[i].t))s]")
}
if failures.isEmpty {
    if !export.isEmpty { readFrames(export: export) }
    print("RIM PASS: \(frames.count) frames, the rim held in every sample from rest to end but the system's lift and its menu")
    exit(0)
}
// Print the first few failures per stretch, and save their frames.
var shown = 0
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
