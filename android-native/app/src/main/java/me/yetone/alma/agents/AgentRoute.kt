// Page ids for the herdr agent screens, which share the threads NavStack.
// A pane's id matches the `herdr:<pane>` thread id its notifications carry.
package me.yetone.alma.agents

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.key
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp

object AgentRoute {
    const val HOME = "herdr"
    const val PANE_PREFIX = "herdr:"
    const val TAB_PREFIX = "herdr-tab:"
    const val WS_PREFIX = "herdr-ws:"
    const val SPACES = "herdr-spaces"
    const val ALL_AGENTS = "herdr-agents"
    const val BOARDS = "herdr-boards"
    const val ARCHIVED = "herdr-archived"
    /** One workspace's archived chats. */
    const val ARCHIVED_PREFIX = "herdr-archived:"
    const val BOARD_PREFIX = "herdr-board:"

    fun pane(id: String): String = PANE_PREFIX + id
    fun tab(id: String): String = TAB_PREFIX + id
    fun workspace(id: String): String = WS_PREFIX + id
    fun board(id: String): String = BOARD_PREFIX + id
    fun archived(workspace: String?): String = workspace?.let { ARCHIVED_PREFIX + it } ?: ARCHIVED
    fun isArchived(id: String): Boolean = id == ARCHIVED || id.startsWith(ARCHIVED_PREFIX)

    fun isAgentPage(id: String): Boolean =
        id == HOME || id == SPACES || id == ALL_AGENTS || id == BOARDS || isArchived(id) || id.startsWith(BOARD_PREFIX) ||
            id.startsWith(PANE_PREFIX) || id.startsWith(TAB_PREFIX) || id.startsWith(WS_PREFIX)

    @Composable
    fun Page(app: AppModel, id: String) {
        CompositionLocalProvider(LocalApp provides app) {
            key(id) {
                when {
                    id == HOME -> AgentsHomeView()
                    id == SPACES -> SpacesView()
                    id == ALL_AGENTS -> AllAgentsView()
                    id == BOARDS -> BoardsView()
                    id == ARCHIVED -> ArchivedChatsView()
                    id.startsWith(ARCHIVED_PREFIX) -> ArchivedChatsView(workspaceID = id.removePrefix(ARCHIVED_PREFIX))
                    id.startsWith(BOARD_PREFIX) -> BoardView(boardId = id.removePrefix(BOARD_PREFIX))
                    id.startsWith(WS_PREFIX) -> AgentsHomeView(workspaceID = id.removePrefix(WS_PREFIX))
                    id.startsWith(PANE_PREFIX) -> {
                        AgentPaneSeen(id.removePrefix(PANE_PREFIX))
                        AgentPaneView(paneID = id.removePrefix(PANE_PREFIX))
                    }
                    else -> AgentTabView(tabID = id.removePrefix(TAB_PREFIX))
                }
            }
        }
    }
}
