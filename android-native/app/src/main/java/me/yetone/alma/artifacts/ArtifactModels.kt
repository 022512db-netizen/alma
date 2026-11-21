// Wire models for the workspace panel: the file tree, one file's content,
// and the writes an agent made during a thread.

package me.yetone.alma.artifacts

import java.time.Instant
import me.yetone.alma.chat.ChatThread
import me.yetone.alma.support.Iso
import me.yetone.alma.support.JsonValue

data class FileNode(
    val name: String,
    /** Relative to the workspace root, forward slashes. */
    val path: String,
    val isDirectory: Boolean,
    val size: Int?,
    val modifiedAt: Instant?,
    val children: List<FileNode>,
) {
    val id: String get() = path

    companion object {
        fun from(json: JsonValue): FileNode? {
            val name = json["name"]?.string ?: return null
            val path = json["path"]?.string ?: return null
            return FileNode(
                name = name,
                path = path,
                isDirectory = json["type"]?.string == "directory",
                size = json["size"]?.int,
                modifiedAt = Iso.parse(json["modifiedAt"]?.string),
                children = sorted((json["children"]?.array ?: emptyList()).mapNotNull { from(it) }),
            )
        }

        /** Folders first, then Finder-style name order. */
        fun sorted(nodes: List<FileNode>): List<FileNode> =
            nodes.sortedWith { a, b ->
                if (a.isDirectory != b.isDirectory) (if (a.isDirectory) -1 else 1)
                else localizedStandardCompare(a.name, b.name)
            }

        /** Depth-first lookup by relative path. */
        fun find(path: String, nodes: List<FileNode>): FileNode? {
            for (n in nodes) {
                if (n.path == path) return n
                if (n.isDirectory && path.startsWith(n.path + "/")) find(path, n.children)?.let { return it }
            }
            return null
        }
    }
}

/** Finder's order (`localizedStandardCompare`): case-insensitive, with runs
 *  of digits compared by value. */
internal fun localizedStandardCompare(a: String, b: String): Int {
    var i = 0
    var j = 0
    while (i < a.length && j < b.length) {
        val ca = a[i]
        val cb = b[j]
        if (ca.isDigit() && cb.isDigit()) {
            var ie = i
            while (ie < a.length && a[ie].isDigit()) ie++
            var je = j
            while (je < b.length && b[je].isDigit()) je++
            val na = a.substring(i, ie).trimStart('0')
            val nb = b.substring(j, je).trimStart('0')
            if (na.length != nb.length) return na.length - nb.length
            val c = na.compareTo(nb)
            if (c != 0) return c
            i = ie
            j = je
        } else {
            val c = java.text.Collator.getInstance().apply { strength = java.text.Collator.SECONDARY }
                .compare(ca.toString(), cb.toString())
            if (c != 0) return c
            i++
            j++
        }
    }
    return (a.length - i) - (b.length - j)
}

data class FileContent(
    var content: String,
    var language: String,
    var size: Int,
    var tooLarge: Boolean,
    var truncated: Boolean,
) {
    companion object {
        fun from(json: JsonValue): FileContent {
            val content = json["content"]?.string ?: ""
            return FileContent(
                content = content,
                language = json["language"]?.string ?: "",
                size = json["size"]?.int ?: content.toByteArray(Charsets.UTF_8).size,
                tooLarge = json["tooLarge"]?.bool ?: false,
                truncated = json["truncated"]?.bool ?: false,
            )
        }
    }
}

/** One Write or Edit the agent made, from GET /api/threads/:id/file-writes. */
data class FileWrite(
    val id: String,
    /** Absolute path on the Mac. */
    val filePath: String,
    val kind: Kind,
    val timestamp: Instant,
) {
    sealed class Kind {
        data class Write(val content: String, val previous: String?) : Kind()
        data class Edit(val old: String, val new: String, val replaceAll: Boolean) : Kind()
    }

    val isEdit: Boolean get() = kind is Kind.Edit

    /** Lines added / removed by this one change. */
    val counts: LineDiff.Counts
        get() = when (val k = kind) {
            is Kind.Write -> k.previous?.let { LineDiff.counts(it, k.content) } ?: LineDiff.Counts(LineDiff.lines(k.content).size, 0)
            is Kind.Edit -> LineDiff.counts(k.old, k.new)
        }

    companion object {
        fun from(json: JsonValue, index: Int): FileWrite? {
            val p = json["filePath"]?.string ?: return null
            val type = json["type"]?.string ?: return null
            val kind = when (type) {
                "write" -> Kind.Write(json["content"]?.string ?: "", json["previousContent"]?.string)
                "edit" -> Kind.Edit(json["oldString"]?.string ?: "", json["newString"]?.string ?: "", json["replaceAll"]?.bool ?: false)
                else -> return null
            }
            return FileWrite(
                id = (json["toolCallId"]?.string ?: "") + "#$index",
                filePath = p,
                kind = kind,
                timestamp = Iso.parse(json["timestamp"]?.string) ?: Instant.now(),
            )
        }
    }
}

data class DiffStats(
    var additions: Int,
    var deletions: Int,
    var filesChanged: Int,
) {
    companion object {
        fun from(json: JsonValue) = DiffStats(
            additions = json["additions"]?.int ?: 0,
            deletions = json["deletions"]?.int ?: 0,
            filesChanged = json["filesChanged"]?.int ?: 0,
        )
    }
}

/** Every change to one path, oldest first. */
class FileChangeGroup(
    val filePath: String,
    /** Path inside the workspace when the file lives there, else null. */
    val relativePath: String?,
    val writes: List<FileWrite>,
    val added: Int,
    val removed: Int,
) {
    val id: String get() = filePath
    val name: String get() = filePath.substringAfterLast('/')
    /** Folder shown under the name: relative when possible, else the
     *  absolute folder. */
    val folder: String
        get() {
            val p = relativePath ?: filePath
            val trimmed = p.trimEnd('/')
            val slash = trimmed.lastIndexOf('/')
            return when {
                slash < 0 -> ""
                slash == 0 -> "/"
                else -> trimmed.substring(0, slash)
            }
        }
    val lastChangedAt: Instant get() = writes.lastOrNull()?.timestamp ?: Instant.now()

    override fun equals(other: Any?): Boolean =
        other is FileChangeGroup && filePath == other.filePath && writes.map { it.id } == other.writes.map { it.id }

    override fun hashCode(): Int = 31 * filePath.hashCode() + writes.size

    companion object {
        fun group(writes: List<FileWrite>, workspacePath: String?): List<FileChangeGroup> {
            val order = ArrayList<String>()
            val byPath = LinkedHashMap<String, MutableList<FileWrite>>()
            for (w in writes) {
                if (byPath[w.filePath] == null) order.add(w.filePath)
                byPath.getOrPut(w.filePath) { mutableListOf() }.add(w)
            }
            val root = workspacePath?.let { if (it.endsWith("/")) it else "$it/" }
            return order.map { p ->
                val ws = byPath[p] ?: emptyList<FileWrite>()
                val rel = root?.let { if (p.startsWith(it)) p.drop(it.length) else null }
                var added = 0
                var removed = 0
                for (w in ws) { val n = w.counts; added += n.added; removed += n.removed }
                FileChangeGroup(p, rel, ws, added, removed)
            }
                // Most recently touched first, like the desktop Changes list.
                .sortedByDescending { it.lastChangedAt }
        }
    }
}

/** Where the workspace navigation stack can go. */
sealed class WorkspaceRoute {
    data class Folder(val path: String) : WorkspaceRoute()
    data class File(val path: String) : WorkspaceRoute()
    data class Changes(val path: String) : WorkspaceRoute()
}

/** Icons and grouping by file name, shared by the tree and the change list. */
enum class FileKind {
    Folder, Code, Markdown, Image, Data, Style, Text, Other;

    val symbol: String
        get() = when (this) {
            Folder -> "folder.fill"
            Code -> "chevron.left.forwardslash.chevron.right"
            Markdown -> "text.alignleft"
            Image -> "photo"
            Data -> "curlybraces"
            Style -> "paintbrush"
            Text -> "doc.text"
            Other -> "doc"
        }

    companion object {
        val imageExtensions = setOf("png", "jpg", "jpeg", "gif", "webp", "heic", "heif", "bmp", "tiff", "tif")
        val codeExtensions = setOf("swift", "ts", "tsx", "js", "jsx", "mjs", "cjs", "py", "rb", "go", "rs", "java", "kt", "c", "cc", "cpp", "h", "hpp", "m", "mm", "cs", "php", "sh", "zsh", "bash", "fish", "lua", "sql", "html", "vue", "svelte", "dart", "scala", "ex", "exs", "zig")
        val dataExtensions = setOf("json", "yaml", "yml", "toml", "xml", "plist", "csv", "lock", "env", "ini", "cfg")

        /** `NSString.pathExtension`: after the last dot of the last component,
         *  empty for none or a leading-dot-only name. */
        fun pathExtension(name: String): String {
            val last = name.substringAfterLast('/')
            val dot = last.lastIndexOf('.')
            return if (dot <= 0) "" else last.substring(dot + 1)
        }

        fun of(name: String, isDirectory: Boolean): FileKind {
            if (isDirectory) return Folder
            val ext = pathExtension(name).lowercase()
            if (ext in imageExtensions || ext == "svg") return Image
            if (ext == "md" || ext == "markdown" || ext == "mdx") return Markdown
            if (ext in codeExtensions) return Code
            if (ext in dataExtensions) return Data
            if (ext == "css" || ext == "scss" || ext == "less") return Style
            if (ext == "txt" || ext == "log" || ext.isEmpty()) return Text
            return Other
        }

        fun isImage(name: String): Boolean = pathExtension(name).lowercase() in imageExtensions
        fun isMarkdown(name: String): Boolean = of(name, false) == Markdown
        fun isHTML(name: String): Boolean = pathExtension(name).lowercase().let { it == "html" || it == "htm" }
        fun isSVG(name: String): Boolean = pathExtension(name).lowercase() == "svg"
        /** Files shown as a page (WebView), with their source one tap away. */
        fun isPage(name: String): Boolean = isHTML(name) || isSVG(name)

        /** Binary documents the phone renders natively (PdfRenderer / a viewer app). */
        val documentExtensions = setOf("pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "key", "pages", "numbers", "rtf")
        fun isDocument(name: String): Boolean = pathExtension(name).lowercase() in documentExtensions
        fun isPDF(name: String): Boolean = pathExtension(name).lowercase() == "pdf"
    }
}

/** The workspace the desktop artifact sidebar would show for this thread. */
val ChatThread.artifactWorkspace: String?
    get() {
        val a = artifactWorkspaceId
        if (enableArtifacts && !a.isNullOrEmpty()) return a
        return workspaceId
    }

/** Links in a reply that name a file of the workspace rather than a web page. */
object WorkspaceLinks {
    private val scheme = Regex("^[A-Za-z][A-Za-z0-9+.-]*:")

    fun relativePath(link: String, workspacePath: String?): String? {
        var p = link.trim()
        if (p.isEmpty() || p.startsWith("#")) return null
        if (p.startsWith("file://", ignoreCase = true)) p = p.substring(7).let { if (it.startsWith("localhost/")) it.substring(9) else it }
        else if (scheme.containsMatchIn(p)) return null
        p = p.substringBefore('#').substringBefore('?')
        p = runCatching { java.net.URLDecoder.decode(p.replace("+", "%2B"), "UTF-8") }.getOrDefault(p)
        if (p.isEmpty()) return null
        if (p.startsWith("/")) {
            val root = workspacePath?.trimEnd('/')?.takeIf { it.isNotEmpty() } ?: return null
            if (!p.startsWith("$root/")) return null
            p = p.substring(root.length + 1)
        }
        while (p.startsWith("./")) p = p.substring(2)
        p = p.trimEnd('/')
        if (p.isEmpty() || p.split('/').any { it == ".." || it == "." || it.isEmpty() }) return null
        return p
    }
}
