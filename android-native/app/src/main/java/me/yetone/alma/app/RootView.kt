// The root: pairing gate or the threads list, with the connection notes
// floating on top. Port of App/RootView.swift + the Appearance handling of
// AlmaApp.swift.

package me.yetone.alma.app

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import me.yetone.alma.design.*
import me.yetone.alma.pairing.PairingView
import me.yetone.alma.support.Haptics
import me.yetone.alma.threads.ThreadsView
import java.time.Instant

@Composable
fun RootView(app: AppModel) {
    CompositionLocalProvider(LocalContentColor provides Theme.Text.primary) {
        Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
            val pairing = app.pairing
            val dev = remember { devSurface() }
            if (dev != null) {
                DevSurface(dev, app)
            } else if (pairing == null) {
                PairingView(app)
            } else {
                // A new identity per Mac: the stack and any sheet on it belong to the Mac being left.
                key(pairing.id) { ThreadsView(app) }
            }
            Box(Modifier.fillMaxWidth().statusBarsPadding(), contentAlignment = Alignment.TopCenter) {
                ReconnectingNote(app)
                LocalRouteNote(app)
            }
        }
        app.pendingPairingLink?.let { l ->
            IosAlert(
                title = "Connect Alma to this computer?",
                message = "${l.host}\n${if (l.e2e) "End-to-end encrypted." else "Not end-to-end encrypted."}",
                buttons = listOf(
                    AlertButton("Cancel", AlertButton.Role.Cancel) { app.pendingPairingLink = null },
                    AlertButton("Connect") {
                        runCatching { app.pair(l) }
                        app.pendingPairingLink = null
                    },
                ),
                onDismiss = { app.pendingPairingLink = null },
            )
        }
    }
}

private val noteEnter = slideInVertically(iosSpring(0.45, 0.8)) { -it } +
    fadeIn(tween(200)) + scaleIn(iosSpring(0.45, 0.8), 0.9f, TransformOrigin(0.5f, 0f))
private val noteExit = slideOutVertically(iosSpring(0.45, 0.8)) { -it } +
    fadeOut(tween(200)) + scaleOut(iosSpring(0.45, 0.8), 0.9f, TransformOrigin(0.5f, 0f))

/**
 * A small note while the link to the Mac is down. Every page keeps what it
 * last showed underneath; this only says it may be out of date and that the
 * phone is already working on it. A tap retries now.
 */
@Composable
private fun ReconnectingNote(app: AppModel) {
    var shown by remember { mutableStateOf(false) }
    var downSince by remember { mutableStateOf<Long?>(null) }
    val agents = app.agents
    val down = app.pairing != null && (
        app.status is ConnectionStatus.Offline || app.status == ConnectionStatus.Connecting ||
            (agents != null && agents.available == true && !agents.connected)
        )
    LaunchedEffect(down) {
        if (down) {
            val since = downSince ?: System.currentTimeMillis()
            downSince = since
            val wait = 2000 - (System.currentTimeMillis() - since)
            if (wait > 0) delay(wait)
            shown = true
        } else {
            delay(1500)
            downSince = null
            shown = false
        }
    }
    AnimatedVisibility(shown, enter = noteEnter, exit = noteExit) {
        val connecting = app.status == ConnectionStatus.Connecting
        Row(
            Modifier
                .padding(top = 58.dp)
                .floatingChrome(CircleShape)
                .clickable(remember { MutableInteractionSource() }, null) { app.resume() }
                .padding(start = 12.dp, end = 14.dp, top = 8.dp, bottom = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Spinner(SpinnerSize.mini)
            val secondary = Sys.secondaryLabel
            androidx.compose.material3.Text(
                buildAnnotatedString {
                    withStyle(SpanStyle(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold)) {
                        append(if (connecting) "Connecting…" else "Connection lost")
                    }
                    if (!connecting) withStyle(SpanStyle(color = secondary)) { append(" · Reconnecting") }
                },
                style = IosFont.footnote, color = Theme.Text.primary, maxLines = 1,
            )
        }
    }
}

/**
 * A short note when the link to the Mac leaves the relay for the local
 * network: same Mac, a shorter road. It drops in under the status bar and
 * leaves on its own.
 */
@Composable
private fun LocalRouteNote(app: AppModel) {
    var shown by remember { mutableStateOf<Instant?>(null) }
    val moved = app.movedToLocal
    // The note for a screenshot run: ALMA_DEV_ROUTE_NOTE=1 (held for a minute).
    val devNote = me.yetone.alma.support.DevFlags.env("ALMA_DEV_ROUTE_NOTE") != null
    LaunchedEffect(Unit) { if (devNote) { delay(2000); app.movedToLocal = Instant.now() } }
    LaunchedEffect(moved) {
        val at = moved ?: return@LaunchedEffect
        shown = at
        Haptics.selection()
        delay(if (devNote) 60_000 else 3200)
        if (shown == at) shown = null
    }
    AnimatedVisibility(shown != null, enter = noteEnter, exit = noteExit) {
        Row(
            Modifier
                .padding(top = 6.dp)
                .floatingChrome(CircleShape)
                .clickable(remember { MutableInteractionSource() }, null) { shown = null }
                .padding(start = 16.dp, end = 20.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Sym("wifi", IosFont.subheadline, Theme.Text.primary)
            Column(verticalArrangement = Arrangement.spacedBy(1.dp)) {
                T("On your local Wi-Fi", IosFont.subheadline.semibold, Theme.Text.primary)
                T("Straight to your computer. Faster and smoother.", IosFont.caption, Sys.secondaryLabel)
            }
        }
    }
}
