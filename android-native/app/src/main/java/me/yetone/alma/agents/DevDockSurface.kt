// ALMA_DEV_SCREEN=herdrdock: an agent pane's dock (AgentDockSheet) over a
// made-up computer, for screenshot runs. ALMA_DEV_DOCK=<tab> opens it on
// files | changes | git | terminal | outputs. iOS draws the same from
// DevHerdrSurface's FakeHerdrBackend (dockRoute).

package me.yetone.alma.agents

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ReceiveChannel
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.Theme
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.JsonValue
import java.time.Instant

@Composable
fun DevDockSurface(app: AppModel) {
    val model = remember { AgentDockModel("p1", "/Users/me/alma", DevDockBackend()) }
    val tab = AgentDockTab.of(DevFlags.env("ALMA_DEV_DOCK")) ?: AgentDockTab.Files
    androidx.compose.runtime.CompositionLocalProvider(LocalApp provides app) {
        Box(Modifier.fillMaxSize().background(Theme.Surface.background).statusBarsPadding()) {
            AgentDockSheet(model, "alma", tab) {}
        }
    }
}

/** The pane's computer: a folder with a few files, a chat that wrote some
 *  and sent one, a subagent, git a commit ahead with one file staged and
 *  two not, and a shell. */
private class DevDockBackend : Backend {
    override val displayName = "Mac mini"
    override val isEncrypted = true

    private var staged = mutableSetOf("ios-native/project.yml")
    private var committed = false
    private val shells = mutableListOf("Terminal 1")
    private val all = listOf(
        "ios-native/project.yml" to "modified",
        "ios-native/Alma/Chat/ChatView.swift" to "modified",
        "scripts/build-sqlite.sh" to "untracked",
    )

    private fun ago(s: Long) = Instant.now().minusSeconds(s).toString()

    private fun tool(id: String, name: String, input: Map<String, Any?>, ago: Long, result: String? = null, done: Boolean = true) =
        JsonValue.of(
            "id" to "i-$id", "kind" to "tool", "time" to ago(ago),
            "tool" to JsonValue.of("id" to id, "name" to name, "input" to JsonValue.of(*input.toList().toTypedArray()), "result" to result, "done" to done),
        )

    private fun chat(): JsonValue {
        val items = listOf(
            JsonValue.of("id" to "u1", "kind" to "user", "time" to ago(90_000), "text" to "Fix the iOS archive"),
            tool("w1", "Write", mapOf("file_path" to "scripts/build-sqlite.sh", "content" to "#!/bin/sh\nset -eu\nxcodebuild -create-xcframework\n"), 90_000),
            tool("e1", "Edit", mapOf("file_path" to "/Users/me/alma/ios-native/project.yml", "old_string" to "iOS: \"16.0\"", "new_string" to "iOS: \"17.0\""), 3_600),
            tool("e2", "Edit", mapOf("file_path" to "/Users/me/alma/ios-native/Alma/Chat/ChatView.swift", "old_string" to "if #available(iOS 17, *) {\n    scroll()\n}", "new_string" to "scroll()"), 1_800),
            tool("e3", "Edit", mapOf("file_path" to "/Users/me/alma/ios-native/project.yml", "old_string" to "SWIFT_VERSION: \"5.9\"", "new_string" to "SWIFT_VERSION: \"6.0\"\nSWIFT_STRICT_CONCURRENCY: complete"), 600),
            tool("s1", "Bash", mapOf("command" to "alma send file ~/Downloads/archive-log.txt"), 300, "sent"),
            tool("a1", "Agent", mapOf("description" to "Find every menu test", "subagent_type" to "Explore", "prompt" to "…"), 120, "Four menu tests, all in MenuUITests."),
        )
        return JsonValue.of("page" to JsonValue.of("start" to 0, "end" to items.size, "items" to items))
    }

    /**
     * ALMA_DEV_FILES_FIXTURE=<dir>: a real computer's folder instead of the
     * made-up one, as its server sent it: `tree.json` is `/api/herdr/files`,
     * `content/<path>.json` each file's `/api/herdr/files/content` (the same
     * name pushed to /data/local/tmp when the path is the Mac's).
     */
    private val fixture: java.io.File? = DevFlags.env("ALMA_DEV_FILES_FIXTURE")?.let { p ->
        java.io.File(p).takeIf { it.isDirectory } ?: java.io.File("/data/local/tmp", java.io.File(p).name)
    }

    private fun fixtureContent(path: String): JsonValue {
        val q = path.substringAfter('?', "").split('&').firstOrNull { it.startsWith("path=") }?.removePrefix("path=") ?: ""
        val file = java.net.URLDecoder.decode(q, "UTF-8").replace('\\', '/')
        return fixture?.resolve("content/$file.json")?.takeIf { it.canRead() }?.let { JsonValue.parse(it.readBytes()) }
            ?: JsonValue.of("error" to "File not found")
    }

    private fun files(): JsonValue {
        fun f(name: String, path: String) = JsonValue.of("name" to name, "path" to path, "type" to "file")
        fun d(name: String, path: String, vararg kids: JsonValue) = JsonValue.of("name" to name, "path" to path, "type" to "directory", "children" to kids.toList())
        return JsonValue.of(
            "files" to listOf(
                d("ios-native", "ios-native", f("project.yml", "ios-native/project.yml")),
                d("scripts", "scripts", f("build-sqlite.sh", "scripts/build-sqlite.sh")),
                f("NOTES.md", "NOTES.md"),
                f("package.json", "package.json"),
                f("README.md", "README.md"),
            ),
        )
    }

    private fun git(path: String, body: JsonValue?): JsonValue {
        val paths = body?.get("paths")?.array?.mapNotNull { it.string } ?: emptyList()
        return when {
            path.contains("/git/status") -> {
                val left = if (committed) all.filter { it.first !in staged && it.first != "ios-native/project.yml" } else all
                fun file(f: Pair<String, String>) = JsonValue.of("path" to f.first, "status" to f.second)
                JsonValue.of(
                    "isGitRepo" to true, "branch" to "fix-ios-archive", "upstream" to "origin/fix-ios-archive",
                    "ahead" to (if (committed) 2 else 1), "behind" to 0,
                    "staged" to left.filter { it.first in staged }.map(::file),
                    "unstaged" to left.filter { it.first !in staged }.map(::file),
                    "conflicted" to emptyList<JsonValue>(),
                )
            }
            path.contains("/git/log") -> JsonValue.of(
                "commits" to listOfNotNull(
                    if (committed) JsonValue.of("hash" to "c0ffee1234", "shortHash" to "c0ffee1", "message" to "Rebuild the vendored SQLite for every slice", "author" to "me", "date" to ago(5)) else null,
                    JsonValue.of("hash" to "9f1c2ab7d0", "shortHash" to "9f1c2ab", "message" to "Raise the deployment target to iOS 17", "author" to "me", "date" to ago(900)),
                    JsonValue.of("hash" to "41be09ce55", "shortHash" to "41be09c", "message" to "Drop the iOS 16 availability checks", "author" to "me", "date" to ago(86_400)),
                ),
            )
            path.contains("/git/diff") -> JsonValue.of("diff" to if (path.contains(".sh")) NEW_FILE_DIFF else YAML_DIFF)
            path.contains("/git/stage-all") -> { staged.addAll(all.map { it.first }); OK }
            path.contains("/git/unstage-all") -> { staged.clear(); OK }
            path.contains("/git/stage") -> { staged.addAll(paths); OK }
            path.contains("/git/unstage") -> { staged.removeAll(paths.toSet()); OK }
            path.contains("/git/commit") -> { committed = true; OK }
            path.contains("/git/generate-commit-message") -> JsonValue.of("message" to "Rebuild the vendored SQLite for every slice")
            else -> OK
        }
    }

    override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
        val json: JsonValue = synchronized(this) {
            val b = body?.let { JsonValue.parse(it) }
            when {
                path.startsWith("/api/workspaces/resolve-path") -> JsonValue.of("id" to "ws-alma", "name" to "alma", "path" to "/Users/me/alma")
                path.startsWith("/api/workspaces/") -> git(path, b)
                path.startsWith("/api/terminal/sessions") -> JsonValue.of(
                    "sessions" to shells.mapIndexed { i, n -> JsonValue.of("id" to "sh${i + 1}", "name" to n, "cols" to 60, "rows" to 24) },
                )
                path.startsWith("/api/terminal/create") -> {
                    shells.add(b?.get("name")?.string ?: "Terminal")
                    JsonValue.of("sessionId" to "sh${shells.size}")
                }
                path.startsWith("/api/herdr/chat") -> chat()
                fixture != null && path.startsWith("/api/herdr/files/content") -> fixtureContent(path)
                fixture != null && path.startsWith("/api/herdr/files") -> fixture.resolve("tree.json").takeIf { it.canRead() }?.let { JsonValue.parse(it.readBytes()) } ?: OK
                path.startsWith("/api/herdr/files/content") -> JsonValue.of("content" to "# Release notes\n\nKeep the changelog short.\n", "size" to 42)
                path.startsWith("/api/herdr/files") -> files()
                path.startsWith("/api/herdr/subagent") -> JsonValue.of(
                    "agent" to JsonValue.of("type" to "Explore", "finished" to true),
                    "page" to JsonValue.of("start" to 0, "end" to 0, "items" to emptyList<JsonValue>()),
                )
                else -> OK
            }
        }
        return HttpResponse(200, mapOf("content-type" to "application/json"), json.encoded())
    }

    override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
        throw RelayError.NotConnected()

    override suspend fun socket(path: String): BackendSocket {
        if (!path.startsWith("/ws/terminal/")) throw RelayError.NotConnected()
        // A shell in the chat's folder.
        val prompt = "\u001b[1;32mme@mac-mini\u001b[0m \u001b[1;34m~/alma\u001b[0m (fix-ios-archive) $ git status -sb\r\n" +
            "## fix-ios-archive...origin/fix-ios-archive [ahead 1]\r\nM  ios-native/project.yml\r\n M ios-native/Alma/Chat/ChatView.swift\r\n" +
            "?? scripts/build-sqlite.sh\r\n\u001b[1;32mme@mac-mini\u001b[0m \u001b[1;34m~/alma\u001b[0m (fix-ios-archive) $ "
        val ch = Channel<SocketMessage>(Channel.UNLIMITED)
        ch.trySend(SocketMessage.Text(JsonValue.of("type" to "terminal_output", "data" to prompt).encoded().decodeToString()))
        return object : BackendSocket {
            override val messages: ReceiveChannel<SocketMessage> = ch
            override suspend fun send(text: String) {}
            override suspend fun close() { ch.close() }
        }
    }

    override suspend fun shutdown() {}

    companion object {
        val OK = JsonValue.of("success" to true)

        const val YAML_DIFF = """diff --git a/ios-native/project.yml b/ios-native/project.yml
index 3b1e2c4..8d0f6a1 100644
--- a/ios-native/project.yml
+++ b/ios-native/project.yml
@@ -4,9 +4,10 @@ options:
   bundleIdPrefix: me.yetone
   deploymentTarget:
-    iOS: "16.0"
+    iOS: "17.0"
   createIntermediateGroups: true
 settings:
   base:
-    SWIFT_VERSION: "5.9"
+    SWIFT_VERSION: "6.0"
+    SWIFT_STRICT_CONCURRENCY: complete
     MARKETING_VERSION: "1.69"
@@ -41,4 +42,4 @@ targets:
     dependencies:
-      - framework: Vendor/SQLite.xcframework
+      - framework: Vendor/SQLite/SQLite.xcframework
         embed: true
"""

        const val NEW_FILE_DIFF = """diff --git a/scripts/build-sqlite.sh b/scripts/build-sqlite.sh
new file mode 100755
--- /dev/null
+++ b/scripts/build-sqlite.sh
@@ -0,0 +1,6 @@
+#!/bin/sh
+set -eu
+for sdk in iphoneos iphonesimulator; do
+  xcodebuild -scheme SQLite -sdk "${'$'}sdk" -configuration Release build
+done
+xcodebuild -create-xcframework -output Vendor/SQLite.xcframework
"""
    }
}
