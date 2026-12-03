import XCTest
@testable import Alma

/// One computer paired over the relay and over the LAN showed twice in Your
/// Devices under one name, both online (Discord: Been). /api/health's
/// `deviceId` (or a shared connect code) tells it is one computer; the phone
/// keeps one row for it.
final class PairingFoldTests: XCTestCase {
    private let relay = URL(string: "https://relay.alma.now")!
    private let lan = URL(string: "http://192.168.1.9:23001")!

    private func relayPairing(_ id: String, code: String, at: TimeInterval, deviceId: String? = nil, target: URL? = nil) -> Pairing {
        Pairing(id: id, link: PairingLink(target: target ?? relay, e2e: true, code: code), pairedAt: Date(timeIntervalSince1970: at), name: "公司电脑", deviceId: deviceId)
    }

    private func lanPairing(_ id: String, at: TimeInterval, deviceId: String?) -> Pairing {
        Pairing(id: id, link: PairingLink(target: lan, e2e: false, code: ""), pairedAt: Date(timeIntervalSince1970: at), name: "公司电脑", deviceId: deviceId)
    }

    func testTheRelayAndTheLANOfOneComputerFoldIntoTheOneOnScreen() {
        let r = relayPairing("R", code: "code", at: 1, deviceId: "dev-1")
        let l = lanPairing("L", at: 2, deviceId: "dev-1")
        XCTAssertEqual(PairingStore.duplicates(in: [r, l], active: "R"), ["L"])
        // Neither on screen: the newest stays.
        XCTAssertEqual(PairingStore.duplicates(in: [r, l], active: nil), ["R"])
    }

    func testTwoComputersWithOneNameStayTwo() {
        XCTAssertEqual(PairingStore.duplicates(in: [relayPairing("A", code: "a", at: 1, deviceId: "dev-a"), lanPairing("B", at: 2, deviceId: "dev-b")], active: "A"), [])
        // Not known yet: nothing is folded on the name alone.
        XCTAssertEqual(PairingStore.duplicates(in: [relayPairing("A", code: "a", at: 1), lanPairing("B", at: 2, deviceId: nil)], active: "A"), [])
    }

    func testOneConnectCodeThroughTwoRelayAddressesIsOneComputer() {
        let a = relayPairing("A", code: "code", at: 1, target: URL(string: "https://relay.example.com")!)
        let b = relayPairing("B", code: "code", at: 2)
        XCTAssertEqual(PairingStore.duplicates(in: [a, b], active: "B"), ["A"])
    }

    func testHealthAnswersAreRead() {
        XCTAssertEqual(MacIdentity(healthBody: Data(#"{"status":"ok","name":" 公司电脑 ","deviceId":"dev-1"}"#.utf8)), MacIdentity(name: "公司电脑", deviceId: "dev-1"))
        // An older server: no id.
        XCTAssertEqual(MacIdentity(healthBody: Data(#"{"status":"ok","name":"Mac"}"#.utf8)), MacIdentity(name: "Mac", deviceId: nil))
    }
}
