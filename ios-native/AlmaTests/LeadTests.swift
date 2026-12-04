import XCTest
@testable import Alma

/// Lead links (docs/lead.md): the answers decode as the contract writes
/// them, the strip counts what it should, and the banners and cards say
/// what the desktop's do.
@MainActor
final class LeadTests: XCTestCase {
    private static let linksJSON = """
    {"etag":"7","ref":"alma:c1",
     "lead":{"ref":"alma:c1","title":"Ship 0.4","goal":"Green CI","active":true,"createdAt":1764720000000,"open":{"threadId":"c1"}},
     "children":[
      {"ref":"herdr:a1b2c3d4e5f60718/w2:p7","n":2,"agent":"codex","kind":"herdr","computer":{"id":"a1b2c3d4e5f60718","label":"Studio"},
       "title":"Port tests","origin":"spawn","state":"working","lastReply":null,"updatedAt":1764720000000,"archived":false,
       "open":{"pane":"w2:p7","computer":{"id":"a1b2c3d4e5f60718","label":"Studio"}}},
      {"ref":"alma:t9","n":1,"agent":"alma","kind":"alma","computer":null,"title":"Notes","origin":"handoff","state":"needs_you",
       "lastReply":"  Which version?  ","updatedAt":1764720000000,"archived":false,"open":{"threadId":"t9"}},
      {"ref":"herdr:p3","n":3,"agent":"claude","kind":"herdr","computer":null,"title":"Old","origin":"attach","state":"done",
       "lastReply":"","updatedAt":1764720000000,"archived":true,"open":{"pane":"p3"}},
      {"ref":"herdr:p4","n":4,"agent":"pi","kind":"herdr","computer":null,"title":"Profile","origin":"spawn","state":"starting",
       "lastReply":null,"updatedAt":1764720000000,"archived":false,"open":{"pane":"p4"}},
      {"ref":"herdr:p5","n":5,"agent":"claude","kind":"herdr","computer":null,"title":"Done one","origin":"spawn","state":"done",
       "lastReply":null,"updatedAt":1764720000000,"archived":false,"open":{}}
     ],
     "ledBy":null,
     "handoffFrom":{"ref":"herdr:p1","agent":"claude","kind":"herdr","computer":null,"title":"Fix CI","at":1764710000000,"open":{"pane":"p1"}},
     "handoffTo":[
      {"ref":"alma:x","agent":"alma","kind":"alma","computer":null,"title":"First","at":1764700000000,"open":{"threadId":"x"}},
      {"ref":"herdr:a1b2c3d4e5f60718/p2","agent":"claude","kind":"herdr","computer":{"id":"a1b2c3d4e5f60718","label":"Mac mini"},
       "title":"Second","at":1764730000000,"open":{"pane":"p2","computer":{"id":"a1b2c3d4e5f60718","label":"Mac mini"}}}
     ]}
    """

    /// The words in the language the tests run in: English, or Chinese
    /// (a simulator set to it).
    private func w(_ en: String, _ zh: String) -> String {
        Bundle.main.preferredLocalizations.first?.hasPrefix("zh") == true ? zh : en
    }

    private func links() throws -> LeadLinks {
        try XCTUnwrap(LeadLinks(try XCTUnwrap(JSONValue.parse(Data(Self.linksJSON.utf8)))))
    }

    func testDecodesLinks() throws {
        let l = try links()
        XCTAssertEqual(l.etag, "7")
        XCTAssertEqual(l.lead?.goal, "Green CI")
        XCTAssertEqual(l.lead?.active, true)
        XCTAssertEqual(l.lead?.createdAt, Date(timeIntervalSince1970: 1_764_720_000))
        // In their numbers' order, whatever the server's.
        XCTAssertEqual(l.children.map(\.n), [1, 2, 3, 4, 5])
        let codex = l.children[1]
        XCTAssertEqual(codex.computer, LeadComputer(id: "a1b2c3d4e5f60718", label: "Studio"))
        XCTAssertEqual(codex.open.pane, "w2:p7")
        XCTAssertEqual(codex.open.computer?.label, "Studio")
        XCTAssertNil(codex.lastReply)
        let alma = l.children[0]
        XCTAssertTrue(alma.isAlma)
        XCTAssertEqual(alma.state, .needsYou)
        XCTAssertEqual(alma.lastReply, "Which version?")
        XCTAssertNil(l.children[2].lastReply, "an empty reply is none")
        // An empty `open` is read off the ref.
        XCTAssertEqual(l.children[4].open.pane, "p5")
        XCTAssertNil(l.ledBy)
        XCTAssertEqual(l.handoffFrom?.title, "Fix CI")
        XCTAssertEqual(l.latestHandoff?.title, "Second")
    }

    func testUnchangedIsNoLinks() {
        XCTAssertNil(LeadLinks(["unchanged": true]))
    }

    func testCounts() throws {
        let l = try links()
        XCTAssertEqual(l.shown.count, 4)
        XCTAssertEqual(l.archived.map(\.ref), ["herdr:p3"])
        XCTAssertEqual(l.needsYou, 1)
        XCTAssertEqual(l.working, 2, "starting counts as at work")
        XCTAssertEqual(l.done, 1)
        XCTAssertEqual(Lead.summary(l), w("4 threads · 1 needs you", "4 个线程 · 1 个等你回复"))
        XCTAssertEqual(Lead.threads(1), w("1 thread", "1 个线程"))
    }

    func testStateMapping() {
        XCTAssertEqual(LeadState("needs_you"), .needsYou)
        XCTAssertEqual(LeadState("missing"), .missing)
        XCTAssertEqual(LeadState("something new"), .idle)
        XCTAssertEqual(LeadState(nil), .idle)
        XCTAssertTrue(LeadState.starting.isActive)
        XCTAssertFalse(LeadState.needsYou.isActive)
        XCTAssertEqual(Lead.stateLabel(.needsYou), w("Needs you", "等你回复"))
        XCTAssertEqual(Lead.stateLabel(.missing), w("Gone", "已不在"))
    }

    func testRefs() {
        XCTAssertEqual(LeadRef("alma:abc"), .alma("abc"))
        XCTAssertEqual(LeadRef("herdr:w2:p7"), .herdr("w2:p7", computer: nil))
        XCTAssertEqual(LeadRef("herdr:a1b2c3d4e5f60718/w2:p7"), .herdr("w2:p7", computer: "a1b2c3d4e5f60718"))
        XCTAssertEqual(LeadRef("herdr:hc:x/y"), .herdr("hc:x/y", computer: nil), "only 16 hex is a computer")
        XCTAssertNil(LeadRef("alma:"))
        XCTAssertNil(LeadRef("w2:p7"))
        XCTAssertEqual(LeadRef.herdr("p1", computer: "a1b2c3d4e5f60718").string, "herdr:a1b2c3d4e5f60718/p1")
        XCTAssertEqual(LeadContext.alma("c1")?.ref, "alma:c1")
        XCTAssertNil(LeadContext.alma("draft-1"), "a draft has no row to lead yet")
        XCTAssertEqual(LeadContext.herdr(pane: "@peer/w1:p2", scope: "peer")?.ref, "herdr:w1:p2")
    }

    func testBanners() throws {
        let l = try links()
        XCTAssertEqual(Lead.continuedFrom(try XCTUnwrap(l.handoffFrom)), w("Continued from Fix CI", "接续自 Fix CI"))
        XCTAssertEqual(Lead.continuedIn(try XCTUnwrap(l.latestHandoff)),
                       w("Continued in Second · Claude Code on Mac mini", "已在 Second 继续 · Mac mini 上的 Claude Code"))
        XCTAssertEqual(Lead.continuedIn(l.handoffTo[0]), w("Continued in First · Alma", "已在 First 继续 · Alma"))
        XCTAssertEqual(Lead.ledBy(try XCTUnwrap(l.lead)), w("Led by Ship 0.4", "由 Ship 0.4 主导"))
        let untitled = try XCTUnwrap(LeadInfo(["ref": "alma:z", "title": " "]))
        XCTAssertEqual(Lead.ledBy(untitled), w("Led by Untitled", "由 未命名 主导"))
    }

    func testCardMeta() throws {
        let l = try links()
        let at = l.children[1].updatedAt
        XCTAssertEqual(Lead.meta(l.children[1], now: at.addingTimeInterval(180)), w("Codex · Studio · Working · 3m", "Codex · Studio · 干活中 · 3 分钟"))
        XCTAssertEqual(Lead.meta(l.children[0], now: at.addingTimeInterval(20)), w("Alma · Needs you · now", "Alma · 等你回复 · 刚刚"))
        XCTAssertEqual(Lead.ago(at, now: at.addingTimeInterval(7200)), w("2h", "2 小时"))
        XCTAssertEqual(Lead.ago(at, now: at.addingTimeInterval(3 * 86_400)), w("3d", "3 天"))
        XCTAssertEqual(Lead.ago(.distantPast, now: at), "", "no time, no word")
    }

    func testPlaces() {
        let peers: [(id: String, pushKey: String?)] = [("studio", "a1b2c3d4e5f60718"), ("lan", nil)]
        // The server's own computer is the chat's.
        XCTAssertEqual(Lead.place(of: nil, context: nil, current: "ffff000011112222", peers: peers), .scope(nil))
        XCTAssertEqual(Lead.place(of: nil, context: "studio", current: "ffff000011112222", peers: peers), .scope("studio"))
        XCTAssertEqual(Lead.place(of: "a1b2c3d4e5f60718", context: nil, current: "ffff000011112222", peers: peers), .scope("studio"))
        XCTAssertEqual(Lead.place(of: "ffff000011112222", context: "studio", current: "ffff000011112222", peers: peers), .scope(nil))
        XCTAssertEqual(Lead.place(of: "0123456789abcdef", context: nil, current: nil, peers: peers), .unpaired)
    }

    func testTargets() throws {
        let t = LeadTargets(try XCTUnwrap(JSONValue.parse(Data("""
        {"agents":[{"id":"alma","label":"Alma","installed":true},{"id":"pi","label":"pi","installed":false}],
         "computers":[{"id":"a1b2c3d4e5f60718","label":"Studio","state":"offline"}],
         "cwd":"/Users/me/alma","projectId":null,"defaultAgent":"alma"}
        """.utf8))))
        XCTAssertEqual(t.installedAgents.map(\.id), ["alma"])
        XCTAssertEqual(t.computers.first?.isOffline, true)
        XCTAssertEqual(t.cwd, "/Users/me/alma")
        XCTAssertNil(t.projectId)
        XCTAssertEqual(LeadHandoffTarget(agent: "claude", computer: "a1", cwd: "").json, ["agent": "claude", "computer": "a1"])
    }

    func testClientRequests() async throws {
        let backend = StubLeadBackend()
        let api = LeadAPI(backend: backend)
        backend.answer = (200, ["unchanged": true])
        let none = try await api.links(ref: "herdr:w1:p2", etag: "e 1")
        XCTAssertNil(none)
        XCTAssertEqual(backend.calls.last?.path, "/api/lead/links?ref=herdr%3Aw1%3Ap2&etag=e%201")

        backend.answer = (201, ["ref": "alma:n", "n": 6, "agent": "alma", "kind": "alma", "title": "x", "state": "starting", "archived": false])
        let c = try await api.spawn(lead: "alma:c1", title: "x", brief: "do x")
        XCTAssertEqual(c.n, 6)
        XCTAssertEqual(backend.calls.last?.body?["brief"], "do x")
        XCTAssertNil(backend.calls.last?.body?["agent"])

        backend.answer = (409, ["error": "The chat is mid-turn"])
        do {
            try await api.send(child: "herdr:p1", text: "hi")
            XCTFail("a 409 throws")
        } catch let e as APIError {
            XCTAssertEqual(e.status, 409)
            XCTAssertEqual(e.message, "The chat is mid-turn")
        }

        backend.answer = (200, ["target": ["ref": "herdr:p9", "agent": "claude", "kind": "herdr", "computer": .null, "title": "t", "at": 1, "open": ["pane": "p9"]], "child": .null])
        let out = try await api.handoff(from: "alma:c1", to: LeadHandoffTarget(agent: "claude", cwd: "/x"), note: "")
        XCTAssertEqual(out.target.open.pane, "p9")
        XCTAssertNil(out.child)
        XCTAssertEqual(backend.calls.last?.body?["to"]?["cwd"], "/x")
        XCTAssertNil(backend.calls.last?.body?["note"], "an empty note isn't sent")
    }

    /// Lead mode switched on in a chat with no thread yet still leaves the
    /// strip on screen: from the menu, nothing else showed it took.
    func testLeadModeShowsStripWithoutThreads() async throws {
        let backend = StubLeadBackend()
        backend.answer = (200, ["etag": "1", "ref": "herdr:w1:p2",
                                "lead": ["ref": "herdr:w1:p2", "title": "", "goal": "", "active": true, "createdAt": 1, "open": ["pane": "w1:p2"]],
                                "children": [], "ledBy": .null, "handoffFrom": .null, "handoffTo": []])
        let model = LeadModel()
        XCTAssertFalse(model.showsStrip)
        let poll = Task { await model.run(backend, ref: "herdr:w1:p2") }
        defer { poll.cancel() }
        for _ in 0..<50 where model.links == nil { try await Task.sleep(for: .milliseconds(20)) }
        XCTAssertTrue(model.leadModeOn)
        XCTAssertTrue(model.showsStrip)
    }

    /// An Alma from before Lead answers 404 "Route not found": the switch
    /// says the computer's Alma needs updating instead of failing silently.
    func testSwitchOnOldServerSaysUpdate() async {
        let backend = StubLeadBackend()
        backend.answer = (404, ["error": "Route not found", "path": "/api/lead/start"])
        let model = LeadModel()
        let ok = await model.setLeadMode(true, ref: "herdr:w1:p2", backend: backend)
        XCTAssertFalse(ok)
        XCTAssertEqual(backend.calls.last?.path, "/api/lead/start")
        XCTAssertEqual(model.error, Lead.unsupported)
    }
}

private final class StubLeadBackend: Backend, @unchecked Sendable {
    var answer: (Int, JSONValue) = (200, [:])
    var calls: [(method: String, path: String, body: JSONValue?)] = []
    var displayName: String { "Stub" }
    var isEncrypted: Bool { false }

    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
        calls.append((method, path, body.flatMap { JSONValue.parse($0) }))
        return HTTPResponse(status: answer.0, headers: [:], body: answer.1.encoded())
    }

    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        throw URLError(.unsupportedURL)
    }

    func socket(path: String) async throws -> any BackendSocket { throw URLError(.unsupportedURL) }
    func shutdown() async {}
}
