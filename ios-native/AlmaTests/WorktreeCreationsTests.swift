import XCTest
@testable import Alma

/// A new chat in a worktree: its page opens at once, then the chat takes
/// its place; a failure stays on the page with Try Again and "Open without
/// worktree", or, the page left, is told the way a failed start is.
@MainActor
final class WorktreeCreationsTests: XCTestCase {
    @MainActor private final class Log {
        var asked: [Bool] = []
        var opened: [String] = []
        var failedAway: [String] = []
        /// What each try answers, in turn: a pane, or an error's message.
        var answers: [Result<String, AgentError>] = []
        /// The steps the computer tells during each try.
        var steps: [WorktreeStep] = []
        var tell: ((WorktreeStep) -> Void)?
    }

    private func begin(_ s: WorktreeCreations, _ log: Log, base: String = "") -> String {
        let route = s.begin(title: "alma", base: base,
                            make: { wt, step in
                                log.asked.append(wt)
                                log.tell = step
                                log.steps.forEach(step)
                                try await Task.sleep(for: .milliseconds(20))
                                return try log.answers.removeFirst().get()
                            },
                            open: { log.opened.append($0) },
                            failedAway: { log.failedAway.append($0) })
        XCTAssertTrue(route.hasPrefix(AgentRoute.creatingPrefix))
        XCTAssertTrue(AgentRoute.isAgentPage(route))
        return String(route.dropFirst(AgentRoute.creatingPrefix.count))
    }

    private func settle(_ c: WorktreeCreation) async {
        for _ in 0..<500 where c.busy { try? await Task.sleep(for: .milliseconds(5)) }
    }

    func testTheChatTakesThePageOnceMade() async {
        let s = WorktreeCreations(), log = Log()
        log.answers = [.success("@mac/p9")]
        let id = begin(s, log, base: "develop")
        let c = try! XCTUnwrap(s.items[id])
        XCTAssertTrue(c.busy)
        XCTAssertEqual(c.base, "develop")
        await settle(c)
        XCTAssertEqual(log.asked, [true])
        XCTAssertEqual(log.opened, ["@mac/p9"])
        XCTAssertNil(s.items[id])
    }

    func testAFailureStaysOnThePageAndTryAgainMakesIt() async {
        let s = WorktreeCreations(), log = Log()
        log.answers = [.failure(AgentError(message: "fatal: a branch named 'x' already exists")), .success("p10")]
        let id = begin(s, log)
        let c = try! XCTUnwrap(s.items[id])
        await settle(c)
        XCTAssertEqual(c.error, "fatal: a branch named 'x' already exists")
        XCTAssertTrue(log.opened.isEmpty)
        XCTAssertNotNil(s.items[id])

        await s.run(c, worktree: true)?.value
        XCTAssertEqual(log.asked, [true, true])
        XCTAssertNil(c.error)
        XCTAssertEqual(log.opened, ["p10"])
        XCTAssertNil(s.items[id])
    }

    func testThePageLogsTheStepsOfThisTryOnly() async {
        let s = WorktreeCreations(), log = Log()
        log.answers = [.failure(AgentError(message: "fatal: no remote")), .success("p14")]
        log.steps = [WorktreeStep(step: "repo", detail: "alma"), WorktreeStep(step: "someday", detail: "x"),
                     WorktreeStep(step: "fetch", detail: "origin")]
        let id = begin(s, log)
        let c = try! XCTUnwrap(s.items[id])
        for _ in 0..<200 where log.tell == nil { try? await Task.sleep(for: .milliseconds(1)) }
        XCTAssertEqual(c.log.map(\.step), ["repo", "fetch"], "a step this app doesn't know is left out")
        XCTAssertTrue(c.log.last?.text?.contains("origin") == true, "the remote in the line, in either language")
        for i in 0..<20 { log.tell?(WorktreeStep(step: "dir", detail: "~/x\(i)")) }
        XCTAssertEqual(c.log.count, 12, "kept to a dozen")
        await settle(c)
        log.tell?(WorktreeStep(step: "open", detail: "late"))
        XCTAssertEqual(c.log.count, 12, "nothing after the try")

        log.steps = []
        let again = s.run(c, worktree: true)
        XCTAssertTrue(c.log.isEmpty, "a new try starts a new log")
        await again?.value
    }

    func testOpenWithoutWorktreeAsksForNone() async {
        let s = WorktreeCreations(), log = Log()
        log.answers = [.failure(AgentError(message: "no free name")), .success("p11")]
        let id = begin(s, log)
        let c = try! XCTUnwrap(s.items[id])
        await settle(c)
        await s.run(c, worktree: false)?.value
        XCTAssertEqual(log.asked, [true, false])
        XCTAssertEqual(log.opened, ["p11"])
    }

    func testOneRunAtATime() async {
        let s = WorktreeCreations(), log = Log()
        log.answers = [.success("p12")]
        let id = begin(s, log)
        let c = try! XCTUnwrap(s.items[id])
        XCTAssertNil(s.run(c, worktree: false))
        await settle(c)
        XCTAssertEqual(log.asked, [true])
    }

    func testAFailureAfterThePageWasLeftIsToldAsAFailedStart() async {
        let s = WorktreeCreations(), log = Log()
        log.answers = [.failure(AgentError(message: "no free name"))]
        let id = begin(s, log)
        let c = try! XCTUnwrap(s.items[id])
        s.left(c)
        XCTAssertNotNil(s.items[id], "still running: kept until it ends")
        await settle(c)
        XCTAssertEqual(log.failedAway, ["no free name"])
        XCTAssertNil(s.items[id])
    }

    func testMadeAfterThePageWasLeftOpensNothing() async {
        let s = WorktreeCreations(), log = Log()
        log.answers = [.success("p13")]
        let id = begin(s, log)
        let c = try! XCTUnwrap(s.items[id])
        s.left(c)
        await settle(c)
        XCTAssertTrue(log.opened.isEmpty)
        XCTAssertNil(s.items[id])
    }
}
