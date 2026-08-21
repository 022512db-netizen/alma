import AppKit

// Alma haptic helper: performs trackpad haptic ticks on demand.
//
// Protocol: one pattern name per stdin line — "generic" | "alignment" | "level".
// Anything else falls back to "generic". Exits when stdin closes.
//
// Haptics only actuate on Force Touch trackpads and only while the user is
// touching the pad — the system makes that call; we just ask. There is no
// TCC permission involved, so this stays a plain background executable
// (no NSApplication, no dock presence).
let performer = NSHapticFeedbackManager.defaultPerformer

DispatchQueue.global().async {
    while let line = readLine(strippingNewline: true) {
        let pattern: NSHapticFeedbackManager.FeedbackPattern
        switch line {
        case "alignment": pattern = .alignment
        case "level": pattern = .levelChange
        default: pattern = .generic
        }
        DispatchQueue.main.async {
            performer.perform(pattern, performanceTime: .now)
        }
    }
    DispatchQueue.main.async { exit(0) }
}

FileHandle.standardOutput.write("ready\n".data(using: .utf8)!)
RunLoop.main.run()
