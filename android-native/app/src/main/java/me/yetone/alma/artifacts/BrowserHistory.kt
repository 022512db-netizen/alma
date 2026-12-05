// The Browser tab's recent pages (Discord: EC), as on iOS
// (BrowserHistory.swift): while the address bar is being edited, the page
// area lists the pages opened last, and the ones matching what is typed, so
// an address visited once never has to be typed out again. A row's ×
// forgets it.
//
// Kept on this phone, with the desktop's matching (bp_history.go): an
// address typed without its scheme or www. matches, pages whose address
// starts with it before those that only contain it. The agent's tabs are
// left out: they are not where the user went.

package me.yetone.alma.artifacts

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.JsonValue

class BrowserHistory(
    private val load: () -> JsonValue? = { Defaults.json(KEY) },
    private val store: (JsonValue) -> Unit = { Defaults.setJson(KEY, it) },
) {
    data class Visit(val url: String, val title: String, val at: Double)

    var visits: List<Visit> by mutableStateOf(emptyList())
        private set
    private var loaded = false

    private fun ensure() {
        if (loaded) return
        loaded = true
        visits = load()?.array?.mapNotNull { j ->
            val u = j["url"]?.string ?: return@mapNotNull null
            Visit(u, j["title"]?.string ?: "", j["at"]?.double ?: 0.0)
        } ?: emptyList()
    }

    private fun save() {
        store(JsonValue.Arr(visits.map { JsonValue.of("url" to it.url, "title" to it.title, "at" to it.at) }))
    }

    /** A visit to url: to the front, or, when it is the newest already, its title. */
    fun note(url: String, title: String, now: Long = System.currentTimeMillis()) {
        if (!webURL(url)) return
        ensure()
        val first = visits.firstOrNull()
        if (first?.url == url) {
            if (title.isEmpty() || first.title == title) return
            visits = listOf(first.copy(title = title)) + visits.drop(1)
            save()
            return
        }
        val old = visits.firstOrNull { it.url == url }
        val v = Visit(url, title.ifEmpty { old?.title ?: "" }, now.toDouble())
        visits = (listOf(v) + visits.filter { it.url != url }).take(MAX)
        save()
    }

    fun forget(url: String) {
        ensure()
        visits = visits.filter { it.url != url }
        save()
    }

    /**
     * The pages to offer for query: the newest when it is empty or the
     * address shown (which is left out), else address prefixes, then pages
     * whose address or title contains it.
     */
    fun matches(query: String, current: String): List<Visit> {
        ensure()
        val q = query.trim()
        if (q.isEmpty() || q == current) return visits.asSequence().filter { it.url != current }.take(SHOWN).toList()
        val bq = bare(q)
        val lq = q.lowercase()
        val first = mutableListOf<Visit>()
        val later = mutableListOf<Visit>()
        for (v in visits) {
            val bu = bare(v.url)
            if (bu.startsWith(bq) || v.url.lowercase().startsWith(lq)) {
                if (bu != bq) first += v
            } else if (bu.contains(bq) || v.title.lowercase().contains(lq)) {
                later += v
            }
            if (first.size >= SHOWN) break
        }
        return (first + later).take(SHOWN)
    }

    companion object {
        const val MAX = 300
        const val SHOWN = 8
        private const val KEY = "browser.history"

        val shared by lazy { BrowserHistory() }

        fun webURL(u: String) = u.startsWith("https://") || u.startsWith("http://")

        /** An address as it is typed: no scheme, no www., no trailing slash. */
        fun bare(u: String): String {
            var s = u.lowercase()
            val i = s.indexOf("://")
            if (i >= 0) s = s.substring(i + 3)
            return s.removePrefix("www.").removeSuffix("/")
        }
    }
}
