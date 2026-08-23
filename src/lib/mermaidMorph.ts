/**
 * Streaming morph engine for beautiful-mermaid SVGs.
 *
 * During streaming a diagram re-renders every few hundred ms and every render is a
 * fresh ELK layout — swapping innerHTML makes the whole graph teleport (抖动). This
 * module instead keeps ONE live <svg> and morphs it toward each new render:
 *
 * - Surviving elements (matched by beautiful-mermaid's semantic data-* keys:
 *   data-id / data-from+data-to / data-actor / data-entity1+2 …) glide from their
 *   old position to the new one (FLIP via WAAPI transform — CSS transforms on SVG
 *   children operate in user-space units, so viewBox-coordinate deltas are exact
 *   at any on-screen scale).
 * - Polyline/line edges with a stable key and matching point counts are lerped
 *   point-by-point in a rAF loop, so arrows stretch WITH their gliding endpoints.
 * - Brand-new elements fade in; vanished ones are removed instantly (streaming is
 *   append-mostly, removals are re-keys that come back a frame later).
 * - The root viewBox + width/height are lerped in the same rAF loop with the same
 *   easing, so the container grows smoothly instead of jumping per render.
 *
 * All animations share one duration/easing → the graph reads as a single organic
 * morph, not N independent tweens.
 */

const MORPH_DURATION_MS = 200;

// easeOutCubic — matches the WAAPI easing below so rAF-lerped parts (viewBox,
// edge points) stay in lockstep with WAAPI-driven parts (node glides, fades).
const EASING_CSS = 'cubic-bezier(0.33, 1, 0.68, 1)';
function easeOutCubic(t: number): number {
    return 1 - Math.pow(1 - t, 3);
}

/** Stable identity for a top-level SVG element across independent renders. */
function keyOf(el: Element, occurrence: Map<string, number>): string {
    const parts: string[] = [el.tagName, el.getAttribute('class') ?? ''];
    let hasData = false;
    // Only identity-ish data attributes: geometry-ish ones (data-style,
    // data-arrow-*, data-line-style…) may legitimately change between renders
    // and must not break the match.
    for (const name of ['data-id', 'data-from', 'data-to', 'data-label', 'data-actor', 'data-entity1', 'data-entity2']) {
        const v = el.getAttribute(name);
        if (v !== null) {
            hasData = true;
            parts.push(`${name}=${v}`);
        }
    }
    if (!hasData) parts.push('#anon');
    const base = parts.join('|');
    // Duplicate keys (e.g. two parallel edges A→B, or anonymous elements of the
    // same tag/class) are disambiguated by occurrence order.
    const n = occurrence.get(base) ?? 0;
    occurrence.set(base, n + 1);
    return `${base}|${n}`;
}

function parsePoints(attr: string | null): number[] | null {
    if (!attr) return null;
    const nums = attr
        .trim()
        .split(/[\s,]+/)
        .map(Number);
    return nums.length >= 4 && nums.every(Number.isFinite) ? nums : null;
}

function parseViewBox(attr: string | null): number[] | null {
    const nums = attr
        ?.trim()
        .split(/[\s,]+/)
        .map(Number);
    return nums && nums.length === 4 && nums.every(Number.isFinite) ? nums : null;
}

interface ActiveMorph {
    cancel: () => void;
}
const activeMorphs = new WeakMap<Element, ActiveMorph>();

/**
 * Morph the live SVG inside `host` toward `newSvg`. Falls back to an instant
 * innerHTML swap whenever the DOM isn't in a morphable state (first render,
 * hidden/unmeasurable element, malformed input).
 */
export function morphMermaidSvg(host: HTMLElement, newSvg: string): void {
    const liveRoot = host.querySelector('svg');
    if (!liveRoot) {
        host.innerHTML = newSvg;
        return;
    }

    // A morph may still be running (updates can outrun the duration). Finish it
    // instantly first: getBBox ignores CSS transforms, so measurements are only
    // trustworthy against settled geometry.
    activeMorphs.get(liveRoot)?.cancel();

    const parsed = new DOMParser().parseFromString(newSvg, 'image/svg+xml').documentElement;
    if (parsed.nodeName !== 'svg') {
        host.innerHTML = newSvg;
        return;
    }
    const newRoot = parsed as unknown as SVGSVGElement;

    // ---- measure OLD ----
    const oldByKey = new Map<string, { cx: number; cy: number; points: number[] | null }>();
    {
        const occ = new Map<string, number>();
        for (const el of Array.from(liveRoot.children)) {
            if (el.tagName === 'style' || el.tagName === 'defs') continue;
            const key = keyOf(el, occ);
            try {
                const b = (el as SVGGraphicsElement).getBBox();
                oldByKey.set(key, {
                    cx: b.x + b.width / 2,
                    cy: b.y + b.height / 2,
                    points: parsePoints(el.getAttribute('points')),
                });
            } catch {
                /* unmeasurable (display:none subtree) → treated as new */
            }
        }
    }
    const oldViewBox = parseViewBox(liveRoot.getAttribute('viewBox'));
    const oldW = parseFloat(liveRoot.getAttribute('width') || '');
    const oldH = parseFloat(liveRoot.getAttribute('height') || '');
    const newViewBox = parseViewBox(newRoot.getAttribute('viewBox'));
    const newW = parseFloat(newRoot.getAttribute('width') || '');
    const newH = parseFloat(newRoot.getAttribute('height') || '');

    const canMorph = oldByKey.size > 0 && oldViewBox && newViewBox && Number.isFinite(oldW) && Number.isFinite(newW);
    if (!canMorph) {
        host.innerHTML = newSvg;
        return;
    }

    // ---- patch DOM (root attrs except size; children wholesale) ----
    for (const attr of Array.from(newRoot.attributes)) {
        if (attr.name === 'viewBox' || attr.name === 'width' || attr.name === 'height') continue;
        liveRoot.setAttribute(attr.name, attr.value);
    }
    liveRoot.replaceChildren(...Array.from(newRoot.children).map(c => document.importNode(c, true)));

    // ---- measure NEW + animate ----
    const animations: Animation[] = [];
    const lerpedEdges: { el: Element; from: number[]; to: number[] }[] = [];
    {
        const occ = new Map<string, number>();
        for (const el of Array.from(liveRoot.children)) {
            if (el.tagName === 'style' || el.tagName === 'defs') continue;
            const key = keyOf(el, occ);
            const old = oldByKey.get(key);
            if (!old) {
                animations.push((el as SVGElement).animate([{ opacity: 0 }, { opacity: 1 }], { duration: MORPH_DURATION_MS, easing: EASING_CSS }));
                continue;
            }
            const newPoints = parsePoints(el.getAttribute('points'));
            if (old.points && newPoints && old.points.length === newPoints.length) {
                if (old.points.some((v, i) => v !== newPoints[i])) {
                    lerpedEdges.push({ el, from: old.points, to: newPoints });
                }
                continue;
            }
            try {
                const b = (el as SVGGraphicsElement).getBBox();
                const dx = old.cx - (b.x + b.width / 2);
                const dy = old.cy - (b.y + b.height / 2);
                if (Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5) {
                    animations.push(
                        (el as SVGElement).animate([{ transform: `translate(${dx}px, ${dy}px)` }, { transform: 'none' }], {
                            duration: MORPH_DURATION_MS,
                            easing: EASING_CSS,
                        })
                    );
                }
            } catch {
                /* leave it in place */
            }
        }
    }

    // ---- rAF loop: root size + edge points ----
    const vbFrom = oldViewBox!;
    const vbTo = newViewBox!;
    const sizeChanged = vbFrom.some((v, i) => v !== vbTo[i]) || oldW !== newW || oldH !== newH;
    let raf = 0;
    const start = performance.now();
    const pointsToAttr = (pts: number[]): string => {
        let s = '';
        for (let i = 0; i < pts.length; i += 2) s += (i ? ' ' : '') + pts[i] + ',' + pts[i + 1];
        return s;
    };
    const applyFinal = () => {
        liveRoot.setAttribute('viewBox', vbTo.join(' '));
        liveRoot.setAttribute('width', String(newW));
        liveRoot.setAttribute('height', String(newH));
        for (const e of lerpedEdges) e.el.setAttribute('points', pointsToAttr(e.to));
    };
    const tick = (now: number) => {
        const t = Math.min(1, (now - start) / MORPH_DURATION_MS);
        const k = easeOutCubic(t);
        if (sizeChanged) {
            liveRoot.setAttribute('viewBox', vbFrom.map((v, i) => v + (vbTo[i] - v) * k).join(' '));
            liveRoot.setAttribute('width', String(oldW + (newW - oldW) * k));
            liveRoot.setAttribute('height', String(oldH + (newH - oldH) * k));
        }
        for (const e of lerpedEdges) {
            e.el.setAttribute('points', pointsToAttr(e.from.map((v, i) => v + (e.to[i] - v) * k)));
        }
        if (t < 1) {
            raf = requestAnimationFrame(tick);
        } else {
            applyFinal();
            activeMorphs.delete(liveRoot);
        }
    };
    if (sizeChanged || lerpedEdges.length) {
        raf = requestAnimationFrame(tick);
    } else {
        applyFinal();
    }

    activeMorphs.set(liveRoot, {
        cancel: () => {
            cancelAnimationFrame(raf);
            for (const a of animations) a.cancel();
            applyFinal();
            activeMorphs.delete(liveRoot);
        },
    });
}
