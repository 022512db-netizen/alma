import AppKit
import SwiftUI

/// EchoApp — the bgclick-rev skill's test target.
///
/// 500×500 red window with a tap counter. In addition to the skill's minimal
/// template, we also log lifecycle notifications to stderr so the test
/// harness can verify the pass criteria from outside:
///   pass #3: target's NSApp.isActive stays false
///   pass #4: target fires NSWindowDidBecomeKey only, NOT
///            NSApplicationDidBecomeActive
///
/// Every log line is prefixed `[ECHO]` and goes to stderr (FileHandle.standardError)
/// so harnesses can `| grep ECHO`.

@main
struct EchoAppMain {
    static func main() {
        EchoApp.main()
    }
}

struct EchoApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate

    var body: some Scene {
        WindowGroup {
            ContentView()
                .frame(width: 500, height: 500, alignment: .center)
                .ignoresSafeArea()
        }
        .windowStyle(.hiddenTitleBar)
        .windowResizability(.contentSize)
    }
}

struct ContentView: View {
    @State private var count = 0

    var body: some View {
        ZStack {
            Color.red
            Text("\(count)")
                .foregroundStyle(.white)
                .font(.largeTitle)
                .contentTransition(.numericText())
        }
        .onTapGesture {
            count += 1
            let ts = ProcessInfo.processInfo.systemUptime
            FileHandle.standardError.write(Data("[ECHO] tap count=\(count) t=\(ts)\n".utf8))
        }
        .animation(.spring, value: count)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        let pid = ProcessInfo.processInfo.processIdentifier
        let win = NSApp.windows.first
        let wid = win?.windowNumber ?? 0
        FileHandle.standardError.write(Data("[ECHO] launched pid=\(pid) windowNumber=\(wid)\n".utf8))
        NotificationCenter.default.addObserver(
            forName: NSWindow.didBecomeKeyNotification, object: nil, queue: nil
        ) { _ in
            FileHandle.standardError.write(Data("[ECHO] NSWindowDidBecomeKey isActive=\(NSApp.isActive)\n".utf8))
        }
        NotificationCenter.default.addObserver(
            forName: NSWindow.didResignKeyNotification, object: nil, queue: nil
        ) { _ in
            FileHandle.standardError.write(Data("[ECHO] NSWindowDidResignKey\n".utf8))
        }
        NotificationCenter.default.addObserver(
            forName: NSApplication.didBecomeActiveNotification, object: nil, queue: nil
        ) { _ in
            FileHandle.standardError.write(Data("[ECHO] NSApplicationDidBecomeActive FAIL-CRITERIA-4\n".utf8))
        }
        NotificationCenter.default.addObserver(
            forName: NSApplication.didResignActiveNotification, object: nil, queue: nil
        ) { _ in
            FileHandle.standardError.write(Data("[ECHO] NSApplicationDidResignActive\n".utf8))
        }
    }
}
