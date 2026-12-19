package me.yetone.alma.threads

import androidx.compose.runtime.mutableStateOf
import me.yetone.alma.app.AppModel
import me.yetone.alma.networking.ProjectThreadSort
import me.yetone.alma.support.Defaults

/**
 * How the chats inside a Projects card or a GTD section sort: Pinned puts
 * the starred ones first (a star pins a chat in its place, as the desktop
 * sidebar does), Recent goes by time alone; Projects also has Manual, the
 * order dragged on the computer. Kept on the phone, apart from Manual,
 * which is the computer's setting (X: @iamforu_).
 */
enum class ChatSort(val key: String, val label: String, val symbol: String) {
    Pinned("pinned", "Pinned", "pin"),
    Recent("recent", "Recent", "clock"),
    Manual("manual", "Manual", "line.3.horizontal");

    companion object {
        fun of(key: String?, fallback: ChatSort) = entries.firstOrNull { it.key == key } ?: fallback

        /** What each layout offers. */
        fun options(layout: ThreadsLayout): List<ChatSort> = when (layout) {
            ThreadsLayout.Projects -> listOf(Pinned, Recent, Manual)
            ThreadsLayout.Gtd -> listOf(Pinned, Recent)
            ThreadsLayout.Recents -> emptyList()
        }
    }
}

object ChatSortPrefs {
    private const val PROJECTS = "threads.sort.projects"
    private const val GTD = "threads.sort.gtd"

    // Unset is what each layout did before: a project's starred chats first,
    // a GTD section newest first.
    private val projectsState by lazy { mutableStateOf(ChatSort.of(Defaults.string(PROJECTS), ChatSort.Pinned).takeIf { it != ChatSort.Manual } ?: ChatSort.Pinned) }
    private val gtdState by lazy { mutableStateOf(ChatSort.of(Defaults.string(GTD), ChatSort.Recent).takeIf { it != ChatSort.Manual } ?: ChatSort.Recent) }

    /** Projects' order: Manual when the computer keeps the dragged order. */
    fun projects(app: AppModel): ChatSort =
        if (app.projectThreadSort == ProjectThreadSort.Manual) ChatSort.Manual else projectsState.value

    val gtd: ChatSort get() = gtdState.value

    fun current(app: AppModel, layout: ThreadsLayout): ChatSort? = when (layout) {
        ThreadsLayout.Projects -> projects(app)
        ThreadsLayout.Gtd -> gtd
        ThreadsLayout.Recents -> null
    }

    fun set(app: AppModel, layout: ThreadsLayout, sort: ChatSort) {
        when (layout) {
            ThreadsLayout.Projects -> {
                if (sort == ChatSort.Manual) {
                    if (app.projectThreadSort != ProjectThreadSort.Manual) app.setProjectThreadSort(ProjectThreadSort.Manual)
                    return
                }
                projectsState.value = sort
                Defaults.set(PROJECTS, sort.key)
                if (app.projectThreadSort != ProjectThreadSort.Recent) app.setProjectThreadSort(ProjectThreadSort.Recent)
            }
            ThreadsLayout.Gtd -> if (sort != ChatSort.Manual) {
                gtdState.value = sort
                Defaults.set(GTD, sort.key)
            }
            ThreadsLayout.Recents -> {}
        }
    }

    /** Whether a project's starred chats lead it (Manual keeps them first
     *  under the dragged order, as before). */
    fun projectsPinnedFirst(app: AppModel): Boolean = projects(app) != ChatSort.Recent
}
