// The phone's own account of its tunnel and thread socket, for the moments
// a message fails to land and there is no Mac console to look at.
// Port of Settings/ConnectionLogView.swift.

package me.yetone.alma.settings

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.ConnectionStatus
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.Log
import me.yetone.alma.support.LogEntry
import me.yetone.alma.support.LogStore
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

@Composable
fun ConnectionLogView(app: AppModel) {
    var entries by remember { mutableStateOf(LogStore.snapshot()) }
    var copied by remember { mutableStateOf(false) }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val nav = LocalNav.current

    LaunchedEffect(Unit) {
        while (isActive) {
            delay(1000)
            val fresh = LogStore.snapshot()
            if (fresh != entries) entries = fresh
        }
    }

    fun header(): String {
        val status = when (val s = app.status) {
            ConnectionStatus.Online -> app.route?.let { "connected (${it.name.lowercase()})" } ?: "connected"
            ConnectionStatus.Connecting -> "connecting"
            is ConnectionStatus.Offline -> "offline: ${s.reason}"
            ConnectionStatus.Unpaired -> "unpaired"
        }
        val now = ZonedDateTime.now(ZoneId.systemDefault()).format(DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.MEDIUM))
        return "${Log.deviceLine} · $status · $now"
    }

    Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
        Column(Modifier.fillMaxSize()) {
            Spacer(Modifier.height(54.dp))
            if (entries.isEmpty()) {
                Box(Modifier.fillMaxWidth().weight(1f), contentAlignment = Alignment.Center) {
                    ContentUnavailable("Nothing logged yet", "waveform.path", "Connection and send activity shows up here.")
                }
            } else {
                val list = rememberLazyListState(initialFirstVisibleItemIndex = (entries.size - 1).coerceAtLeast(0))
                // `.onAppear { proxy.scrollTo(last.id, anchor: .bottom) }`
                LaunchedEffect(Unit) { list.scrollToItem((entries.size - 1).coerceAtLeast(0)) }
                LazyColumn(
                    Modifier.fillMaxWidth().weight(1f).glassSource(),
                    state = list,
                    contentPadding = PaddingValues(bottom = iosBottomInset),
                ) {
                    items(entries, key = { it.id }) { e ->
                        // A plain List row: the 6pt insets plus ~1.5pt more each side, and
                        // a one-line entry still takes the 52pt row (measured on iOS 26).
                        Row(e, Modifier.padding(horizontal = Theme.Spacing.gutter, vertical = 7.5.dp).heightIn(min = 37.dp))
                    }
                }
            }
        }
        NavBar(
            title = { NavTitle("Connection log") },
            leading = { NavCircleButton("chevron.left", "Back") { nav?.pop() } },
            trailing = {
                Box(
                    Modifier.size(44.dp).floatingChrome(CircleShape)
                        .pressable(entries.isNotEmpty()) {
                            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                            cm.setPrimaryClip(ClipData.newPlainText("Connection log", header() + "\n" + LogStore.text()))
                            Haptics.selection()
                            copied = true
                            scope.launch { delay(1500); copied = false }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    AnimatedContent(
                        copied,
                        transitionSpec = { (fadeIn(Motion.snappy()) + scaleIn(Motion.snappy(), 0.8f)) togetherWith (fadeOut(Motion.snappy()) + scaleOut(Motion.snappy(), 0.8f)) },
                        label = "copy",
                    ) { done ->
                        Sym(if (done) "checkmark" else "doc.on.doc", 17.dp, if (entries.isEmpty()) Sys.tertiaryLabel else Sys.label, contentDescription = "Copy log")
                    }
                }
            },
            // The sheet already sits below the status bar.
            modifier = Modifier.consumeWindowInsets(WindowInsets.statusBars),
        )
    }
}

@Composable
private fun Row(entry: LogEntry, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically)) {
        androidx.compose.foundation.layout.Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            T(LogStore.stamp.format(entry.at), IosFont.caption2.monospaced, Theme.Text.tertiary, maxLines = 1)
            T(
                entry.category, IosFont.caption2.monospaced, Theme.Text.tertiary,
                Modifier.clip(RoundedCornerShape(4.dp)).background(Theme.Surface.code).padding(horizontal = 5.dp, vertical = 1.dp),
                maxLines = 1,
            )
        }
        SelectionContainer {
            T(entry.message, IosFont.caption.monospaced, if (entry.level == LogEntry.Level.Error) Theme.Text.destructive else Theme.Text.primary)
        }
    }
}
