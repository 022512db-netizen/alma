// Which road the phone takes to the Mac, as a small glyph beside a root
// screen's title: Wi-Fi for the local network, a globe for the relay.

package me.yetone.alma.app

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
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
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
        if (mark != null) {
            androidx.compose.foundation.Image(
                androidx.compose.ui.res.painterResource(mark), null,
                Modifier.padding(end = 1.dp).size(20.dp),
                colorFilter = androidx.compose.ui.graphics.ColorFilter.tint(Theme.Text.primary),
            )
        }
        // The title gives way first: squeezed, it truncates while the
        // chevron and the route glyph keep their room inside the row.
        T(title, IosFont.headline, Theme.Text.primary, Modifier.weight(1f, fill = false), maxLines = 1)
        if (chevron) Sym("chevron.down", 9.dp, Sys.secondaryLabel)
        AnimatedVisibility(route != null, enter = fadeIn(Motion.snappy()), exit = fadeOut(Motion.snappy())) {
            Sym(if (route == TunnelRoute.Direct) "wifi" else "globe", 11.dp, Sys.secondaryLabel, Modifier.padding(start = 2.dp),
                contentDescription = if (route == TunnelRoute.Direct) "Local network" else "Via relay")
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
