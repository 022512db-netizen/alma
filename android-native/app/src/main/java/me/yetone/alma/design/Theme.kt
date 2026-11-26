// Design tokens, the port of Design/Theme.swift. Colours mirror the desktop
// palette (src/index.css :root / .dark). iOS system colours (label, fills,
// separators, tints) are reproduced in `Sys` so ported views keep the exact
// values SwiftUI resolves for `.secondary`, `.tertiary`, `Color(.systemFill)`…

package me.yetone.alma.design

import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

/** True while the app renders in dark mode (system or the Appearance setting). */
val LocalDark = staticCompositionLocalOf { false }

/** A light/dark colour pair, like a CSS custom property that flips under `.dark`. */
class Dyn(val light: Color, val dark: Color) {
    val value: Color @Composable @ReadOnlyComposable get() = if (LocalDark.current) dark else light
    fun resolve(dark: Boolean) = if (dark) this.dark else light
}

fun hex(v: Long, alpha: Float = 1f) = Color(
    red = ((v shr 16) and 0xff) / 255f, green = ((v shr 8) and 0xff) / 255f, blue = (v and 0xff) / 255f, alpha = alpha,
)

fun dyn(light: Long, dark: Long) = Dyn(hex(light), hex(dark))
fun dyn(light: Color, dark: Color) = Dyn(light, dark)

object Theme {
    /** Desktop `--primary`: teal in light mode, One Dark blue in dark mode. */
    val accent: Color @Composable @ReadOnlyComposable get() = Palette.primary

    object Palette {
        val background: Color @Composable @ReadOnlyComposable get() = P.background.value
        val foreground: Color @Composable @ReadOnlyComposable get() = P.foreground.value
        val card: Color @Composable @ReadOnlyComposable get() = P.card.value
        val popover: Color @Composable @ReadOnlyComposable get() = P.popover.value
        val primary: Color @Composable @ReadOnlyComposable get() = P.primary.value
        val primaryForeground: Color @Composable @ReadOnlyComposable get() = P.primaryForeground.value
        val secondary: Color @Composable @ReadOnlyComposable get() = P.secondary.value
        val muted: Color @Composable @ReadOnlyComposable get() = P.muted.value
        val mutedForeground: Color @Composable @ReadOnlyComposable get() = P.mutedForeground.value
        val border: Color @Composable @ReadOnlyComposable get() = P.border.value
        val input: Color @Composable @ReadOnlyComposable get() = P.input.value
        val destructive: Color @Composable @ReadOnlyComposable get() = P.destructive.value
        val chatUser: Color @Composable @ReadOnlyComposable get() = P.chatUser.value
        val chatUserForeground: Color @Composable @ReadOnlyComposable get() = P.chatUserForeground.value
    }

    /** Raw pairs, for non-composable code (e.g. the window background). */
    object P {
        val background = dyn(0xffffff, 0x282c34)
        val foreground = dyn(0x1a1a1a, 0xdcdfe4)
        val card = dyn(0xf8fafc, 0x21252b)
        val popover = dyn(0xeef2f6, 0x21252b)
        val primary = dyn(0x7299a0, 0x61afef)
        val primaryForeground = dyn(0xf8fafc, 0x0c111a)
        val secondary = dyn(0xe8ecf1, 0x3e4451)
        val muted = dyn(0xf1f5f9, 0x3b404c)
        val mutedForeground = dyn(0x64748b, 0x8b92a4)
        val border = dyn(0xe2e8f0, 0x3e4451)
        val input = dyn(0xe2e8f0, 0x4b5263)
        val destructive = dyn(0xc45c5c, 0xb56b6f)
        val chatUser = dyn(0x7299a0, 0x2f3643)
        val chatUserForeground = dyn(0xf8fafc, 0xf6f8fb)
        val surfaceCard = dyn(0xf2f4f7, 0x30353f)
    }

    object Bubble {
        val user: Color @Composable @ReadOnlyComposable get() = Palette.chatUser
        val userText: Color @Composable @ReadOnlyComposable get() = Palette.chatUserForeground
    }

    object Text {
        val primary: Color @Composable @ReadOnlyComposable get() = Palette.foreground
        val secondary: Color @Composable @ReadOnlyComposable get() = Palette.mutedForeground
        val tertiary: Color @Composable @ReadOnlyComposable get() = Palette.mutedForeground.copy(alpha = 0.7f)
        val destructive: Color @Composable @ReadOnlyComposable get() = Palette.destructive
    }

    object Surface {
        val background: Color @Composable @ReadOnlyComposable get() = Palette.background
        /** Grouped lists (settings, pickers): the desktop sidebar tone. */
        val grouped: Color @Composable @ReadOnlyComposable get() = Palette.card
        val cell: Color @Composable @ReadOnlyComposable get() = Palette.background
        /** A card on the page background (the Projects list's groups). */
        val card: Color @Composable @ReadOnlyComposable get() = P.surfaceCard.value
        val composer: Color @Composable @ReadOnlyComposable get() = Palette.muted
        val code: Color @Composable @ReadOnlyComposable get() = Palette.muted
        val separator: Color @Composable @ReadOnlyComposable get() = Palette.border
        /**
         * An inline `code` span: a wash of the text colour, so it shows on
         * the white thread and on the grey personal page alike.
         */
        val inlineCode: Color @Composable @ReadOnlyComposable get() = inlineCodeP.value
        private val inlineCodeP = dyn(hex(0x1D1D1F, 0.075f), hex(0xFFFFFF, 0.11f))
    }

    object Radius {
        val bubble = 20.dp
        val composer = 22.dp
        val code = 12.dp
        val chip = 14.dp
    }

    object Spacing {
        val gutter = 16.dp
        val messageGap = 18.dp
    }

    /**
     * The personal look (home with Alma, Routines, About you): a cool grey
     * page with frosted glass resting on it. Port of Theme.Personal.
     */
    object Personal {
        object P {
            val page = dyn(0xE4E7EC, 0x111317)
            val ink = dyn(0x1D1D1F, 0xF2F3F5)
            val muted = dyn(0x4C525B, 0xA3A9B2)
            val mutedOnPage = dyn(0x3B424D, 0xB4BAC3)
            /** The flat light-gray disc the mascot sits in. */
            val mascotDisc = dyn(0xD5D8DD, 0x2C3038)
            val glass = dyn(hex(0xFFFFFF, 0.66f), hex(0x262A31, 0.78f))
            val glassLight = dyn(hex(0xFFFFFF, 0.42f), hex(0x262A31, 0.48f))
            val glassEdge = dyn(hex(0xFFFFFF, 0.75f), hex(0xFFFFFF, 0.07f))
            val shadow = dyn(hex(0x1F2D46, 0.08f), hex(0x000000, 0.35f))
            val shadowNear = dyn(hex(0x1F2D46, 0.05f), hex(0x000000, 0.25f))
            val well = dyn(hex(0xFFFFFF, 0.86f), hex(0xFFFFFF, 0.06f))
            val chip = dyn(0xFFFFFF, 0x3A3F48)
            val hairline = dyn(hex(0x3C465A, 0.15f), hex(0xFFFFFF, 0.08f))
            val primary = dyn(0x1D1D1F, 0xF2F3F5)
            val onPrimary = dyn(0xFFFFFF, 0x111317)
            val graphite = dyn(0x24292F, 0x4A525C)
            /** A failed run's mark: a muted warm brick, never alarm red. */
            val rust = dyn(0xA65A45, 0xCF8B74)
            /** What waits on the user: Needs you's count, a pending row's mark. */
            val ochre = dyn(0xB07A22, 0xD6A458)
        }

        val page: Color @Composable @ReadOnlyComposable get() = P.page.value
        val ink: Color @Composable @ReadOnlyComposable get() = P.ink.value
        val muted: Color @Composable @ReadOnlyComposable get() = P.muted.value
        val mutedOnPage: Color @Composable @ReadOnlyComposable get() = P.mutedOnPage.value
        val mascotDisc: Color @Composable @ReadOnlyComposable get() = P.mascotDisc.value
        val glass: Color @Composable @ReadOnlyComposable get() = P.glass.value
        val glassLight: Color @Composable @ReadOnlyComposable get() = P.glassLight.value
        val glassEdge: Color @Composable @ReadOnlyComposable get() = P.glassEdge.value
        val shadow: Color @Composable @ReadOnlyComposable get() = P.shadow.value
        val shadowNear: Color @Composable @ReadOnlyComposable get() = P.shadowNear.value
        val well: Color @Composable @ReadOnlyComposable get() = P.well.value
        val chip: Color @Composable @ReadOnlyComposable get() = P.chip.value
        val hairline: Color @Composable @ReadOnlyComposable get() = P.hairline.value
        val primary: Color @Composable @ReadOnlyComposable get() = P.primary.value
        val onPrimary: Color @Composable @ReadOnlyComposable get() = P.onPrimary.value
        val graphite: Color @Composable @ReadOnlyComposable get() = P.graphite.value
        val rust: Color @Composable @ReadOnlyComposable get() = P.rust.value
        val ochre: Color @Composable @ReadOnlyComposable get() = P.ochre.value

        val blue = hex(0x2F7BF6)
        val amber = hex(0xF0A531)
        val violet = hex(0x7A68DE)
        val coral = hex(0xE3654A)
        val teal = hex(0x3FA796)
        val navy = hex(0x1D3E8A)
        val red = hex(0xE5534B)
    }
}

/**
 * iOS system colours (UIKit's dynamic values, iOS 17–26). SwiftUI's
 * hierarchical styles map as: `.primary` → label, `.secondary` →
 * secondaryLabel, `.tertiary` → tertiaryLabel, `.quaternary` → quaternaryLabel.
 */
object Sys {
    private val labelP = dyn(Color(0xFF000000), Color(0xFFFFFFFF))
    private val secondaryLabelP = dyn(Color(60, 60, 67).copy(alpha = 0.6f), Color(235, 235, 245).copy(alpha = 0.6f))
    private val tertiaryLabelP = dyn(Color(60, 60, 67).copy(alpha = 0.3f), Color(235, 235, 245).copy(alpha = 0.3f))
    private val quaternaryLabelP = dyn(Color(60, 60, 67).copy(alpha = 0.18f), Color(235, 235, 245).copy(alpha = 0.16f))
    private val fillP = dyn(Color(120, 120, 128).copy(alpha = 0.2f), Color(120, 120, 128).copy(alpha = 0.36f))
    private val secondaryFillP = dyn(Color(120, 120, 128).copy(alpha = 0.16f), Color(120, 120, 128).copy(alpha = 0.32f))
    private val tertiaryFillP = dyn(Color(118, 118, 128).copy(alpha = 0.12f), Color(118, 118, 128).copy(alpha = 0.24f))
    private val quaternaryFillP = dyn(Color(116, 116, 128).copy(alpha = 0.08f), Color(118, 118, 128).copy(alpha = 0.18f))
    private val separatorP = dyn(Color(60, 60, 67).copy(alpha = 0.29f), Color(84, 84, 88).copy(alpha = 0.6f))
    private val opaqueSeparatorP = dyn(0xc6c6c8, 0x38383a)
    private val systemBackgroundP = dyn(0xffffff, 0x000000)
    private val secondarySystemBackgroundP = dyn(0xf2f2f7, 0x1c1c1e)
    private val tertiarySystemBackgroundP = dyn(0xffffff, 0x2c2c2e)
    private val groupedBackgroundP = dyn(0xf2f2f7, 0x000000)
    private val secondaryGroupedBackgroundP = dyn(0xffffff, 0x1c1c1e)
    private val redP = dyn(0xff3b30, 0xff453a)
    private val orangeP = dyn(0xff9500, 0xff9f0a)
    private val yellowP = dyn(0xffcc00, 0xffd60a)
    private val greenP = dyn(0x34c759, 0x30d158)
    private val mintP = dyn(0x00c7be, 0x63e6e2)
    private val tealP = dyn(0x30b0c7, 0x40c8e0)
    private val cyanP = dyn(0x32ade6, 0x64d2ff)
    private val blueP = dyn(0x007aff, 0x0a84ff)
    private val indigoP = dyn(0x5856d6, 0x5e5ce6)
    private val purpleP = dyn(0xaf52de, 0xbf5af2)
    private val pinkP = dyn(0xff2d55, 0xff375f)
    private val brownP = dyn(0xa2845e, 0xac8e68)
    private val grayP = dyn(0x8e8e93, 0x8e8e93)
    private val gray2P = dyn(0xaeaeb2, 0x636366)
    private val gray3P = dyn(0xc7c7cc, 0x48484a)
    private val gray4P = dyn(0xd1d1d6, 0x3a3a3c)
    private val gray5P = dyn(0xe5e5ea, 0x2c2c2e)
    private val gray6P = dyn(0xf2f2f7, 0x1c1c1e)

    val label: Color @Composable @ReadOnlyComposable get() = labelP.value
    /**
     * SwiftUI `.secondary`. RootView sets `.foregroundStyle(Theme.Text.primary)`,
     * so hierarchical secondary resolves to that colour at 50% (measured:
     * #1a1a1a→(140,140,140) on white, (220,223,228)→(130,134,140) on dark),
     * not UIKit's secondaryLabel. UIKit-drawn chrome uses [uiSecondaryLabel].
     */
    val secondaryLabel: Color @Composable @ReadOnlyComposable get() = Theme.Text.primary.copy(alpha = 0.5f)
    /** UIKit's secondaryLabel, for system-drawn chrome (search placeholders). */
    val uiSecondaryLabel: Color @Composable @ReadOnlyComposable get() = secondaryLabelP.value
    val tertiaryLabel: Color @Composable @ReadOnlyComposable get() = tertiaryLabelP.value
    val quaternaryLabel: Color @Composable @ReadOnlyComposable get() = quaternaryLabelP.value
    val fill: Color @Composable @ReadOnlyComposable get() = fillP.value
    val secondaryFill: Color @Composable @ReadOnlyComposable get() = secondaryFillP.value
    val tertiaryFill: Color @Composable @ReadOnlyComposable get() = tertiaryFillP.value
    val quaternaryFill: Color @Composable @ReadOnlyComposable get() = quaternaryFillP.value
    val separator: Color @Composable @ReadOnlyComposable get() = separatorP.value
    val opaqueSeparator: Color @Composable @ReadOnlyComposable get() = opaqueSeparatorP.value
    val systemBackground: Color @Composable @ReadOnlyComposable get() = systemBackgroundP.value
    val secondarySystemBackground: Color @Composable @ReadOnlyComposable get() = secondarySystemBackgroundP.value
    val tertiarySystemBackground: Color @Composable @ReadOnlyComposable get() = tertiarySystemBackgroundP.value
    val groupedBackground: Color @Composable @ReadOnlyComposable get() = groupedBackgroundP.value
    val secondaryGroupedBackground: Color @Composable @ReadOnlyComposable get() = secondaryGroupedBackgroundP.value
    val red: Color @Composable @ReadOnlyComposable get() = redP.value
    val orange: Color @Composable @ReadOnlyComposable get() = orangeP.value
    val yellow: Color @Composable @ReadOnlyComposable get() = yellowP.value
    val green: Color @Composable @ReadOnlyComposable get() = greenP.value
    val mint: Color @Composable @ReadOnlyComposable get() = mintP.value
    val teal: Color @Composable @ReadOnlyComposable get() = tealP.value
    val cyan: Color @Composable @ReadOnlyComposable get() = cyanP.value
    val blue: Color @Composable @ReadOnlyComposable get() = blueP.value
    val indigo: Color @Composable @ReadOnlyComposable get() = indigoP.value
    val purple: Color @Composable @ReadOnlyComposable get() = purpleP.value
    val pink: Color @Composable @ReadOnlyComposable get() = pinkP.value
    val brown: Color @Composable @ReadOnlyComposable get() = brownP.value
    val gray: Color @Composable @ReadOnlyComposable get() = grayP.value
    val gray2: Color @Composable @ReadOnlyComposable get() = gray2P.value
    val gray3: Color @Composable @ReadOnlyComposable get() = gray3P.value
    val gray4: Color @Composable @ReadOnlyComposable get() = gray4P.value
    val gray5: Color @Composable @ReadOnlyComposable get() = gray5P.value
    val gray6: Color @Composable @ReadOnlyComposable get() = gray6P.value
    /** SwiftUI `Color.primary`: black / white. */
    val primary: Color @Composable @ReadOnlyComposable get() = labelP.value
}
