// The model and thinking level a new agent chat starts on: two quiet chips
// over its composer until the first message goes (AgentLaunch.kt). The model
// opens a sheet — searchable when the list is long, grouped by provider —
// and the level a menu of what the model takes, least to most. "Default"
// passes no flag. Desktop: hds_launch.go; iOS: AgentLaunchChips.swift.

package me.yetone.alma.agents

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp
import me.yetone.alma.chat.effortLabel
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n

/** A thinking level's name ("ultra" too, which only agents have). */
internal fun launchEffortLabel(level: String): String =
    if (level == "ultra") L10n.tr("Ultra") else effortLabel(level)

private val enterEase = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)

/** The chips; [visible] false once the first message is on its way. */
@Composable
fun AgentLaunchChips(launch: AgentLaunchChoice, visible: Boolean, modifier: Modifier = Modifier) {
    var showSheet by remember { mutableStateOf(launch.devOpen == "sheet") }
    AnimatedVisibility(
        visible && launch.available,
        modifier,
        enter = fadeIn(tween(200, easing = enterEase)) + expandVertically(tween(200, easing = enterEase), expandFrom = Alignment.Top),
        exit = fadeOut(tween(140, easing = enterEase)) + shrinkVertically(tween(160, easing = enterEase)),
    ) {
        Row(Modifier.testTag("agentLaunchChips"), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
            if (launch.canPickModel) {
                val name = launch.model?.title ?: L10n.tr("Default")
                LaunchChip(L10n.tr("Model, $name"), Modifier.weight(1f, fill = false), { showSheet = true }) {
                    Sym("cpu", 13.dp, chipInk)
                    T(name, IosFont.footnote.medium, chipInk, Modifier.weight(1f, fill = false), maxLines = 1)
                    Sym("chevron.down", 8.dp, Theme.Personal.ink.copy(alpha = 0.4f))
                }
            }
            if (launch.canPickEffort) LaunchEffortChip(launch)
        }
    }
    if (showSheet && launch.catalog != null) {
        AgentModelSheet(launch, onDismiss = { showSheet = false })
    }
}

private val chipInk @Composable get() = Theme.Personal.ink.copy(alpha = 0.75f)

@Composable
private fun LaunchChip(label: String, modifier: Modifier, onClick: () -> Unit, content: @Composable RowScope.() -> Unit) {
    Row(
        modifier.defaultMinSize(minHeight = 30.dp)
            .pressable(scale = 0.97f, dim = 0.7f) { Haptics.selection(); onClick() }
            .semantics { contentDescription = label }
            .padding(horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) { content() }
}

@Composable
private fun LaunchEffortChip(launch: AgentLaunchChoice) {
    var open by remember { mutableStateOf(launch.devOpen == "effort") }
    val current = launch.pick.effort
    val name = current?.let { launchEffortLabel(it) } ?: L10n.tr("Default")
    Box {
        LaunchChip(L10n.tr("Reasoning effort, $name"), Modifier.testTag("agentLaunchEffort"), { open = true }) {
            Sym("brain", 13.dp, chipInk)
            T(name, IosFont.footnote.medium, chipInk, maxLines = 1)
        }
        // Opens upward, its first row nearest the chip: Default, then the
        // levels least to most.
        val items = listOf(MenuItem(L10n.tr("Default"), checked = current == null) { launch.chooseEffort(null) }, MenuItem.Divider) +
            launch.efforts.map { level -> MenuItem(launchEffortLabel(level), checked = level == current) { launch.chooseEffort(level) } }
        IosMenu(
            open, { open = false }, items.reversed(),
            offset = DpOffset(0.dp, (-36).dp), alignment = Alignment.BottomStart, width = 200.dp, focusable = false,
        )
    }
}

/** The models the agent can start on: Default, then each provider's. */
@Composable
fun AgentModelSheet(launch: AgentLaunchChoice, onDismiss: () -> Unit, initialQuery: String = "") {
    val catalog = launch.catalog ?: return
    var query by remember { mutableStateOf(initialQuery) }
    val searchable = catalog.models.size > 12
    val sections = remember(catalog, query) { catalog.sections(query) }
    val current = launch.pick.model
    val pick: (String?) -> Unit = { id ->
        if (id != current) Haptics.selection()
        launch.chooseModel(id)
        onDismiss()
    }
    IosSheet(onDismiss = onDismiss, background = Theme.Surface.background, medium = !searchable) {
        Box(Modifier.fillMaxWidth().padding(top = 2.dp).height(44.dp).padding(horizontal = 16.dp)) {
            Box(Modifier.align(Alignment.Center).padding(horizontal = 48.dp)) { NavTitle("Model") }
            Box(Modifier.align(Alignment.CenterStart)) { NavCircleButton("xmark", "Close") { onDismiss() } }
        }
        if (searchable) {
            SearchField(query, { query = it }, "Search models", Modifier.padding(horizontal = 16.dp, vertical = 6.dp).testTag("agentModelSearch"))
        }
        val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
        LazyColumn(Modifier.fillMaxWidth().weight(1f, fill = false), contentPadding = PaddingValues(top = 4.dp, bottom = navBottom + 16.dp)) {
            if (query.isBlank()) {
                item("default") { LaunchModelRow(L10n.tr("Default"), null, null, current == null) { pick(null) } }
            }
            if (sections.isEmpty()) {
                item("empty") {
                    T("No results", IosFont.subheadline, Theme.Text.secondary, Modifier.fillMaxWidth().padding(24.dp), align = androidx.compose.ui.text.style.TextAlign.Center)
                }
            }
            sections.forEach { (group, models) ->
                if (group != null) item("h:$group") {
                    T(group, IosFont.footnote.weight(FontWeight.Medium), Theme.Text.secondary,
                        Modifier.padding(start = 22.dp, end = 22.dp, top = 14.dp, bottom = 6.dp), maxLines = 1)
                }
                items(models, key = { (group ?: "") + "/" + it.id }) { m ->
                    LaunchModelRow(m.title, m.id.takeIf { it != m.title }, m.description, m.id == current) { pick(m.id) }
                }
            }
        }
    }
}

@Composable
private fun LaunchModelRow(title: String, id: String?, description: String?, checked: Boolean, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().pressableRow(onClick = onClick).heightIn(min = 48.dp).padding(horizontal = 22.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(title, IosFont.body, Theme.Text.primary, maxLines = 1)
            if (id != null) T(id, IosFont.caption.monospaced, Theme.Text.tertiary, maxLines = 1)
            if (description != null) T(description, IosFont.footnote, Theme.Text.secondary, maxLines = 2)
        }
        Box(Modifier.width(18.dp), contentAlignment = Alignment.Center) {
            if (checked) Sym("checkmark", IosFont.subheadline.semibold, Theme.Personal.ink)
        }
    }
}
