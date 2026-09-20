// Debug-only switches read from the environment so headless screenshot
// runs can reach states that normally need a tap. All false in Release.

import Foundation

enum DevFlags {
    #if DEBUG
    nonisolated(unsafe) static let expandAll = ProcessInfo.processInfo.environment["ALMA_DEV_EXPAND"] == "1"
    nonisolated(unsafe) static let openFirstTool = ProcessInfo.processInfo.environment["ALMA_DEV_OPEN_TOOL"] == "1"
    #else
    static let expandAll = false
    static let openFirstTool = false
    #endif
}
