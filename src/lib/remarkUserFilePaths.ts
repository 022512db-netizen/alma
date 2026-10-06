import { looksLikeFilePath } from '@/lib/fileReference';

// An absolute path typed or pasted into the user's own message. Windows drive paths
// (`C:\Users\…\book.pdf`) or POSIX paths (`/Users/…/book.pdf`). The POSIX form must not
// follow a word char, slash, dot or colon (nor a drive letter a letter), so URLs (`https://x/y`) and prose like
// `and/or` stay plain text. Whitespace ends a path — a path with spaces needs quoting.
const ABSOLUTE_PATH_RE = /(?<![A-Za-z0-9])[A-Za-z]:[\\/](?![\\/])[^\s<>"'|?*`，。；！？）】」』、]+|(?<![\w/.:\\])\/[^\s<>"'`，。；！？）】」』、]+/g;
// Sentence punctuation the path regex swallows at its end (`…/book.pdf。`).
const TRAILING_PUNCT_RE = /[.,;:!?)\]}，。；：！？）】」』、]+$/;

interface MdNode {
    type: string;
    value?: string;
    children?: MdNode[];
    data?: { hName?: string; hProperties?: Record<string, unknown> };
}

/** Split `text` into plain runs and absolute file paths (paths with a file extension only). */
export function splitAbsoluteFilePaths(text: string): Array<{ path?: string; text: string }> {
    const out: Array<{ path?: string; text: string }> = [];
    let last = 0;
    for (const m of text.matchAll(ABSOLUTE_PATH_RE)) {
        const start = m.index ?? 0;
        const path = m[0].replace(TRAILING_PUNCT_RE, '');
        // Needs a directory part and a file extension: `/` alone or `/api/users` is not a file.
        if (!/[\\/][^\\/]+[\\/]/.test(path) || !looksLikeFilePath(path)) continue;
        if (start > last) out.push({ text: text.slice(last, start) });
        out.push({ path, text: path });
        last = start + path.length;
    }
    if (last < text.length) out.push({ text: text.slice(last) });
    return out;
}

/**
 * remark plugin for the user's message bubble: absolute file paths become
 * `<a data-file-path>` elements, which the bubble renders as a link that opens the
 * file in the sidebar preview. A file the user points at by path (a book outside the
 * project) is otherwise a dead string — the assistant's copy of the same path is
 * already clickable as inline code.
 */
export function remarkUserFilePaths() {
    const walk = (node: MdNode) => {
        if (!node.children || node.type === 'link' || node.type === 'linkReference') return;
        const next: MdNode[] = [];
        for (const child of node.children) {
            // A backticked path (`C:\…\book.pdf`) keeps its code look, wrapped in the link.
            if (child.type === 'inlineCode' && child.value) {
                const parts = splitAbsoluteFilePaths(child.value.trim());
                if (parts.length === 1 && parts[0].path) {
                    next.push({ type: 'filePath', children: [child], data: { hName: 'a', hProperties: { dataFilePath: parts[0].path } } });
                    continue;
                }
            }
            if (child.type !== 'text' || !child.value) {
                walk(child);
                next.push(child);
                continue;
            }
            const parts = splitAbsoluteFilePaths(child.value);
            if (parts.length === 1 && !parts[0].path) {
                next.push(child);
                continue;
            }
            for (const part of parts) {
                next.push(
                    part.path
                        ? {
                              type: 'filePath',
                              children: [{ type: 'text', value: part.text }],
                              data: { hName: 'a', hProperties: { dataFilePath: part.path } },
                          }
                        : { type: 'text', value: part.text }
                );
            }
        }
        node.children = next;
    };
    return (tree: MdNode) => walk(tree);
}
