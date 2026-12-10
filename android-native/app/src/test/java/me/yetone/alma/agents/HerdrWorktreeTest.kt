package me.yetone.alma.agents

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** A workspace in a git repository says so, with the worktree choice its
 *  computer remembers (electron/herdr/worktree.ts); the switch moves at
 *  once, goes back when the computer refuses, and a new tab asks for the
 *  worktree. Mirrors desktop's TestWorktreeSetting. */
class HerdrWorktreeTest {
    /** The computer: keeps the setting, answers tab.create with p9. */
    private class Mac : Backend {
        var kept = WorktreeSetting(base = "develop")
        var refuse: Int? = null
        val puts = mutableListOf<JsonValue>()
        val rpcs = mutableListOf<JsonValue>()
        /** Told each tab.create's progress id while it runs, as the socket would. */
        var steps: ((String) -> Unit)? = null
        override val displayName = "fake"
        override val isEncrypted = false

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val json = body?.let { JsonValue.parse(it) } ?: JsonValue.Null
            fun ok(j: JsonValue) = HttpResponse(200, emptyMap(), j.encoded())
            return when (path) {
                "/api/herdr/worktree-settings" -> {
                    puts += json
                    when (refuse) {
                        400 -> HttpResponse(400, emptyMap(), """{"error":{"code":"bad_request","message":"Not a branch name: a..b"}}""".toByteArray())
                        404 -> HttpResponse(404, emptyMap(), "Not Found".toByteArray())
                        else -> {
                            kept = WorktreeSetting(json["on"]?.bool ?: kept.on, json["base"]?.string ?: kept.base)
                            ok(JsonValue.of("workspace" to json["workspace"]?.string, "on" to kept.on, "base" to kept.base))
                        }
                    }
                }
                "/api/herdr/rpc" -> {
                    rpcs += json
                    json["params"]?.get("worktree")?.get("progress")?.string?.let { steps?.invoke(it) }
                    ok(JsonValue.of("result" to JsonValue.of("tab" to JsonValue.of("tab_id" to "t9"), "root_pane" to JsonValue.of("pane_id" to "p9"))))
                }
                else -> HttpResponse(404, emptyMap(), ByteArray(0))
            }
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private val snap = HerdrSnapshot.from(
        JsonValue.parse(
            """{"workspaces":[
              {"workspace_id":"w1","label":"app","tab_count":1,"git_repo":true,"worktree_setting":{"on":false,"base":"develop"}},
              {"workspace_id":"w2","label":"notes","tab_count":0}
            ],"tabs":[{"tab_id":"t9","workspace_id":"w1","label":"9"}],
            "panes":[{"pane_id":"p9","workspace_id":"w1","tab_id":"t9"}]}""",
        )!!,
    )

    private fun model(mac: Mac) = AgentsModel(mac, CoroutineScope(Dispatchers.Unconfined)).apply { devShow(snap, live = false) }

    @Test fun theSnapshotSaysWhichWorkspacesAreRepos() {
        val w1 = snap.workspace("w1")!!
        val w2 = snap.workspace("w2")!!
        assertTrue(w1.gitRepo)
        assertEquals(WorktreeSetting(false, "develop"), w1.worktree)
        assertFalse(w1.worktreeOn)
        assertFalse(w2.gitRepo)
        assertEquals(WorktreeSetting(), w2.worktree)
        // Scoped to another computer, it keeps both.
        assertEquals(w1.worktree, w1.scoped("mac2").local.worktree)
        assertTrue(w1.scoped("mac2").gitRepo)
    }

    @Test fun onlyARepoWithTheSwitchOnAsks() {
        val off = HerdrWorkspace("w2", "notes", 0, worktree = WorktreeSetting(on = true))
        assertFalse("not a repo: never", off.worktreeOn)
        val p = AgentsModel.tabCreateParams(snap.workspace("w1")!!, "/r/app", worktree = true)
        assertEquals(true, p["worktree"])
        assertEquals("/r/app", p["cwd"])
        assertNull(AgentsModel.tabCreateParams(off, null, worktree = false)["worktree"])
    }

    @Test fun theSwitchIsRememberedAndANewTabAsks() = runBlocking {
        val mac = Mac()
        val m = model(mac)
        val got = m.setWorktree(snap.workspace("w1")!!, on = true)
        assertEquals(WorktreeSetting(true, "develop"), got)
        assertEquals(got, m.snapshot.workspace("w1")!!.worktree)
        assertEquals(true, mac.puts.single()["on"]?.bool)
        assertNull("the base is left as it was", mac.puts.single()["base"])

        // A new tab reads the workspace as it is now, not the stale copy.
        m.newAgentTab(snap.workspace("w1")!!, "/r/app", agent = null)
        m.newAgentTab(snap.workspace("w2")!!, "/r/notes", agent = null)
        assertEquals("tab.create", mac.rpcs[0]["method"]?.string)
        assertEquals(true, mac.rpcs[0]["params"]?.get("worktree")?.bool)
        assertNull(mac.rpcs[1]["params"]?.get("worktree"))
    }

    @Test fun aNewTabHearsTheComputersStepsUnderItsOwnId() = runBlocking {
        val mac = Mac()
        val m = model(mac)
        val heard = mutableListOf<WorktreeStep>()
        mac.steps = { id ->
            assertTrue(id, Regex("wt-[0-9a-f]{16}").matches(id))
            m.apply(JsonValue.of("type" to "worktree_progress", "id" to "wt-someone-else", "step" to "repo", "detail" to "x"))
            m.apply(JsonValue.of("type" to "worktree_progress", "id" to id, "step" to "fetch", "detail" to "origin"))
            m.apply(JsonValue.of("type" to "worktree_progress", "id" to id, "step" to "dir", "detail" to "~/wt/app/brave-otter"))
        }
        assertEquals("p9", m.newAgentTab(snap.workspace("w1")!!, "/r/app", agent = null, worktree = true) { heard += it })
        assertEquals(listOf(WorktreeStep("fetch", "origin"), WorktreeStep("dir", "~/wt/app/brave-otter")), heard)
        assertEquals("Pulling the latest from origin", heard[0].text)
        val id = mac.rpcs[0]["params"]?.get("worktree")?.get("progress")?.string!!
        // Done: a late step goes nowhere.
        m.apply(JsonValue.of("type" to "worktree_progress", "id" to id, "step" to "open", "detail" to "b"))
        assertEquals(2, heard.size)

        // Without a worktree, nothing to hear: no progress asked for.
        m.newAgentTab(snap.workspace("w1")!!, "/r/app", agent = null, worktree = false) { heard += it }
        assertNull(mac.rpcs[1]["params"]?.get("worktree"))
        // Nobody listening: the plain ask an old computer knows.
        assertEquals(true, AgentsModel.tabCreateParams(snap.workspace("w1")!!, null, worktree = true)["worktree"])
    }

    @Test fun aRefusalPutsTheSwitchBack() = runBlocking {
        val mac = Mac().apply { refuse = 400 }
        val m = model(mac)
        try {
            m.setWorktree(snap.workspace("w1")!!, on = true, base = "a..b")
            fail("refused but kept")
        } catch (e: AgentError) {
            assertEquals("Not a branch name: a..b", e.message)
        }
        assertEquals(WorktreeSetting(false, "develop"), m.snapshot.workspace("w1")!!.worktree)

        mac.refuse = 404
        try {
            m.setWorktree(snap.workspace("w1")!!, on = true)
            fail("an old server answered")
        } catch (e: AgentError) {
            assertEquals("Update Alma on that computer to give chats a worktree.", e.message)
        }
        assertFalse(m.snapshot.workspace("w1")!!.worktree.on)
    }
}
