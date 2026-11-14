// Searchable, provider-grouped model sheet plus a thinking-effort row when
// the chosen model supports it. Port of Chat/ModelPickerView.swift.

package me.yetone.alma.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics

/**
 * [threadId]/[threadModel]: the open chat, when there is one — picking then
 * switches that chat, not just the default for new chats. [threadEffort]:
 * the open chat's own thinking level; picking one switches that chat.
 */
@Composable
fun ModelPickerView(
    threadId: String? = null,
    threadModel: String? = null,
    threadEffort: String? = null,
    onDismiss: () -> Unit,
) {
    val app = LocalApp.current ?: return
    var query by remember { mutableStateOf("") }

    LaunchedEffect(Unit) { app.refreshModels(); app.refreshSettings() }

    class Group(val key: String, val title: String, val models: List<ModelInfo>)

    // Favorites first (as starred on the Mac), then providers A→Z. A starred
    // model also stays in its provider's section, like the Mac picker.
    val q = query.trim().lowercase()
    val filtered = if (q.isEmpty()) app.models else app.models.filter {
        it.name.lowercase().contains(q) || it.modelId.lowercase().contains(q) || it.providerName.lowercase().contains(q)
    }
    val byId = LinkedHashMap<String, ModelInfo>().apply { filtered.forEach { putIfAbsent(it.id, it) } }
    val favorites = app.settings.favoriteModels.mapNotNull { byId[it] }
    val dict = filtered.groupBy { it.providerName }
    val providers = dict.keys.sorted().map { Group("provider:$it", it, dict.getValue(it)) }
    val grouped = if (favorites.isEmpty()) providers else listOf(Group("favorites", "Favorites", favorites)) + providers

    val currentId = threadModel ?: app.selectedModel
    val selected = app.models.firstOrNull { it.id == currentId }

    val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val searchBottom = maxOf(28.dp, navBottom + 4.dp)
    IosSheet(onDismiss = onDismiss, background = Theme.Surface.grouped) {
      Box(Modifier.fillMaxWidth().weight(1f, fill = false)) {
       Column {
        // The sheet's inline bar: Done sits 16pt under the sheet's top edge (measured).
        Box(Modifier.fillMaxWidth().padding(top = 2.dp).height(44.dp).padding(horizontal = 16.dp)) {
            Box(Modifier.align(Alignment.Center)) { NavTitle("Model") }
            Box(Modifier.align(Alignment.CenterEnd)) { NavTextButton("Done") { onDismiss() } }
        }
        // A sheet's list rows take the elevated grouped fill, like Settings:
        // measured (44,44,46) on iOS in dark.
        androidx.compose.runtime.CompositionLocalProvider(me.yetone.alma.design.LocalSectionFill provides Sys.tertiarySystemBackground) {
        LazyColumn(Modifier.fillMaxWidth(), contentPadding = PaddingValues(top = 11.5.dp, bottom = searchBottom + 48.dp + 12.dp)) {
            if (selected != null && selected.reasoning) {
                item("thinking") {
                    IosSection(header = "Thinking") {
                        val levels = selected.reasoningLevels.ifEmpty { listOf("low", "medium", "high") }
                        val current = threadEffort ?: app.reasoningEffort ?: "medium"
                        Box(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 14.dp)) {
                            SegmentedPicker(
                                options = levels,
                                selection = current,
                                label = { l -> l.replaceFirstChar { it.uppercase() } },
                                onSelect = { effort ->
                                    app.updateReasoningEffort(effort)
                                    if (threadId != null) app.scope.launch { app.setThreadEffort(threadId, effort) }
                                },
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    }
                }
            }
            grouped.forEach { group ->
                item(group.key) {
                    IosSection(header = group.title) {
                        group.models.forEachIndexed { i, m ->
                            IosRow(
                                onClick = {
                                    app.updateSelectedModel(m.id)
                                    if (threadId != null) app.scope.launch { app.setThreadModel(threadId, m.id) }
                                    Haptics.selection()
                                    onDismiss()
                                },
                                separator = i != group.models.lastIndex,
                            ) {
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    T(m.name, IosFont.body, Theme.Text.primary)
                                    if (m.reasoning || m.vision) {
                                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            if (m.reasoning) ModelTag("thinking")
                                            if (m.vision) ModelTag("vision")
                                        }
                                    }
                                }
                                if (m.id == currentId) Sym("checkmark", IosFont.body.semibold, Theme.accent)
                            }
                        }
                    }
                }
            }
        }
        }
       }
        // The soft scroll edge under the field: rows fade out over the last
        // ~105pt (measured: ~15% gone 95pt up, ~82% at the very bottom).
        val edge = Theme.Surface.grouped
        Box(
            Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(105.dp)
                .background(androidx.compose.ui.graphics.Brush.verticalGradient(listOf(edge.copy(alpha = 0f), edge.copy(alpha = 0.9f)))),
        )
        // iOS 26 `.searchable` in a sheet: a floating glass field at the bottom.
        // It frosts the elevated rows under it, so it reads greyer than the
        // sheet's own glass: (41,45,51) on iOS, not (37,42,50).
        val glass = me.yetone.alma.design.LocalSheetGlass.current
        CompositionLocalProvider(
            me.yetone.alma.design.LocalSheetGlass provides glass?.copy(background = androidx.compose.ui.graphics.Color(0xFF26292C)),
        ) {
        SearchField(
            query, { query = it }, "Search models",
            Modifier.align(Alignment.BottomCenter).padding(horizontal = 28.dp).padding(bottom = searchBottom),
            height = 48.dp,
        )
        }
      }
    }
}

@Composable
private fun ModelTag(t: String) {
    T(
        t, IosFont.caption2, Sys.secondaryLabel,
        Modifier.clip(CircleShape).background(Theme.Surface.code).padding(horizontal = 6.dp, vertical = 2.dp),
    )
}
