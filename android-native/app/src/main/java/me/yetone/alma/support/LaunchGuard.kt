// Breaks a launch crash loop (iOS: Support/LaunchGuard.swift). A launch
// that crashes or hangs before it settles leaves its mark behind; after two
// such launches in a row the next one opens in safe mode: the chat list as
// home instead of Alma's conversation, and no herdr page restored. It stays
// that way for this build until the reader asks to open normally; a new
// build tries normally again, since it may carry the fix.
//
// The crash itself is kept too (CrashLog): written as the process dies, it
// goes into the connection log on the next launch, where Settings →
// Connection log → Export hands it out, and safe mode offers to share it.
// Android has no crash reporting of its own here, so a "crashes on launch
// after the update" was a report with nothing to go on (X: @hobart24928224).

package me.yetone.alma.support

import android.content.Context
import android.content.SharedPreferences
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.io.File
import java.io.PrintWriter
import java.io.StringWriter
import java.time.Instant

object LaunchGuard {
    /** Launches since the last one that settled. */
    private const val UNFINISHED = "launch.unfinished"
    /** The build that went into safe mode. */
    private const val SAFE_BUILD = "launch.safeModeBuild"
    /** Unsettled launches in a row before the next goes safe. */
    const val THRESHOLD = 2
    /** How long the app must stay in the foreground to count as settled. */
    const val SETTLE_MS = 5_000L

    /** The launch page is the chat list, and nothing is restored. */
    var safeMode by mutableStateOf(false)
        private set
    /** A word to the reader about safe mode is due (once per launch). */
    var alertPending by mutableStateOf(false)

    private var begun = false
    private var settled = false
    private val main = Handler(Looper.getMainLooper())
    private val settle = Runnable { markSettled() }

    // Its own file, written with commit(): a crash a moment after launch
    // must still find the count on disk.
    private val prefs: SharedPreferences by lazy { Platform.context.getSharedPreferences("launch", Context.MODE_PRIVATE) }

    /**
     * The reader opened the app: the first activity of this process. Not in
     * Application.onCreate, which also runs for a push or the updater with
     * nothing on screen and would read as a launch that never settled.
     */
    fun begin(build: Long = Platform.versionCode) {
        if (begun) return
        begun = true
        val p = prefs
        val unfinished = p.getInt(UNFINISHED, 0)
        val safeBuild = p.getLong(SAFE_BUILD, -1L).takeIf { it >= 0 }
        val e = p.edit()
        // A new build: it may carry the fix, so try normally again.
        if (safeBuild != null && safeBuild != build) e.remove(SAFE_BUILD)
        val carried = safeBuild == build
        val entering = !carried && unfinished >= THRESHOLD
        val safe = carried || entering
        if (entering) e.putLong(SAFE_BUILD, build)
        e.putInt(UNFINISHED, (if (entering) 0 else unfinished) + 1)
        if (DevFlags.isDevLaunch) {
            // Screenshot runs relaunch the app every few seconds.
            e.remove(SAFE_BUILD).putInt(UNFINISHED, 0)
            e.commit()
            Log.app.info("launch guard: dev launch, off")
            return
        }
        e.commit()
        safeMode = safe
        alertPending = safe
        Log.app.info("launch guard: $unfinished unsettled before, safe mode ${if (safe) (if (entering) "entered" else "kept") else "off"}")
    }

    /** In the foreground: settled once it has stayed so for a while. */
    fun foreground() {
        if (!begun || settled) return
        main.removeCallbacks(settle)
        main.postDelayed(settle, SETTLE_MS)
    }

    /** Left for the background before settling: the reader's doing, not a crash. */
    fun background() {
        main.removeCallbacks(settle)
        if (begun) markSettled()
    }

    private fun markSettled() {
        if (settled) return
        settled = true
        prefs.edit().putInt(UNFINISHED, 0).commit()
        Log.app.info("launch settled")
    }

    /** The reader asks for the normal home. If that crashes again, the next launch is safe again. */
    fun openNormally() {
        Log.app.info("launch guard: leaving safe mode")
        prefs.edit().remove(SAFE_BUILD).putInt(UNFINISHED, THRESHOLD).commit()
        settled = false
        alertPending = false
        safeMode = false
        foreground()
    }
}

/** The last uncaught exception, kept across the process's death. */
object CrashLog {
    private var file: File? = null

    /** The report the last crash left, read once on this launch. */
    var last: String? = null
        private set

    fun install(context: Context) {
        val f = File(context.filesDir, "last-crash.txt")
        file = f
        last = runCatching { f.takeIf { it.exists() }?.readText() }.getOrNull()?.takeIf { it.isNotBlank() }
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, error ->
            runCatching { f.writeText(report(thread, error)) }
            previous?.uncaughtException(thread, error)
        }
    }

    /** Into the connection log, once, after Platform is up. */
    fun carryIntoLog() {
        val text = last ?: return
        Log.app.error("crashed last time:\n$text")
        runCatching { file?.delete() }
    }

    private fun report(thread: Thread, error: Throwable): String {
        val trace = StringWriter().also { error.printStackTrace(PrintWriter(it)) }.toString()
        val device = runCatching { Log.deviceLine }.getOrDefault("Alma ${runCatching { Platform.versionString }.getOrDefault("?")}")
        return "${Instant.now()} · $device · thread ${thread.name}\n${trace.take(16_000)}"
    }
}
