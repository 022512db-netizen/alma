// The computer's git for a folder, as the desktop dock's Commit tab reads
// and drives it (desktop-native/internal/api/artifacts.go): status, diffs,
// stage, unstage, discard, commit with an AI message, push and pull. Every
// call goes to /api/workspaces/:id/git/…, the id from resolve-path.
// Port of Artifacts/GitAPI.swift.

package me.yetone.alma.artifacts

import me.yetone.alma.chat.Workspace
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.ApiError
import me.yetone.alma.support.JsonValue
import java.time.Instant

data class GitFile(
    val path: String,
    val status: Status,
    val staged: Boolean,
    val originalPath: String? = null,
) {
    enum class Status(val raw: String) {
        Modified("modified"), Added("added"), Deleted("deleted"), Renamed("renamed"), Copied("copied"), Untracked("untracked");

        companion object {
            fun of(raw: String?): Status = entries.firstOrNull { it.raw == raw } ?: Modified
        }
    }

    val id: String get() = (if (staged) "s:" else "u:") + path
    val name: String get() = path.trimEnd('/').substringAfterLast('/')
    val folder: String get() = if (path.contains('/')) path.substringBeforeLast('/') else ""

    /** The one letter git's short status shows. */
    val letter: String
        get() = when (status) {
            Status.Modified -> "M"
            Status.Added -> "A"
            Status.Deleted -> "D"
            Status.Renamed -> "R"
            Status.Copied -> "C"
            Status.Untracked -> "U"
        }

    companion object {
        fun from(j: JsonValue, staged: Boolean): GitFile? {
            val path = j["path"]?.string?.takeIf { it.isNotEmpty() } ?: return null
            return GitFile(path, Status.of(j["status"]?.string), staged, j["originalPath"]?.string)
        }
    }
}

data class GitStatus(
    val isRepo: Boolean = false,
    val branch: String? = null,
    val upstream: String? = null,
    val ahead: Int = 0,
    val behind: Int = 0,
    val staged: List<GitFile> = emptyList(),
    val unstaged: List<GitFile> = emptyList(),
    val conflicted: List<GitFile> = emptyList(),
) {
    val isClean: Boolean get() = staged.isEmpty() && unstaged.isEmpty() && conflicted.isEmpty()

    companion object {
        fun from(j: JsonValue): GitStatus = GitStatus(
            isRepo = j["isGitRepo"]?.bool ?: false,
            branch = j["branch"]?.string,
            upstream = j["upstream"]?.string,
            ahead = j["ahead"]?.int ?: 0,
            behind = j["behind"]?.int ?: 0,
            staged = (j["staged"]?.array ?: emptyList()).mapNotNull { GitFile.from(it, true) },
            unstaged = (j["unstaged"]?.array ?: emptyList()).mapNotNull { GitFile.from(it, false) },
            conflicted = (j["conflicted"]?.array ?: emptyList()).mapNotNull { GitFile.from(it, false) },
        )
    }
}

data class GitCommit(
    val hash: String,
    val shortHash: String,
    val message: String,
    val author: String,
    val date: Instant?,
) {
    val id: String get() = hash
    val subject: String get() = message.substringBefore('\n')

    companion object {
        fun from(j: JsonValue): GitCommit? {
            val hash = j["hash"]?.string ?: return null
            return GitCommit(
                hash,
                j["shortHash"]?.string ?: hash.take(7),
                j["message"]?.string ?: "",
                j["author"]?.string ?: "",
                j["date"]?.string?.let { runCatching { Instant.parse(it) }.getOrNull() },
            )
        }
    }
}

/** The workspace a folder belongs to: its git top level, or a hidden row
 *  the computer makes for the folder. */
suspend fun AlmaApi.resolveWorkspace(path: String): Workspace {
    val r = check(backend.post("/api/workspaces/resolve-path", JsonValue.of("path" to path)))
    return Workspace.from(r.json) ?: throw ApiError(r.status, "Bad workspace payload")
}

private fun git(ws: String, op: String) = "/api/workspaces/$ws/git/$op"
private fun paths(p: List<String>) = JsonValue.Obj(mapOf("paths" to JsonValue.Arr(p.map { JsonValue.Str(it) })))
private val empty = JsonValue.Obj(emptyMap())

suspend fun AlmaApi.gitStatus(workspaceId: String): GitStatus {
    val r = check(backend.get(git(workspaceId, "status")))
    return GitStatus.from(r.json ?: throw ApiError(r.status, "Bad status payload"))
}

/** The file's diff as git prints it; an untracked file's against nothing. */
suspend fun AlmaApi.gitDiff(workspaceId: String, path: String, staged: Boolean): String {
    val r = check(backend.get(git(workspaceId, "diff") + AlmaApi.query("path" to path, "staged" to staged.toString())))
    return r.json?.get("diff")?.string ?: ""
}

suspend fun AlmaApi.gitLog(workspaceId: String, limit: Int = 20): List<GitCommit> {
    val r = check(backend.get(git(workspaceId, "log") + "?limit=$limit"))
    return (r.json?.get("commits")?.array ?: emptyList()).mapNotNull { GitCommit.from(it) }
}

suspend fun AlmaApi.gitStage(workspaceId: String, paths: List<String>) { check(backend.post(git(workspaceId, "stage"), paths(paths))) }
suspend fun AlmaApi.gitUnstage(workspaceId: String, paths: List<String>) { check(backend.post(git(workspaceId, "unstage"), paths(paths))) }
suspend fun AlmaApi.gitDiscard(workspaceId: String, paths: List<String>) { check(backend.post(git(workspaceId, "discard"), paths(paths))) }
suspend fun AlmaApi.gitStageAll(workspaceId: String) { check(backend.post(git(workspaceId, "stage-all"), empty)) }
suspend fun AlmaApi.gitUnstageAll(workspaceId: String) { check(backend.post(git(workspaceId, "unstage-all"), empty)) }

suspend fun AlmaApi.gitCommit(workspaceId: String, message: String) {
    check(backend.post(git(workspaceId, "commit"), JsonValue.of("message" to message)))
}

/** A message for what is staged, written by the computer's model. */
suspend fun AlmaApi.gitGenerateCommitMessage(workspaceId: String): String =
    check(backend.post(git(workspaceId, "generate-commit-message"), empty)).json?.get("message")?.string ?: ""

suspend fun AlmaApi.gitPush(workspaceId: String, setUpstream: Boolean) {
    check(backend.post(git(workspaceId, "push"), JsonValue.of("setUpstream" to setUpstream)))
}

suspend fun AlmaApi.gitPull(workspaceId: String) { check(backend.post(git(workspaceId, "pull"), empty)) }

suspend fun AlmaApi.gitFetch(workspaceId: String) {
    check(backend.post(git(workspaceId, "fetch"), JsonValue.of("prune" to true)))
}

/**
 * git's unified diff read into the rows `DiffView` draws: each hunk's lines
 * numbered from its `@@ -a,b +c,d @@` header, the lines skipped between
 * hunks as a gap.
 */
object UnifiedDiff {
    fun rows(text: String): List<LineDiff.Row> {
        val rows = ArrayList<LineDiff.Row>()
        var id = 0
        var gapId = 0
        var oldNo = 0
        var newNo = 0
        var inHunk = false
        var lastNew = 0
        val lines = text.split('\n')
        for ((i, raw) in lines.withIndex()) {
            val line = raw.removeSuffix("\r")
            if (line.startsWith("@@")) {
                val (o, n) = header(line) ?: continue
                // Lines before the first hunk, or between two, that the diff left out.
                val skipped = n - 1 - lastNew
                if (skipped > 0) rows.add(LineDiff.Row.Gap(gapId++, skipped))
                oldNo = o; newNo = n
                inHunk = true
                continue
            }
            if (!inHunk) continue
            if (line.startsWith("\\")) continue // "\ No newline at end of file"
            when {
                line.startsWith("+") -> {
                    rows.add(LineDiff.Row.LineRow(LineDiff.Line(id, LineDiff.Op.Insert, line.substring(1), null, newNo)))
                    lastNew = newNo
                    newNo++
                }
                line.startsWith("-") -> {
                    rows.add(LineDiff.Row.LineRow(LineDiff.Line(id, LineDiff.Op.Delete, line.substring(1), oldNo, null)))
                    oldNo++
                }
                line.startsWith(" ") || line.isEmpty() -> {
                    if (line.isEmpty() && i == lines.size - 1) continue // the trailing newline
                    rows.add(LineDiff.Row.LineRow(LineDiff.Line(id, LineDiff.Op.Equal, line.drop(1), oldNo, newNo)))
                    lastNew = newNo
                    oldNo++; newNo++
                }
                else -> {
                    // A header of the next file ("diff --git", "index …").
                    inHunk = false
                    continue
                }
            }
            id++
        }
        return rows
    }

    /** Lines added and removed. */
    fun counts(text: String): LineDiff.Counts {
        var added = 0
        var removed = 0
        for (r in rows(text)) {
            val l = (r as? LineDiff.Row.LineRow)?.line ?: continue
            if (l.op == LineDiff.Op.Insert) added++ else if (l.op == LineDiff.Op.Delete) removed++
        }
        return LineDiff.Counts(added, removed)
    }

    /** The old and new start lines of `@@ -a,b +c,d @@`. */
    fun header(line: String): Pair<Int, Int>? {
        val parts = line.split(' ').filter { it.isNotEmpty() }
        if (parts.size < 3 || !parts[1].startsWith("-") || !parts[2].startsWith("+")) return null
        fun start(s: String) = s.drop(1).substringBefore(',').toIntOrNull()
        val o = start(parts[1]) ?: return null
        val n = start(parts[2]) ?: return null
        // A side with no lines ("-0,0") starts after line 0.
        return maxOf(o, 1) to maxOf(n, 1)
    }
}
