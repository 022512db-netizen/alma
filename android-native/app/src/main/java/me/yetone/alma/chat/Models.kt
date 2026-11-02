// Wire models for threads and messages, the port of Chat/Models.swift.
// Parts are decoded tolerantly from AI SDK v5 UIMessage JSON; unknown part
// types survive as `Other`. Values are immutable; edits go through copy().

package me.yetone.alma.chat

import me.yetone.alma.support.Iso
import me.yetone.alma.support.JsonValue
import java.time.Instant

data class ChatThread(
    val id: String,
    val title: String,
    val model: String?,
    val reasoningEffort: String?,
    val isGenerating: Boolean,
    val isFavorited: Boolean,
    val workspaceId: String?,
    val sidebarPinSlot: Int?,
    val artifactWorkspaceId: String?,
    val enableArtifacts: Boolean,
    val skillIds: List<String>,
    val activePath: List<String>,
    val createdAt: Instant,
    val updatedAt: Instant,
    val raw: JsonValue,
) {
    val displayTitle: String get() = displayTitle(title)

    fun apply(json: JsonValue): ChatThread = from(json) ?: this

    companion object {
        /** The server only auto-names threads whose title is exactly this sentinel. */
        const val UNTITLED = "New Chat"

        fun displayTitle(title: String): String {
            val t = title.trim()
            return if (t.isEmpty() || t == UNTITLED) "New chat" else t
        }

        fun from(json: JsonValue?): ChatThread? {
            val id = json?.get("id")?.string ?: return null
            val created = Iso.parse(json["createdAt"]?.string) ?: Instant.now()
            return ChatThread(
                id = id,
                title = json["title"]?.string ?: "",
                model = json["model"]?.string,
                reasoningEffort = json["reasoningEffort"]?.string,
                isGenerating = json["isGenerating"]?.bool ?: false,
                isFavorited = json["isFavorited"]?.bool ?: false,
                workspaceId = json["workspaceId"]?.string,
                sidebarPinSlot = json["sidebarPinSlot"]?.int,
                artifactWorkspaceId = json["artifactWorkspaceId"]?.string,
                enableArtifacts = json["enableArtifacts"]?.bool ?: false,
                skillIds = json["skillIds"]?.array?.mapNotNull { it.string } ?: emptyList(),
                activePath = json["metadata"]?.get("activePath")?.array?.mapNotNull { it.string } ?: emptyList(),
                createdAt = created,
                updatedAt = Iso.parse(json["updatedAt"]?.string) ?: created,
                raw = json,
            )
        }
    }
}

/** A workspace row from GET /api/workspaces. */
data class Workspace(
    val id: String,
    val name: String,
    val path: String,
    val isTemporary: Boolean,
    val isSession: Boolean,
    val isWorktree: Boolean,
    val parentWorkspaceId: String?,
    val threadCount: Int,
) {
    /** Mirrors src/lib/workspaceDisplay.ts. */
    val displayName: String
        get() {
            if (isSession || name.contains('/') || name.contains('\\')) {
                val base = (path.ifEmpty { name }).split('/', '\\').lastOrNull { it.isNotEmpty() } ?: name
                return base.ifEmpty { name }
            }
            return name
        }

    companion object {
        fun from(json: JsonValue?): Workspace? {
            val id = json?.get("id")?.string ?: return null
            return Workspace(
                id = id,
                name = json["name"]?.string ?: "",
                path = json["path"]?.string ?: "",
                isTemporary = json["isTemporary"]?.bool ?: false,
                isSession = json["isSession"]?.bool ?: false,
                isWorktree = json["isWorktree"]?.bool ?: false,
                parentWorkspaceId = json["parentWorkspaceId"]?.string,
                threadCount = json["threadCount"]?.int ?: 0,
            )
        }
    }
}

enum class MessageRole(val raw: String) {
    User("user"), Assistant("assistant"), System("system");

    companion object {
        fun of(s: String?) = entries.firstOrNull { it.raw == s } ?: Assistant
    }
}

data class StreamingOutput(val stdout: String = "", val stderr: String = "")

sealed class PartKind {
    data object Text : PartKind()
    data object Reasoning : PartKind()
    data object File : PartKind()
    data object StepStart : PartKind()
    data object Tool : PartKind()
    data class Other(val type: String) : PartKind()
}

/** One UIMessage part. */
data class Part(
    val index: Int = 0,
    val kind: PartKind,
    val text: String = "",
    val state: String? = null,
    val mediaType: String? = null,
    val url: String? = null,
    val filename: String? = null,
    val toolName: String? = null,
    val toolCallId: String? = null,
    val input: JsonValue = JsonValue.Null,
    val output: JsonValue = JsonValue.Null,
    val errorText: String? = null,
    val streamingOutput: StreamingOutput? = null,
    /** Server-stamped thinking time for a reasoning part, in seconds. */
    val reasoningDuration: Double? = null,
    val raw: JsonValue = JsonValue.Null,
    /** Set by the row that renders the part; parts don't carry their thread. */
    val threadIdHint: String? = null,
) {
    val id: String get() = toolCallId ?: "$index"
    val isTool: Boolean get() = kind == PartKind.Tool
    val isCompletion: Boolean get() = isTool && toolName == "AttemptCompletion"
    val completionResult: String?
        get() {
            if (!isCompletion) return null
            val r = input["result"]?.string ?: output["result"]?.string
            return if (r.isNullOrEmpty()) null else r
        }
    val isDone: Boolean get() = state == "done" || state == null

    fun withThread(id: String) = copy(threadIdHint = id)

    companion object {
        fun from(json: JsonValue, index: Int = 0): Part {
            val type = json["type"]?.string ?: ""
            var toolName: String? = null
            val kind = when {
                type == "text" -> PartKind.Text
                type == "reasoning" -> PartKind.Reasoning
                type == "file" -> PartKind.File
                type == "step-start" -> PartKind.StepStart
                type == "dynamic-tool" -> { toolName = json["toolName"]?.string ?: "tool"; PartKind.Tool }
                type.startsWith("tool-") -> { toolName = type.removePrefix("tool-"); PartKind.Tool }
                else -> PartKind.Other(type)
            }
            val so = json["streamingOutput"]
            return Part(
                index = index,
                kind = kind,
                text = json["text"]?.string ?: "",
                state = json["state"]?.string,
                mediaType = json["mediaType"]?.string,
                url = json["url"]?.string,
                filename = json["filename"]?.string,
                toolName = toolName,
                toolCallId = json["toolCallId"]?.string,
                input = json["input"] ?: json["rawInput"] ?: JsonValue.Null,
                output = json["output"] ?: JsonValue.Null,
                errorText = json["errorText"]?.string,
                streamingOutput = so?.let { StreamingOutput(it["stdout"]?.string ?: "", it["stderr"]?.string ?: "") },
                reasoningDuration = json["reasoningDurationMs"]?.double?.let { it / 1000 },
                raw = json,
            )
        }
    }
}

data class MessageMetadata(val raw: JsonValue = JsonValue.Obj(emptyMap())) {
    val slotId: String? get() = raw["slotId"]?.string
    val depth: Int? get() = raw["depth"]?.int
    val versionIndex: Int? get() = raw["versionIndex"]?.int
    val versionCount: Int? get() = raw["versionCount"]?.int
    val optimisticId: String? get() = raw["optimisticId"]?.string
    val turnEndReason: String? get() = raw["turnEndReason"]?.string
    val reasoningDuration: Double? get() = raw["reasoningDuration"]?.double
    val isCompactionIndicator: Boolean get() = raw["isCompactionIndicator"]?.bool ?: false
    val isCompactionSummary: Boolean get() = raw["isCompactionSummary"]?.bool ?: false
    val compactedMessageCount: Int? get() = raw["compactedMessageCount"]?.int
    val originalTokens: Int? get() = raw["originalTokens"]?.int
    val compactedTokens: Int? get() = raw["compactedTokens"]?.int
    val compactionSummary: String? get() = raw["compactionSummary"]?.string

    fun merge(json: JsonValue) = MessageMetadata(raw.merging(json))

    companion object {
        fun of(json: JsonValue?) = MessageMetadata(json ?: JsonValue.Obj(emptyMap()))
    }
}

data class FileAttachment(val mediaType: String, val dataURL: String, val filename: String)

data class ChatMessage(
    val id: String,
    val threadId: String,
    val role: MessageRole,
    val parts: List<Part>,
    val metadata: MessageMetadata,
    val createdAt: Instant,
) {
    val isOptimistic: Boolean get() = id.startsWith("optimistic-")

    /** Concatenated visible text (for copy / share / previews). */
    val plainText: String
        get() = parts.mapNotNull { if (it.kind == PartKind.Text) it.text else it.completionResult }.joinToString("\n\n")

    val slotId: String get() = metadata.slotId ?: id

    fun reindexParts() = copy(parts = parts.mapIndexed { i, p -> p.copy(index = i) })

    companion object {
        fun from(json: JsonValue?): ChatMessage? {
            val id = json?.get("id")?.string ?: return null
            val m = json["message"] ?: JsonValue.Obj(emptyMap())
            return ChatMessage(
                id = id,
                threadId = json["threadId"]?.string ?: "",
                role = MessageRole.of(m["role"]?.string ?: "assistant"),
                parts = (m["parts"]?.array ?: emptyList()).mapIndexed { i, p -> Part.from(p, i) },
                metadata = MessageMetadata.of(json["metadata"]),
                createdAt = Iso.parse(json["createdAt"]?.string) ?: Iso.parse(json["timestamp"]?.string) ?: Instant.now(),
            )
        }

        fun optimistic(optimisticId: String, threadId: String, text: String, files: List<FileAttachment>): ChatMessage {
            val ps = mutableListOf<Part>()
            for (f in files) {
                ps.add(Part.from(JsonValue.of("type" to "file", "mediaType" to f.mediaType, "url" to f.dataURL, "filename" to f.filename), ps.size))
            }
            ps.add(Part.from(JsonValue.of("type" to "text", "text" to text), ps.size))
            return ChatMessage(optimisticId, threadId, MessageRole.User, ps, MessageMetadata(), Instant.now())
        }
    }
}

data class ModelInfo(
    val providerId: String,
    val providerName: String,
    val modelId: String,
    val name: String,
    val reasoning: Boolean,
    val vision: Boolean,
    val reasoningLevels: List<String>,
) {
    val id: String get() = "$providerId:$modelId"

    companion object {
        fun from(json: JsonValue?): ModelInfo? {
            val p = json?.get("providerId")?.string ?: return null
            val m = json["id"]?.string ?: return null
            val caps = json["capabilities"]
            return ModelInfo(
                providerId = p,
                providerName = json["providerName"]?.string ?: p,
                modelId = m,
                name = json["name"]?.string ?: m,
                reasoning = caps?.get("reasoning")?.bool ?: false,
                vision = caps?.get("vision")?.bool ?: false,
                reasoningLevels = caps?.get("reasoningLevels")?.array?.mapNotNull { it.string } ?: emptyList(),
            )
        }
    }
}

fun MessageMetadata.withSlot(slot: String?): MessageMetadata =
    if (slot == null) this else MessageMetadata(raw.merging(JsonValue.of("slotId" to slot)))
