// A split view's list, beside the open page. On a foldable held upright or a
// small tablet in portrait the column is as good as half the window, and the
// page beside it is what the reader is looking at, so the list can be put
// away. Put away, the page draws the button that brings it back in its
// leading slot (iOS's `.sidebarToggle`); on show, its own bar puts it away:
// the chats' list and the agents' alike (X: @Orz_C).

package me.yetone.alma.design

import androidx.compose.runtime.compositionLocalOf

/** A split view's list as it stands beside a page (null on a phone, where
 *  the list is a page of its own). */
class SplitSidebar(
    /** The list is put away: the page has the window to itself. */
    val hidden: Boolean,
    /** Given to the list itself, not to the page beside it. */
    val list: Boolean = false,
    /** Show the list, or put it away. */
    val toggle: () -> Unit,
)

val LocalSplitSidebar = compositionLocalOf<SplitSidebar?> { null }

/**
 * Whether the list is actually off screen. Put away, it still stands when no
 * page is open beside it: a window of nothing but its own margin is not a
 * state a reader can do anything with, and the list's toggle would be gone
 * with it.
 */
fun splitListHidden(putAway: Boolean, pageOpen: Boolean): Boolean = putAway && pageOpen

/**
 * The page's way back to a put-away list, for a page's bar to draw before
 * whatever else it has there. Nothing when the list stands beside it.
 */
@androidx.compose.runtime.Composable
fun SidebarBackButton() {
    val sidebar = LocalSplitSidebar.current ?: return
    if (!sidebar.hidden) return
    NavCircleButton("sidebar.left", "Show Sidebar") { sidebar.toggle() }
}

/**
 * The list's own way to step aside, for its bar to draw: only in the list,
 * and only with a page beside it to give the room to.
 */
@androidx.compose.runtime.Composable
fun SidebarHideButton() {
    val sidebar = LocalSplitSidebar.current ?: return
    if (!sidebar.list || sidebar.hidden) return
    NavCircleButton("sidebar.left", "Hide Sidebar") {
        me.yetone.alma.support.Haptics.selection()
        sidebar.toggle()
    }
}
