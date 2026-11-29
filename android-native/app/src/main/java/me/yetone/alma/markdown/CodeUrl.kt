package me.yetone.alma.markdown

import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import java.net.Inet6Address
import java.net.InetAddress
import java.net.URI

/**
 * Inline code that is wholly an address one would type into a browser
 * opens as a link, its look still code's: an agent writes the LAN address
 * of a server it started as `http://10.0.0.111:8788/` or `my.local:8788`,
 * and having to select and copy it was one step too many. The same rule
 * runs on the desktop (codeurl.go) and iOS (CodeURL.swift); keep the three
 * and their tests together.
 *
 * What counts, the whole of the code and nothing else:
 *  - http(s)://… with a host: an IP, a port, a path, a query;
 *  - host:port[/path], made http://: localhost, an IPv4 address, [an IPv6
 *    one], or a name on the LAN (.local, .lan, .internal, .home.arpa,
 *    .localhost).
 *
 * A plain domain with a port is not taken (app.py:3 reads the same), nor a
 * bind address (0.0.0.0:8788, *:8788), nor code with anything more in it
 * (`curl http://x`). In a command's output, each word is taken that is
 * wholly one, without the punctuation around it.
 */
object CodeUrl {
    private val web = Regex("""^https?://[^\s/?#]+\S*$""", RegexOption.IGNORE_CASE)
    private val hostPort = Regex(
        """^(localhost|\d{1,3}(?:\.\d{1,3}){3}|\[[0-9a-f:.]+\]|(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+(?:local|lan|internal|home\.arpa|localhost)):(\d{1,5})((?:[/?#]\S*)?)$""",
        RegexOption.IGNORE_CASE,
    )
    private val ipv6Literal = Regex("""^[0-9a-fA-F:.]+$""")

    /** The address code that is wholly one opens, or null. */
    fun url(code: String): String? {
        val t = code.trim()
        if (t.isEmpty() || t.length > 2048 || t.any { it == '\n' || it == '\r' }) return null
        if (web.matches(t)) {
            val host = runCatching { URI(t).host }.getOrNull()
            return if (host.isNullOrEmpty()) null else t
        }
        val m = hostPort.matchEntire(t) ?: return null
        val host = m.groupValues[1]
        if (host.startsWith("[")) {
            val inner = host.substring(1, host.length - 1)
            if (!inner.contains(':') || !ipv6Literal.matches(inner)) return null
            if (runCatching { InetAddress.getByName(inner) as? Inet6Address }.getOrNull() == null) return null
        } else if (host[0].isDigit()) {
            val octets = host.split('.').map { it.toIntOrNull() ?: 999 }
            if (octets.size != 4 || octets.any { it > 255 } || octets.all { it == 0 }) return null
        }
        val port = m.groupValues[2].toIntOrNull() ?: return null
        if (port !in 1..65535) return null
        return "http://$t"
    }

    /** A word of a command's output that is an address: its chars [start, end) and what it opens. */
    data class Word(val start: Int, val end: Int, val url: String)

    /** The words of [text] that are wholly an address, the brackets, quotes
     *  and sentence punctuation around them left out. */
    fun words(text: String): List<Word> {
        if (!text.contains(':')) return emptyList()
        val out = ArrayList<Word>()
        var i = 0
        while (i < text.length) {
            while (i < text.length && text[i].isWhitespace()) i++
            var j = i
            while (j < text.length && !text[j].isWhitespace()) j++
            var s = i
            var e = j
            i = j
            while (s < e && "([{<\"'`".indexOf(text[s]) >= 0) s++
            while (s < e) {
                val c = text[e - 1]
                val w = text.substring(s, e)
                val drop = when {
                    ".,;:!?\"'`>".indexOf(c) >= 0 -> true
                    c == ')' -> w.count { it == '(' } < w.count { it == ')' }
                    c == ']' -> w.count { it == '[' } < w.count { it == ']' }
                    c == '}' -> w.count { it == '{' } < w.count { it == '}' }
                    else -> false
                }
                if (!drop) break
                e--
            }
            if (e - s < 6 || !text.substring(s, e).contains(':')) continue
            url(text.substring(s, e))?.let { out.add(Word(s, e, it)) }
        }
        return out
    }

    /** The look of code made a link: code's own colour, underlined as the one sign it can be tapped. */
    val linkStyles = TextLinkStyles(SpanStyle(textDecoration = TextDecoration.Underline))

    /** A command's output with its addresses links, in the output's own colour. */
    fun linked(text: String): AnnotatedString = buildAnnotatedString {
        var at = 0
        for (w in words(text)) {
            append(text, at, w.start)
            withLink(LinkAnnotation.Url(w.url, linkStyles)) { append(text, w.start, w.end) }
            at = w.end
        }
        append(text, at, text.length)
    }

    /** A loopback address (localhost:3000) means nothing on the phone. */
    fun isLoopback(url: String): Boolean {
        val host = runCatching { URI(url).host }.getOrNull()?.lowercase()?.trim('[', ']') ?: return false
        return host == "localhost" || host.endsWith(".localhost") || host == "::1" || host.startsWith("127.")
    }

}
