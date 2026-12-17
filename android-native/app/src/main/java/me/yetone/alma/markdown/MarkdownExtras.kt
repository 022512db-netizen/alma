// What commonmark-java (without the footnote extension) leaves out, and
// what the blank-line block split breaks, brought back for chat: footnotes,
// reference links, GitHub alerts, <details>, the inline HTML models write
// (<kbd>, <sup>, <br>…; see `inlines` in MarkdownBlocks.kt) and LaTeX.
// Port of Markdown/MarkdownExtras.swift (X: pancraslu89217).

package me.yetone.alma.markdown

import android.content.Context
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import me.yetone.alma.design.Hairline
import me.yetone.alma.design.Mono
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Sys
import me.yetone.alma.design.Theme
import me.yetone.alma.design.pressable
import me.yetone.alma.design.sysFont
import ru.noties.jlatexmath.JLatexMathAndroid
import ru.noties.jlatexmath.JLatexMathDrawable

// MARK: - Whole-text passes

private fun isFence(line: String): Boolean {
    val t = line.trimStart(' ')
    return t.startsWith("```") || t.startsWith("~~~")
}

/** [transform] applied to the parts of [line] outside `code spans`. */
internal fun outsideCode(line: String, transform: (String) -> String): String {
    if (line.indexOf('`') < 0) return transform(line)
    return line.split("`").mapIndexed { i, s -> if (i % 2 == 0) transform(s) else s }.joinToString("`")
}

/**
 * Footnotes: `[^id]` becomes a superscript number and the `[^id]: …` lines
 * move to a list at the end, numbered in order of first mention. A
 * reference with no definition (yet, while streaming) stays as written,
 * the way GitHub leaves it.
 */
object Footnotes {
    private val definition = Regex("""^ {0,3}\[\^([^\]\s]+)\]:[ \t]?(.*)$""")
    private val reference = Regex("""\[\^([^\]\s]+)\](?!:)""")

    /** The text with definitions taken out and references numbered, and the
     *  notes as a markdown ordered list ("" when there are none). */
    fun extract(text: String): Pair<String, String> {
        if (!text.contains("[^")) return text to ""
        val defs = mutableListOf<Pair<String, String>>()
        val kept = mutableListOf<String>()
        var inFence = false
        var lastWasDef = false
        for (line in text.split("\n")) {
            if (isFence(line)) inFence = !inFence
            val m = if (inFence) null else definition.matchEntire(line)
            if (m != null) {
                defs.add(m.groupValues[1] to m.groupValues[2])
                lastWasDef = true
                continue
            }
            // An indented line right under a definition continues it.
            if (lastWasDef && !inFence && line.startsWith("  ") && line.isNotBlank()) {
                val (id, body) = defs.last()
                defs[defs.size - 1] = id to "$body ${line.trim()}"
                continue
            }
            lastWasDef = false
            kept.add(line)
        }
        if (defs.isEmpty()) return text to ""
        val known = defs.map { it.first }.toSet()
        val order = mutableListOf<String>()
        inFence = false
        val out = kept.map { line ->
            if (isFence(line)) inFence = !inFence
            if (inFence || !line.contains("[^")) line
            else outsideCode(line) { seg ->
                reference.replace(seg) { m ->
                    val id = m.groupValues[1]
                    if (id !in known) m.value
                    else {
                        if (id !in order) order.add(id)
                        superscript(order.indexOf(id) + 1)
                    }
                }
            }
        }
        for ((id, _) in defs) if (id !in order) order.add(id)
        val bodies = LinkedHashMap<String, String>()
        for ((id, body) in defs) bodies.putIfAbsent(id, body)
        val notes = order.mapIndexed { i, id -> "${i + 1}. ${bodies[id] ?: ""}" }.joinToString("\n")
        return out.joinToString("\n") to notes
    }

    fun superscript(n: Int): String {
        val digits = "⁰¹²³⁴⁵⁶⁷⁸⁹"
        return n.toString().map { digits[it - '0'] }.joinToString("")
    }
}

/**
 * `[label]: url` definitions. The text is split at blank lines before
 * commonmark sees it, so a definition sits in a block of its own and every
 * `[text][label]` elsewhere printed as brackets: each block that might use
 * one gets the definitions appended (they draw nothing).
 */
object LinkDefinitions {
    private val line = Regex("""^ {0,3}\[[^\]^\n][^\]\n]*\]:[ \t]*\S+.*$""")

    fun isDefinition(s: String): Boolean = line.matches(s)

    fun collect(text: String): List<String> {
        if (!text.contains("]:")) return emptyList()
        var inFence = false
        val out = mutableListOf<String>()
        for (l in text.split("\n")) {
            if (isFence(l)) { inFence = !inFence; continue }
            if (!inFence && isDefinition(l)) out.add(l)
        }
        return out
    }
}

// MARK: - Math

/**
 * LaTeX drawn by JLaTeXMath. Inline math travels through commonmark as an
 * inline image (`alma-math:` + the LaTeX, base64url) so its `_` and `\`
 * aren't read as markdown; `inlines` draws it as inline content.
 */
object MathText {
    // Pandoc's rule, so prices stay prices: the opening $ is followed by a
    // non-space, the closing one follows a non-space and is not followed by
    // a digit ("$5 and $10" is not math).
    private val dollar = Regex("""(?<![\\$\w])\$(?=[^\s$])([^$\n]*?[^\s$\\])\$(?![$\d])""")
    private val double = Regex("""\$\$(.+?)\$\$""")
    private val paren = Regex("""\\\((.+?)\\\)""")
    const val SCHEME = "alma-math:"

    fun rewrite(block: String): String {
        if (!block.contains('$') && !block.contains("\\(")) return block
        var inFence = false
        return block.split("\n").joinToString("\n") { line ->
            if (isFence(line)) inFence = !inFence
            if (inFence) line else outsideCode(line) { s ->
                var r = s
                if (r.contains("$$")) r = double.replace(r) { inlineMarkdown(it.groupValues[1]) }
                if (r.contains('$')) r = dollar.replace(r) { inlineMarkdown(it.groupValues[1]) }
                if (r.contains("\\(")) r = paren.replace(r) { if (TeXProse.isProse(it.groupValues[1])) it.value else inlineMarkdown(it.groupValues[1]) }
                r
            }
        }
    }

    fun inlineMarkdown(latex: String): String {
        val b64 = java.util.Base64.getUrlEncoder().withoutPadding().encodeToString(latex.toByteArray())
        return "![math]($SCHEME$b64)"
    }

    fun latex(url: String): String? {
        if (!url.startsWith(SCHEME)) return null
        return runCatching { String(java.util.Base64.getUrlDecoder().decode(url.substring(SCHEME.length))) }.getOrNull()
    }
}

/**
 * Prose between \[ and \] or \( and \) is no TeX: the backslashes only
 * escape the brackets, as CommonMark reads them. Models escape brackets
 * around words, as Codex's memory citations do,
 * note=\[Storage and delivery constraints\] (X: @Tomyu_2034). The desktop
 * parser's rule (proseInMath), as iOS has it: none of the characters TeX
 * is written with, and a word of four letters or more, or two words of two
 * letters or more one of which has three, or two letters in a row of Han,
 * kana or Hangul. \(x\), \(dx dy\), \(sin x\) stay math.
 */
object TeXProse {
    private val spaceless = setOf(
        Character.UnicodeScript.HAN, Character.UnicodeScript.HIRAGANA,
        Character.UnicodeScript.KATAKANA, Character.UnicodeScript.HANGUL,
    )

    fun isProse(s: CharSequence): Boolean {
        if (s.any { it in "\\^_{}=+<>|&\$" }) return false
        var run = 0
        var i = 0
        while (i < s.length) {
            val cp = Character.codePointAt(s, i)
            if (Character.isLetter(cp) && Character.UnicodeScript.of(cp) in spaceless) {
                if (++run >= 2) return true
            } else {
                run = 0
            }
            i += Character.charCount(cp)
        }
        var words = 0
        var three = false
        for (field in s.split(Regex("\\s+"))) {
            val w = trimPunct(field)
            var letters = 0
            var j = 0
            while (j < w.length) {
                val cp = Character.codePointAt(w, j)
                if (Character.isLetter(cp)) {
                    letters++
                } else if (cp != '\''.code && cp != '-'.code && cp != 0x2019) {
                    letters = 0 // sin(x), 2x: no word
                    break
                }
                j += Character.charCount(cp)
            }
            if (letters >= 4) return true
            if (letters >= 2) {
                words++
                three = three || letters == 3
            }
        }
        return words >= 2 && three
    }

    /** Whether a line beginning \\[ opens display math: not when prose follows the bracket. */
    fun opensBracketMath(bare: String): Boolean {
        if (!bare.startsWith("\\[")) return false
        val body = bare.substring(2)
        val end = body.indexOf("\\]")
        return !isProse(if (end >= 0) body.substring(0, end) else body)
    }

    private fun isPunct(cp: Int): Boolean = when (Character.getType(cp).toByte()) {
        Character.CONNECTOR_PUNCTUATION, Character.DASH_PUNCTUATION, Character.START_PUNCTUATION,
        Character.END_PUNCTUATION, Character.INITIAL_QUOTE_PUNCTUATION, Character.FINAL_QUOTE_PUNCTUATION,
        Character.OTHER_PUNCTUATION -> true
        else -> false
    }

    private fun trimPunct(s: String): String {
        var a = 0
        var b = s.length
        while (a < b && isPunct(Character.codePointAt(s, a))) a += Character.charCount(Character.codePointAt(s, a))
        while (b > a && isPunct(Character.codePointBefore(s, b))) b -= Character.charCount(Character.codePointBefore(s, b))
        return s.substring(a, b)
    }
}

/** JLaTeXMath drawables, or null where it can't parse the LaTeX. */
internal object MathImages {
    @Volatile private var ready = false
    @Volatile private var warmStarted = false
    private val warmScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val cache = me.yetone.alma.support.Lru<String, Any>(300)
    private val none = Any()

    fun warm(context: Context) {
        if (ready || warmStarted) return
        warmStarted = true
        val app = context.applicationContext
        warmScope.launch { ensureInit(app) }
    }

    private fun ensureInit(app: Context) {
        if (!ready) synchronized(this) { if (!ready) { JLatexMathAndroid.init(app); ready = true } }
    }

    private fun cacheKey(latex: String, px: Float, color: Int) = "$px|$color|$latex"

    fun cachedEntry(latex: String, px: Float, color: Int): Pair<Boolean, JLatexMathDrawable?> {
        val hit = cache.get(cacheKey(latex, px, color)) ?: return false to null
        return true to (hit as? JLatexMathDrawable)
    }

    fun drawable(context: Context, latex: String, px: Float, color: Int): JLatexMathDrawable? {
        ensureInit(context.applicationContext)
        val key = cacheKey(latex, px, color)
        val hit = cache.getOrPut(key) {
            runCatching { JLatexMathDrawable.builder(latex.trim()).textSize(px).color(color).align(JLatexMathDrawable.ALIGN_LEFT).build() }.getOrNull() ?: none
        }
        return hit as? JLatexMathDrawable
    }

    fun inlineId(latex: String) = "math:$latex"

    @Composable
    fun inlineContent(latexes: Collection<String>, density: Density, fontPx: Float): Map<String, InlineTextContent> {
        if (latexes.isEmpty()) return emptyMap()
        val context = LocalContext.current
        val color = LocalContentColor.current.toArgb()
        val unique = remember(latexes) { if (latexes is Set<String>) latexes else latexes.toSet() }
        val initial = remember(unique, fontPx, color) {
            val out = LinkedHashMap<String, JLatexMathDrawable?>(unique.size)
            var allHit = true
            for (latex in unique) {
                val (hit, d) = cachedEntry(latex, fontPx, color)
                if (hit) out[latex] = d else allHit = false
            }
            allHit to out
        }
        val resolved by produceState(initialValue = initial.second, unique, fontPx, color) {
            if (initial.first) {
                value = initial.second
                return@produceState
            }
            warm(context)
            value = withContext(Dispatchers.Default) {
                val out = LinkedHashMap<String, JLatexMathDrawable?>(unique.size)
                for (latex in unique) out[latex] = drawable(context, latex, fontPx, color)
                out
            }
        }
        return remember(unique, resolved, density, fontPx, color) {
            unique.associate { latex ->
                val hasValue = resolved.containsKey(latex)
                val d = resolved[latex]
                val w = d?.intrinsicWidth ?: (if (hasValue) 1 else (fontPx * 0.8f).toInt().coerceAtLeast(1))
                val h = d?.intrinsicHeight ?: (if (hasValue) 1 else fontPx.toInt().coerceAtLeast(1))
                val ph = with(density) { Placeholder(w.toSp(), h.toSp(), PlaceholderVerticalAlign.TextCenter) }
                inlineId(latex) to InlineTextContent(ph) {
                    if (d == null) {
                        if (hasValue) Text(latex, fontFamily = Mono, fontSize = 13.sp)
                    } else {
                        Canvas(Modifier.size(with(density) { w.toDp() }, with(density) { h.toDp() })) {
                            drawIntoCanvas { d.setBounds(0, 0, w, h); d.draw(it.nativeCanvas) }
                        }
                    }
                }
            }
        }
    }
}

/** A `$$…$$` / `\[…\]` block; scrolls sideways when wider than the
 *  column. LaTeX JLaTeXMath can't parse shows as its source. */
@Composable
fun MathBlockView(latex: String) {
    val context = LocalContext.current
    val density = LocalDensity.current
    val color = Theme.Text.primary
    val px = with(density) { 19.sp.toPx() }
    val argb = color.toArgb()
    val cached = remember(latex, px, argb) { MathImages.cachedEntry(latex, px, argb) }
    val resolved by produceState(initialValue = cached, latex, px, argb) {
        if (cached.first) {
            value = cached
            return@produceState
        }
        MathImages.warm(context)
        val d = withContext(Dispatchers.Default) { MathImages.drawable(context, latex, px, argb) }
        value = true to d
    }
    val d = if (resolved.first) resolved.second else null
    if (d == null) {
        Text(latex, fontFamily = Mono, fontSize = 14.sp, color = Sys.secondaryLabel)
        return
    }
    Box(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(vertical = 4.dp), contentAlignment = Alignment.Center) {
        val w = d.intrinsicWidth
        val h = d.intrinsicHeight
        Canvas(Modifier.size(with(density) { w.toDp() }, with(density) { h.toDp() })) {
            drawIntoCanvas { d.setBounds(0, 0, w, h); d.draw(it.nativeCanvas) }
        }
    }
}

// MARK: - Blocks

private val Ink = SolidColor(Color.Black)

private fun lucide(name: String, d: String): ImageVector =
    ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f).apply {
        addPath(addPathNodes(d), stroke = Ink, strokeLineWidth = 2f, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round)
    }.build()

private object AlertIcons {
    val note by lazy { lucide("info", "M2 12A10 10 0 1 0 22 12A10 10 0 1 0 2 12ZM12 16L12 12M12 8L12.01 8") }
    val tip by lazy { lucide("lightbulb", "M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5M9 18h6M10 22h4") }
    val important by lazy { lucide("message-square-warning", "M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2zM12 7v2M12 13h.01") }
    val warning by lazy { lucide("triangle-alert", "M21.73 18l-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3M12 9v4M12 17h.01") }
    val caution by lazy { lucide("octagon-alert", "M12 16h.01M12 8v4M15.312 2a2 2 0 0 1 1.414.586l4.688 4.688A2 2 0 0 1 22 8.688v6.624a2 2 0 0 1-.586 1.414l-4.688 4.688a2 2 0 0 1-1.414.586H8.688a2 2 0 0 1-1.414-.586l-4.688-4.688A2 2 0 0 1 2 15.312V8.688a2 2 0 0 1 .586-1.414l4.688-4.688A2 2 0 0 1 8.688 2z") }
}

/** GitHub's `> [!NOTE]` callouts. */
@Composable
fun AlertBlockView(kind: String, text: String, streaming: Boolean = false) {
    val (title, icon, color) = when (kind) {
        "TIP" -> Triple("Tip", AlertIcons.tip, Sys.green)
        "IMPORTANT" -> Triple("Important", AlertIcons.important, Sys.purple)
        "WARNING" -> Triple("Warning", AlertIcons.warning, Sys.orange)
        "CAUTION" -> Triple("Caution", AlertIcons.caution, Sys.red)
        else -> Triple("Note", AlertIcons.note, Sys.blue)
    }
    Column(
        Modifier.drawWithContent {
            drawContent()
            drawRect(color, Offset.Zero, androidx.compose.ui.geometry.Size(2.dp.toPx(), size.height))
        }.padding(start = 12.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Icon(icon, null, Modifier.size(16.dp), tint = color)
            Text(title, style = sysFont(15).copy(fontWeight = FontWeight.SemiBold), color = color)
        }
        if (text.isNotEmpty()) MarkdownText(text, streaming)
    }
}

private val detailsEase = CubicBezierEasing(.23f, 1f, .32f, 1f)

/** `<details><summary>…</summary>…</details>`: closed until tapped. */
@Composable
fun DetailsBlockView(summary: String, text: String, streaming: Boolean = false) {
    var open by rememberSaveable { mutableStateOf(false) }
    val turn by animateFloatAsState(if (open) 90f else 0f, tween(200, easing = detailsEase), label = "details")
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(
            Modifier.pressable(scale = 1f) { open = !open },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(Modifier.rotate(turn)) { Sym("chevron.right", 13.dp, Sys.secondaryLabel) }
            Text(summary.ifEmpty { "Details" }, style = sysFont(17).copy(fontWeight = FontWeight.Medium), color = Theme.Text.primary)
        }
        if (open && text.isNotEmpty()) Box(Modifier.padding(start = 18.dp)) { MarkdownText(text, streaming) }
    }
}

/** The footnotes, under a rule, in smaller type. */
@Composable
fun FootnotesView(text: String) {
    val notes = remember(text) {
        text.split("\n").mapNotNull { l ->
            val dot = l.indexOf(". ")
            if (dot <= 0) null else l.substring(0, dot) to MarkdownParse.parse(l.substring(dot + 2))
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Hairline()
        CompositionLocalProvider(LocalContentColor provides Theme.Text.secondary) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                val style = sysFont(14).copy(lineHeight = 19.sp)
                for ((n, doc) in notes) Row {
                    Text("$n.", Modifier.widthIn(min = 22.dp).padding(end = 6.dp), style = style.copy(fontFeatureSettings = "tnum"), color = Theme.Text.secondary)
                    Box(Modifier.weight(1f)) { MdInlineText(doc.firstChild ?: doc, style) }
                }
            }
        }
    }
}
