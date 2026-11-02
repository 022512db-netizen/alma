// Unified logging, the port of Support/Log.swift. Every line goes to
// logcat, an in-app ring buffer that Settings → Connection log shows, and a
// small file that survives a relaunch.

package me.yetone.alma.support

import android.os.Build
import android.util.Log as ALog
import java.io.File
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.UUID
import java.util.concurrent.Executors

object Log {
    val relay = LogChannel("relay")
    val socket = LogChannel("socket")
    val chat = LogChannel("chat")
    val app = LogChannel("app")
    val view = LogChannel("view")

    val deviceLine: String
        get() {
            val m = Platform.context.resources.displayMetrics
            return "Alma ${Platform.versionString} · ${Build.MANUFACTURER} ${Build.MODEL} Android ${Build.VERSION.RELEASE} · ${(m.widthPixels / m.density).toInt()}×${(m.heightPixels / m.density).toInt()}@${"%.1f".format(m.density)}x"
        }
}

class LogChannel(val category: String) {
    fun info(message: String) {
        ALog.i("Alma.$category", message)
        LogStore.append(LogEntry(LogEntry.Level.Info, category, message))
    }

    fun error(message: String) {
        ALog.e("Alma.$category", message)
        LogStore.append(LogEntry(LogEntry.Level.Error, category, message))
    }

    fun debug(message: String) {
        ALog.d("Alma.$category", message)
    }
}

data class LogEntry(
    val level: Level,
    val category: String,
    val message: String,
    val at: Instant = Instant.now(),
    val id: String = UUID.randomUUID().toString(),
) {
    enum class Level { Info, Error }
}

object LogStore {
    private val lock = Any()
    private val entries = ArrayList<LogEntry>()
    private const val CAPACITY = 600
    private const val CARRIED = 300
    private val io = Executors.newSingleThreadExecutor()
    private val file: File by lazy { File(Platform.context.cacheDir, "connection.log") }
    @Volatile private var restored = false

    val stamp: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm:ss.SSS").withZone(ZoneId.systemDefault())

    private fun ensureRestored() {
        if (restored) return
        synchronized(lock) {
            if (restored) return
            restored = true
            restore()
        }
    }

    fun append(e: LogEntry) {
        ensureRestored()
        synchronized(lock) {
            entries.add(e)
            if (entries.size > CAPACITY) entries.subList(0, entries.size - CAPACITY).clear()
        }
        val line = serialize(e)
        io.execute { runCatching { file.appendText(line + "\n") } }
    }

    fun snapshot(): List<LogEntry> {
        ensureRestored()
        return synchronized(lock) { entries.toList() }
    }

    fun clear() {
        synchronized(lock) { entries.clear() }
        io.execute { runCatching { file.writeText("") } }
    }

    fun text(): String = snapshot().joinToString("\n") {
        "${stamp.format(it.at)} [${it.category}] ${if (it.level == LogEntry.Level.Error) "ERROR " else ""}${it.message}"
    }

    private fun serialize(e: LogEntry): String {
        val msg = e.message.replace("\n", "⏎")
        return "${Iso.format(e.at)}\t${if (e.level == LogEntry.Level.Error) "E" else "I"}\t${e.category}\t$msg"
    }

    private fun parse(line: String): LogEntry? {
        val f = line.split("\t", limit = 4)
        if (f.size != 4) return null
        val at = Iso.parse(f[0]) ?: return null
        return LogEntry(if (f[1] == "E") LogEntry.Level.Error else LogEntry.Level.Info, f[2], f[3], at)
    }

    private fun restore() {
        val previous = runCatching { file.readLines().takeLast(CARRIED).mapNotNull { parse(it) } }.getOrDefault(emptyList())
        entries.addAll(previous)
        runCatching { file.writeText(previous.joinToString("") { serialize(it) + "\n" }) }
        if (previous.isNotEmpty()) {
            val gap = java.time.Duration.between(previous.last().at, Instant.now()).seconds
            val e = LogEntry(LogEntry.Level.Info, "app", "— relaunch (${gap}s after the last line above) —")
            entries.add(e)
            io.execute { runCatching { file.appendText(serialize(e) + "\n") } }
        }
    }
}
