// The model and thinking level a new herdr agent is started on, picked on
// its new chat's page before the first message (AgentLaunchPicker.kt).
// GET /api/herdr/models?agent= lists the models the agent can run on and,
// from a computer that can start it on a pick, the flags that do it
// (electron/herdr/agent-models.ts, server-go/internal/herdr/agent_models.go):
//
//   { "models": [{ "id", "label"?, "group"?, "description"?, "efforts"?, "defaultEffort"? }],
//     "efforts": ["low", …], "launch"?: { "model"?: ["--model", "{model}"], "effort"?: [...] } }
//
// No `launch` (an older computer, or an agent like OpenCode that can't be
// started on one): no pickers. The flags go after any of the computer's own
// in agent.start's `args`; "Default" passes none.

package me.yetone.alma.agents

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import me.yetone.alma.support.DefaultsKeyValue
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.KeyValue

/** A model the agent can be started on. */
data class AgentModelOption(
    val id: String,
    val label: String? = null,
    /** Its provider, for pi and omp's long lists. */
    val group: String? = null,
    val description: String? = null,
    /** Its own thinking levels, least to most; empty: it doesn't think;
     *  null: the agent's. */
    val efforts: List<String>? = null,
    val defaultEffort: String? = null,
) {
    val title: String get() = label?.trim()?.takeIf { it.isNotEmpty() } ?: id

    companion object {
        fun from(j: JsonValue): AgentModelOption? {
            val id = j["id"]?.string?.trim()?.takeIf { it.isNotEmpty() } ?: return null
            return AgentModelOption(
                id = id,
                label = j["label"]?.string?.takeIf { it.isNotBlank() },
                group = j["group"]?.string?.takeIf { it.isNotBlank() },
                description = j["description"]?.string?.trim()?.takeIf { it.isNotEmpty() },
                efforts = j["efforts"]?.array?.mapNotNull { it.string?.takeIf { s -> s.isNotBlank() } },
                defaultEffort = j["defaultEffort"]?.string?.takeIf { it.isNotBlank() },
            )
        }
    }
}

/** What's picked: null is "Default", no flag. */
data class AgentLaunchPick(val model: String? = null, val effort: String? = null) {
    val isDefault: Boolean get() = model == null && effort == null

    fun encoded(): String = JsonValue.of("model" to model, "effort" to effort).text

    companion object {
        fun decode(text: String?): AgentLaunchPick? {
            val j = text?.let { JsonValue.parse(it) } ?: return null
            if (j !is JsonValue.Obj) return null
            return AgentLaunchPick(j["model"]?.string?.takeIf { it.isNotBlank() }, j["effort"]?.string?.takeIf { it.isNotBlank() })
        }
    }
}

/** GET /api/herdr/models?agent=, decoded. */
data class AgentLaunchCatalog(
    val models: List<AgentModelOption>,
    /** The agent's thinking levels, least to most. */
    val efforts: List<String> = emptyList(),
    /** `launch.model`: the flags that start it on a model, `{model}` in them. */
    val modelArgs: List<String>? = null,
    /** `launch.effort`: the flags that set its thinking level, `{effort}` in them. */
    val effortArgs: List<String>? = null,
) {
    fun model(id: String?): AgentModelOption? = id?.let { m -> models.firstOrNull { it.id == m } }

    /** The model picker shows. */
    val canPickModel: Boolean get() = modelArgs != null && models.isNotEmpty()

    /** The thinking levels [model] takes (null: the default model): its own
     *  when it says, the agent's otherwise. */
    fun efforts(model: String?): List<String> = model(model)?.efforts ?: efforts

    /** The thinking-level picker shows with [model] picked. */
    fun canPickEffort(model: String?): Boolean = effortArgs != null && efforts(model).isNotEmpty()

    /** The flags [pick] starts the agent with, after the computer's own. A
     *  model id with spaces or control characters, or a level the model
     *  doesn't take, passes nothing. */
    fun args(pick: AgentLaunchPick): List<String> {
        val out = mutableListOf<String>()
        val m = pick.model
        if (m != null && modelArgs != null && validModelId(m)) out += modelArgs.map { it.replace("{model}", m) }
        val e = pick.effort
        if (e != null && effortArgs != null && e in efforts(m)) out += effortArgs.map { it.replace("{effort}", e) }
        return out
    }

    /** A remembered pick, as far as this computer still has it: a model it
     *  no longer lists goes back to Default, and so does a level the model
     *  doesn't take. */
    fun restore(saved: AgentLaunchPick?): AgentLaunchPick {
        if (saved == null) return AgentLaunchPick()
        val m = saved.model?.takeIf { canPickModel && model(it) != null && validModelId(it) }
        val effort = saved.effort?.takeIf { effortArgs != null && it in efforts(m) }
        return AgentLaunchPick(m, effort)
    }

    /** [pick] with [model] chosen: its level kept when the new model takes it. */
    fun withModel(pick: AgentLaunchPick, model: String?): AgentLaunchPick {
        val effort = pick.effort?.takeIf { it in efforts(model) }
        return AgentLaunchPick(model, effort)
    }

    /** The models in the picker's sections: those with no provider first,
     *  then each provider's, in the order the computer listed them. */
    fun sections(query: String = ""): List<Pair<String?, List<AgentModelOption>>> {
        val q = query.trim().lowercase()
        val shown = if (q.isEmpty()) models else models.filter {
            it.id.lowercase().contains(q) || it.title.lowercase().contains(q) ||
                (it.group?.lowercase()?.contains(q) == true) || (it.description?.lowercase()?.contains(q) == true)
        }
        val groups = LinkedHashMap<String?, MutableList<AgentModelOption>>()
        shown.filter { it.group == null }.takeIf { it.isNotEmpty() }?.let { groups[null] = it.toMutableList() }
        for (m in shown) if (m.group != null) groups.getOrPut(m.group) { mutableListOf() } += m
        return groups.map { it.key to it.value }
    }

    companion object {
        /** An old computer's answer (`{models}` alone) decodes with no flags. */
        fun decode(j: JsonValue?): AgentLaunchCatalog? {
            if (j !is JsonValue.Obj) return null
            val models = j["models"]?.array.orEmpty().mapNotNull { AgentModelOption.from(it) }.distinctBy { it.id }
            val efforts = j["efforts"]?.array.orEmpty().mapNotNull { it.string?.takeIf { s -> s.isNotBlank() } }
            val launch = j["launch"]
            fun template(key: String, slot: String): List<String>? {
                val a = launch?.get(key)?.array ?: return null
                val parts = a.map { it.string ?: return null }
                return parts.takeIf { p -> p.isNotEmpty() && p.any { slot in it } }
            }
            return AgentLaunchCatalog(models, efforts, template("model", "{model}"), template("effort", "{effort}"))
        }

        /** A model id fit for a command line's argument, never read as a flag. */
        fun validModelId(id: String): Boolean =
            id.isNotEmpty() && !id.startsWith("-") && id.length <= 200 && id.none { it.isWhitespace() || it.isISOControl() }
    }
}

/** The last pick per agent, `herdr.launch.<agent>`. */
object AgentLaunchPrefs {
    /** Tests swap it. */
    internal var store: KeyValue = DefaultsKeyValue

    fun key(agent: AgentKind) = "herdr.launch." + agent.raw

    fun load(agent: AgentKind): AgentLaunchPick? = AgentLaunchPick.decode(store.get(key(agent)))

    fun save(agent: AgentKind, pick: AgentLaunchPick) = store.set(key(agent), if (pick.isDefault) null else pick.encoded())
}

/** One new chat's pick, while its page waits for the first message. */
class AgentLaunchChoice(
    val agent: AgentKind,
    private val fetch: suspend () -> AgentLaunchCatalog?,
) {
    /** What the computer offers; null until it answers (or if it can't). */
    var catalog by mutableStateOf<AgentLaunchCatalog?>(null)
        private set
    var pick by mutableStateOf(AgentLaunchPick())
        private set
    /** The user picked something here: an answer that arrives late doesn't
     *  overwrite it with the remembered one. */
    private var touched = false
    private var loading = false

    val canPickModel: Boolean get() = catalog?.canPickModel == true
    val canPickEffort: Boolean get() = catalog?.canPickEffort(pick.model) == true
    /** Anything to pick at all. */
    val available: Boolean get() = canPickModel || canPickEffort
    val efforts: List<String> get() = catalog?.efforts(pick.model).orEmpty()
    val model: AgentModelOption? get() = catalog?.model(pick.model)

    /** The flags the agent starts with. */
    val args: List<String> get() = catalog?.args(pick).orEmpty()

    /** Asks the computer once (again after a failure). */
    fun load(scope: CoroutineScope) {
        if (catalog != null || loading) return
        loading = true
        scope.launch {
            try {
                val c = fetch() ?: return@launch
                catalog = c
                if (!touched) pick = c.restore(AgentLaunchPrefs.load(agent))
            } catch (e: CancellationException) {
                throw e
            } catch (_: Throwable) {
            } finally {
                loading = false
            }
        }
    }

    fun chooseModel(id: String?) {
        val c = catalog ?: return
        touched = true
        pick = c.withModel(pick, id)
        AgentLaunchPrefs.save(agent, pick)
    }

    fun chooseEffort(level: String?) {
        val c = catalog ?: return
        touched = true
        pick = AgentLaunchPick(pick.model, level?.takeIf { it in c.efforts(pick.model) })
        AgentLaunchPrefs.save(agent, pick)
    }

    /** Screenshot rigs: "sheet" or "effort" opens that picker at once. */
    internal var devOpen: String? = null

    /** Test and screenshot rigs: a catalog as if the computer had answered. */
    internal fun devSet(c: AgentLaunchCatalog, p: AgentLaunchPick = c.restore(AgentLaunchPrefs.load(agent))) {
        catalog = c
        pick = p
    }
}

/** A command line's word for a shell: quoted unless it is plain. */
internal fun shellWord(s: String): String =
    if (s.isNotEmpty() && s.all { it.isLetterOrDigit() && it.code < 128 || it in "-_./=:,@%+" }) s
    else "'" + s.replace("'", "'\\''") + "'"
