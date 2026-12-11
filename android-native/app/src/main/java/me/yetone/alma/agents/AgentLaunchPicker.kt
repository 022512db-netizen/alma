// The model and thinking level of an agent chat: a brain button right of
// the composer's +, opening a menu. A new chat's pick is what the agent
// starts on, until the first message goes (AgentLaunch.kt); a running
// Claude chat's sends `/model` or `/effort` (AgentSessionPick). The checks
// sit on what runs: a pick, else what the agent starts on by itself, never
// "Default" where the computer says what that is. A short list is the
// menu's own rows; a long one (pi and omp list hundreds, by provider) opens
// the sheet — searchable, grouped by provider, a typed id taken as is.
// Desktop: hds_launch.go; iOS: AgentPickerMenu.swift.

package me.yetone.alma.agents

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import me.yetone.alma.chat.effortLabel
import me.yetone.alma.design.*
import me.yetone.alma.personal.personalGlass
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n

/** A thinking level's name ("ultra" too, which only agents have). */
internal fun launchEffortLabel(level: String): String =
    if (level == "ultra") L10n.tr("Ultra") else effortLabel(level)

/** "Default · Opus", or "Default" when what it runs isn't known. */
internal fun defaultLabel(runs: String?): String =
    if (runs == null) L10n.tr("Default") else L10n.tr("Default · $runs")

/** The models fit in the menu: a short list in one group. */
internal fun AgentLaunchCatalog.fitsInMenu(): Boolean = models.size <= 10 && sections().size <= 1

/** The brain button, the size and glass of the + beside it, and its menu:
 *  Model, then Effort, then [extra] (a running chat's Compact context). */
@Composable
fun AgentPickerMenu(launch: AgentModelPicking, modifier: Modifier = Modifier, extra: List<MenuItem> = emptyList()) {
    var open by remember { mutableStateOf(launch.devOpen == "menu") }
    var showSheet by remember { mutableStateOf(launch.devOpen == "sheet") }
    var typing by remember { mutableStateOf(false) }
    var typed by remember { mutableStateOf("") }
    val catalog = launch.catalog
    val chooseModel: (String?, Boolean) -> Unit = { id, custom ->
        if (id != launch.checkedModel) Haptics.selection()
        launch.chooseModel(id, custom)
    }
    Box(modifier) {
        Box(
            Modifier.size(40.dp).personalGlass(CircleShape)
                .pressable { open = true }
                .semantics { contentDescription = "Model and effort" }
                .testTag("agentPicker"),
            contentAlignment = Alignment.Center,
        ) { Sym("brain", IosFont.body.medium, Theme.Text.primary) }
        IosMenu(
            open,
            { open = false },
            buildList {
                if (launch.canPickModel && catalog != null) {
                    add(MenuItem.Header("Model"))
                    if (catalog.fitsInMenu()) {
                        val picked = launch.checkedModel
                        val checked = catalog.listed(picked)?.id
                        // A model in use that the list doesn't hold stays where it can be seen.
                        if (picked != null && checked == null) add(MenuItem(HerdrAgentSettings.displayName(picked), checked = true))
                        // Only a computer too old to name its default keeps the row.
                        if (launch.offersDefault) add(MenuItem(defaultLabel(launch.defaultModelName), checked = picked == null) { chooseModel(null, false) })
                        catalog.models.forEach { m -> add(MenuItem(m.title, checked = m.id == checked) { chooseModel(m.id, false) }) }
                        add(MenuItem("Custom model…") {
                            typed = ""
                            typing = true
                        })
                    } else {
                        add(MenuItem(launch.modelLabel ?: L10n.tr("Default"), "cpu") { showSheet = true })
                    }
                }
                if (launch.canPickEffort) {
                    if (isNotEmpty()) add(MenuItem.Divider)
                    add(MenuItem.Header("Effort"))
                    val checked = launch.checkedEffort
                    launch.efforts.forEach { level ->
                        add(MenuItem(launchEffortLabel(level), checked = level == checked) {
                            if (level != checked) Haptics.selection()
                            launch.chooseEffort(level)
                        })
                    }
                }
                if (extra.isNotEmpty()) {
                    if (isNotEmpty()) add(MenuItem.Divider)
                    addAll(extra)
                }
                if (launch.outdated) {
                    if (isNotEmpty()) add(MenuItem.Divider)
                    add(MenuItem("Update Alma on the computer to see which is in use", enabled = false))
                }
            },
            // Over the button, as iOS opens it.
            alignment = Alignment.BottomStart,
        )
    }
    if (showSheet && catalog != null) {
        AgentModelSheet(launch, onDismiss = { showSheet = false })
    }
    if (typing) {
        val id = HerdrAgentSettings.customModel(typed)?.takeIf { AgentLaunchCatalog.validModelId(it) }
        IosAlert(
            title = "Custom model",
            message = launch.customNote,
            buttons = listOf(
                AlertButton("Cancel", AlertButton.Role.Cancel),
                AlertButton("Use") { if (id != null) chooseModel(id, catalog?.model(id) == null) },
            ),
            onDismiss = { typing = false },
            field = AlertField("Model ID", typed, { typed = it }, autocap = false),
        )
    }
}

/** The models to pick from: Default (on an old computer only), then each
 *  provider's; a typed id the list doesn't have is offered as is. */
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
                // Only a computer too old to name its default keeps the row.
                if (launch.offersDefault) {
                    item("default") { LaunchModelRow(defaultLabel(launch.defaultModelName), null, null, picked == null) { pick(null, false) } }
                }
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
