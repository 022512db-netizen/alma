// The personal look's one material: frosted glass on the solid page, a
// hairline of light on its edge and a soft shadow under it. Cards,
// bubbles, the header controls and the composer all wear it, so the
// screen reads as one surface with things resting on it.
// Port of Personal/PersonalGlass.swift.

package me.yetone.alma.personal

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.asAndroidPath
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.chrisbanes.haze.HazeStyle
import dev.chrisbanes.haze.HazeTint
import dev.chrisbanes.haze.hazeEffect
import me.yetone.alma.design.LocalHaze
import me.yetone.alma.design.hasSource
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Theme
import me.yetone.alma.design.pressable
import me.yetone.alma.design.sysFont
import me.yetone.alma.support.Haptics

enum class GlassWeight {
    /** Cards, controls, the composer. */
    Regular,
    /** The reader's own bubble: quieter than what Alma hands over. */
    Light,
}

/** A shadow of [color] around [shape], drawn only outside it (so it never greys translucent glass). */
fun Modifier.tintedShadow(shape: Shape, color: Color, radius: Dp, dy: Dp): Modifier =
    if (color.alpha <= 0f) this else this.drawBehind {
        val outline = shape.createOutline(size, layoutDirection, this)
        val path = Path().apply {
            when (outline) {
                is androidx.compose.ui.graphics.Outline.Rectangle -> addRect(outline.rect)
                is androidx.compose.ui.graphics.Outline.Rounded -> addRoundRect(outline.roundRect)
                is androidx.compose.ui.graphics.Outline.Generic -> addPath(outline.path)
            }
        }.asAndroidPath()
        val paint = android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG).apply {
            this.color = android.graphics.Color.TRANSPARENT
            // SwiftUI's shadow radius is a blur radius; Skia's shadow layer
            // takes about the same number for a similar spread.
            setShadowLayer(radius.toPx().coerceAtLeast(0.5f), 0f, dy.toPx(), color.toArgb())
        }
        val canvas = drawContext.canvas.nativeCanvas
        canvas.save()
        canvas.clipOutPath(path)
        canvas.drawPath(path, paint)
        canvas.restore()
    }

/**
 * Frosted glass in [shape]: blurs the page behind it when a glass source is
 * provided (`LocalHaze`), then the light or regular tint, a 0.5dp edge of
 * light and, unless [shadow] is off, a near and a soft far shadow.
 */
fun Modifier.personalGlass(shape: Shape, weight: GlassWeight = GlassWeight.Regular, shadow: Boolean = true): Modifier = composed {
    val haze = LocalHaze.current
    val tint = if (weight == GlassWeight.Regular) Theme.Personal.glass else Theme.Personal.glassLight
    val page = Theme.Personal.page
    val shadowed = if (!shadow) this else this
        .tintedShadow(shape, Theme.Personal.shadow, if (weight == GlassWeight.Regular) 15.dp else 10.dp, if (weight == GlassWeight.Regular) 10.dp else 6.dp)
        .tintedShadow(shape, Theme.Personal.shadowNear, 1.dp, 1.dp)
    val clipped = shadowed.clip(shape)
    // Visual effects off: the material over the page, as with no source
    // (the blur was redrawn each time what is under it moved).
    val filled = if (haze != null && haze.hasSource && !me.yetone.alma.design.plainEffects) {
        clipped.hazeEffect(haze, HazeStyle(backgroundColor = page, tints = listOf(HazeTint(tint)), blurRadius = 24.dp, noiseFactor = 0f))
    } else if (haze != null) {
        // Rows scroll under it but stay out of the blur (a chat holding a
        // widget): Haze would draw nothing, so the composer was clear and
        // the reply read through what was typed. The material over the
        // page itself, which hides them.
        clipped.background(page).background(tint)
    } else {
        // Nothing to blur: the material over the solid page.
        clipped.background(page.copy(alpha = 0.35f)).background(tint)
    }
    filled.border(0.5.dp, Theme.Personal.glassEdge, shape)
}

/** The raised white chip: a selected segment, an action's verb. */
fun Modifier.personalChip(shape: Shape): Modifier = composed {
    this.tintedShadow(shape, Theme.Personal.shadowNear.copy(alpha = (Theme.Personal.shadowNear.alpha * 2).coerceAtMost(1f)), 1.5.dp, 1.dp)
        .clip(shape).background(Theme.Personal.chip)
}

/** A 44dp frosted circle holding one symbol: the header's controls. */
@Composable
fun GlassCircleButton(symbol: String, label: String, badge: Boolean = false, modifier: Modifier = Modifier, action: () -> Unit) {
    Box(
        modifier.size(44.dp)
            .pressable {
                Haptics.selection()
                action()
            }
            .semantics { contentDescription = label },
    ) {
        Box(Modifier.size(44.dp).personalGlass(CircleShape), contentAlignment = Alignment.Center) {
            Sym(symbol, 17.dp, Theme.Personal.ink)
        }
        if (badge) {
            Box(Modifier.align(Alignment.TopEnd).offset(x = (-6).dp, y = 6.dp).size(8.dp).clip(CircleShape).background(me.yetone.alma.design.Sys.orange))
        }
    }
}

/** A small coloured disc with a white glyph: what a panel or card is about. */
@Composable
fun PersonalDot(symbol: String, tint: Color, size: Dp = 22.dp) {
    Box(Modifier.size(size).clip(CircleShape).background(tint), contentAlignment = Alignment.Center) {
        Sym(symbol, size * 0.5f, Color.White)
    }
}

/** The larger rounded tile a routine wears. */
@Composable
fun PersonalTile(symbol: String, tint: Color) {
    Box(Modifier.size(38.dp).clip(RoundedCornerShape(11.dp)).background(tint), contentAlignment = Alignment.Center) {
        Sym(symbol, 17.dp, Color.White)
    }
}

/**
 * A sentence in two tones: the fact in ink, the rest quieter. The page's
 * headline and every panel's summary are written this way.
 */
@Composable
fun TwoTone(
    lead: String,
    rest: String,
    size: Int = 22,
    restColor: Color = Theme.Personal.mutedOnPage,
    restWeight: FontWeight = FontWeight.SemiBold,
    modifier: Modifier = Modifier,
    maxLines: Int = Int.MAX_VALUE,
) {
    // Full-width CJK punctuation already carries its own space.
    val last = lead.lastOrNull()?.code ?: 0
    val sep = if (last in 0x3000..0x303F || last in 0xFF00..0xFFEF) "" else " "
    val ink = Theme.Personal.ink
    val text = buildAnnotatedString {
        withStyle(SpanStyle(color = ink)) { append(me.yetone.alma.support.L10n.tr(lead)) }
        if (rest.isNotEmpty()) withStyle(SpanStyle(color = restColor, fontWeight = restWeight)) { append(sep + me.yetone.alma.support.L10n.tr(rest)) }
    }
    val base = sysFont(size, FontWeight.SemiBold)
    androidx.compose.material3.Text(
        text,
        modifier.fillMaxWidth(),
        maxLines = maxLines,
        overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis,
        style = base.copy(
            letterSpacing = if (size >= 20) (-0.4).sp else (-0.1).sp,
            lineHeight = (size * 1.2f + size * 0.08f).sp,
        ),
    )
}
