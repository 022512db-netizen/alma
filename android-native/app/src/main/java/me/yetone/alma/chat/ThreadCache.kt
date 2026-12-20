// What the phone last saw of a computer's chats, kept on disk so a cold
// start (or a computer out of reach) shows the list and the open
// conversation at once instead of a spinner while the link comes up and
// the latest page crosses the relay. Only a stand-in: the first answer from
// the computer replaces it, through the same ledger reconcile a live page
// uses, so nothing cached can outlive what the computer says.
// Port of Chat/ThreadCache.swift.

package me.yetone.alma.chat

import me.yetone.alma.support.Iso
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.Platform
import java.io.File
import java.util.concurrent.Executors

class ThreadCache(val dir: File) {
    data class Listing(val threads: List<ChatThread>, val workspaces: List<Workspace>)

    fun list(): Listing? {
        val j = read(LIST_FILE) ?: return null
        val threads = j["threads"]?.array.orEmpty().mapNotNull { ChatThread.from(it) }
        if (threads.isEmpty()) return null
        return Listing(threads, j["workspaces"]?.array.orEmpty().mapNotNull { Workspace.from(it) })
    }

    fun save(threads: List<ChatThread>, workspaces: List<Workspace>) {
        // Snapshot lists on caller thread, then build & encode JSON off main thread.
        val threadsSnap = threads.toList()
        val workspacesSnap = workspaces.toList()
        write(LIST_FILE) {
            // The list's rows go without their active paths: a long chat's is
            // thousands of ids, and the list is read on the main thread at
            // launch. The open conversation's own copy keeps its path.
            JsonValue.of(
                "threads" to JsonValue.Arr(threadsSnap.map { it.cacheJSON(keepPath = false) }),
                "workspaces" to JsonValue.Arr(workspacesSnap.map { it.cacheJSON }),
            )
        }
    }

    data class Conversation(val thread: ChatThread, val messages: List<ChatMessage>)

    /** Reads the copy from disk (or memory): call it off the main thread,
     *  or use [cached]. */
    fun conversation(threadId: String): Conversation? {
        val file = File(dir, threadFile(threadId))
        Memory.get(file)?.let { return it }
        val bytes = runCatching { if (file.exists()) file.readBytes() else null }.getOrNull() ?: return null
        val c = runCatching { JsonValue.parse(bytes)?.let { decode(it) } }.getOrNull() ?: return null
        Memory.put(file, c, bytes.size.toLong())
        return c
    }

    /** The copy if it is already in memory: never touches the disk, so a
     *  page opening on the main thread can ask. Reading and decoding a
     *  conversation's file took 3–45 ms (a few hundred KB to a few MB of
     *  tool output), all inside the frame of the tap that opened it
     *  (postmortem/378). */
    fun cached(threadId: String): Conversation? = Memory.get(File(dir, threadFile(threadId)))

    /** [cached], else the copy read on the cache's own thread, in order
     *  with its writes: a read racing a save cannot put the older copy
     *  back in memory after the newer one. */
    suspend fun load(threadId: String): Conversation? {
        cached(threadId)?.let { return it }
        val d = kotlinx.coroutines.CompletableDeferred<Conversation?>()
        io.execute { d.complete(runCatching { conversation(threadId) }.getOrNull()) }
        return d.await()
    }

    /** Reads these conversations into memory in the background, so
     *  opening one finds it in [cached]. Queued behind pending writes, so
     *  what it reads is what was last saved. */
    fun prewarm(threadIds: List<String>) {
        for (id in threadIds) {
            if (Memory.get(File(dir, threadFile(id))) != null) continue
            io.execute { conversation(id) }
        }
    }

    /** The tail of the conversation; optimistic bubbles stay out (the
     *  outbox owns those, and restores them itself). */
    fun save(thread: ChatThread, messages: List<ChatMessage>) {
        val kept = messages.filter { !it.isOptimistic }.takeLast(MESSAGE_LIMIT)
        val file = File(dir, threadFile(thread.id))
        // What memory held is older than this; the write puts the new copy
        // back once it is encoded (as it would read back from disk).
        Memory.remove(file)
        write(threadFile(thread.id), onWritten = { j, size -> decode(j)?.let { Memory.put(file, it, size) } }) {
            JsonValue.of(
                "thread" to thread.cacheJSON(keepPath = true),
                "messages" to JsonValue.Arr(kept.map { it.cacheJSON }),
            )
        }
        prune()
    }

    fun remove(threadId: String) {
        val f = File(dir, threadFile(threadId))
        Memory.remove(f)
        io.execute { Memory.remove(f); f.delete() }
    }

    /** A forgotten computer's folder goes with it. */
    fun clear() {
        Memory.removeUnder(dir)
        io.execute { Memory.removeUnder(dir); dir.deleteRecursively() }
    }

    /** Waits for the writes queued so far (tests). */
    internal fun flush() { io.submit {}.get() }

    private fun prune() {
        io.execute {
            val files = dir.listFiles()?.filter { it.name.startsWith("thread-") && it.name.endsWith(".json") } ?: return@execute
            if (files.size <= THREAD_LIMIT) return@execute
            for (f in files.sortedByDescending { it.lastModified() }.drop(THREAD_LIMIT)) { Memory.remove(f); f.delete() }
        }
    }

    private fun read(name: String): JsonValue? = runCatching {
        val f = File(dir, name)
        if (f.exists()) JsonValue.parse(f.readBytes()) else null
    }.getOrNull()

    private fun write(name: String, onWritten: ((JsonValue, Long) -> Unit)? = null, build: () -> JsonValue) {
        io.execute {
            runCatching {
                val j = build()
                val data = j.encoded()
                dir.mkdirs()
                // Atomic: a half-written file must never be read back.
                val tmp = File(dir, "$name.tmp")
                tmp.writeBytes(data)
                tmp.renameTo(File(dir, name))
                onWritten?.invoke(j, data.size.toLong())
            }
        }
    }

    private fun decode(j: JsonValue): Conversation? {
        val t = ChatThread.from(j["thread"]) ?: return null
        return Conversation(t, j["messages"]?.array.orEmpty().mapNotNull { ChatMessage.from(it) })
    }

    /** Decoded conversations, least recently used out first, bounded by
     *  the size of their files: a few chats' worth, never a big one that
     *  would cost more memory than its read costs time. */
    private object Memory {
        private const val BUDGET = 3L shl 20
        private const val LARGEST = 1L shl 20
        private val map = LinkedHashMap<String, Pair<Conversation, Long>>(16, 0.75f, true)
        private var total = 0L

        @Synchronized fun get(f: File): Conversation? = map[f.path]?.first

        @Synchronized fun put(f: File, c: Conversation, size: Long) {
            remove(f)
            if (size > LARGEST) return
            map[f.path] = c to size
            total += size
            val it = map.entries.iterator()
            while (total > BUDGET && it.hasNext()) {
                total -= it.next().value.second
                it.remove()
            }
        }

        @Synchronized fun remove(f: File) {
            map.remove(f.path)?.let { total -= it.second }
        }

        @Synchronized fun removeUnder(dir: File) {
            val prefix = dir.path + File.separator
            val it = map.entries.iterator()
            while (it.hasNext()) {
                val e = it.next()
                if (e.key.startsWith(prefix)) { total -= e.value.second; it.remove() }
            }
        }
    }

    companion object {
        /** The newest messages kept per conversation: what the first
         *  screen shows, as many as the first page asks for. */
        const val MESSAGE_LIMIT = ThreadModel.TAIL_PAGE
        /** Conversations kept; the least recently written go first. */
        const val THREAD_LIMIT = 40
        private const val LIST_FILE = "list.json"

        private val io = Executors.newSingleThreadExecutor { r -> Thread(r, "thread-cache").apply { isDaemon = true } }

        private fun safe(s: String): String = s.map { if (it.isLetterOrDigit() || it == '-') it else '_' }.joinToString("")

        fun threadFile(id: String): String = "thread-" + safe(id) + ".json"

        /** One folder per paired computer. */
        fun forPairing(pairing: String?): ThreadCache? {
            if (pairing == null) return null
            val base = runCatching { Platform.context.cacheDir }.getOrNull() ?: return null
            return ThreadCache(File(File(base, "threads"), safe(pairing)))
        }
    }
}

// The wire shape back out of the models, for the cache. Each model keeps
// the JSON it was read from; the fields the phone edits in place (streamed
// text, a rename, reactions) are written over it.

internal fun ChatThread.cacheJSON(keepPath: Boolean): JsonValue {
    val o = LinkedHashMap(raw.obj ?: emptyMap())
    o["id"] = JsonValue.Str(id)
    o["title"] = JsonValue.Str(title)
    o["model"] = model?.let { JsonValue.Str(it) } ?: JsonValue.Null
    o["reasoningEffort"] = reasoningEffort?.let { JsonValue.Str(it) } ?: JsonValue.Null
    o["fastMode"] = fastMode?.let { JsonValue.Bool(it) } ?: JsonValue.Null
    o["isFavorited"] = JsonValue.Bool(isFavorited)
    o["workspaceId"] = workspaceId?.let { JsonValue.Str(it) } ?: JsonValue.Null
    o["skillIds"] = JsonValue.Arr(skillIds.map { JsonValue.Str(it) })
    // A turn that was running when the copy was taken is long over by the
    // time it is read back; the computer says if one still is.
    o["isGenerating"] = JsonValue.Bool(false)
    val meta = LinkedHashMap(raw["metadata"]?.obj ?: emptyMap())
    if (keepPath) meta["activePath"] = JsonValue.Arr(activePath.map { JsonValue.Str(it) }) else meta.remove("activePath")
    o["metadata"] = JsonValue.Obj(meta)
    return JsonValue.Obj(o)
}

internal val Workspace.cacheJSON: JsonValue
    get() = JsonValue.of(
        "id" to id, "name" to name, "path" to path,
        "isTemporary" to isTemporary, "isSession" to isSession, "isWorktree" to isWorktree,
        "parentWorkspaceId" to parentWorkspaceId, "threadCount" to threadCount,
        "additionalPaths" to additionalPaths,
    )

internal val Part.cacheJSON: JsonValue
    get() {
        val o = LinkedHashMap(raw.obj ?: emptyMap())
        when (kind) {
            PartKind.Text, PartKind.Reasoning -> o["text"] = JsonValue.Str(text)
            PartKind.Tool -> {
                if (!input.isNull) o["input"] = input
                if (!output.isNull) o["output"] = output
                errorText?.let { o["errorText"] = JsonValue.Str(it) }
                streamingOutput?.let { o["streamingOutput"] = JsonValue.of("stdout" to it.stdout, "stderr" to it.stderr) }
            }
            else -> {}
        }
        // Whatever was still streaming stopped with the app.
        state?.let { o["state"] = JsonValue.Str(if (it == "streaming") "done" else it) }
        reasoningDuration?.let { o["reasoningDurationMs"] = JsonValue.Num(it * 1000) }
        return JsonValue.Obj(o)
    }

internal val ChatMessage.cacheJSON: JsonValue
    get() {
        val meta = LinkedHashMap(metadata.raw.obj ?: emptyMap())
        metadata.slotId?.let { meta["slotId"] = JsonValue.Str(it) }
        meta["reactions"] = JsonValue.Arr(metadata.reactions.map { it.json })
        return JsonValue.of(
            "id" to id,
            "threadId" to threadId,
            "createdAt" to Iso.format(createdAt),
            "message" to JsonValue.of("role" to role.raw, "parts" to JsonValue.Arr(parts.map { it.cacheJSON })),
            "metadata" to JsonValue.Obj(meta),
        )
    }
