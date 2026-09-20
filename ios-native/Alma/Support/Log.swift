// Unified logging. Every line goes two places: the system log (Console.app,
// `log stream`) and an in-app ring buffer that Settings → Connection log
// shows, because a phone in the wild has no other way to tell us what its
// tunnel and thread socket were doing when a message failed to land.

import Foundation
import os

enum Log {
    static let relay = LogChannel("relay")
    static let socket = LogChannel("socket")
    static let chat = LogChannel("chat")
    static let app = LogChannel("app")
}

struct LogChannel: Sendable {
    let category: String
    private let logger: Logger

    init(_ category: String) {
        self.category = category
        logger = Logger(subsystem: "me.yetone.alma", category: category)
    }

    func info(_ message: String) {
        logger.info("\(message)")
        LogStore.shared.append(.init(level: .info, category: category, message: message))
    }

    func error(_ message: String) {
        logger.error("\(message)")
        LogStore.shared.append(.init(level: .error, category: category, message: message))
    }

    func debug(_ message: String) {
        logger.debug("\(message)")
    }
}

struct LogEntry: Identifiable, Sendable, Equatable {
    enum Level: Sendable { case info, error }
    let id = UUID()
    let at = Date()
    let level: Level
    let category: String
    let message: String
}

/// Bounded, lock-protected: writers are actors and background tasks, the
/// reader is the diagnostics screen.
final class LogStore: @unchecked Sendable {
    static let shared = LogStore()
    private let lock = NSLock()
    private var entries: [LogEntry] = []
    private let capacity = 600

    func append(_ e: LogEntry) {
        lock.lock()
        entries.append(e)
        if entries.count > capacity { entries.removeFirst(entries.count - capacity) }
        lock.unlock()
    }

    func snapshot() -> [LogEntry] {
        lock.lock(); defer { lock.unlock() }
        return entries
    }

    func clear() {
        lock.lock(); entries.removeAll(); lock.unlock()
    }

    static let stamp: DateFormatter = {
        let f = DateFormatter()
        f.dateFormat = "HH:mm:ss.SSS"
        return f
    }()

    func text() -> String {
        snapshot().map { "\(Self.stamp.string(from: $0.at)) [\($0.category)] \($0.level == .error ? "ERROR " : "")\($0.message)" }.joined(separator: "\n")
    }
}
