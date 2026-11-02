// The chip strip above the Browser and Terminal tabs: one chip per tab or
// session on the Mac, the active one filled, a "+" at the end. Flat, the
// desktop sidebar's strip at phone size.

package me.yetone.alma.artifacts

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.medium
import me.yetone.alma.design.semibold
import me.yetone.alma.design.weight
import me.yetone.alma.support.Haptics

data class StripTab(
    val id: String,
    val title: String,
    val symbol: String,
    /** Marked with the agent glyph: the agent is driving this one. */
    val agent: Boolean = false,
    val busy: Boolean = false,
)

@Composable
fun WorkspaceTabStrip(
    tabs: List<StripTab>,
    activeId: String,
    onSelect: (String) -> Unit,
    onClose: (String) -> Unit,
    onAdd: () -> Unit,
) {
    val state = rememberLazyListState()
    LaunchedEffect(activeId, tabs.size) {
        val i = tabs.indexOfFirst { it.id == activeId }
        if (i < 0) return@LaunchedEffect
        // `scrollTo(id, anchor: .center)`.
        val info = state.layoutInfo
        val viewport = info.viewportEndOffset - info.viewportStartOffset
        val item = info.visibleItemsInfo.firstOrNull { it.index == i }
        val itemSize = item?.size ?: 0
        state.animateScrollToItem(i, -(viewport - itemSize) / 2)
    }
    LazyRow(
        state = state,
        modifier = Modifier.fillMaxWidth().background(Theme.Surface.background),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
        contentPadding = PaddingValues(horizontal = Theme.Spacing.gutter, vertical = 8.dp),
    ) {
        items(tabs, key = { it.id }) { t -> Chip(t, t.id == activeId, onSelect, onClose) }
        item(key = "__add") {
            Box(
                Modifier.size(30.dp).clip(CircleShape).background(Theme.Surface.composer)
                    .semantics { contentDescription = "New" }
                    .clickable(remember { MutableInteractionSource() }, null) {
                        Haptics.selection()
                        onAdd()
                    },
                contentAlignment = Alignment.Center,
            ) { Sym("plus", IosFont.footnote.semibold, Theme.Text.secondary) }
        }
    }
}

@Composable
private fun Chip(t: StripTab, active: Boolean, onSelect: (String) -> Unit, onClose: (String) -> Unit) {
    val separator = Theme.Surface.separator
    Row(
        Modifier.height(30.dp)
            .clip(CircleShape)
            .background(if (active) Theme.Surface.composer else Color.Transparent)
            .then(if (!active) Modifier.border(1.dp, separator, CircleShape) else Modifier)
            .clickable(remember { MutableInteractionSource() }, null) {
                if (active) return@clickable
                Haptics.selection()
                onSelect(t.id)
            }
            .padding(start = 10.dp, end = if (active) 4.dp else 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (t.busy) {
            Spinner(size = 12.dp)
        } else {
            Sym(
                if (t.agent) "cpu" else t.symbol, IosFont.caption.medium,
                if (t.agent) Theme.accent else if (active) Theme.Text.primary else Theme.Text.secondary,
            )
        }
        T(
            t.title, IosFont.footnote.weight(if (active) FontWeight.Medium else FontWeight.Normal),
            if (active) Theme.Text.primary else Theme.Text.secondary,
            modifier = Modifier.widthIn(max = 140.dp), maxLines = 1,
        )
        if (active) {
            Box(
                Modifier.size(20.dp)
                    .semantics { contentDescription = "Close ${t.title}" }
                    .clickable(remember { MutableInteractionSource() }, null) {
                        Haptics.impact(Haptics.Impact.Light)
                        onClose(t.id)
                    },
                contentAlignment = Alignment.Center,
            ) { Sym("xmark", IosFont.caption2.semibold, Theme.Text.secondary) }
        }
    }
}
