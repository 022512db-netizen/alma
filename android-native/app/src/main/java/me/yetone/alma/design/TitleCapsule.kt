package me.yetone.alma.design

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.LocalTextStyle

/**
 * A page's title in the middle of the bar, as Amp draws it on a phone (and
 * iOS's `TitleCapsule`): a glass capsule over the conversation, the name on
 * top and, under it, small marked tokens — where the page lives (a folder),
 * what answers (a model's or an agent's mark), whether it is pinned. The
 * marks read at a glance where one grey line joined by dots read as a
 * footnote. The capsule hugs its content and never grows past `maxWidth`.
 */
@Composable
fun TitleCapsule(
    title: String,
    maxWidth: Dp,
    modifier: Modifier = Modifier,
    chevron: Boolean = false,
    meta: @Composable RowScope.() -> Unit,
) {
    Column(
        // As tall as the bar's 44dp circle buttons either side, so the
        // three read as one row of glass.
        modifier.widthIn(max = maxWidth)
            .heightIn(min = 44.dp)
            .floatingChrome(CircleShape)
            .padding(horizontal = 14.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(1.dp, Alignment.CenterVertically),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(3.dp)) {
            T(title, IosFont.subheadline.semibold, Theme.Text.primary, Modifier.weight(1f, fill = false), maxLines = 1)
            if (chevron) Sym("chevron.down", 8.dp, Theme.Text.tertiary)
        }
        CompositionLocalProvider(LocalContentColor provides Theme.Text.secondary, LocalTextStyle provides IosFont.caption2.medium) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), content = meta)
        }
    }
}

/** One token under a capsule title: a small mark and, when there is one, a
 *  word, which gives way when the capsule runs out of room. A `firm` token
 *  (the agent's state, the model: iOS's `layoutPriority(1)`) keeps its
 *  word and the others shorten first. */
@Composable
fun RowScope.TitleToken(text: String?, modifier: Modifier = Modifier, firm: Boolean = false, icon: @Composable () -> Unit) {
    // Too narrow for a few letters, the word goes and the mark stays: an
    // ellipsis alone after a folder read as a stray dot.
    androidx.compose.ui.layout.Layout(
        content = {
            icon()
            if (!text.isNullOrEmpty()) T(text, IosFont.caption2.medium, Theme.Text.secondary, maxLines = 1)
        },
        modifier = if (firm) modifier else modifier.weight(1f, fill = false),
    ) { measurables, c ->
        val loose = c.copy(minWidth = 0)
        val mark = measurables[0].measure(loose)
        val gap = 3.dp.roundToPx()
        // The bar asks for intrinsic widths first, with no bound.
        val bounded = c.hasBoundedWidth
        val room = if (bounded) c.maxWidth - mark.width - gap else androidx.compose.ui.unit.Constraints.Infinity
        // A short word is narrower than the floor: it goes only when it
        // doesn't fit whole.
        val word = measurables.getOrNull(1)
            ?.takeIf { !bounded || room >= minOf(24.dp.roundToPx(), it.maxIntrinsicWidth(c.maxHeight)) }
            ?.measure(loose.copy(maxWidth = room))
        val w = mark.width + (word?.let { gap + it.width } ?: 0)
        val h = maxOf(mark.height, word?.height ?: 0)
        layout(w, h) {
            mark.place(0, (h - mark.height) / 2)
            word?.place(mark.width + gap, (h - word.height) / 2)
        }
    }
}

@Composable
fun RowScope.TitleToken(text: String?, symbol: String, modifier: Modifier = Modifier) =
    TitleToken(text, modifier) { Sym(symbol, 9.dp, Theme.Text.secondary) }

/** A model's mark for a title token: Claude's for Claude models, a plain
 *  sparkle for the rest. */
@Composable
fun ModelMark(modelId: String?) {
    val id = modelId?.lowercase()
    if (id != null && ("claude" in id || "anthropic" in id)) {
        androidx.compose.foundation.Image(
            androidx.compose.ui.res.painterResource(me.yetone.alma.R.drawable.agent_claude), null,
            Modifier.size(10.dp),
            colorFilter = androidx.compose.ui.graphics.ColorFilter.tint(Theme.Text.secondary),
        )
    } else {
        Sym("sparkle", 9.dp, Theme.Text.secondary)
    }
}
