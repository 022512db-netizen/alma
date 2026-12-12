import XCTest
@testable import Alma

/// X (@Orz_C): three Magpie routing groups with no name of their own were
/// listed as " · routing group" and the picker showed three identical rows.
/// A blank or source-only name shows the model id in its place.
final class ModelNameTests: XCTestCase {
    private func name(_ id: String, _ name: String?) throws -> String {
        var o: [String: Any] = ["providerId": "magpie", "id": id]
        if let name { o["name"] = name }
        let data = try JSONSerialization.data(withJSONObject: o)
        let json = try XCTUnwrap(JSONValue.parse(String(decoding: data, as: UTF8.self)))
        return try XCTUnwrap(ModelInfo(json)).name
    }

    func testNamelessGroupsShowTheirIds() throws {
        let names = try [
            name("group/fast", " · routing group"),
            name("group/cheap", "· routing group"),
            name("auto/deepseek-flash", " · routing group"),
        ]
        XCTAssertEqual(names, ["fast · routing group", "cheap · routing group", "deepseek-flash · routing group"])
        XCTAssertEqual(Set(names).count, 3)
    }

    func testNamedModelsStayAsListed() throws {
        XCTAssertEqual(try name("opencode-go/deepseek-v4-pro", "DeepSeek V4 Pro · OpenCode Go"), "DeepSeek V4 Pro · OpenCode Go")
        XCTAssertEqual(try name("group/fast", "Fast · routing group"), "Fast · routing group")
    }

    func testBlankNameIsTheId() throws {
        XCTAssertEqual(try name("m", ""), "m")
        XCTAssertEqual(try name("m", "   "), "m")
        XCTAssertEqual(try name("m", nil), "m")
        XCTAssertEqual(try name("group/fast", " · "), "group/fast")
        XCTAssertEqual(try name("opencode-go/x", " · OpenCode Go"), "opencode-go/x · OpenCode Go")
    }
}
