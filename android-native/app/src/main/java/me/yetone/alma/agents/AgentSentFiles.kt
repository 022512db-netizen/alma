// The files an agent sends the user with `alma send file|photo|widget …`
// (electron/herdr/send-skill.ts) show under its steps as the desktop shows
// them (desktop-native/internal/app/hdc_filecards.go, hdcSentCards): a
// picture as a picture, a widget's page drawn as Alma's chat draws
// widgetRenderer, any other file as a card that opens it. The
// computer serves them from GET /api/herdr/sent, and only a path one of the
// pane's own finished `alma send` calls names
// (server-go/internal/herdr/sent.go).

package me.yetone.alma.agents

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.webkit.MimeTypeMap
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.FileChip
import me.yetone.alma.chat.WidgetPlaceholder
import me.yetone.alma.chat.WidgetView
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Theme
import me.yetone.alma.design.pressable
import me.yetone.alma.networking.Backend
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.RemoteImage
import java.io.File

object HerdrSent {
    /** One file an `alma send` gave the user; a widget's is a page to
     *  draw, titled by the words after its path. */
    data class Sent(val path: String, val widget: Boolean = false, val title: String = "")

    /** The files a finished, successful shell call sent the user. */
    fun files(tool: HerdrToolCall?): List<String> = sends(tool).map { it.path }

    /** What a finished, successful shell call sent the user, in order. */
    fun sends(tool: HerdrToolCall?): List<Sent> {
        if (tool == null || !tool.done || tool.isError || tool.name != "Bash") return emptyList()
        return sends(tool.string("command") ?: return emptyList())
    }

    fun files(cmd: String): List<String> = sends(cmd).map { it.path }

    private val kinds = setOf("file", "document", "doc", "photo", "image", "audio", "music", "video", "widget")
    private val ops = setOf("&&", "||", ";", "|")

    /**
     * The files a shell command sends with `alma send file|photo …`, in
     * order: absolute paths, and `~/…` ones as written (the computer
     * expands them). Reads a command as SentFiles does on the computer.
     */
    fun sends(cmd: String): List<Sent> {
        if (!cmd.contains("send")) return emptyList()
        val words = shellWords(cmd)
        val out = ArrayList<Sent>()
        var i = 0
        while (i + 2 < words.size) {
            val w = words[i]
            val at = i
            i++
            if ((w != "alma" && !w.endsWith("/alma")) || words[at + 1] != "send") continue
            if (at > 0 && words[at - 1] !in ops) continue // a command, not a word of another's
            if (words[at + 2] !in kinds) continue
            val widget = words[at + 2] == "widget"
            var j = at + 3
            while (j < words.size) {
                val a = words[j]
                if (a in ops) break
                if (a == "--chat" || a == "--thread" || a == "--text") {
                    j += 2
                    continue
                }
                val path = when {
                    a.startsWith("~/") -> a
                    a.startsWith("/") -> clean(a)
                    else -> break
                }
                val title = if (widget) words.drop(j + 1).takeWhile { it !in ops }.joinToString(" ") else ""
                out.add(Sent(path, widget, title))
                break
            }
        }
        return out
    }

    /** filepath.Clean for an absolute path. */
    internal fun clean(p: String): String {
        val out = ArrayList<String>()
        for (seg in p.split('/')) when (seg) {
            "", "." -> {}
            ".." -> if (out.isNotEmpty()) out.removeAt(out.size - 1)
            else -> out.add(seg)
        }
        return "/" + out.joinToString("/")
    }

    /** Splits a command line as a shell would its words: quotes and
     *  backslashes, with && || ; | and newlines words of their own. */
    fun shellWords(s: String): List<String> {
        val words = ArrayList<String>()
        val b = StringBuilder()
        var inWord = false
        fun flush() {
            if (inWord) {
                words.add(b.toString())
                b.setLength(0)
                inWord = false
            }
        }
        var i = 0
        while (i < s.length) {
            val r = s[i]
            when {
                r == '\'' -> {
                    inWord = true
                    i++
                    while (i < s.length && s[i] != '\'') { b.append(s[i]); i++ }
                }
                r == '"' -> {
                    inWord = true
                    i++
                    while (i < s.length && s[i] != '"') {
                        if (s[i] == '\\' && i + 1 < s.length && s[i + 1] in "\"\\$`") i++
                        b.append(s[i])
                        i++
                    }
                }
                r == '\\' && i + 1 < s.length -> {
                    i++
                    if (s[i] != '\n') {
                        inWord = true
                        b.append(s[i])
                    }
                }
                r == ' ' || r == '\t' -> flush()
                r == '\n' || r == ';' -> {
                    flush()
                    words.add(";")
                }
                r == '&' || r == '|' -> {
                    flush()
                    if (i + 1 < s.length && s[i + 1] == r) {
                        words.add("$r$r")
                        i++
                    } else {
                        words.add(r.toString())
                    }
                }
                else -> {
                    inWord = true
                    b.append(r)
                }
            }
            i++
        }
        flush()
        return words
    }

    fun name(path: String): String = path.trimEnd('/').substringAfterLast('/').takeUnless { it.isEmpty() || it == "." || it == ".." } ?: "file"

    fun isImage(path: String): Boolean = name(path).substringAfterLast('.', "").lowercase() in HerdrMedia.extensions

    fun url(pane: String, path: String): String = "/api/herdr/sent?pane=" + queryEncode(pane) + "&path=" + queryEncode(path)

    /** The file under its own name in the app's cache, where the
     *  FileProvider hands it to other apps (xml/workspace_file_paths). */
    suspend fun download(context: Context, backend: Backend, pane: String, path: String): File =
        downloadFrom(context, backend, url(pane, path), path)

    /** A file the computer serves at `route` (a herdr send, or a file a
     *  reply hands over in metadata.endResources), saved as [download]. */
    suspend fun downloadFrom(context: Context, backend: Backend, route: String, path: String): File {
        val (head, body) = backend.stream("GET", route)
        if (head.status !in 200..299) {
            val text = runCatching { body.readAll() }.getOrNull()
            throw AgentError(failure(head.status, text?.let { JsonValue.parse(it) }?.get("error")?.string))
        }
        val dir = File(context.cacheDir, "share/sent/" + Integer.toHexString(path.hashCode()))
        val file = File(dir, name(path))
        val tmp = File(dir, ".${file.name}.part")
        try {
            withContext(Dispatchers.IO) {
                dir.mkdirs()
                tmp.outputStream().use { out -> for (chunk in body.chunks) out.write(chunk) }
                if (!tmp.renameTo(file)) {
                    tmp.copyTo(file, overwrite = true)
                    tmp.delete()
                }
            }
        } catch (e: Throwable) {
            body.cancel()
            tmp.delete()
            throw e
        }
        return file
    }

    /** What a card says when the computer won't hand the file over. */
    internal fun failure(status: Int, error: String?): String = when {
        // An older Alma's catch-all.
        status == 404 && error == "Route not found" -> "Update Alma on your computer to do this from here."
        status == 404 -> "No longer on the computer"
        status == 413 -> "Too large to open here"
        else -> "Couldn't open"
    }

    /** Opens the file in the app that views its kind; with none, the share sheet. */
    fun open(context: Context, file: File) {
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.files", file)
        val type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(file.extension.lowercase()) ?: "application/octet-stream"
        val view = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, type)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        try {
            context.startActivity(view)
        } catch (_: ActivityNotFoundException) {
            val send = Intent(Intent.ACTION_SEND).apply {
                this.type = type
                putExtra(Intent.EXTRA_STREAM, uri)
                clipData = ClipData.newRawUri(file.name, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            context.startActivity(Intent.createChooser(send, null).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
    }
}

/** Under a group of steps, the files its calls sent: pictures as
 *  pictures, widgets drawn, other files as cards. */
@Composable
fun AgentSentFiles(sent: List<HerdrSent.Sent>) {
    val pane = LocalHerdrPaneID.current ?: return
    val images = sent.filter { !it.widget && HerdrSent.isImage(it.path) }.map { it.path }
    val others = sent.filter { it.widget || !HerdrSent.isImage(it.path) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (images.isNotEmpty()) {
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                images.forEach { key(it) { RemoteImage(HerdrSent.url(pane, it), 200.dp) } }
            }
        }
        others.forEach {
            key(it.path) {
                if (it.widget) AgentSentWidget(pane, it.path, it.title)
                else SentFileCard(HerdrSent.url(pane, it.path), it.path)
            }
        }
    }
}

/** Pages as last fetched, so a row scrolled back shows at once. */
private val sentPages = HashMap<String, String>()

/**
 * A page the agent sent with `alma send widget`, brought over from the
 * computer and drawn as Alma's chat draws a widgetRenderer call. Its
 * sendPrompt goes to the pane's agent. A page that can't be had or drawn
 * stays a file card.
 */
@Composable
fun AgentSentWidget(pane: String, path: String, title: String) {
    val app = LocalApp.current
    // The pane's own computer, which may not be the one on screen.
    val computer = LocalHerdrComputer.current
    val sendPrompt = LocalHerdrSendPrompt.current
    val route = HerdrSent.url(pane, path)
    var html by remember(route) { mutableStateOf(sentPages[route]) }
    var asFile by remember(route) { mutableStateOf(false) }
    LaunchedEffect(route) {
        val backend = app?.backend(computer) ?: return@LaunchedEffect
        // Fetched again each time it shows: the chat shows what the file holds now.
        try {
            val r = backend.get(route)
            val page = if (r.isOK) r.body.toString(Charsets.UTF_8) else ""
            if (page.isEmpty()) {
                if (html == null) asFile = true
                return@LaunchedEffect
            }
            sentPages[route] = page
            html = page
        } catch (e: CancellationException) {
            throw e
        } catch (_: Throwable) {
            if (html == null) asFile = true
        }
    }
    if (asFile) {
        SentFileCard(route, path)
        return
    }
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (title.isNotEmpty()) {
            Text(title, style = IosFont.footnote.copy(fontWeight = FontWeight.Medium), color = Theme.Text.secondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        val page = html
        if (page == null) WidgetPlaceholder()
        else WidgetView(null, page, onPrompt = sendPrompt) { SentFileCard(route, path) }
    }
}

/** One sent file: a tap fetches it from the computer (`route`) and opens it. */
@Composable
fun SentFileCard(route: String, path: String, title: String? = null, about: String? = null) {
    val app = LocalApp.current
    val computer = LocalHerdrComputer.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember(route) { mutableStateOf(false) }
    var error by remember(route) { mutableStateOf<String?>(null) }
    val name = title ?: HerdrSent.name(path)
    FileChip(
        name, "",
        Modifier.semantics { contentDescription = name }.pressable(enabled = !busy) {
            val backend = app?.backend(computer)
            if (backend == null) {
                error = "Couldn't open"
                Haptics.notify(Haptics.Notify.Error)
                return@pressable
            }
            busy = true
            error = null
            scope.launch {
                try {
                    HerdrSent.open(context, HerdrSent.downloadFrom(context, backend, route, path))
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Throwable) {
                    error = if (e is AgentError) e.message else ErrorText.of(e, "Couldn't open")
                    Haptics.notify(Haptics.Notify.Error)
                }
                busy = false
            }
        },
        detail = error ?: about,
        busy = busy,
    )
}
