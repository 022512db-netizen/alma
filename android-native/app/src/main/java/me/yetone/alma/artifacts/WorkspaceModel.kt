// State behind the workspace panel for one thread: the file tree, the
// agent's writes, and a live socket that keeps both fresh while the panel
// is open. Created with the ThreadModel so the panel remembers where the
// reader was between opens.

package me.yetone.alma.artifacts

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.yetone.alma.app.AppModel
import me.yetone.alma.chat.Workspace
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.ApiError
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.ThreadEvent
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.JsonValue

class WorkspaceModel(threadId: String, private val app: AppModel, private val pairingId: String? = app.pairing?.id) : TerminalSource {
    var threadId: String by mutableStateOf(threadId)
        private set

    override var workspaceId: String? by mutableStateOf(null)
        private set
    var workspace: Workspace? by mutableStateOf(null)
        private set
    /** The thread has no workspace, or the Mac no longer knows it. */
    override var workspaceMissing by mutableStateOf(false)
        private set

    var files: List<FileNode> by mutableStateOf(emptyList())
        private set
    var filesLoaded by mutableStateOf(false)
        private set
    var filesError: String? by mutableStateOf(null)
        private set

    var writes: List<FileWrite> by mutableStateOf(emptyList())
        private set
    var stats: DiffStats? by mutableStateOf(null)
        private set
    var changesLoaded by mutableStateOf(false)
        private set

    /** Bumped per relative path on every file_change so an open preview reloads. */
    var fileVersions: Map<String, Int> by mutableStateOf(emptyMap())
        private set

    private var _showHidden by mutableStateOf(Defaults.bool("workspace.showHidden"))
    var showHidden: Boolean
        get() = _showHidden
        set(value) {
            if (_showHidden == value) return
            _showHidden = value
            Defaults.set("workspace.showHidden", value)
            app.scope.launch { sendHiddenPreference(); loadFiles() }
        }

    private var socket: BackendSocket? = null
    private var socketLoop: Job? = null
    private var connectedFor: String? = null

    /** The Mac's in-app browser for this thread, streamed live (Browser tab). */
    val browser: BrowserLiveModel = BrowserLiveModel(app)
    /** The Mac's whole desktop, streamed live and driven from here (Screen tab,
     *  and the floating thumbnail over the chat while the agent uses the Mac). */
    val screen: ScreenLiveModel = ScreenLiveModel(app)

    /** The Mac's terminals for this thread (Terminal tab); each one is a PTY
     *  on the Mac that the phone mirrors over `/ws/terminal/<id>`. */
    override var terminals: List<TerminalSessionInfo> by mutableStateOf(emptyList())
        private set
    override var terminalsLoaded by mutableStateOf(false)
        private set
    override var activeTerminalId: String? by mutableStateOf(null)
    override val activeTerminal: TerminalSessionInfo?
        get() = terminals.firstOrNull { it.id == activeTerminalId } ?: terminals.lastOrNull()

    /** A draft chat's server row landed under a different id. */
    fun rebind(threadId: String) { this.threadId = threadId }

    /** Its computer's connection, while that computer is on screen. */
    override val api: AlmaApi? get() = app.apiFor(pairingId)

    /** Grouped once per change of [writes] or the workspace's path, not on
     *  every read (the sheet's tab label and each tool row read it). */
    val groups: List<FileChangeGroup>
        get() {
            val w = writes
            val root = workspace?.path
            groupsCache?.let { (kw, kr, g) -> if (kw === w && kr == root) return g }
            return FileChangeGroup.group(w, root).also { groupsCache = Triple(w, root, it) }
        }
    private var groupsCache: Triple<List<FileWrite>, String?, List<FileChangeGroup>>? = null
    val hasChanges: Boolean get() = writes.isNotEmpty()

    /** Set by a tool row in the chat; ChatView presents the panel and the
     *  sheet navigates there, then clears it. */
    var openRequest: WorkspaceRoute? by mutableStateOf(null)

    /** Set from outside the chat (the Personal home's header): ChatView
     *  presents the panel as it is, then clears it. */
    var sheetRequested: Boolean by mutableStateOf(false)

    /** Whether this thread wrote the file at an absolute path. */
    fun hasWrites(absolutePath: String): Boolean = writes.any { it.filePath == absolutePath }

    /** Opens a workspace HTML page in the computer's Alma browser (the
     *  Browser tab), served from the workspace's folder so its relative
     *  scripts, styles and images load as on the desktop. */
    suspend fun openPageInBrowser(path: String) {
        val api = this.api ?: throw ApiError(0, "No workspace")
        val id = workspaceId ?: throw ApiError(0, "No workspace")
        browser.open(api.startStaticPreview(id, path))
    }

    /**
     * Where a tap on a finished Write/Edit of [absolutePath] lands: a page
     * (HTML, SVG) inside the workspace opens rendered, as the desktop
     * preview shows it; anything else opens its diff. Null when the panel
     * doesn't know the write.
     */
    fun routeForWrite(absolutePath: String): WorkspaceRoute? {
        if (!hasWrites(absolutePath)) return null
        val rel = groups.firstOrNull { it.filePath == absolutePath }?.relativePath
        if (rel != null && workspaceId != null && FileKind.isPage(rel)) return WorkspaceRoute.File(rel)
        return WorkspaceRoute.Changes(absolutePath)
    }

    /**
     * The file a link in a reply points at (`index.html`, `./site/index.html`,
     * `src/app.ts:12`, `file:///…/index.html`, an absolute path), matched
     * against the workspace's tree when it is loaded; an absolute path
     * outside the workspace comes back as is. Null for a web link.
     */
    fun linkedFile(link: String): String? =
        WorkspaceLinks.resolve(link, workspace?.path, if (filesLoaded && files.isNotEmpty()) WorkspaceLinks.paths(files) else null)

    /**
     * Opens the file [link] names in the panel; false for a web link. A
     * relative name the loaded tree doesn't hold is looked up in the whole
     * tree (hidden folders too) first, as the desktop does on a miss.
     */
    fun openLink(link: String): Boolean {
        val target = linkedFile(link) ?: return false
        val loaded = if (filesLoaded) WorkspaceLinks.paths(files) else emptyList()
        if (WorkspaceLinks.isAbsolute(target) || target in loaded) {
            openRequest = WorkspaceRoute.File(target)
            return true
        }
        val api = this.api
        val id = workspaceId
        app.scope.launch {
            val tree = if (api == null || id == null) null else try {
                WorkspaceLinks.paths(api.workspaceFiles(id, true))
            } catch (e: CancellationException) { throw e } catch (_: Throwable) { null }
            if (id != workspaceId) return@launch
            openRequest = WorkspaceRoute.File(tree?.let { WorkspaceLinks.match(target, it) } ?: target)
        }
        return true
    }

    /** Point the panel at a workspace; a null id means "no project". */
    fun bind(workspaceId: String?) {
        if (workspaceId == this.workspaceId) return
        this.workspaceId = workspaceId
        workspace = null
        files = emptyList()
        filesLoaded = false
        filesError = null
        workspaceMissing = workspaceId == null
        terminals = emptyList()
        terminalsLoaded = false
        activeTerminalId = null
        if (connectedFor != null) { disconnect(); connect() }
    }

    // MARK: - Terminals

    override suspend fun loadTerminals() {
        val api = this.api
        if (api == null || workspaceId == null) { terminalsLoaded = true; return }
        val list = try { api.terminalSessions(threadId) } catch (e: CancellationException) { throw e } catch (_: Throwable) { null }
        if (list != null) {
            terminals = list
            if (activeTerminalId == null || list.none { it.id == activeTerminalId }) {
                activeTerminalId = list.lastOrNull()?.id
            }
        }
        terminalsLoaded = true
    }

    /** Opens a PTY on the Mac (in this workspace) and shows it, on both ends. */
    override suspend fun createTerminal() {
        val api = this.api ?: return
        val wsId = workspaceId ?: return
        val name = "Terminal ${terminals.size + 1}"
        val id = try { api.createTerminal(wsId, threadId, name) } catch (e: CancellationException) { throw e } catch (_: Throwable) { null }
        if (id != null) {
            activeTerminalId = id
            loadTerminals()
        }
    }

    /** Kills the Mac's PTY; the terminal_closed broadcast drops it everywhere. */
    override suspend fun closeTerminal(id: String) {
        val api = this.api ?: return
        try { api.killTerminal(id) } catch (e: CancellationException) { throw e } catch (_: Throwable) {}
        removeTerminal(id)
    }

    private fun removeTerminal(id: String) {
        if (terminals.none { it.id == id }) return
        terminals = terminals.filter { it.id != id }
        if (activeTerminalId == id) activeTerminalId = terminals.lastOrNull()?.id
    }

    /** terminal_created / terminal_closed for this thread (routed by ThreadModel). */
    fun handleTerminalEvent(e: ThreadEvent) {
        when (e.type) {
            "terminal_created" -> {
                // The listing carries the PTY's grid; the event does not.
                e.data["sessionId"]?.string?.let { activeTerminalId = it }
                app.scope.launch { loadTerminals() }
            }
            "terminal_closed" -> e.data["sessionId"]?.string?.let { removeTerminal(it) }
        }
    }

    suspend fun loadAll() {
        coroutineScope {
            val w = async { loadWorkspace() }
            val f = async { loadFiles() }
            val c = async { loadChanges() }
            val t = async { loadTerminals() }
            w.await(); f.await(); c.await(); t.await()
        }
    }

    suspend fun loadWorkspace() {
        val api = this.api
        val id = workspaceId
        if (api == null || id == null) { workspaceMissing = true; return }
        try {
            workspace = api.workspace(id)
            workspaceMissing = false
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            if ((e as? ApiError)?.status == 404) workspaceMissing = true
        }
    }

    suspend fun loadFiles() {
        val id = workspaceId
        if (id == null) { filesLoaded = true; return }
        // No link to the Mac yet: say so, rather than show the project as empty.
        val api = this.api
        if (api == null) {
            if (files.isEmpty()) filesError = "Not connected to your computer."
            filesLoaded = true
            return
        }
        try {
            files = api.workspaceFiles(id, showHidden)
            filesError = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (files.isEmpty()) filesError = me.yetone.alma.support.ErrorText.of(e, e.toString())
        }
        filesLoaded = true
    }

    suspend fun loadChanges() {
        val api = this.api ?: return
        val tid = threadId
        coroutineScope {
            val w = async { try { api.threadFileWrites(tid) } catch (e: CancellationException) { throw e } catch (_: Throwable) { null } }
            val s = async { try { api.threadDiffStats(tid) } catch (e: CancellationException) { throw e } catch (_: Throwable) { null } }
            w.await()?.let { writes = it }
            s.await()?.let { stats = it }
        }
        changesLoaded = true
    }

    fun node(path: String): FileNode? = FileNode.find(path, files)

    fun children(path: String?): List<FileNode> {
        if (path.isNullOrEmpty()) return files
        return node(path)?.children ?: emptyList()
    }

    // MARK: - Live updates

    fun connect() {
        val id = workspaceId ?: return
        if (connectedFor == id) return
        val backend = this.api?.backend ?: return
        connectedFor = id
        socketLoop = app.scope.launch {
            try {
                val s = backend.socket("/ws/workspace/$id")
                socket = s
                if (showHidden) sendHiddenPreference()
                for (m in s.messages) {
                    val text = (m as? SocketMessage.Text)?.text ?: continue
                    // file_tree_sync carries the whole tree: parse and build it
                    // off the main thread, then only swap it in there.
                    val event = withContext(Dispatchers.Default) { parse(text) } ?: continue
                    handle(event)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Throwable) {
                // The panel still works from plain fetches; pull-to-refresh covers it.
            }
            if (connectedFor == id) connectedFor = null
        }
    }

    fun disconnect() {
        socketLoop?.cancel()
        socketLoop = null
        socket?.let { s -> app.scope.launch { try { s.close() } catch (_: Throwable) {} } }
        socket = null
        connectedFor = null
    }

    private suspend fun sendHiddenPreference() {
        val socket = socket ?: return
        val msg = JsonValue.of("type" to "set_show_hidden_files", "showHiddenFiles" to showHidden)
        try { socket.send(msg.text) } catch (e: CancellationException) { throw e } catch (_: Throwable) {}
    }

    /**
     * The file's size and modification time from the tree, which name its
     * bytes for the disk cache. Null once the computer said it changed since
     * the tree came (the tree may not have caught up) or when it didn't say:
     * then it is fetched.
     */
    fun cacheVersion(path: String): String? {
        if (fileVersions[path] != null) return null
        val node = FileNode.find(path, files) ?: return null
        if (node.isDirectory) return null
        val size = node.size ?: return null
        val modified = node.modifiedAt ?: return null
        return "$size@${modified.toEpochMilli()}"
    }

    private sealed class SocketEvent {
        class Tree(val files: List<FileNode>) : SocketEvent()
        class Changed(val path: String) : SocketEvent()
    }

    private fun parse(text: String): SocketEvent? {
        val json = JsonValue.parse(text) ?: return null
        return when (json["type"]?.string) {
            "file_tree_sync" -> SocketEvent.Tree(FileNode.sorted((json["files"]?.array ?: emptyList()).mapNotNull { FileNode.from(it) }))
            "file_change" -> json["path"]?.string?.let(FileNode::slashed)?.let { SocketEvent.Changed(it) }
            else -> null
        }
    }

    private fun handle(event: SocketEvent) {
        when (event) {
            is SocketEvent.Tree -> {
                files = event.files
                filesLoaded = true
                filesError = null
            }
            is SocketEvent.Changed -> {
                val p = event.path
                fileVersions = fileVersions + (p to ((fileVersions[p] ?: 0) + 1))
            }
        }
    }
}
