package me.yetone.alma.support

/**
 * A reply's `alma://compose?…` or `alma://thread/new` link (turn-prompt.ts,
 * DEEP LINKS): a chat with words waiting in its composer, never sent, for
 * the person to read and send. The phone sent both out as intents that came
 * back to an app with no route for them, so a reply that drafted the next
 * task into a new chat did nothing on the phone; only the desktop's card
 * worked (Discord: Been). As there: `thread=new` is a new chat,
 * `thread=<id>` that chat, none the chat it was tapped in. As iOS's
 * ComposeLink.
 */
data class ComposeLink(val target: Target, val text: String) {
    sealed interface Target {
        data object New : Target
        data object Here : Target
        data class Thread(val id: String) : Target
    }

    companion object {
        fun parse(link: String): ComposeLink? {
            if (!link.startsWith("alma://", ignoreCase = true)) return null
            val rest = link.substring("alma://".length).substringBefore('#')
            val hostPath = rest.substringBefore('?')
            val query = if ('?' in rest) rest.substringAfter('?') else ""
            val host = hostPath.substringBefore('/').lowercase()
            val parts = hostPath.substringAfter('/', "").split('/').filter { it.isNotEmpty() }
            if (host == "thread" && parts == listOf("new")) return ComposeLink(Target.New, "")
            if (host != "compose" || parts.isNotEmpty()) return null
            // URLDecoder reads `+` as a space, as Go's url.Query on the desktop.
            fun value(name: String): String {
                val raw = query.split('&').firstOrNull { it.substringBefore('=') == name }?.substringAfter('=', "") ?: return ""
                return runCatching { java.net.URLDecoder.decode(raw, "UTF-8") }.getOrDefault(raw)
            }
            val text = value("text")
            val thread = value("thread")
            if (text.length > 4096 || thread.length > 128) return null
            val target = when (thread) {
                "" -> Target.Here
                "new" -> Target.New
                else -> Target.Thread(thread)
            }
            return ComposeLink(target, text)
        }
    }
}
