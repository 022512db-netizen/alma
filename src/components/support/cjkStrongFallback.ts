/**
 * CommonMark refuses to close a `**` run whose left neighbour is punctuation
 * and whose right neighbour is a letter — which is exactly the shape of every
 * CJK sentence: `**引用（@）**怎么用` renders as literal asterisks. remark-gfm
 * does not relax the flanking rule, so the leftovers arrive here as plain
 * `text` nodes; we re-emphasize them after parsing.
 *
 * Post-parse on purpose: anything markdown DID understand (code spans, fenced
 * blocks, links) is no longer a `text` node, so this can never reach inside it.
 */

interface MdNode {
    type: string;
    value?: string;
    children?: MdNode[];
}

// `**x**` on one line, no whitespace hugging the markers (that is the one part
// of the flanking rule CommonMark and humans agree on), no empty span.
const LEFTOVER_STRONG = /\*\*(?!\s)([^\n*]+?)(?<!\s)\*\*/g;

function reemphasize(node: MdNode): MdNode[] | null {
    const value = node.value ?? '';
    if (!value.includes('**')) return null;
    const out: MdNode[] = [];
    let cursor = 0;
    LEFTOVER_STRONG.lastIndex = 0;
    for (let match = LEFTOVER_STRONG.exec(value); match; match = LEFTOVER_STRONG.exec(value)) {
        if (match.index > cursor) out.push({ type: 'text', value: value.slice(cursor, match.index) });
        out.push({ type: 'strong', children: [{ type: 'text', value: match[1] }] });
        cursor = match.index + match[0].length;
    }
    if (!out.length) return null;
    if (cursor < value.length) out.push({ type: 'text', value: value.slice(cursor) });
    return out;
}

function walk(node: MdNode): void {
    if (!node.children?.length) return;
    const next: MdNode[] = [];
    for (const child of node.children) {
        if (child.type === 'text') {
            const parts = reemphasize(child);
            if (parts) {
                next.push(...parts);
                continue;
            }
        } else {
            walk(child);
        }
        next.push(child);
    }
    node.children = next;
}

/** remark plugin: rescue `**bold**` that CJK punctuation kept unparsed. */
export function remarkCjkStrong() {
    return (tree: MdNode) => walk(tree);
}

export const __test = { walk };
