// Which road the phone takes to the Mac, as a small glyph beside a root
// screen's title: Wi-Fi for the local network, a globe for the relay.

package me.yetone.alma.app

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.layoutId
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.*
import me.yetone.alma.relay.TunnelRoute

@Composable
fun RouteTitle(
    app: AppModel,
    title: String,
    chevron: Boolean = false,
    modifier: Modifier = Modifier,
    /** A template mark before the title (the agents page's herdr mark):
     *  20pt, 1pt more room after it. */
    mark: Int? = null,
) {
    val route: TunnelRoute? = app.shownRoute
    // A row of mark, title, chevron and route glyph, 5dp apart. Squeezed
    // (a narrow phone's chat list: back button and two groups, OnePlus
    // 13T), the route glyph goes first, since the computer button beside
    // it badges the same road, and the title truncates after that; a
    // title left a lone "…" beside its glyphs read as broken.
    androidx.compose.ui.layout.Layout(
        modifier = modifier,
        content = {
            if (mark != null) {
                androidx.compose.foundation.Image(
                    androidx.compose.ui.res.painterResource(mark), null,
                    Modifier.layoutId("mark").padding(end = 1.dp).size(20.dp),
                    colorFilter = androidx.compose.ui.graphics.ColorFilter.tint(Theme.Text.primary),
                )
            }
            T(title, IosFont.headline, Theme.Text.primary, Modifier.layoutId("title"), maxLines = 1)
            if (chevron) Sym("chevron.down", 9.dp, Sys.secondaryLabel, Modifier.layoutId("chevron"))
            AnimatedVisibility(route != null, Modifier.layoutId("route"), enter = fadeIn(Motion.snappy()), exit = fadeOut(Motion.snappy())) {
                Sym(if (route == TunnelRoute.Direct) "wifi" else "globe", 11.dp, Sys.secondaryLabel, Modifier.padding(start = 2.dp),
                    contentDescription = if (route == TunnelRoute.Direct) "Local network" else "Via relay")
            }
        },
    ) { ms, c ->
        val gap = 5.dp.roundToPx()
        val loose = c.copy(minWidth = 0, minHeight = 0)
        fun m(id: String) = ms.firstOrNull { it.layoutId == id }
        val markP = m("mark")?.measure(loose)
        val chevP = m("chevron")?.measure(loose)
        val routeP = m("route")?.measure(loose)?.takeIf { it.width > 0 }
        val titleM = m("title")!!
        fun span(vararg ps: androidx.compose.ui.layout.Placeable?) = ps.filterNotNull().sumOf { it.width + gap }
        val fixed = span(markP, chevP)
        val natural = titleM.maxIntrinsicWidth(c.maxHeight)
        // The route glyph stays while the title keeps a word's worth (or all of itself).
        val keepRoute = routeP != null && (c.maxWidth == androidx.compose.ui.unit.Constraints.Infinity ||
            c.maxWidth - fixed - span(routeP) >= minOf(natural, 56.dp.roundToPx()))
        val shownRoute = if (keepRoute) routeP else null
        val titleMax = if (c.maxWidth == androidx.compose.ui.unit.Constraints.Infinity) c.maxWidth
            else (c.maxWidth - fixed - span(shownRoute)).coerceAtLeast(0)
        val titleP = titleM.measure(loose.copy(maxWidth = titleMax))
        val parts = listOfNotNull(markP, titleP, chevP, shownRoute)
        val w = (parts.sumOf { it.width } + gap * (parts.size - 1)).coerceIn(c.minWidth, c.maxWidth)
        val h = parts.maxOf { it.height }.coerceIn(c.minHeight, c.maxHeight)
        layout(w, h) {
            var x = 0
            for (p in parts) { p.place(x, (h - p.height) / 2); x += p.width + gap }
        }
    }
}

/** The road to the Mac while there is one. Screenshot runs may pin it with
 *  ALMA_DEV_ROUTE=direct | relay (other values of that flag are herdr routes). */
val AppModel.shownRoute: TunnelRoute?
    get() {
        when (me.yetone.alma.support.DevFlags.env("ALMA_DEV_ROUTE")) {
            "direct" -> return TunnelRoute.Direct
            "relay" -> return TunnelRoute.Relay
        }
        return if (status.isOnline) route else null
    }

/**
 * The road as a badge on the computer's own button: shown on the
 * computer's screen, centred in it, one glyph rather than a sticker pressed
 * against the frame. The screen's middle is 1.5pt above the "display"
 * glyph's, its stand taking the bottom. Port of `RouteBadge`.
 */
@Composable
fun RouteBadge(app: AppModel, content: @Composable () -> Unit) {
    val route = app.shownRoute
    androidx.compose.foundation.layout.Box(contentAlignment = Alignment.Center) {
        content()
        AnimatedVisibility(route != null, enter = fadeIn(Motion.snappy()), exit = fadeOut(Motion.snappy()),
            modifier = Modifier.offset(y = (-1.5).dp)) {
            Sym(if (route == TunnelRoute.Direct) "wifi" else "globe", 7.dp, Sys.secondaryLabel,
                contentDescription = if (route == TunnelRoute.Direct) "Local network" else "Via relay")
        }
    }
}
