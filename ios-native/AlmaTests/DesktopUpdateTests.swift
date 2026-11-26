import XCTest
@testable import Alma

/// The computer's Alma update from the phone: read from /api/update/status,
/// restarted with POST /api/update/install, and an older computer's answer
/// (it asked at the desk instead) said as such.
@MainActor
final class DesktopUpdateTests: XCTestCase {
    /// Answered from any thread: the model's own tasks (the restart's poll,
    /// a reconnect's several fetches) ask it at once, so its state is locked.
    private final class FakeBackend: Backend, @unchecked Sendable {
        private let lock = NSLock()
        private var _status: JSONValue
        private var _install: JSONValue = .object(["status": "installing"])
        private var _requests: [String] = []
        var status: JSONValue {
            get { lock.withLock { _status } }
            set { lock.withLock { _status = newValue } }
        }
        var install: JSONValue {
            get { lock.withLock { _install } }
            set { lock.withLock { _install = newValue } }
        }
        var requests: [String] { lock.withLock { _requests } }
        init(_ status: JSONValue) { _status = status }
        var displayName: String { "fake" }
        var isEncrypted: Bool { true }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            let out: JSONValue = lock.withLock {
                _requests.append("\(method) \(path)")
                return path == "/api/update/install" ? _install : _status
            }
            return HTTPResponse(status: 200, headers: [:], body: out.encoded())
        }
        func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
            throw RelayError.notConnected
        }
        func socket(path: String) async throws -> any BackendSocket { throw RelayError.notConnected }
        func shutdown() async {}
    }

    private func info(_ st: String, version: String? = "0.4.2") -> JSONValue {
        var s: [String: JSONValue] = ["status": .string(st)]
        if let version { s["version"] = .string(version) }
        return .object(["name": "Alma", "version": "0.4.1", "autoUpdateSupported": true, "autoUpdateStatus": .object(s)])
    }

    func testReadsTheComputersUpdate() async {
        let backend = FakeBackend(info("update-downloaded"))
        let app = AppModel()
        app.useBackendForTesting(backend)
        await app.refreshDesktopUpdate()
        XCTAssertEqual(app.desktopUpdate?.current, "0.4.1")
        XCTAssertEqual(app.desktopUpdate?.version, "0.4.2")
        XCTAssertEqual(app.desktopUpdate?.ready, true)
        XCTAssertEqual(app.desktopUpdate?.needsAttention, true)

        backend.status = info("idle", version: nil)
        await app.refreshDesktopUpdate()
        XCTAssertEqual(app.desktopUpdate?.needsAttention, false)
    }

    func testRestartMarksTheComputerRestartingUntilItIsBackOnTheNewVersion() async {
        let backend = FakeBackend(info("update-downloaded"))
        let app = AppModel()
        app.useBackendForTesting(backend)
        await app.refreshDesktopUpdate()
        let r = await app.installDesktopUpdate()
        XCTAssertEqual(r, .restarting)
        XCTAssertNotNil(app.desktopRestarting)
        XCTAssertTrue(backend.requests.contains("POST /api/update/install"))

        // Still the old version (the restart hasn't happened yet): still restarting.
        await app.refreshDesktopUpdate()
        XCTAssertNotNil(app.desktopRestarting)
        // Back on the new one: done.
        backend.status = .object(["version": "0.4.2", "autoUpdateStatus": .object(["status": "idle"])])
        await app.refreshDesktopUpdate()
        XCTAssertNil(app.desktopRestarting)
    }

    /// Waits for `done` while the model's own tasks run.
    private func eventually(_ seconds: Double = 8, _ done: () -> Bool) async -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end {
            if done() { return true }
            try? await Task.sleep(for: .milliseconds(100))
        }
        return done()
    }

    func testTheRestartEndsOnItsOwnOnceTheComputerIsBack() async {
        // The phone's link outlived the computer's restart (the relay kept
        // it): no connect, resume or Settings visit asks again, yet the row
        // must not stay on "Restarting to Update…" beside the old version.
        let backend = FakeBackend(info("update-downloaded"))
        let app = AppModel()
        app.useBackendForTesting(backend)
        await app.refreshDesktopUpdate()
        let r = await app.installDesktopUpdate()
        XCTAssertEqual(r, .restarting)
        backend.status = .object(["version": "0.4.2", "autoUpdateStatus": .object(["status": "update-not-available"])])
        let back = await eventually { app.desktopRestarting == nil }
        XCTAssertTrue(back, "still restarting after the computer came back")
        XCTAssertEqual(app.desktopUpdate?.current, "0.4.2")
        XCTAssertEqual(app.desktopUpdate?.ready, false)
    }

    func testBackOnTheSameVersionEndsTheRestart() async {
        // The update didn't take: a new process on the old version has no
        // downloaded update, and says so.
        let backend = FakeBackend(info("update-downloaded"))
        let app = AppModel()
        app.useBackendForTesting(backend)
        await app.refreshDesktopUpdate()
        _ = await app.installDesktopUpdate()
        backend.status = info("idle", version: nil)
        await app.refreshDesktopUpdate()
        XCTAssertNil(app.desktopRestarting)
        XCTAssertEqual(app.desktopUpdate?.current, "0.4.1")
    }

    func testAReconnectAsksTheComputerAgain() async {
        // The computer restarted (into an update, from its own menu) while
        // the link was down: the version shown is the one it runs now.
        let backend = FakeBackend(info("update-downloaded"))
        let app = AppModel()
        app.useBackendForTesting(backend)
        app.seedThreadsForTesting([])
        await app.refreshDesktopUpdate()
        backend.status = .object(["version": "0.4.2", "autoUpdateStatus": .object(["status": "idle"])])
        app.handleForTesting(.local("sync_connected"))
        let fresh = await eventually { app.desktopUpdate?.current == "0.4.2" }
        XCTAssertTrue(fresh, "the reconnect kept the old version")
        XCTAssertEqual(app.desktopUpdate?.needsAttention, false)
    }

    func testAnOlderComputerAsksAtTheDesk() async {
        let backend = FakeBackend(info("update-downloaded"))
        backend.install = .object(["status": "declined"])
        let app = AppModel()
        app.useBackendForTesting(backend)
        await app.refreshDesktopUpdate()
        let r = await app.installDesktopUpdate()
        XCTAssertEqual(r, .askedOnComputer)
        XCTAssertNil(app.desktopRestarting)
    }
}
