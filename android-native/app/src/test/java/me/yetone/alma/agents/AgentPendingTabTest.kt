package me.yetone.alma.agents

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import me.yetone.alma.design.NavPath
import me.yetone.alma.design.SidebarPath
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** A new tab in a workspace whose worktree is on opens its page at once;
 *  the tab's page takes its place when the computer has made it, and a
 *  failure stays there to try again or open without a worktree. Mirrors
 *  desktop's TestE2EHdWorktree. */
class AgentPendingTabTest {
    private val now = CoroutineScope(Dispatchers.Unconfined)

    @After fun tearDown() = PendingTabs.clear()

    /** Answers tab.create with p9, or with [fail]. */
    private class Mac : Backend {
        var fail: String? = null
        val rpcs = mutableListOf<JsonValue>()
        override val displayName = "fake"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val json = body?.let { JsonValue.parse(it) } ?: JsonValue.Null
            if (path != "/api/herdr/rpc") return HttpResponse(404, emptyMap(), ByteArray(0))
            rpcs += json
            val f = fail
            val out = if (f != null) JsonValue.of("error" to JsonValue.of("message" to f))
                else JsonValue.of("result" to JsonValue.of("tab" to JsonValue.of("tab_id" to "t9"), "root_pane" to JsonValue.of("pane_id" to "p9")))
            return HttpResponse(200, emptyMap(), out.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private val snap = HerdrSnapshot.from(
        JsonValue.parse(
            """{"workspaces":[{"workspace_id":"w1","label":"app","tab_count":1,"git_repo":true,"worktree_setting":{"on":true,"base":"develop"}}],
            "tabs":[{"tab_id":"t9","workspace_id":"w1","label":"9"}],
            "panes":[{"pane_id":"p9","workspace_id":"w1","tab_id":"t9"}]}""",
        )!!,
    )

    @Test fun openWithoutWorktreeLeavesTheWorktreeOut() = runBlocking {
        val mac = Mac()
        val m = AgentsModel(mac, CoroutineScope(Dispatchers.Unconfined)).apply { devShow(snap, live = false) }
        val ws = snap.workspace("w1")!!
        assertEquals("p9", m.newAgentTab(ws, "/r/app", agent = null))
        assertEquals("p9", m.newAgentTab(ws, "/r/app", agent = null, worktree = false))
        assertEquals(true, mac.rpcs[0]["params"]?.get("worktree")?.bool)
        assertNull(mac.rpcs[1]["params"]?.get("worktree"))
    }

    @Test fun theTabTakesThePendingPagesPlace() {
        val gate = CompletableDeferred<String?>()
        val nav = NavPath(listOf(AgentRoute.HOME))
        val asked = mutableListOf<Boolean>()
        val t = PendingTabs.begin("app", " develop ", nav) { w, _ -> asked += w; gate.await() }
        assertEquals("develop", t.base)
        nav.push(t.route)
        t.shown = 1
        t.run(now)
        assertTrue(t.busy)
        assertNull(t.pane)
        assertEquals(listOf(AgentRoute.HOME, t.route), nav.ids)

        gate.complete("p9")
        assertEquals(AgentRoute.pane("p9"), t.pane)
        assertEquals(listOf(AgentRoute.HOME, AgentRoute.pane("p9")), nav.ids)
        // In place, not pushed: no slide, and Back goes to the list.
        assertTrue(nav.cut)
        assertEquals(listOf(true), asked)
    }

    @Test fun aFailureStaysOnThePageToTryAgainOrGoWithout() {
        var fail: String? = "fatal: invalid reference: develop"
        val nav = NavPath(listOf(AgentRoute.HOME))
        val asked = mutableListOf<Boolean>()
        val t = PendingTabs.begin("app", "develop", nav) { w, _ -> asked += w; fail?.let { throw AgentError(it) } ?: "p9" }
        nav.push(t.route)
        t.shown = 1
        t.run(now)
        assertEquals("fatal: invalid reference: develop", t.failed)
        assertFalse(t.busy)
        assertEquals(t, PendingTabs[t.id])
        assertEquals(listOf(AgentRoute.HOME, t.route), nav.ids)
        assertNull(PendingTabs.lost)

        t.run(now)
        assertEquals("fatal: invalid reference: develop", t.failed)

        fail = null
        t.run(now, worktree = false)
        assertNull(t.failed)
        assertEquals(listOf(true, true, false), asked)
        assertEquals(listOf(AgentRoute.HOME, AgentRoute.pane("p9")), nav.ids)
    }

    @Test fun thePageLogsTheStepsOfThisTryOnly() {
        val gate = CompletableDeferred<String?>()
        var tell: ((WorktreeStep) -> Unit)? = null
        val nav = NavPath(listOf(AgentRoute.HOME))
        val t = PendingTabs.begin("app", "", nav) { _, onStep -> tell = onStep; gate.await() }
        nav.push(t.route)
        t.shown = 1
        t.run(now)
        tell!!(WorktreeStep("repo", "app"))
        tell!!(WorktreeStep("someday", "x")) // a step this app doesn't know
        tell!!(WorktreeStep("fetch", "origin"))
        assertEquals(listOf("repo", "fetch"), t.log.map { it.step })
        repeat(20) { tell!!(WorktreeStep("dir", "~/x$it")) }
        assertEquals("kept to a dozen", 12, t.log.size)

        gate.completeExceptionally(AgentError("fatal: no remote"))
        tell!!(WorktreeStep("open", "late"))
        assertEquals("nothing after the try", 12, t.log.size)
        t.run(now, worktree = false)
        assertTrue("a new try starts a new log", t.log.isEmpty())
    }

    @Test fun aPageLeftDoesNotSwapAndAFailureGoesToTheList() {
        val gate = CompletableDeferred<String?>()
        val nav = NavPath(listOf(AgentRoute.HOME))
        val t = PendingTabs.begin("app", "", nav) { _, _ -> gate.await() }
        assertEquals("", t.base)
        nav.push(t.route)
        t.shown = 1
        t.run(now)
        nav.pop()
        t.shown = 0
        PendingTabs.left(t)
        assertEquals(t, PendingTabs[t.id]) // still at it

        gate.completeExceptionally(AgentError("no space left on device"))
        assertEquals(listOf(AgentRoute.HOME), nav.ids)
        assertNull(PendingTabs[t.id])
        assertEquals("no space left on device", PendingTabs.lost)

        // Succeeding after Back: the tab is simply in the list.
        val g2 = CompletableDeferred<String?>()
        val t2 = PendingTabs.begin("app", "", nav) { _, _ -> g2.await() }
        nav.push(t2.route)
        t2.run(now)
        nav.pop()
        g2.complete("p9")
        assertEquals(listOf(AgentRoute.HOME), nav.ids)
        assertNull(PendingTabs[t2.id])
    }

    @Test fun besideTheListTheTabOpensBesideIt() {
        val root = NavPath(emptyList())
        val list = SidebarPath(root, listOf(AgentRoute.HOME)) {}
        val t = PendingTabs.begin("app", "", list) { _, _ -> "p9" }
        list.push(t.route)
        assertEquals(t.route, list.shown)
        t.run(now)
        assertEquals(listOf(AgentRoute.HOME, AgentRoute.pane("p9")), root.ids)
        assertFalse(swapPage(list, t.route, AgentRoute.pane("p8")))
        assertTrue(AgentRoute.isAgentPage(t.route))
    }
}
