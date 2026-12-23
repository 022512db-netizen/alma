// ALMA_DEV_SCREEN=threads: the chat list of a made-up computer with bots, a
// room and a few chats, for looking at what stands on top of the list
// (BotsSidebar.kt). ALMA_DEV_LAYOUT picks its layout.

package me.yetone.alma.threads

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import me.yetone.alma.app.AppModel
import me.yetone.alma.chat.ChatThread
import me.yetone.alma.personal.DevBotBackend
import me.yetone.alma.support.JsonValue
import java.time.Instant

@Composable
internal fun DevThreadsSurface(app: AppModel) {
    remember {
        fun chat(id: String, title: String, minutes: Long) = ChatThread.from(JsonValue.of(
            "id" to id, "title" to title,
            "createdAt" to Instant.now().minusSeconds(minutes * 60 + 600).toString(),
            "updatedAt" to Instant.now().minusSeconds(minutes * 60).toString(),
        ))
        app.devSeedThreads(
            listOfNotNull(
                chat("t-writer", "Writer", 4), chat("r1", "Release room", 9),
                chat("c1", "Plan the weekend trip", 12), chat("c2", "Why the build got slower", 55),
                chat("c3", "Tidy the photo folders", 60 * 26),
            ),
            emptyList(),
        )
        fun member(id: String, name: String, avatar: String?) = mapOf("botId" to id, "slug" to id, "name" to name, "avatar" to avatar)
        app.devUseBackend(DevBotBackend(rooms = listOf(mapOf(
            "threadId" to "r1", "title" to "Release room", "mode" to "group",
            "members" to listOf(member("alma", "Alma", null), member("writer", "Writer", "✍️")),
        ))))
        true
    }
    LaunchedEffect(Unit) { app.bots.refresh(app.api) }
    ThreadsView(app)
}
