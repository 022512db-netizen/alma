// What opening an agent pane tells the agents model, kept out of the pane
// page itself: a finished agent that's been looked at leaves Needs You
// (01929877), and the pane on screen gets no banner of its own (91f34e70).
package me.yetone.alma.agents

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import me.yetone.alma.app.LocalApp

@Composable
fun AgentPaneSeen(paneID: String) {
    val agents = LocalApp.current?.agents(LocalHerdrComputer.current) ?: return
    // Keyed on the status, so a pane that finishes while open is read too.
    val status = agents.snapshot.pane(paneID)?.agentStatus
    LaunchedEffect(paneID, status) { agents.markRead(paneID) }
    DisposableEffect(agents, paneID) {
        agents.visiblePane = paneID
        AgentNotifications.remove(agents, setOf(paneID), anyCopy = true)
        onDispose { if (agents.visiblePane == paneID) agents.visiblePane = null }
    }
}
