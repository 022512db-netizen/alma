// duo-switch-judge.swift — reads a simulator recording of
// DuoHerdrSwitchUITests frame by frame: for each tap (SWMARK in/out lines)
// how long until the screen first moves, how long until it is still again,
// how many frames it moves over, and the biggest single step between two
// frames. A slide moves over many frames in small steps; a swap is one
// frame that changes most of the screen.
//
//   swiftc -O duo-switch-judge.swift -o switch-judge
//   switch-judge <video.mp4> <marks> <recording-start-epoch>
//
// Frames are read with AVAssetReader on the recording's own timestamps
// (ffmpeg's drift from the test's clock). The recorder repeats frames: a
// frame within 0.15 of the one before it is a copy, not a step.
import AVFoundation
import Foundation

func fail(_ s: String) -> Never { FileHandle.standardError.write((s + "\n").data(using: .utf8)!); exit(2) }

let args = CommandLine.arguments
guard args.count >= 4, let start = Double(args[3]),
      let marks = try? String(contentsOfFile: args[2], encoding: .utf8) else { fail("usage: switch-judge <video> <marks> <start-epoch>") }
var taps: [(String, Double)] = []
for line in marks.split(separator: "\n") {
    guard let r = line.range(of: "SWMARK ") else { continue }
    let p = line[r.upperBound...].split(separator: " ").map(String.init)
    if p.count == 2, p[0] != "screen", let e = Double(p[1]) { taps.append((p[0], e - start)) }
}
guard !taps.isEmpty else { fail("no SWMARK taps in \(args[2])") }

let asset = AVURLAsset(url: URL(fileURLWithPath: args[1]))
guard let track = asset.tracks(withMediaType: .video).first else { fail("no video track") }

func frames(from: Double, to: Double) -> [(t: Double, px: [Double])] {
    guard let reader = try? AVAssetReader(asset: asset) else { fail("can't read") }
    reader.timeRange = CMTimeRange(start: CMTime(seconds: max(0, from), preferredTimescale: 600),
                                   end: CMTime(seconds: to, preferredTimescale: 600))
    let out = AVAssetReaderTrackOutput(track: track, outputSettings: [kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA])
    reader.add(out)
    reader.startReading()
    var all: [(Double, [Double])] = []
    while let sb = out.copyNextSampleBuffer() {
        guard let pb = CMSampleBufferGetImageBuffer(sb) else { continue }
        CVPixelBufferLockBaseAddress(pb, .readOnly)
        let w = CVPixelBufferGetWidth(pb), h = CVPixelBufferGetHeight(pb), bpr = CVPixelBufferGetBytesPerRow(pb)
        let base = CVPixelBufferGetBaseAddress(pb)!.assumingMemoryBound(to: UInt8.self)
        var px: [Double] = []
        // The status bar's clock ticks: leave the top 8% out.
        for y in stride(from: h * 8 / 100, to: h, by: 6) {
            for x in stride(from: 0, to: w, by: 6) {
                let p = base + y * bpr + x * 4
                px.append(0.299 * Double(p[2]) + 0.587 * Double(p[1]) + 0.114 * Double(p[0]))
            }
        }
        CVPixelBufferUnlockBaseAddress(pb, .readOnly)
        all.append((CMSampleBufferGetPresentationTimeStamp(sb).seconds, px))
    }
    return all
}

func diff(_ a: [Double], _ b: [Double]) -> Double { zip(a, b).map { abs($0 - $1) }.reduce(0, +) / Double(max(1, a.count)) }

for (name, t) in taps {
    var fs = frames(from: t - 0.25, to: t + 1.4)
    guard fs.count > 2 else { print("\(name): no frames"); continue }
    // Drop the recorder's copies.
    var kept = [fs[0]]
    for f in fs.dropFirst() where diff(f.px, kept.last!.px) >= 0.15 { kept.append(f) }
    fs = kept
    var steps: [(t: Double, d: Double)] = []
    for i in 1..<fs.count where fs[i].t > t - 0.05 { steps.append((fs[i].t, diff(fs[i].px, fs[i - 1].px))) }
    let moving = steps.filter { $0.d >= 0.5 }
    guard let first = moving.first, let last = moving.last else { print("\(name): the screen never changed"); continue }
    let total = diff(fs.last!.px, fs.first!.px)
    let biggest = moving.map(\.d).max() ?? 0
    let trace = moving.prefix(12).map { String(format: "%.0f:%.1f", ($0.t - t) * 1000, $0.d) }.joined(separator: " ")
    defer { print("    steps (ms:|Δ|) \(trace)") }
    print(String(format: "%@: first move %3.0fms, still at %3.0fms, %2d frames moving, biggest step %4.1f of %4.1f (%2.0f%%)",
                 name, (first.t - t) * 1000, (last.t - t) * 1000, moving.count, biggest, total, total > 0 ? biggest / total * 100 : 0))
}
