package me.yetone.alma.threads

// A phone's chat list and herdr's list are laid out as the desktop's
// sidebar (Discord: Alex): the computer's name on top, then one switch for
// Alma, herdr and the computer's screen (the desktop's SidebarSideToggle),
// the list, and along the foot Settings and the layout on the left, a new
// chat on the right. Port of iOS SideSwitch.swift.

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.ui.draw.clip
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics

enum class SidebarSide { Alma, Herdr, Screen }

/** Set over herdr's list on a phone: picks the other side of the switch. */
val LocalSidePick = compositionLocalOf<((SidebarSide) -> Unit)?> { null }

/** Alma | herdr | Remote Desktop. The side shown stays picked. */
@Composable
fun SideSwitch(side: SidebarSide, modifier: Modifier = Modifier, herdr: Boolean = true, pick: (SidebarSide) -> Unit) {
    val sides = listOfNotNull(SidebarSide.Alma, if (herdr || side == SidebarSide.Herdr) SidebarSide.Herdr else null, SidebarSide.Screen)
    SegmentedPicker(
        sides, side,
        { when (it) { SidebarSide.Alma -> "Alma"; SidebarSide.Herdr -> "herdr"; SidebarSide.Screen -> "Desktop" } },
        { if (it != side) { Haptics.selection(); pick(it) } },
        modifier,
        icon = { s ->
            // The desktop's toggle: the app's icon, herdr's mark, a monitor.
            when (s) {
                SidebarSide.Alma -> androidx.compose.foundation.Image(
                    androidx.compose.ui.res.painterResource(if (LocalDark.current) me.yetone.alma.R.drawable.app_icon_display_dark else me.yetone.alma.R.drawable.app_icon_display),
                    null, Modifier.size(16.dp).clip(androidx.compose.foundation.shape.RoundedCornerShape(3.6.dp)),
                )
                SidebarSide.Herdr -> androidx.compose.material3.Icon(
                    androidx.compose.ui.res.painterResource(me.yetone.alma.R.drawable.herdr_mark), null, Modifier.size(15.dp), tint = Sys.label,
                )
                SidebarSide.Screen -> Sym("display", 13.dp, Sys.label)
            }
        },
    )
}

val ThreadsLayout.symbol: String
    get() = when (this) {
        ThreadsLayout.Recents -> "clock"
        ThreadsLayout.Projects -> "folder"
        ThreadsLayout.Gtd -> "checklist"
    }

/** Settings and the list's layout at the foot of a phone's list, on the left. */
@Composable
fun SidebarFootTools(layout: ThreadsLayout, updateDot: Color?, settings: () -> Unit, pickLayout: (ThreadsLayout) -> Unit) {
    var open by remember { mutableStateOf(false) }
    NavButtonGroup(spacing = 8.dp) {
        NavGroupIcon("gearshape", contentDescription = "Settings", badge = updateDot, width = 48.dp) { settings() }
        Box {
            NavGroupIcon(layout.symbol, contentDescription = "Layout", width = 48.dp) { Haptics.selection(); open = true }
            IosMenu(open, { open = false },
                ThreadsLayout.entries.map { l -> MenuItem(l.label, l.symbol, checked = l == layout) { pickLayout(l) } },
                offset = DpOffset(0.dp, (-8).dp), alignment = Alignment.BottomStart)
        }
    }
}
