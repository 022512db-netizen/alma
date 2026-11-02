// A small live picture of the Mac's screen floating over the chat while
// the agent is working the desktop, the way a video call shrinks to a
// corner: drag it to any corner, tap it to open the Screen page and take
// over, or close it for this turn.
// Port of Chat/ScreenPIP.swift.

package me.yetone.alma.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import me.yetone.alma.artifacts.PageZoom
import me.yetone.alma.artifacts.ScreenLiveModel
import me.yetone.alma.artifacts.ScreenStage
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Sym

@Composable
fun ScreenPIP(live: ScreenLiveModel, onOpen: () -> Unit, onClose: () -> Unit) {
    var zoom by remember { mutableStateOf(PageZoom()) }
    DisposableEffect(live) {
        live.retain()
        onDispose { live.release() }
    }
    PIPFrame(label = "Computer screen", closeLabel = "Hide screen", onOpen = onOpen, onClose = onClose) {
        if (live.hasPicture) {
            ScreenStage(live = live, zoom = zoom, onZoom = { zoom = it }, interactive = false)
        } else {
            Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).background(Color.Black), contentAlignment = Alignment.Center) {
                if (live.connected || live.lastError == null) Spinner(color = Color.White)
                else Sym("wifi.exclamationmark", tint = Color.White.copy(alpha = 0.7f))
            }
        }
    }
}
