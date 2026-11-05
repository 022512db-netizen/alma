/**
 * A remark plugin that keeps every newline inside a paragraph as a line
 * break. Terminal agents (Claude Code, Codex in herdr) write for a terminal,
 * where a single newline is a new line: "A. …\nB. …\nC. …" is three lines
 * there, and plain Markdown would run them together into one paragraph.
 * Code, inline code and math are their own node types, so they are untouched.
 */
type MdNode = { type: string; value?: string; children?: MdNode[] };

export function remarkTerminalBreaks() {
    return (tree: MdNode) => splitBreaks(tree);
}

function splitBreaks(node: MdNode): void {
    if (!node.children) return;
    const out: MdNode[] = [];
    for (const child of node.children) {
        if (child.type === 'text' && child.value?.includes('\n')) {
            child.value.split('\n').forEach((line, i) => {
                if (i > 0) out.push({ type: 'break' });
                if (line) out.push({ type: 'text', value: line });
            });
        } else {
            splitBreaks(child);
            out.push(child);
        }
    }
    node.children = out;
}
