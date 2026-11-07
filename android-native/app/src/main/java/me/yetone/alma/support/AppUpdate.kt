// The APK is not on Play: each release is a GitHub release on
// yetone/alma-releases tagged `android-v<versionName>`, with the APK
// attached. This finds a newer one and hands its download to the browser;
// it never downloads or installs anything itself.

package me.yetone.alma.support

import android.content.Intent
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import me.yetone.alma.BuildConfig
import okhttp3.OkHttpClient
import okhttp3.Request
import java.util.concurrent.TimeUnit

/** Tag parsing and version order, kept free of Android for unit tests. */
object ReleaseTags {
    const val PREFIX = "android-v"

    /** "android-v2.4" → [2, 4]; null for anything else (other platforms' tags, "-beta" suffixes). */
    fun version(tag: String): List<Int>? {
        if (!tag.startsWith(PREFIX)) return null
        return parse(tag.removePrefix(PREFIX))
    }

    /** "2.4" → [2, 4]. Numeric parts only. */
    fun parse(version: String): List<Int>? {
        val parts = version.trim().split('.')
        if (parts.isEmpty() || parts.any { it.isEmpty() || !it.all(Char::isDigit) || it.length > 9 }) return null
        return parts.map { it.toInt() }
    }

    /** Part by part, numerically; a missing part is 0 ("2.4" == "2.4.0", "2.10" > "2.9"). */
    fun compare(a: List<Int>, b: List<Int>): Int {
        for (i in 0 until maxOf(a.size, b.size)) {
            val c = (a.getOrElse(i) { 0 }).compareTo(b.getOrElse(i) { 0 })
            if (c != 0) return c
        }
        return 0
    }

    fun isNewer(candidate: String, current: String): Boolean {
        val c = parse(candidate) ?: return false
        val cur = parse(current) ?: return false
        return compare(c, cur) > 0
    }

    /** `android-v*` tags newer than [current], newest first. */
    fun newerTags(tags: List<String>, current: String): List<String> {
        val cur = parse(current) ?: return emptyList()
        return tags.mapNotNull { t -> version(t)?.let { t to it } }
            .filter { compare(it.second, cur) > 0 }
            .sortedWith { x, y -> compare(y.second, x.second) }
            .map { it.first }
            .distinct()
    }

    /** Tag names out of a `git/matching-refs/tags/…` response. */
    fun tagsFromRefs(refs: JsonValue): List<String> =
        refs.array.orEmpty().mapNotNull { it["ref"]?.string?.removePrefix("refs/tags/") }

    /** A published release out of a `releases/tags/{tag}` response: the APK asset, else the release page. */
    fun release(json: JsonValue): AppUpdate.Release? {
        if (json["draft"]?.bool == true) return null
        val tag = json["tag_name"]?.string ?: return null
        val version = tag.removePrefix(PREFIX).takeIf { version(tag) != null } ?: return null
        val apk = json["assets"]?.array.orEmpty()
            .firstOrNull { it["name"]?.string?.endsWith(".apk", ignoreCase = true) == true }
            ?.get("browser_download_url")?.string
        val url = apk ?: json["html_url"]?.string ?: return null
        return AppUpdate.Release(version, url)
    }
}

object AppUpdate {
    data class Release(val version: String, val url: String)

    private const val REPO = "https://api.github.com/repos/yetone/alma-releases"
    private const val CHECKED_AT = "update.checkedAt"
    private const val FOUND_VERSION = "update.version"
    private const val FOUND_URL = "update.url"
    private const val NOTICED = "update.noticed"
    private const val LAUNCH_INTERVAL_MS = 12 * 60 * 60 * 1000L
    private const val MANUAL_INTERVAL_MS = 60 * 1000L

    val current: String get() = BuildConfig.VERSION_NAME

    /** A release newer than this build, from the last check (kept across launches). */
    var available by mutableStateOf(stored())
        private set
    var checking by mutableStateOf(false)
        private set
    /** The last check finished and found nothing newer. */
    var upToDate by mutableStateOf(false)
        private set

    private val client by lazy {
        OkHttpClient.Builder().callTimeout(20, TimeUnit.SECONDS).followRedirects(true).build()
    }

    private fun stored(): Release? {
        val v = Defaults.string(FOUND_VERSION) ?: return null
        val url = Defaults.string(FOUND_URL) ?: return null
        return Release(v, url).takeIf { ReleaseTags.isNewer(v, current) }
    }

    /** Main thread. On launch: at most every 12 hours. From Settings: at most every minute. */
    suspend fun check(manual: Boolean = false) {
        if (checking) return
        val last = Defaults.double(CHECKED_AT)?.toLong() ?: 0L
        val interval = if (manual) MANUAL_INTERVAL_MS else LAUNCH_INTERVAL_MS
        if (System.currentTimeMillis() - last < interval) return
        checking = true
        try {
            val found = withContext(Dispatchers.IO) { fetchNewest() }
            Defaults.set(CHECKED_AT, System.currentTimeMillis().toDouble())
            Defaults.set(FOUND_VERSION, found?.version)
            Defaults.set(FOUND_URL, found?.url)
            available = found
            upToDate = found == null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            Log.app.info("update check failed · ${e.message}")
        } finally {
            checking = false
        }
    }

    /** The newest published `android-v*` release above this build, or null. */
    private fun fetchNewest(): Release? {
        // Only the Android tags (a few KB); the releases list is mostly the desktop app's, over a megabyte.
        val refs = get("$REPO/git/matching-refs/tags/${ReleaseTags.PREFIX}") ?: return null
        for (tag in ReleaseTags.newerTags(ReleaseTags.tagsFromRefs(refs), current).take(3)) {
            val json = get("$REPO/releases/tags/$tag") ?: continue
            ReleaseTags.release(json)?.let { return it }
        }
        return null
    }

    private fun get(url: String): JsonValue? {
        val req = Request.Builder().url(url)
            .header("Accept", "application/vnd.github+json")
            .header("User-Agent", "Alma-Android/$current")
            .build()
        client.newCall(req).execute().use { r ->
            if (r.code == 404) return null
            if (!r.isSuccessful) throw java.io.IOException("HTTP ${r.code}")
            return JsonValue.parse(r.body?.string() ?: return null)
        }
    }

    /** The launch notice goes up once per version. Returns true the first time. */
    fun takeNotice(release: Release): Boolean {
        if (Defaults.string(NOTICED) == release.version) return false
        Defaults.set(NOTICED, release.version)
        return true
    }

    fun open(release: Release) {
        runCatching {
            Platform.context.startActivity(
                Intent(Intent.ACTION_VIEW, Uri.parse(release.url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        }
    }
}
