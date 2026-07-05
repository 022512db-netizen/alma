import { atom } from 'jotai';

/**
 * Element pick handoff from the artifact-preview in-app browser.
 *
 * When the user toggles inspect mode in the Preview panel and clicks an
 * element, the main process (IabManager) reports the pick — selector, CSS
 * provenance from CSS.getMatchedStylesForNode, and a cropped screenshot —
 * back to the renderer. PreviewContainer pushes it into
 * `pendingElementPickAtom`; the active chat page consumes it once, attaches
 * the screenshot as a composer chip, and stashes the structured context in
 * `elementPickHiddenContextsAtom` keyed by the attachment's synthetic
 * filePath. At submit time the context rides invisibly in the message as a
 * `<picked-element>` block (same mechanism as appshots' `<appshot>` blocks).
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
}

export interface PickedElementCssRule {
    selector: string;
    source?: string;
    cssText: string;
}

export interface PickedElementPayload {
    workspaceId?: string;
    cancelled?: boolean;
    url?: string;
    title?: string;
    element?: PickedElementInfo;
    cssRules?: PickedElementCssRule[];
    inlineStyle?: string | null;
    screenshot?: { base64: string; width: number; height: number } | null;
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

/** Build the invisible `<picked-element>` context block for one pick. */
export function buildElementPickContext(p: PickedElementPayload): string {
    const el = p.element;
    if (!el) return '';
    const lines: string[] = [
        "The user point-and-clicked this element in the artifact preview browser (a cropped screenshot of it is attached). Their message describes what should change about it. Locate the source in this thread's workspace that renders/styles this element and make the change.",
        '',
    ];
    if (p.url) lines.push(`- page: ${p.url}${p.title ? ` (${p.title})` : ''}`);
    lines.push(`- selector: ${el.selector}`);
    const idPart = el.id ? ` id="${el.id}"` : '';
    const clsPart = el.classes && el.classes.length > 0 ? ` class="${el.classes.join(' ')}"` : '';
    lines.push(`- element: <${el.tag}${idPart}${clsPart}>`);
    if (el.role) lines.push(`- role: ${el.role}`);
    if (el.text) lines.push(`- text: "${el.text}"`);
    if (el.rect) {
        lines.push(`- box: ${Math.round(el.rect.width)}×${Math.round(el.rect.height)} at (${Math.round(el.rect.x)}, ${Math.round(el.rect.y)}) in the viewport`);
    }
    if (el.attrs && Object.keys(el.attrs).length > 0) {
        lines.push(
            `- attributes: ${Object.entries(el.attrs)
                .map(([k, v]) => `${k}="${v}"`)
                .join(' ')}`
        );
    }
    if (el.html) lines.push(`- outerHTML (truncated): ${el.html}`);
    if (el.react && el.react.components.length > 0) {
        lines.push(`- React owner components (innermost first): ${el.react.components.join(' < ')}${el.react.source ? ` — ${el.react.source}` : ''}`);
    }
    if (p.cssRules && p.cssRules.length > 0) {
        lines.push('- matched CSS rules (cascade order, later rules win):');
        p.cssRules.forEach((r, i) => {
            lines.push(`  ${i + 1}. ${r.selector}${r.source ? ` — ${r.source}` : ''} { ${r.cssText} }`);
        });
    }
    if (p.inlineStyle) lines.push(`- inline style: ${p.inlineStyle}`);
    return `<picked-element>\n${lines.join('\n')}\n</picked-element>`;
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
