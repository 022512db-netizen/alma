// A small live picture of the Mac's sidebar browser floating over the
// chat once the agent has opened a page there — the thing it built, or
// the site it is working through — so the result is in front of the user
// without opening the workspace. Tap it to open the Browser tab and take
// over; close it for this turn. Same interaction as the Mac's own
// picture-in-picture when its sidebar is closed.
// Port of Chat/BrowserPIP.swift.

package me.yetone.alma.chat

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.layout.ContentScale
import me.yetone.alma.artifacts.BrowserLiveModel
import me.yetone.alma.artifacts.RTCVideoSurface
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Theme
import kotlin.math.max

@Composable
fun BrowserPIP(live: BrowserLiveModel, threadId: String, onOpen: () -> Unit, onClose: () -> Unit) {
    DisposableEffect(live, threadId) {
        live.retain(threadId)
        onDispose { live.release() }
    }
    PIPFrame(label = "Browser page", closeLabel = "Hide browser", onOpen = onOpen, onClose = onClose) {
        if (live.frame != null || live.videoTrack != null) BrowserPIPPage(live) else BrowserPIPPlaceholder(live)
    }
}

/**
 * The page at its own aspect: the video once it draws, the last JPEG
 * until then. Not interactive — a tap opens the Browser tab.
 */
@Composable
private fun BrowserPIPPage(live: BrowserLiveModel) {
    val size = live.frameSize
    val frame = live.frame
    val aspect = if (size.width > 0 && size.height > 0) size.width / size.height
    else frame?.let { it.width.toFloat() / max(it.height, 1) } ?: (4f / 3f)
    Box(Modifier.fillMaxWidth().aspectRatio(aspect).clipToBounds().background(Theme.Surface.background)) {
        if (frame != null && !live.rtcActive) {
            Image(frame, null, Modifier.fillMaxSize(), contentScale = ContentScale.FillBounds)
        }
        val track = live.videoTrack
        if (track != null) {
            androidx.compose.runtime.key(live.videoEpoch) {
                RTCVideoSurface(track = track, onFirstFrame = { live.videoReady = true }, modifier = Modifier.fillMaxSize().alpha(if (live.rtcActive) 1f else 0f))
            }
        }
    }
}

@Composable
private fun BrowserPIPPlaceholder(live: BrowserLiveModel) {
    Box(Modifier.fillMaxWidth().aspectRatio(4f / 3f).background(Theme.Surface.background), contentAlignment = Alignment.Center) {
        when {
            !live.connected && live.lastError != null -> Sym("wifi.exclamationmark", tint = Theme.Text.tertiary)
            live.connected && !live.bound -> Sym("globe", tint = Theme.Text.tertiary)
            else -> Spinner()
        }
    }
}
