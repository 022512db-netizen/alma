/**
 * Dust-burst effect for the thread-title typewriter's delete phase: each batch
 * of deleted characters disintegrates in place — the glyphs blur and drift up
 * as a ghost while a few tiny specks scatter and fade (metalterm-style).
 *
 * Particles render on a shared body-level fixed overlay because the title's
 * container uses `truncate` (overflow:hidden), which would clip anything that
 * drifts outside the line box. Everything is driven by the Web Animations API
 * and self-removes on finish, so no React state or cleanup is involved.
 */

let overlay: HTMLDivElement | null = null;
let measureCtx: CanvasRenderingContext2D | null = null;
let reducedMotionQuery: MediaQueryList | null = null;

// Safety valve: never accumulate unbounded particles if many titles animate at once.
const MAX_OVERLAY_CHILDREN = 140;

function getOverlay(): HTMLDivElement {
    if (overlay && overlay.isConnected) return overlay;
    overlay = document.createElement('div');
    overlay.setAttribute('data-title-dust-layer', '');
    overlay.style.cssText = 'position:fixed;inset:0;pointer-events:none;z-index:2147483647;overflow:hidden;';
    document.body.appendChild(overlay);
    return overlay;
}

function prefersReducedMotion(): boolean {
    if (!reducedMotionQuery) reducedMotionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
    return reducedMotionQuery.matches;
}

function measureTextWidth(text: string, font: string): number {
    if (!measureCtx) measureCtx = document.createElement('canvas').getContext('2d');
    if (!measureCtx || !font) return text.length * 7;
    measureCtx.font = font;
    return measureCtx.measureText(text).width;
}

function animateAndRemove(el: HTMLElement, keyframes: Keyframe[], options: KeyframeAnimationOptions): void {
    el.animate(keyframes, options).onfinish = () => el.remove();
    // Backstop: an occluded window freezes WAAPI animations and onfinish never
    // fires, leaving a half-faded particle stuck on screen until the next paint.
    // Timers are throttled too but do eventually run — hard-remove regardless.
    const duration = typeof options.duration === 'number' ? options.duration : 600;
    setTimeout(() => el.remove(), duration + 3000);
}

/**
 * Spawn the disintegration effect for `removedText`, which was just deleted
 * from the right edge of `textEl`. Call BEFORE the React state update removes
 * the characters, so the measured right edge still includes them.
 */
export function spawnTitleDeleteDust(textEl: HTMLElement, clipEl: HTMLElement, removedText: string): void {
    if (!removedText || prefersReducedMotion()) return;

    const rect = textEl.getBoundingClientRect();
    const clipRect = clipEl.getBoundingClientRect();
    // While a long title is still truncated, the deleted characters are hidden
    // behind the ellipsis — bursting dust over the neighboring UI would look
    // detached from anything. Wait until the text fits.
    if (rect.right > clipRect.right + 1 || rect.width === 0) return;

    const layer = getOverlay();
    if (layer.childElementCount > MAX_OVERLAY_CHILDREN) return;

    const cs = getComputedStyle(textEl);
    const font = cs.font || `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize}/${cs.lineHeight} ${cs.fontFamily}`;
    const removedWidth = Math.min(measureTextWidth(removedText, font), rect.width);
    const fontSize = parseFloat(cs.fontSize) || 14;
    const midY = rect.top + rect.height / 2;

    // 1) Ghost of the removed glyphs: lifts, blurs, and dissolves in place.
    const ghost = document.createElement('span');
    ghost.textContent = removedText;
    ghost.style.cssText = `position:fixed;left:${rect.right - removedWidth}px;top:${rect.top}px;height:${rect.height}px;display:inline-flex;align-items:center;font:${font};color:${cs.color};white-space:pre;will-change:transform,opacity,filter;`;
    layer.appendChild(ghost);
    animateAndRemove(
        ghost,
        [
            { opacity: 0.75, transform: 'translateY(0)', filter: 'blur(0px)' },
            { opacity: 0, transform: `translateY(${-fontSize * 0.45}px)`, filter: 'blur(2.5px)' },
        ],
        { duration: 240, easing: 'cubic-bezier(0.3, 0, 0.55, 1)', fill: 'forwards' }
    );

    // 2) Dust specks: tiny text-colored dots scattering up from where the
    //    glyphs stood, with a slight leftward bias (the caret sweeps left).
    const dotCount = Math.min(2 + removedText.length * 2, 10);
    for (let i = 0; i < dotCount; i++) {
        const dot = document.createElement('span');
        const size = 1.2 + Math.random() * 1.3;
        const startX = rect.right - Math.random() * removedWidth;
        const startY = midY + (Math.random() - 0.5) * fontSize * 0.7;
        dot.style.cssText = `position:fixed;left:${startX}px;top:${startY}px;width:${size}px;height:${size}px;border-radius:50%;background:${cs.color};will-change:transform,opacity;`;
        layer.appendChild(dot);
        const dx = (Math.random() - 0.65) * fontSize * 1.1;
        const dy = -(fontSize * 0.4 + Math.random() * fontSize * 0.9);
        animateAndRemove(
            dot,
            [
                { opacity: 0.85, transform: 'translate(0, 0) scale(1)' },
                { opacity: 0, transform: `translate(${dx}px, ${dy}px) scale(0.25)` },
            ],
            { duration: 300 + Math.random() * 260, easing: 'cubic-bezier(0.16, 1, 0.3, 1)', fill: 'forwards' }
        );
    }
}
