import { atom } from 'jotai';

/**
 * Element pick handoff from the artifact-preview in-app browser.
 *
 * When the user toggles inspect mode in the Preview panel, an in-page review
 * panel lets them click any number of elements and describe a change for each,
 * building up a queue. On "Send" the main process (IabManager) reports the
 * whole batch — for each item: selector, CSS provenance from
 * CSS.getMatchedStylesForNode, viewport box, React owner, plus the user's
 * `message` — back to the renderer. PreviewContainer pushes it into
 * `pendingElementPickAtom`; the active chat page consumes it once and
 * auto-submits, with the structured locations riding invisibly in one
 * `<picked-element>` block (same mechanism as appshots' `<appshot>` blocks) and
 * a readable summary of the requested changes shown in the bubble. No
 * screenshot is captured — the coding agent edits by provenance, not pixels.
 */

export interface PickedElementInfo {
    selector: string;
    tag: string;
    id?: string | null;
    classes?: string[];
    role?: string | null;
    text?: string;
    html?: string;
    rect?: { x: number; y: number; width: number; height: number };
    attrs?: Record<string, string>;
    react?: { components: string[]; source?: string | null } | null;
    /** Non-DOM pick kinds used by artifact editors. */
    kind?: 'region' | 'presentation' | 'presentation-region';
    /** Region only: rect in page coordinates (scroll-independent). */
    pageRect?: { x: number; y: number; width: number; height: number };
    /** Region only: sampled elements inside the box, for code locality. */
    anchors?: Array<{ selector: string; label: string; rect: { x: number; y: number; width: number; height: number } }>;
    /** Region only: smallest element fully containing the box. */
    container?: { selector: string; label: string } | null;
    /** Presentation only: durable structured location used for targeted edits. */
    presentation?:
        | {
              target: 'element';
              presentationId: string;
              statePath: string;
              revision: number;
              slideId: string;
              slideNumber: number;
              elementId: string;
              elementType: string;
              label: string;
          }
        | {
              target: 'chart-point';
              presentationId: string;
              statePath: string;
              revision: number;
              slideId: string;
              slideNumber: number;
              pointId: string;
              chartElementId: string;
              seriesIndex: number;
              pointIndex: number;
              seriesName: string;
              category: string;
              value: number;
              seriesColor?: string;
              pointColor?: string | null;
          }
        | {
              target: 'region';
              presentationId: string;
              statePath: string;
              revision: number;
              slideId: string;
              slideNumber: number;
              region: { x: number; y: number; width: number; height: number };
              intersectingElements: Array<{ id: string; type: string; label: string }>;
          };
}

export interface PickedElementCssRule {
    selector: string;
    source?: string;
    cssText: string;
}

/** One picked element + the change the user requested for it. */
export interface PickedElementItem {
    element: PickedElementInfo;
    /** What the user typed in the in-page panel about what should change. */
    message?: string;
    cssRules?: PickedElementCssRule[];
    inlineStyle?: string | null;
    /** Region picks: a data-URL screenshot of exactly the drawn box. */
    regionShot?: string | null;
    /**
     * A small data-URL thumbnail of the pick, for the card in the user's
     * message. Uploaded to the attachment cache before the message is built,
     * so what rides along in the message is a short URL rather than base64 —
     * the card marker is part of the content the model receives.
     */
    cardShot?: string | null;
}

export interface PickedElementPayload {
    workspaceId?: string;
    cancelled?: boolean;
    url?: string;
    title?: string;
    /** One or more elements the user marked, in the order they queued them. */
    items?: PickedElementItem[];
}

export interface PendingElementPick {
    payload: PickedElementPayload;
    // Monotonic token so the consumer can detect a fresh pick even if the
    // payload happens to be identical to the previous one.
    token: number;
}

export const pendingElementPickAtom = atom<PendingElementPick | null>(null);

/**
 * Hidden context blocks tied to live element-pick attachments, keyed by the
 * attachment's synthetic `filePath`. Stitched into the outgoing message at
 * submit time, never shown in the composer or the user bubble.
 */
export const elementPickHiddenContextsAtom = atom<Record<string, string>>({});

/** A short human label for an element, e.g. `button#submit` or `div.card`. */
function shortElementLabel(el: PickedElementInfo): string {
    if (el.kind === 'presentation' && el.presentation?.target === 'element') return `${el.presentation.elementType}#${el.presentation.elementId}`;
    if (el.kind === 'presentation' && el.presentation?.target === 'chart-point') {
        return `${el.presentation.seriesName} · ${el.presentation.category}`;
    }
    if (el.kind === 'presentation-region' && el.presentation?.target === 'region') {
        return `slide region ${el.presentation.region.width.toFixed(1)}×${el.presentation.region.height.toFixed(1)}`;
    }
    if (el.kind === 'region') {
        const r = el.rect;
        return r ? `region ${Math.round(r.width)}×${Math.round(r.height)}` : 'region';
    }
    if (el.id) return `${el.tag}#${el.id}`;
    if (el.classes && el.classes.length > 0) return `${el.tag}.${el.classes[0]}`;
    return el.tag;
}

/** Emit the `- ...` location detail lines for one picked element. */
function elementDetailLines(item: PickedElementItem, indent: string): string[] {
    const el = item.element;
    const lines: string[] = [];
    if ((el.kind === 'presentation' || el.kind === 'presentation-region') && el.presentation) {
        const p = el.presentation;
        lines.push(`${indent}- presentation id: ${p.presentationId}`);
        lines.push(`${indent}- durable state: ${p.statePath}`);
        lines.push(`${indent}- revision: ${p.revision}`);
        lines.push(`${indent}- slide: ${p.slideNumber} (id: ${p.slideId})`);
        if (p.target === 'element') {
            lines.push(`${indent}- element: ${p.elementType} (id: ${p.elementId}, label: "${p.label}")`);
        } else if (p.target === 'chart-point') {
            lines.push(`${indent}- chart element: chart (id: ${p.chartElementId})`);
            lines.push(
                `${indent}- exact data point: series[${p.seriesIndex}] "${p.seriesName}", point[${p.pointIndex}] category "${p.category}", value ${p.value}`
            );
            lines.push(`${indent}- current series color: ${p.seriesColor ?? 'theme accent (inherited)'}`);
            lines.push(`${indent}- current point color override: ${p.pointColor ?? 'none (inherits series color)'}`);
        } else {
            lines.push(
                `${indent}- selected slide region: ${p.region.width.toFixed(2)}×${p.region.height.toFixed(2)} at (${p.region.x.toFixed(2)}, ${p.region.y.toFixed(2)}) inches`
            );
            if (p.intersectingElements.length > 0) {
                lines.push(`${indent}- elements intersecting the selected region:`);
                p.intersectingElements.forEach((element, index) => {
                    lines.push(`${indent}  ${index + 1}. ${element.type}#${element.id} — "${element.label}"`);
                });
            } else {
                lines.push(`${indent}- elements intersecting the selected region: none (the request may add a new element here)`);
            }
        }
        if (p.target !== 'region' && el.rect) {
            lines.push(
                `${indent}- slide box: ${el.rect.width.toFixed(2)}×${el.rect.height.toFixed(2)} at (${el.rect.x.toFixed(2)}, ${el.rect.y.toFixed(2)}) inches`
            );
        }
        lines.push(
            p.target === 'element'
                ? `${indent}- edit rule: read the durable state, change only this target, preserve every unrelated slide and element, then checkpoint with PresentationUpsertSlide`
                : p.target === 'chart-point'
                  ? `${indent}- edit rule: change only this data point. For point styling, set series[${p.seriesIndex}].pointColors[${p.pointIndex}] and keep every other pointColors entry unchanged or null; never change series.color unless the user explicitly asks for the whole series. Preserve all values, categories, other elements, and slides, then checkpoint with PresentationUpsertSlide`
                  : `${indent}- edit rule: read the durable state, apply the request inside this region (editing intersecting elements or adding elements as needed), preserve content outside the region and every unrelated slide, then checkpoint with PresentationUpsertSlide`
        );
        return lines;
    }
    if (el.kind === 'region') {
        lines.push(`${indent}- kind: freeform REGION the user drew with a marquee — an area, not a single element`);
        if (el.rect) {
            lines.push(
                `${indent}- box: ${Math.round(el.rect.width)}×${Math.round(el.rect.height)} at (${Math.round(el.rect.x)}, ${Math.round(el.rect.y)}) in the viewport`
            );
        }
        if (el.container) lines.push(`${indent}- smallest element containing the region: ${el.container.label} — selector: ${el.container.selector}`);
        if (el.anchors && el.anchors.length > 0) {
            lines.push(`${indent}- elements inside the region:`);
            el.anchors.forEach((a, i) => {
                lines.push(
                    `${indent}  ${i + 1}. ${a.label} — ${a.selector} (${Math.round(a.rect.width)}×${Math.round(a.rect.height)} at ${Math.round(a.rect.x)}, ${Math.round(a.rect.y)})`
                );
            });
        }
        if (el.text) lines.push(`${indent}- text in the containing element: "${el.text}"`);
        if (el.react && el.react.components.length > 0) {
            lines.push(
                `${indent}- React owner components of the container (innermost first): ${el.react.components.join(' < ')}${el.react.source ? ` — ${el.react.source}` : ''}`
            );
        }
        if (item.regionShot) lines.push(`${indent}- a screenshot of exactly this region is attached as an image on this message`);
        return lines;
    }
    lines.push(`${indent}- selector: ${el.selector}`);
    const idPart = el.id ? ` id="${el.id}"` : '';
    const clsPart = el.classes && el.classes.length > 0 ? ` class="${el.classes.join(' ')}"` : '';
    lines.push(`${indent}- element: <${el.tag}${idPart}${clsPart}>`);
    if (el.role) lines.push(`${indent}- role: ${el.role}`);
    if (el.text) lines.push(`${indent}- text: "${el.text}"`);
    if (el.rect) {
        lines.push(
            `${indent}- box: ${Math.round(el.rect.width)}×${Math.round(el.rect.height)} at (${Math.round(el.rect.x)}, ${Math.round(el.rect.y)}) in the viewport`
        );
    }
    if (el.attrs && Object.keys(el.attrs).length > 0) {
        lines.push(
            `${indent}- attributes: ${Object.entries(el.attrs)
                .map(([k, v]) => `${k}="${v}"`)
                .join(' ')}`
        );
    }
    if (el.html) lines.push(`${indent}- outerHTML (truncated): ${el.html}`);
    if (el.react && el.react.components.length > 0) {
        lines.push(`${indent}- React owner components (innermost first): ${el.react.components.join(' < ')}${el.react.source ? ` — ${el.react.source}` : ''}`);
    }
    if (item.cssRules && item.cssRules.length > 0) {
        lines.push(`${indent}- matched CSS rules (cascade order, later rules win):`);
        item.cssRules.forEach((r, i) => {
            lines.push(`${indent}  ${i + 1}. ${r.selector}${r.source ? ` — ${r.source}` : ''} { ${r.cssText} }`);
        });
    }
    if (item.inlineStyle) lines.push(`${indent}- inline style: ${item.inlineStyle}`);
    return lines;
}

/** Short source location for the card, e.g. `Clock.tsx:42`. */
function shortSource(item: PickedElementItem): string | undefined {
    const reactSrc = item.element.react?.source || undefined;
    const cssSrc = item.cssRules?.find(r => r.source && !r.source.startsWith('inline'))?.source;
    const raw = reactSrc || cssSrc;
    if (!raw) return undefined;
    // Keep only the trailing `File.ext:line`, dropping any long path prefix.
    const base = raw.split(/[\\/]/).pop() || raw;
    return base.slice(0, 42);
}

/** Compact per-element data the user message card renders (short keys keep it tiny). */
export interface PickedElementCardItem {
    l: string; // label, e.g. div#seconds
    t: string; // tag
    n?: string; // the requested change
    b?: string; // box, e.g. 104×150
    src?: string; // source location, e.g. Clock.tsx:42
    sel?: string; // full CSS selector, used to re-highlight the element in the preview
    r?: { x: number; y: number; width: number; height: number }; // region pageRect — hover highlights this exact box
    sh?: string; // thumbnail URL of what was picked (attachment-cache URL, not base64)
    p?: {
        presentationId: string;
        slideId: string;
        elementId?: string;
        region?: { x: number; y: number; width: number; height: number };
    }; // presentation target for hover highlighting
}

function pickCardData(item: PickedElementItem): PickedElementCardItem {
    const el = item.element;
    const note = (item.message || '').trim();
    return {
        l: shortElementLabel(el),
        t: el.tag,
        n: note || undefined,
        b: el.rect ? `${Math.round(el.rect.width)}×${Math.round(el.rect.height)}` : undefined,
        src: shortSource(item),
        sel: (el.kind === 'region' ? el.container?.selector : el.selector) || undefined,
        // Regions highlight the exact drawn box on hover, not the container.
        r: el.kind === 'region' ? el.pageRect : undefined,
        // Only ever a URL. A base64 thumbnail here would ride into the model's
        // context on every send, for a picture only the user looks at.
        sh: item.cardShot && !item.cardShot.startsWith('data:') ? item.cardShot : undefined,
        p:
            (el.kind === 'presentation' || el.kind === 'presentation-region') && el.presentation
                ? {
                      presentationId: el.presentation.presentationId,
                      slideId: el.presentation.slideId,
                      elementId:
                          el.presentation.target === 'element'
                              ? el.presentation.elementId
                              : el.presentation.target === 'chart-point'
                                ? el.presentation.pointId
                                : undefined,
                      region: el.presentation.target === 'region' ? el.presentation.region : undefined,
                  }
                : undefined,
    };
}

/**
 * The CSS selector currently hovered in a picked-elements card (or null). The
 * artifact Preview panel watches this and draws the inspector overlay over the
 * matching element in its <webview>, so hovering a row lights up the element.
 */
export type PreviewHighlight =
    | string
    | { pageRect: { x: number; y: number; width: number; height: number } }
    | {
          presentation: {
              presentationId: string;
              slideId: string;
              elementId?: string;
              region?: { x: number; y: number; width: number; height: number };
          };
      };
export const previewHighlightAtom = atom<PreviewHighlight | null>(null);

/** Marker prefix the message card looks for on a `<system-reminder>` line. */
export const PICKED_ELEMENTS_MARKER = 'alma-picked-elements:';

/**
 * Turn a batch of element picks into the outgoing message pieces:
 *  - `content`: what gets submitted — a `<picked-element>` block with full
 *    provenance + each requested change (stripped from the bubble, sent to the
 *    model), plus a `<system-reminder>alma-picked-elements:…</system-reminder>`
 *    marker the user message card parses to render the elements beautifully
 *    (never shown as raw text).
 *  - `summary`: a plain-text fallback, used only when no model is selected yet.
 */
export function buildElementPickMessage(p: PickedElementPayload): { content: string; summary: string } {
    const items = (p.items || []).filter(it => it && it.element);
    if (items.length === 0) return { content: '', summary: '' };
    const single = items.length === 1;

    const hasRegion = items.some(it => it.element.kind === 'region');
    const hasPresentation = items.some(it => it.element.kind === 'presentation' || it.element.kind === 'presentation-region');
    const single1 = single && !hasRegion;
    const intro = hasPresentation
        ? single
            ? items[0].element.kind === 'presentation-region'
                ? "The user drew a freeform region in Alma's structured PowerPoint preview and described what should change there. Use the durable presentation state, exact slide coordinates, and intersecting element IDs below. Preserve everything outside the selected region and every unrelated slide."
                : "The user selected one editable element in Alma's structured PowerPoint preview and described what should change. Use the durable presentation state plus the stable slide and element IDs below to make a surgical edit. Preserve every unrelated slide and element."
            : `The user selected ${items.length} elements or regions in Alma's structured PowerPoint preview. Apply each requested change to its stable target, preserving unrelated content.`
        : single1
          ? "The user point-and-clicked this element in the artifact preview browser and described what should change about it. Use the location details below (selector, viewport box, matched CSS source, React owner) to locate the source in this thread's workspace that renders/styles this element, and make the change."
          : single
            ? "The user drew a region over the artifact preview browser and described what should change inside it. Use the location details below (containing element, elements inside the region, viewport box) — plus the attached region screenshot, if any — to locate the source in this thread's workspace and make the change."
            : `The user marked ${items.length} elements/regions in the artifact preview browser and described a change for each. For every numbered item below, use its location details (selector or containing element, viewport box, matched CSS source, React owner) to locate the source in this thread's workspace and make the requested change.`;
    const lines: string[] = [intro, ''];
    if (p.url) lines.push(`page: ${p.url}${p.title ? ` (${p.title})` : ''}`, '');

    items.forEach((item, i) => {
        const note = (item.message || '').trim();
        const prefix = single ? '' : `[${i + 1}] `;
        lines.push(`${prefix}requested change: "${note}"`);
        lines.push(...elementDetailLines(item, single ? '' : '  '));
        lines.push('');
    });
    const block = `<picked-element>\n${lines.join('\n').replace(/\n+$/, '')}\n</picked-element>`;

    // Compact data for the message card, kept to a single line so the reminder
    // parser (which reads only the marker's first line) picks it up intact.
    const cardJson = JSON.stringify({ els: items.map(pickCardData) });
    const content = `${block}\n\n<system-reminder>${PICKED_ELEMENTS_MARKER}${cardJson}</system-reminder>`;

    const summary = single
        ? (items[0].message || '').trim()
        : items.map((item, i) => `${i + 1}. [${shortElementLabel(item.element)}] ${(item.message || '').trim()}`).join('\n');
    return { content, summary };
}

/**
 * Serialise the hidden contexts for the attachments being sent. Mirrors
 * serialiseAppshotContexts: only contexts whose attachment chip is still
 * present ride along.
 */
export function serialiseElementPickContexts(contexts: Record<string, string>, attachmentPaths: ReadonlyArray<string | undefined>): string {
    const blocks: string[] = [];
    for (const p of attachmentPaths) {
        if (!p) continue;
        const ctx = contexts[p];
        if (ctx) blocks.push(ctx);
    }
    return blocks.join('\n\n');
}

/**
 * Strip `<picked-element>...</picked-element>` blocks for visible rendering —
 * the structured element context stays in the persisted message the LLM sees,
 * but the user bubble only shows their own words + the screenshot chip.
 */
export function stripElementPickBlocks(content: string): string {
    return content
        .replace(/\s*<picked-element\b[^>]*>[\s\S]*?<\/picked-element>\s*/g, '\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
}

let nextToken = 1;
export function makePendingElementPick(payload: PickedElementPayload): PendingElementPick {
    return { payload, token: nextToken++ };
}
