// Unified logging. Nothing here is user-facing: it is what a device log
// (Console.app, `log stream`) shows when the phone misbehaves in the wild.

import os

enum Log {
    static let relay = Logger(subsystem: "me.yetone.alma", category: "relay")
    static let socket = Logger(subsystem: "me.yetone.alma", category: "socket")
    static let chat = Logger(subsystem: "me.yetone.alma", category: "chat")
    static let app = Logger(subsystem: "me.yetone.alma", category: "app")
}
