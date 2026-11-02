// The Terminal tab's typeface. The Mac's prompt is full of Nerd Font glyphs
// (git branch, folder, powerline arrows); Android ships no font that has
// them, so the app bundles a few patched monospace families and draws the
// prompt the way the Mac does. The system face is not offered: a bold
// prompt segment in it would box out on the Nerd Font glyphs.

package me.yetone.alma.artifacts

import android.content.Context
import android.graphics.Typeface
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.core.content.res.ResourcesCompat
import me.yetone.alma.R
import me.yetone.alma.support.Defaults

enum class TerminalFont(val rawValue: String) {
    Jetbrains("jetbrains"), Hack("hack"), Cascadia("cascadia");

    val id: String get() = rawValue

    val title: String
        get() = when (this) {
            Jetbrains -> "JetBrains Mono"
            Hack -> "Hack"
            Cascadia -> "Cascadia Code"
        }

    /** The bundled regular face; the bold face sits next to it. */
    private val regularRes: Int
        get() = when (this) {
            Jetbrains -> R.font.jetbrainsmononerdfontmono_regular
            Hack -> R.font.hacknerdfontmono_regular
            Cascadia -> R.font.caskaydiacovenerdfontmono_regular
        }
    private val boldRes: Int
        get() = when (this) {
            Jetbrains -> R.font.jetbrainsmononerdfontmono_bold
            Hack -> R.font.hacknerdfontmono_bold
            Cascadia -> R.font.caskaydiacovenerdfontmono_bold
        }

    /** The family for Compose text (sample rows, previews). */
    val fontFamily: FontFamily
        get() = FontFamily(Font(regularRes, FontWeight.Normal), Font(boldRes, FontWeight.Bold))

    /** The regular face for the terminal's canvas renderer. */
    fun typeface(context: Context): Typeface =
        (try { ResourcesCompat.getFont(context, regularRes) } catch (_: Throwable) { null }) ?: Typeface.MONOSPACE

    /** The bold face, for cells drawn bold. */
    fun boldTypeface(context: Context): Typeface =
        (try { ResourcesCompat.getFont(context, boldRes) } catch (_: Throwable) { null }) ?: Typeface.create(Typeface.MONOSPACE, Typeface.BOLD)

    companion object {
        const val defaultsKey = "terminal.font"

        /** Bumped on every change (the `TerminalFont.changed` notification). */
        var changed by mutableIntStateOf(0)
            private set

        /** A prompt line with the glyphs a Nerd Font is for. */
        const val sample = "  main  ~/alma ❯ ls"

        val allCases: List<TerminalFont> get() = entries

        fun fromRaw(raw: String?): TerminalFont? = entries.firstOrNull { it.rawValue == raw }

        var current: TerminalFont
            get() = fromRaw(Defaults.string(defaultsKey)) ?: Jetbrains
            set(newValue) {
                if (newValue == current) return
                Defaults.set(defaultsKey, newValue.rawValue)
                changed++
            }
    }
}
