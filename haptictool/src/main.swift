import AppKit
import IOKit

// Alma haptic helper: performs trackpad haptic ticks on demand.
//
// Protocol: one SEQUENCE per stdin line. Exits when stdin closes.
// A sequence is comma-separated steps: pulse names and integer delays (ms),
// e.g. "strong" or "weak,30,strong" (light catch, 30ms, then the snap).
//   Sanctioned AppKit pulses:   "generic" | "alignment" | "level"
//   Private-actuator strengths: "weak" | "medium" | "strong"
//
// The AppKit patterns go through NSHapticFeedbackManager and are quite
// subtle. The strength names use the private MultitouchSupport framework's
// MTActuator API (the BetterTouchTool/HapticKey approach) which can drive
// the Taptic Engine's stronger waveforms directly. Everything is resolved
// via dlopen/dlsym at runtime with a graceful fallback to the sanctioned
// patterns, so a macOS release that drops the private API degrades to
// "subtle" instead of breaking.
//
// Haptics only actuate on Force Touch hardware and only while the user is
// touching the pad — the system makes that call; we just ask. No TCC
// permission is involved, so this stays a plain background executable.

private typealias MTActuatorCreateFromDeviceIDFunc = @convention(c) (UInt64) -> Unmanaged<CFTypeRef>?
private typealias MTActuatorOpenFunc = @convention(c) (CFTypeRef) -> Int32
private typealias MTActuatorActuateFunc = @convention(c) (CFTypeRef, Int32, UInt32, Float, Float) -> Int32

/// Wraps opened MTActuators on EVERY multitouch device. Machines routinely
/// have more than one (built-in trackpad + Magic Trackpad); the user only
/// feels the one under their hand, and we can't know which that is — so a
/// pulse actuates all of them. Opening just the first device silently sent
/// every tick to a built-in pad nobody was touching.
private final class PrivateActuator {
    // Known-good actuation IDs (HapticKey): 3 = weak, 4 = medium, 6 = strong.
    static let weakID: Int32 = 3
    static let mediumID: Int32 = 4
    static let strongID: Int32 = 6

    private let actuators: [(product: String, ref: CFTypeRef)]
    private let actuateFn: MTActuatorActuateFunc

    var products: [String] { actuators.map { $0.product } }

    init?() {
        guard
            let handle = dlopen(
                "/System/Library/PrivateFrameworks/MultitouchSupport.framework/MultitouchSupport",
                RTLD_NOW
            ),
            let createSym = dlsym(handle, "MTActuatorCreateFromDeviceID"),
            let openSym = dlsym(handle, "MTActuatorOpen"),
            let actuateSym = dlsym(handle, "MTActuatorActuate")
        else { return nil }

        let create = unsafeBitCast(createSym, to: MTActuatorCreateFromDeviceIDFunc.self)
        let open = unsafeBitCast(openSym, to: MTActuatorOpenFunc.self)
        let actuate = unsafeBitCast(actuateSym, to: MTActuatorActuateFunc.self)

        // Multitouch device IDs live in the IORegistry (HapticKey's approach —
        // avoids MTDeviceCreateList, which spins up touch callbacks we don't want).
        var devices: [(product: String, id: UInt64)] = []
        var iterator: io_iterator_t = 0
        if IOServiceGetMatchingServices(kIOMainPortDefault, IOServiceMatching("AppleMultitouchDevice"), &iterator) == KERN_SUCCESS {
            while true {
                let service = IOIteratorNext(iterator)
                if service == 0 { break }
                if let prop = IORegistryEntryCreateCFProperty(service, "Multitouch ID" as CFString, kCFAllocatorDefault, 0)?
                    .takeRetainedValue() as? NSNumber
                {
                    let product =
                        (IORegistryEntryCreateCFProperty(service, "Product" as CFString, kCFAllocatorDefault, 0)?
                            .takeRetainedValue() as? String) ?? "unknown"
                    devices.append((product, prop.uint64Value))
                }
                IOObjectRelease(service)
            }
            IOObjectRelease(iterator)
        }

        var opened: [(product: String, ref: CFTypeRef)] = []
        for device in devices {
            guard let candidate = create(device.id)?.takeRetainedValue() else { continue }
            if open(candidate) == 0 {
                opened.append((device.product, candidate))
            }
        }
        if opened.isEmpty { return nil }
        self.actuators = opened
        self.actuateFn = actuate
    }

    @discardableResult
    func tick(_ actuationID: Int32) -> Bool {
        var ok = false
        for actuator in actuators where actuateFn(actuator.ref, actuationID, 0, 0, 0) == 0 {
            ok = true
        }
        return ok
    }
}

let performer = NSHapticFeedbackManager.defaultPerformer
private let privateActuator = PrivateActuator()
let debug = ProcessInfo.processInfo.environment["ALMA_HAPTIC_DEBUG"] == "1"

func log(_ message: String) {
    if debug {
        FileHandle.standardOutput.write((message + "\n").data(using: .utf8)!)
    }
}

func performPulse(_ pulse: String) {
    // Tuning probe: "raw:N" actuates private actuation ID N directly.
    if pulse.hasPrefix("raw:"), let id = Int32(pulse.dropFirst(4)) {
        let ok = privateActuator?.tick(id) ?? false
        log("raw \(id) -> \(ok ? "ok" : "FAILED")")
        return
    }
    switch pulse {
    case "weak", "medium", "strong":
        let id: Int32 = pulse == "weak" ? PrivateActuator.weakID : pulse == "medium" ? PrivateActuator.mediumID : PrivateActuator.strongID
        if let actuator = privateActuator, actuator.tick(id) {
            log("actuated \(pulse) (id \(id))")
            return
        }
        // Private path unavailable — degrade to the closest sanctioned pattern.
        performer.perform(pulse == "weak" ? .alignment : .levelChange, performanceTime: .now)
        log("fallback \(pulse) -> \(pulse == "weak" ? "alignment" : "levelChange")")
    case "alignment":
        performer.perform(.alignment, performanceTime: .now)
        log("performed alignment")
    case "level":
        performer.perform(.levelChange, performanceTime: .now)
        log("performed levelChange")
    default:
        performer.perform(.generic, performanceTime: .now)
        log("performed generic")
    }
}

/// "weak,30,strong" → weak now, strong at +30ms. Numeric tokens accumulate
/// delay; pulse tokens fire at the current offset. Delays are clamped so a
/// malformed sequence can never queue far-future surprise buzzes.
func performSequence(_ sequence: String) {
    var offsetMs = 0
    for token in sequence.split(separator: ",") {
        let step = token.trimmingCharacters(in: .whitespaces)
        if let delay = Int(step) {
            offsetMs += min(max(delay, 0), 500)
            continue
        }
        if offsetMs == 0 {
            performPulse(step)
        } else {
            DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(offsetMs)) {
                performPulse(step)
            }
        }
    }
}

DispatchQueue.global().async {
    while let line = readLine(strippingNewline: true) {
        DispatchQueue.main.async {
            performSequence(line)
        }
    }
    DispatchQueue.main.async { exit(0) }
}

FileHandle.standardOutput.write("ready private=\(privateActuator != nil) devices=\(privateActuator?.products.joined(separator: "|") ?? "-")\n".data(using: .utf8)!)
RunLoop.main.run()
