import Network
import XCTest
@testable import Alma

final class LanDirectTests: XCTestCase {
    private func snap(_ interfaces: [(NWInterface.InterfaceType, String)], lan: Bool, tunnel: Bool, satisfied: Bool = true) -> NetworkSnapshot {
        NetworkSnapshot(satisfied: satisfied, interfaces: interfaces, usesLan: lan, usesTunnel: tunnel, gateways: ["192.168.1.1"])
    }

    func testCellularAloneNeverTriesDirect() {
        let s = snap([(.cellular, "pdp_ip0")], lan: false, tunnel: false)
        XCTAssertFalse(s.local)
        XCTAssertFalse(s.tunnelOnly)
    }

    func testVPNOnCellularTriesDirectOverCellular() {
        // Surge / WireGuard on cellular, routing to the Mac's network.
        let s = snap([(.other, "utun4"), (.cellular, "pdp_ip0")], lan: false, tunnel: true)
        XCTAssertTrue(s.local)
        XCTAssertTrue(s.tunnelOnly)
        XCTAssertEqual(s.key, "tunnel,utun4")
    }

    func testVPNOverWiFiIsTheWiFi() {
        let wifi = snap([(.wifi, "en0")], lan: true, tunnel: false)
        let vpn = snap([(.other, "utun4"), (.wifi, "en0")], lan: false, tunnel: true)
        XCTAssertTrue(wifi.local)
        XCTAssertTrue(vpn.local)
        XCTAssertFalse(vpn.tunnelOnly, "under the VPN the phone is still on the Wi-Fi")
        XCTAssertEqual(vpn.key, wifi.key, "switching the VPN on at home is not a new network")
    }

    func testOffline() {
        let s = snap([(.other, "utun4")], lan: false, tunnel: true, satisfied: false)
        XCTAssertFalse(s.local)
        XCTAssertFalse(s.tunnelOnly)
        XCTAssertEqual(s.key, "offline")
    }
}
