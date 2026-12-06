#!/usr/bin/env swift
// PR-0 Reproducible Performance Baseline — macOS Computer-Use (AX IPC + Frame Pipeline)
//
// Strictly read-only. Measures:
//   C1: Serial AXUIElementCopyAttributeValue (12 attrs/node, matching AXBridge.walk)
//       vs batched AXUIElementCopyMultipleAttributeValues (1 IPC/node) on live macOS windows.
//   C2: 1920x1080 CGImage JPEG encode -> disk write -> disk read -> Base64
//       (current screen-live / pipFrameSources pipeline) vs in-memory binary JPEG data.
//
// Run:
//   swift computer-use/scripts/perf-baseline.swift

import AppKit
import ApplicationServices
import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

func nowMs() -> Double {
    Double(DispatchTime.now().uptimeNanoseconds) / 1_000_000.0
}

let attrs: [CFString] = [
    kAXRoleAttribute as CFString,
    kAXSubroleAttribute as CFString,
    kAXRoleDescriptionAttribute as CFString,
    kAXTitleAttribute as CFString,
    kAXValueAttribute as CFString,
    kAXDescriptionAttribute as CFString,
    kAXHelpAttribute as CFString,
    kAXEnabledAttribute as CFString,
    kAXFocusedAttribute as CFString,
    kAXSelectedAttribute as CFString,
    kAXIdentifierAttribute as CFString,
    kAXPositionAttribute as CFString,
    kAXSizeAttribute as CFString,
]

// Collect up to 300 real AX elements from any accessible frontmost/running GUI app (read-only)
func collectElements(limit: Int = 300) -> (appName: String, elements: [AXUIElement]) {
    let candidates = NSWorkspace.shared.runningApplications.filter {
        $0.activationPolicy == .regular && !$0.isTerminated
    }
    var bestName = ""
    var best: [AXUIElement] = []
    for app in candidates {
        let appEl = AXUIElementCreateApplication(app.processIdentifier)
        var winsRef: CFTypeRef?
        guard AXUIElementCopyAttributeValue(appEl, kAXWindowsAttribute as CFString, &winsRef) == .success,
              let wins = winsRef as? [AXUIElement], let win = wins.first else { continue }
        var found: [AXUIElement] = []
        var stack: [(AXUIElement, Int)] = [(win, 8)]
        while let (el, depth) = stack.popLast(), found.count < limit {
            found.append(el)
            if depth > 0 {
                var kidsRef: CFTypeRef?
                if AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &kidsRef) == .success,
                   let kids = kidsRef as? [AXUIElement] {
                    for k in kids.reversed() { stack.append((k, depth - 1)) }
                }
            }
        }
        if found.count > best.count {
            best = found
            bestName = app.localizedName ?? "pid=\(app.processIdentifier)"
            if best.count >= limit { break }
        }
    }
    return (bestName, best)
}

print("=== COMPUTER-USE BASELINE (macOS) ===")
let trusted = AXIsProcessTrusted()
print("AXIsProcessTrusted=\(trusted)")

if trusted {
    let (appName, elements) = collectElements(limit: 250)
    print("C1 target app='\(appName)' nodes=\(elements.count) attrsPerNode=\(attrs.count)")
    if !elements.isEmpty {
        // Serial (current AXBridge.walk pattern)
        var serialTimes: [Double] = []
        for _ in 0..<5 {
            let t0 = nowMs()
            var hits = 0
            for el in elements {
                for a in attrs {
                    var v: CFTypeRef?
                    if AXUIElementCopyAttributeValue(el, a, &v) == .success { hits += 1 }
                }
            }
            serialTimes.append(nowMs() - t0)
            if hits < 0 { print(hits) }
        }
        // Batched (AXUIElementCopyMultipleAttributeValues)
        let cfAttrs = attrs as CFArray
        var batchTimes: [Double] = []
        for _ in 0..<5 {
            let t0 = nowMs()
            var hits = 0
            for el in elements {
                var values: CFArray?
                if AXUIElementCopyMultipleAttributeValues(el, cfAttrs, [], &values) == .success, let arr = values {
                    hits += CFArrayGetCount(arr)
                }
            }
            batchTimes.append(nowMs() - t0)
            if hits < 0 { print(hits) }
        }
        serialTimes.sort()
        batchTimes.sort()
        let sMed = serialTimes[serialTimes.count / 2]
        let bMed = batchTimes[batchTimes.count / 2]
        let ratio = sMed / max(bMed, 0.001)
        print(String(format: "C1a | AX serial (%d nodes x %d attrs = %d IPCs) | median=%.2fms", elements.count, attrs.count, elements.count * attrs.count, sMed))
        print(String(format: "C1b | AX batched CopyMultiple (%d IPCs)         | median=%.2fms | speedup=%.2fx", elements.count, bMed, ratio))
    }
} else {
    print("C1 skipped: process does not have Accessibility permission in this shell")
}

// C2: 1920x1080 JPEG encode -> disk write -> disk read -> base64 vs in-memory JPEG bytes
let w = 1920, h = 1080
let cs = CGColorSpaceCreateDeviceRGB()
let ctx = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: cs, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
if let ptr = ctx.data?.assumingMemoryBound(to: UInt8.self) {
    for y in 0..<h {
        let row = y * w * 4
        for x in 0..<w {
            let off = row + x * 4
            ptr[off] = UInt8((x * 3 + y) & 0xFF)
            ptr[off + 1] = UInt8((y * 5) & 0xFF)
            ptr[off + 2] = UInt8(((x ^ y) * 7) & 0xFF)
            ptr[off + 3] = 255
        }
    }
}
let img = ctx.makeImage()!
let tmpFile = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("alma-perf-frame.jpg")

func encodeJPEGToData(_ image: CGImage, quality: Double) -> Data {
    let data = NSMutableData()
    let dest = CGImageDestinationCreateWithData(data, UTType.jpeg.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(dest, image, [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary)
    CGImageDestinationFinalize(dest)
    return data as Data
}

var diskB64Times: [Double] = []
var memBinTimes: [Double] = []
var jpegBytes = 0
for i in 0..<15 {
    let t0 = nowMs()
    let dest = CGImageDestinationCreateWithURL(tmpFile as CFURL, UTType.jpeg.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(dest, img, [kCGImageDestinationLossyCompressionQuality: 0.65] as CFDictionary)
    CGImageDestinationFinalize(dest)
    let readBack = try Data(contentsOf: tmpFile)
    let b64 = readBack.base64EncodedString()
    let dt1 = nowMs() - t0
    if i >= 2 { diskB64Times.append(dt1) }
    jpegBytes = readBack.count
    if b64.isEmpty { print("empty") }

    let t1 = nowMs()
    let memData = encodeJPEGToData(img, quality: 0.65)
    let dt2 = nowMs() - t1
    if i >= 2 { memBinTimes.append(dt2) }
    if memData.isEmpty { print("empty") }
}
try? FileManager.default.removeItem(at: tmpFile)
diskB64Times.sort()
memBinTimes.sort()
let dMed = diskB64Times[diskB64Times.count / 2]
let mMed = memBinTimes[memBinTimes.count / 2]
print(String(format: "C2a | 1080p JPEG encode+disk write+read+Base64 (%d KB) | median=%.2fms", jpegBytes / 1024, dMed))
print(String(format: "C2b | 1080p JPEG in-memory binary only                 | median=%.2fms | overhead=%.2fms", mMed, dMed - mMed))

// C3: screen_windows thumbnail batch (20 windows: serial vs 6-worker concurrent ImageIO JPEG)
let thumbCount = 20
let thumbImgs = (0..<thumbCount).map { _ in img }
func makeThumb(_ src: CGImage) -> String {
    let w = 320, h = 180
    let c = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    c.draw(src, in: CGRect(x: 0, y: 0, width: w, height: h))
    let scaled = c.makeImage()!
    return encodeJPEGToData(scaled, quality: 0.6).base64EncodedString()
}
var serialThumbTimes: [Double] = []
var parallelThumbTimes: [Double] = []
for iter in 0..<7 {
    let ts0 = nowMs()
    var ser = [String](repeating: "", count: thumbCount)
    for i in 0..<thumbCount { ser[i] = makeThumb(thumbImgs[i]) }
    let dtS = nowMs() - ts0
    if iter >= 2 { serialThumbTimes.append(dtS) }

    let tp0 = nowMs()
    var par = [String](repeating: "", count: thumbCount)
    let lock = NSLock()
    let sem = DispatchSemaphore(value: 6)
    let grp = DispatchGroup()
    let q = DispatchQueue.global(qos: .userInitiated)
    for i in 0..<thumbCount {
        sem.wait()
        grp.enter()
        q.async {
            let s = makeThumb(thumbImgs[i])
            lock.lock(); par[i] = s; lock.unlock()
            sem.signal()
            grp.leave()
        }
    }
    grp.wait()
    let dtP = nowMs() - tp0
    if iter >= 2 { parallelThumbTimes.append(dtP) }
    precondition(ser.count == par.count && !par[0].isEmpty)
}
serialThumbTimes.sort()
parallelThumbTimes.sort()
let sMed = serialThumbTimes[serialThumbTimes.count / 2]
let pMed = parallelThumbTimes[parallelThumbTimes.count / 2]
print(String(format: "C3a | screen_windows 20x 1080p->320w JPEG thumbs (serial)    | median=%.2fms", sMed))
print(String(format: "C3b | screen_windows 20x 1080p->320w JPEG thumbs (6-worker)  | median=%.2fms | speedup=%.2fx", pMed, sMed / max(pMed, 0.001)))
