import type { Element, ElementContent, Root, Text } from 'hast';
import { SKIP, visit } from 'unist-util-visit';

// Element the citation markers become; ResponseWithCitations maps it to <CitationPopover>.
export const CITATION_TAG = 'alma-citation';

// [1], [1,2], [1-3] — but not a markdown link's [text](url).
const CITATION_PATTERN = /\[(\d+(?:\s*[-,]\s*\d+)*)\](?!\()/g;

// Citations are never inside code, nor inside a link (a popover inside an <a> nests interactive content).
const SKIP_TAGS = new Set(['code', 'pre', 'a', 'script', 'style', CITATION_TAG]);

function citationIndices(content: string, known: ReadonlySet<number>): number[] {
    const range = content.match(/^(\d+)\s*-\s*(\d+)$/);
    if (range) {
        const out: number[] = [];
        for (let i = parseInt(range[1], 10); i <= parseInt(range[2], 10); i++) if (known.has(i)) out.push(i);
        return out;
    }
    return content
        .split(/\s*,\s*/)
        .map(n => parseInt(n.trim(), 10))
        .filter(n => !isNaN(n) && known.has(n));
}

function splitText(node: Text, known: ReadonlySet<number>): ElementContent[] | null {
    const text = node.value;
    const out: ElementContent[] = [];
    let last = 0;
    CITATION_PATTERN.lastIndex = 0;
    let match: RegExpExecArray | null;
    while ((match = CITATION_PATTERN.exec(text)) !== null) {
        const indices = citationIndices(match[1], known);
        if (indices.length === 0) continue;
        if (match.index > last) out.push({ type: 'text', value: text.slice(last, match.index) });
        for (const index of indices) {
            out.push({ type: 'element', tagName: CITATION_TAG, properties: { dataCitationIndex: String(index) }, children: [] });
        }
        last = match.index + match[0].length;
    }
    if (out.length === 0) return null;
    if (last < text.length) out.push({ type: 'text', value: text.slice(last) });
    return out;
}

/**
 * Turns `[n]` markers that point at a known search result into <alma-citation> elements in the
 * hast tree, so React renders the citation itself. Splitting React-owned text nodes in the DOM
 * after commit instead made the next re-render of that block throw insertBefore/removeChild
 * NotFoundError, which blanked the whole window on every visit to the thread.
 */
export function rehypeCitations(options: { indices: ReadonlySet<number> }) {
    const known = options.indices;
    return (tree: Root) => {
        if (known.size === 0) return;
        visit(tree, (node, index, parent) => {
            if (node.type === 'element' && SKIP_TAGS.has((node as Element).tagName)) return SKIP;
            if (node.type !== 'text' || !parent || index === undefined) return;
            const parts = splitText(node as Text, known);
            if (!parts) return;
            (parent as Element).children.splice(index, 1, ...parts);
            return [SKIP, index + parts.length];
        });
    };
}
