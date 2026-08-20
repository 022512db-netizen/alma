/**
 * Composer overlay segmentation: one pass that recognises both the legacy
 * `<skill-name>` tokens and reference tokens (`@label` shorthand backed by a
 * token table, or fully materialised `@[label](alma://…)`). Renderer-only
 * helper; the wire-format rules live in ./core.
 */
import { matchInlineReferenceAt, type ComposerReferenceToken } from './core';

export type OverlaySegment =
    | { type: 'text'; text: string }
    | { type: 'skill'; name: string; text: string }
    | { type: 'ref'; token: ComposerReferenceToken; text: string; start: number; end: number };

export function segmentComposerOverlay(text: string, skillNames: ReadonlySet<string>, refTokens: readonly ComposerReferenceToken[]): OverlaySegment[] {
    const segments: OverlaySegment[] = [];
    if (!text) return segments;
    const byLength = [...refTokens].filter(t => t.label).sort((a, b) => b.label.length - a.label.length);
    let textStart = 0;
    let i = 0;
    const flush = (until: number) => {
        if (until > textStart) segments.push({ type: 'text', text: text.slice(textStart, until) });
    };
    while (i < text.length) {
        const ch = text.charCodeAt(i);
        if (ch === 60 /* < */ && skillNames.size > 0) {
            const close = text.indexOf('>', i + 1);
            if (close !== -1) {
                const name = text.slice(i + 1, close);
                if (!name.includes('\n') && skillNames.has(name)) {
                    flush(i);
                    segments.push({ type: 'skill', name, text: text.slice(i, close + 1) });
                    i = close + 1;
                    textStart = i;
                    continue;
                }
            }
            i++;
            continue;
        }
        if (ch === 64 /* @ */) {
            const materialised = matchInlineReferenceAt(text, i);
            if (materialised) {
                flush(i);
                segments.push({
                    type: 'ref',
                    token: { label: materialised.label, uri: materialised.ref.uri, kind: materialised.ref.kind },
                    text: text.slice(i, materialised.end),
                    start: i,
                    end: materialised.end,
                });
                i = materialised.end;
                textStart = i;
                continue;
            }
            let matched: ComposerReferenceToken | null = null;
            for (const t of byLength) {
                if (text.startsWith(t.label, i + 1)) {
                    matched = t;
                    break;
                }
            }
            if (matched) {
                flush(i);
                const end = i + 1 + matched.label.length;
                segments.push({ type: 'ref', token: matched, text: text.slice(i, end), start: i, end });
                i = end;
                textStart = i;
                continue;
            }
        }
        i++;
    }
    flush(text.length);
    return segments;
}

/**
 * For atomic Backspace/Delete: the reference token run that ends exactly at
 * `caret` (backspace) or starts exactly at `caret` (forward delete), if any.
 * A single trailing space after the token is swallowed on backspace, matching
 * the skill-token behaviour.
 */
export function referenceTokenAtCaret(
    text: string,
    caret: number,
    refTokens: readonly ComposerReferenceToken[],
    direction: 'backward' | 'forward'
): { from: number; to: number } | null {
    const segs = segmentComposerOverlay(text, new Set(), refTokens);
    for (const s of segs) {
        if (s.type !== 'ref') continue;
        if (direction === 'backward') {
            if (s.end === caret) return { from: s.start, to: s.end };
            if (s.end + 1 === caret && text[s.end] === ' ') return { from: s.start, to: s.end + 1 };
        } else if (s.start === caret) {
            return { from: s.start, to: s.end };
        }
    }
    return null;
}

/**
 * Insert a `@label ` shorthand at the caret, replacing an active `@query`
 * trigger run that ends at the caret when present. Returns the new text and
 * caret position.
 */
export function insertReferenceShorthand(text: string, caret: number, label: string, options?: { replaceTrigger?: boolean }): { text: string; caret: number } {
    let start = caret;
    if (options?.replaceTrigger !== false) {
        const before = text.slice(0, caret);
        const m = /(?:^|\s)@(\S*)$/.exec(before);
        if (m) start = caret - m[0].length + (m[0].startsWith('@') ? 0 : 1);
    }
    const prefix = text.slice(0, start);
    const suffix = text.slice(caret);
    const needsSpaceBefore = prefix.length > 0 && !/\s$/.test(prefix);
    const insertion = `${needsSpaceBefore ? ' ' : ''}@${label} `;
    const next = prefix + insertion + suffix;
    return { text: next, caret: prefix.length + insertion.length };
}
