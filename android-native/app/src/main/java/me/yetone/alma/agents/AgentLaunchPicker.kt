// The model and thinking level of an agent chat: two quiet chips over its
// composer. A new chat's pick is what the agent starts on, until the first
// message goes (AgentLaunch.kt); a running Claude chat's sends `/model` or
// `/effort` (AgentSessionPick). The model opens a sheet — searchable when
// the list is long, grouped by provider, a typed id taken as is — and the
// level a menu of what the model takes, least to most. With nothing picked
// the chips name what the agent runs by itself; "Default" alone only when
// nobody says. Desktop: hds_launch.go; iOS: AgentLaunchChips.swift.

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

/** "Default · Opus", or "Default" when what it runs isn't known. */
internal fun defaultLabel(runs: String?): String =
    if (runs == null) L10n.tr("Default") else L10n.tr("Default · $runs")

/** The chips; [visible] false once the first message is on its way. */
@Composable
fun AgentLaunchChips(launch: AgentModelPicking, visible: Boolean, modifier: Modifier = Modifier) {
    var showSheet by remember { mutableStateOf(launch.devOpen == "sheet") }
    AnimatedVisibility(
        visible && launch.available,
        modifier,
        enter = fadeIn(tween(200, easing = enterEase)) + expandVertically(tween(200, easing = enterEase), expandFrom = Alignment.Top),
        exit = fadeOut(tween(140, easing = enterEase)) + shrinkVertically(tween(160, easing = enterEase)),
    ) {
        Row(Modifier.testTag("agentLaunchChips"), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
            if (launch.canPickModel) {
                val name = launch.modelLabel ?: L10n.tr("Default")
                LaunchChip(L10n.tr("Model, $name"), Modifier.weight(1f, fill = false).testTag("agentLaunchModel"), { showSheet = true }) {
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
private fun LaunchEffortChip(launch: AgentModelPicking) {
    var open by remember { mutableStateOf(launch.devOpen == "effort") }
    val checked = launch.checkedEffort
    val name = launch.effortLevel?.let { launchEffortLabel(it) } ?: L10n.tr("Default")
    Box {
        LaunchChip(L10n.tr("Reasoning effort, $name"), Modifier.testTag("agentLaunchEffort"), { open = true }) {
            Sym("brain", 13.dp, chipInk)
            T(name, IosFont.footnote.medium, chipInk, maxLines = 1)
        }
        // Opens upward, its first row nearest the chip: Default, then the
        // levels least to most.
        val items = listOf(
            MenuItem(defaultLabel(launch.defaultEffort?.let { launchEffortLabel(it) }), checked = checked == null) { launch.chooseEffort(null) },
            MenuItem.Divider,
        ) + launch.efforts.map { level -> MenuItem(launchEffortLabel(level), checked = level == checked) { launch.chooseEffort(level) } }
        IosMenu(
            open, { open = false }, items.reversed(),
            offset = DpOffset(0.dp, (-36).dp), alignment = Alignment.BottomStart, width = 220.dp, focusable = false,
        )
    }
}

/** The models to pick from: Default, then each provider's; a typed id the
 *  list doesn't have is offered as is. */
@Composable
fun AgentModelSheet(launch: AgentModelPicking, onDismiss: () -> Unit, initialQuery: String = "") {
    val catalog = launch.catalog ?: return
    var query by remember { mutableStateOf(initialQuery) }
    var typing by remember { mutableStateOf(false) }
    var typed by remember { mutableStateOf("") }
    val searchable = catalog.models.size > 12
    val sections = remember(catalog, query) { catalog.sections(query) }
    val picked = launch.checkedModel
    val checked = catalog.listed(picked)?.id
    val pick: (String?, Boolean) -> Unit = { id, custom ->
        if (id != picked) Haptics.selection()
        launch.chooseModel(id, custom)
        onDismiss()
    }
    val q = query.trim()
    val typedID = q.takeIf { it.isNotEmpty() && catalog.model(it) == null && AgentLaunchCatalog.validModelId(it) }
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
            if (q.isEmpty()) {
                item("default") { LaunchModelRow(defaultLabel(launch.defaultModelName), null, null, picked == null) { pick(null, false) } }
                // A model the list doesn't have (typed in, or what the
                // session runs) stays where it can be seen.
                if (picked != null && checked == null) {
                    item("picked") { LaunchModelRow(picked, null, null, true, mono = true) { onDismiss() } }
                }
            }
            if (sections.isEmpty() && typedID == null) {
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
                    LaunchModelRow(m.title, m.id.takeIf { it != m.title }, m.description, m.id == checked) { pick(m.id, false) }
                }
            }
            if (typedID != null) {
                item("typed") { LaunchModelRow(L10n.tr("Use") + " “$typedID”", null, null, false) { pick(typedID, true) } }
            } else if (!searchable) {
                item("custom") {
                    LaunchModelRow(L10n.tr("Custom model…"), null, null, false) {
                        typed = ""
                        typing = true
                    }
                }
            }
            if (launch.outdated) {
                item("outdated") {
                    T("Update Alma on the computer to see which is in use", IosFont.footnote, Theme.Text.secondary,
                        Modifier.fillMaxWidth().padding(horizontal = 22.dp, vertical = 12.dp))
                }
            }
        }
    }
    if (typing) {
        val id = HerdrAgentSettings.customModel(typed)?.takeIf { AgentLaunchCatalog.validModelId(it) }
        IosAlert(
            title = "Custom model",
            buttons = listOf(
                AlertButton("Cancel", AlertButton.Role.Cancel),
                AlertButton("Use") { if (id != null) pick(id, catalog.model(id) == null) },
            ),
            onDismiss = { typing = false },
            field = AlertField("Model ID", typed, { typed = it }, autocap = false),
        )
    }
}

@Composable
private fun LaunchModelRow(title: String, id: String?, description: String?, checked: Boolean, mono: Boolean = false, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().pressableRow(onClick = onClick).heightIn(min = 48.dp).padding(horizontal = 22.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(title, if (mono) IosFont.body.monospaced else IosFont.body, Theme.Text.primary, maxLines = 1)
            if (id != null) T(id, IosFont.caption.monospaced, Theme.Text.tertiary, maxLines = 1)
            if (description != null) T(description, IosFont.footnote, Theme.Text.secondary, maxLines = 2)
        }
        Box(Modifier.width(18.dp), contentAlignment = Alignment.Center) {
            if (checked) Sym("checkmark", IosFont.subheadline.semibold, Theme.Personal.ink)
        }
    }
}
