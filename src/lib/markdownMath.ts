/**
 * Math in Markdown documents (the file preview), as people and other tools
 * write it, turned into what remark-math + KaTeX understand.
 *
 * remark-math only knows `$…$` / `$$…$$`, and KaTeX is not LaTeX. Documents
 * written for Typora, Obsidian, Jupyter or a LaTeX habit also use `\[…\]`,
 * `\(…\)`, bare `\begin{equation}…\end{equation}` blocks, `\label`/`\eqref`
 * and environments KaTeX lacks; without this they showed as raw text or a red
 * parse error. Code blocks and inline code are never touched.
 */

// Environments KaTeX renders only inside display math.
const DISPLAY_ENVS =
    'equation\\*?|align\\*?|aligned|alignat\\*?|gather\\*?|gathered|multline\\*?|eqnarray\\*?|split|flalign\\*?|cases|array|[pbBvV]?matrix|subequations|CD';
const BARE_ENV_RE = new RegExp(`^([ \\t]*)\\\\begin\\{(${DISPLAY_ENVS})\\}[\\s\\S]*?\\\\end\\{\\2\\}[ \\t]*$`, 'gm');

/** Equation numbers as KaTeX will paint them, page-wide and in order. */
interface Numbering {
    next: number;
    labels: Map<string, string>;
}

const NUMBERED_ENV_RE = /\\begin\{(equation|align|gather|alignat|flalign)\}([\s\S]*?)\\end\{\1\}/g;
const REF_MARK = '\uE000REF';

/** Assign numbers to the rows of numbered environments and remember their labels. */
function numberEquations(tex: string, numbering: Numbering): void {
    for (const [, env, body] of tex.matchAll(NUMBERED_ENV_RE)) {
        // Rows of nested matrices/splits are not equation rows.
        const flat = body.replace(/\\begin\{(\w+\*?)\}[\s\S]*?\\end\{\1\}/g, '');
        const rows = env === 'equation' ? [flat] : flat.split(/\\\\(?![a-zA-Z])/);
        for (const row of rows) {
            if (!row.trim() && env !== 'equation') continue;
            const tag = /\\tag\*?\{([^{}]*)\}/.exec(row);
            const numbered = !/\\(nonumber|notag)\b/.test(row);
            const shown = tag ? tag[1] : numbered ? String(numbering.next++) : null;
            for (const [, label] of row.matchAll(/\\label\{([^{}]*)\}/g)) {
                if (shown) numbering.labels.set(label, shown);
            }
        }
    }
}

/** Mark \eqref/\ref for resolution once every label on the page is known. */
function markRefs(text: string, inMath: boolean): string {
    return text.replace(/\\(eqref|ref)\{([^{}]*)\}/g, (_m, kind: string, label: string) => `${REF_MARK}:${kind}:${inMath ? 'm' : 't'}:${label}\uE000`);
}

function resolveRefs(text: string, numbering: Numbering): string {
    return text.replace(/\uE000REF:(eqref|ref):([mt]):([^\uE000]*)\uE000/g, (_m, kind: string, where: string, label: string) => {
        const n = numbering.labels.get(label) ?? '??';
        const shown = kind === 'eqref' ? `(${n})` : n;
        return where === 'm' ? `\\text{${shown}}` : shown;
    });
}

/** TeX inside display math: drop or approximate what KaTeX cannot parse. */
export function adaptTexForKatex(tex: string): string {
    return (
        tex
            // A wrapper that only groups numbering.
            .replace(/\\(begin|end)\{subequations\}/g, '')
            // Not in KaTeX: the nearest environment that lays out the same.
            .replace(/\\begin\{eqnarray(\*?)\}/g, (_m, star: string) => `\\begin{align${star}}`)
            .replace(/\\end\{eqnarray(\*?)\}/g, (_m, star: string) => `\\end{align${star}}`)
            .replace(/&=&/g, '&=')
            .replace(/\\begin\{multline(\*?)\}/g, '\\begin{gather$1}')
            .replace(/\\end\{multline(\*?)\}/g, '\\end{gather$1}')
            // `equation` holds a single line; a multi-line one is meant as `split`.
            .replace(/\\begin\{equation(\*?)\}([\s\S]*?)\\end\{equation\*?\}/g, (whole, star: string, body: string) =>
                /\\\\|&/.test(body) ? `\\begin{equation${star}}\\begin{split}${body}\\end{split}\\end{equation${star}}` : whole
            )
    );
}

/** Adapt, number, then drop the \label bookkeeping KaTeX cannot parse. */
function adaptDisplayMath(tex: string, numbering: Numbering): string {
    const adapted = adaptTexForKatex(tex);
    numberEquations(adapted, numbering);
    return markRefs(adapted.replace(/\\label\{[^{}]*\}/g, ''), true);
}

function normalizeProse(text: string): string {
    return (
        text
            // \[ … \] display math (may span lines).
            .replace(/\\\[([\s\S]+?)\\\]/g, (_m, tex: string) => `\n$$\n${tex.trim()}\n$$\n`)
            // \( … \) inline math, single line.
            .replace(/\\\(([^\n]+?)\\\)/g, (_m, tex: string) => `$${tex.trim()}$`)
    );
}

/**
 * Pandoc's rule for `$…$`: the opening `$` is followed by a non-space, the
 * closing one is preceded by a non-space and not followed by a digit, both on
 * one paragraph. remark-math pairs any two dollars, so "costs $5 and $10"
 * became a formula; a `$` that does not pair this way is escaped as text.
 */
function escapeUnpairedDollars(text: string): string {
    let out = '';
    let i = 0;
    while (i < text.length) {
        const ch = text[i];
        if (ch === '\\') {
            out += text.slice(i, i + 2);
            i += 2;
            continue;
        }
        if (ch !== '$') {
            out += ch;
            i++;
            continue;
        }
        let close = -1;
        if (text[i + 1] !== undefined && !/\s/.test(text[i + 1])) {
            for (let j = i + 1; j < text.length; j++) {
                if (text[j] === '\\') {
                    j++;
                    continue;
                }
                if (text[j] === '\n' && text[j + 1] === '\n') break;
                if (text[j] === '$') {
                    if (!/\s/.test(text[j - 1]) && !/\d/.test(text[j + 1] ?? '')) close = j;
                    break;
                }
            }
        }
        if (close === -1) {
            out += '\\$';
            i++;
        } else {
            out += text.slice(i, close + 1);
            i = close + 1;
        }
    }
    return out;
}

/** Split into [prose, math, prose, math, …] on `$$` fences. */
function splitDisplayMath(text: string): string[] {
    return text.split(/(\$\$[\s\S]*?\$\$)/g);
}

function normalizeTextSegment(text: string, numbering: Numbering): string {
    // Wrap bare environments that sit outside `$$`.
    const wrapped = splitDisplayMath(normalizeProse(text))
        .map((part, i) => (i % 2 === 1 ? part : part.replace(BARE_ENV_RE, (block: string) => `\n$$\n${block.trim()}\n$$\n`)))
        .join('');
    return splitDisplayMath(wrapped)
        .map((part, i) => (i % 2 === 1 ? adaptDisplayMath(part, numbering) : markRefs(escapeUnpairedDollars(part), false)))
        .join('');
}

/** Protect inline code spans inside a prose chunk. */
function normalizeOutsideInlineCode(text: string, numbering: Numbering): string {
    return text
        .split(/(`+[^`\n]*`+)/g)
        .map((part, i) => (i % 2 === 1 ? part : normalizeTextSegment(part, numbering)))
        .join('');
}

export function normalizeMarkdownMath(markdown: string): string {
    if (!/[\\$]/.test(markdown)) return markdown;
    // Fenced code blocks (``` or ~~~) are kept verbatim.
    const lines = markdown.split('\n');
    const out: string[] = [];
    let prose: string[] = [];
    let fence: string | null = null;
    const numbering: Numbering = { next: 1, labels: new Map() };
    const flush = () => {
        if (prose.length) out.push(normalizeOutsideInlineCode(prose.join('\n'), numbering));
        prose = [];
    };
    for (const line of lines) {
        const m = /^\s*(`{3,}|~{3,})/.exec(line);
        if (fence) {
            out.push(line);
            if (m && m[1][0] === fence[0] && m[1].length >= fence.length && line.trim() === m[1]) fence = null;
        } else if (m) {
            flush();
            fence = m[1];
            out.push(line);
        } else {
            prose.push(line);
        }
    }
    flush();
    // References may point forward, so they resolve after every label is numbered.
    return resolveRefs(out.join('\n'), numbering);
}
