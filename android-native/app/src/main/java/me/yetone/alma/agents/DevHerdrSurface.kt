// ALMA_DEV_SCREEN=herdr: the agents list with no computer, for screenshot
// runs (iOS's DevHerdrSurface). ALMA_DEV_HERDR_PEERS=Studio,Old iMac! adds
// more paired computers beside the one on screen, with herdr's same ids
// (t1, p1, w1…) over other work; one ending in "!" doesn't answer, its last
// state kept. ALMA_DEV_HERDR_GROUP=1 lists by workspace;
// ALMA_DEV_HERDR_COMPUTER=<pairing id> filters to one computer;
// ALMA_DEV_HERDR_STYLE=chips|cards|deck picks the workspace style.

package me.yetone.alma.agents

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import me.yetone.alma.app.AppModel
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.pairing.Pairing
import me.yetone.alma.pairing.PairingLink
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.JsonValue
import java.net.URI
import java.time.Instant

@Composable
fun DevHerdrSurface(app: AppModel) {
    remember {
        Defaults.set("agents.groupByWorkspace", DevFlags.env("ALMA_DEV_HERDR_GROUP") == "1")
        Defaults.set("agents.computer", DevFlags.env("ALMA_DEV_HERDR_COMPUTER") ?: "")
        Defaults.set("agents.workspaceStyle", DevFlags.env("ALMA_DEV_HERDR_STYLE") ?: "chips")
        val scope = CoroutineScope(Dispatchers.Main)
        val here = AgentsModel(DevHerdrFixture.Offline("Mac mini"), scope)
        here.devShow(DevHerdrFixture.here())
        app.devUseAgents(here)
        for ((i, raw) in (DevFlags.env("ALMA_DEV_HERDR_PEERS") ?: "").split(',').filter { it.isNotBlank() }.withIndex()) {
            val offline = raw.endsWith("!")
            val name = raw.trim('!', ' ')
            val model = AgentsModel(DevHerdrFixture.Offline(name), scope)
            model.devShow(DevHerdrFixture.peer(i), live = !offline)
            val link = PairingLink(URI("https://peer$i.local"), e2e = false, code = "")
            app.devUsePeer(Pairing("dev-peer-$i", link, Instant.now(), name), model)
        }
        true
    }
    androidx.compose.runtime.CompositionLocalProvider(me.yetone.alma.app.LocalApp provides app) {
        Box(Modifier.fillMaxSize()) { AgentsHomeView() }
    }
}

internal object DevHerdrFixture {
    /** A computer that never answers: the list shows what it was given. */
    class Offline(override val displayName: String) : Backend {
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse =
            throw RelayError.NotConnected()
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private class Chat(val ws: String, val agent: String, val status: String, val title: String, val kind: String? = null, val asleep: Boolean = false)

    private fun snapshot(spaces: List<Pair<String, String>>, chats: List<Chat>, minutesFrom: Int, session: String): HerdrSnapshot {
        val now = System.currentTimeMillis()
        val tabs = mutableListOf<JsonValue>()
        val panes = mutableListOf<JsonValue>()
        for ((n, c) in chats.withIndex()) {
            val id = "${n + 1}"
            val folder = spaces.firstOrNull { it.first == c.ws }?.second ?: "work"
            tabs += JsonValue.of("tab_id" to "t$id", "workspace_id" to c.ws, "number" to n + 1, "label" to c.title, "agent_status" to c.status)
            val pane = mutableListOf<Pair<String, Any?>>(
                "pane_id" to "p$id", "tab_id" to "t$id", "workspace_id" to c.ws, "agent" to c.agent,
                "agent_status" to c.status, "cwd" to "/Users/me/$folder", "turn_title" to c.title,
                "agent_session" to JsonValue.of("agent" to c.agent, "kind" to "id", "value" to "$session-p$id"),
                "last_active" to (now - (n * 7 + 3 + minutesFrom) * 60_000L).toDouble(),
            )
            if (c.kind != null) pane += "blocked_kind" to c.kind
            if (c.asleep) pane += "sleeping" to true
            panes += JsonValue.of(*pane.toTypedArray())
        }
        return HerdrSnapshot.from(
            JsonValue.of(
                "version" to "0.9.0",
                "workspaces" to spaces.map { (id, label) -> JsonValue.of("workspace_id" to id, "label" to label, "tab_count" to chats.count { it.ws == id }) },
                "tabs" to tabs,
                "panes" to panes,
            ),
        )
    }

    /** The computer on screen. */
    fun here(): HerdrSnapshot = snapshot(
        listOf("w1" to "alma", "w2" to "magpie"),
        listOf(
            Chat("w1", "claude", "blocked", "Ship the multi-computer list", "approve"),
            Chat("w1", "codex", "working", "Port the fleet to Android"),
            Chat("w2", "claude", "done", "Relay reconnect metrics"),
            Chat("w2", "claude", "idle", "Tidy the settings page", asleep = true),
        ),
        minutesFrom = 0, session = "here",
    )

    /** Another paired computer: herdr's own ids, the same as the first's. */
    fun peer(i: Int): HerdrSnapshot = when (i % 2) {
        0 -> snapshot(
            listOf("w1" to "ml-lab", "w2" to "infra"),
            listOf(
                Chat("w1", "codex", "blocked", "Train the reranker on the new set", "approve"),
                Chat("w1", "claude", "working", "Profile the eval loop"),
                Chat("w2", "claude", "done", "Rotate the TLS certificates"),
            ),
            minutesFrom = i * 40, session = "s$i",
        )
        else -> snapshot(
            listOf("w1" to "photos"),
            listOf(
                Chat("w1", "claude", "done", "Dedupe the 2019 library"),
                Chat("w1", "codex", "idle", "Tag the trip albums", asleep = true),
            ),
            minutesFrom = i * 40, session = "s$i",
        )
    }
}
