import XCTest
@testable import Alma

/// The computer's Alma update from the phone: read from /api/update/status,
/// restarted with POST /api/update/install, and an older computer's answer
/// (it asked at the desk instead) said as such.
@MainActor
final class DesktopUpdateTests: XCTestCase {
    private final class FakeBackend: Backend, @unchecked Sendable {
        var status: JSONValue
        var install: JSONValue = .object(["status": "installing"])
        var requests: [String] = []
        init(_ status: JSONValue) { self.status = status }
        var displayName: String { "fake" }
        var isEncrypted: Bool { true }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            requests.append("\(method) \(path)")
            let out: JSONValue = path == "/api/update/install" ? install : status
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
