/**
 * Makes a bundle pure ASCII without changing what it does.
 *
 * V8 keeps a script's source for its whole life, and one character above
 * U+00FF anywhere stores all of it two bytes a character: a 13 MB bundle
 * then holds 26 MB of every idle server's heap. esbuild already escapes
 * strings and templates; what it leaves are regular expression literals
 * (the date parsers' 星期|礼拜 and the like) and String.raw templates,
 * whose raw text is their value. Both are rewritten here to the same
 * meaning in escapes (strings and plain templates too, should esbuild ever
 * leave one):
 *   - a regex or string character becomes \uXXXX, which means the same
 *     character in every regex flag mode (a surrogate pair of escapes is one
 *     code point under /u and /v); an identity escape `\中` drops its
 *     backslash;
 *   - String.raw`…` becomes String.raw({raw:[…]}, …subs), the call the tag
 *     makes, with the raw strings as escaped string literals.
 * Comments (the legal notices esbuild keeps) are escaped too, which no
 * one runs. Anything else non-ASCII fails the build rather than be guessed
 * at.
 */
import ts from 'typescript';

function escapeUnits(s: string): string {
    let out = '';
    for (let i = 0; i < s.length; i++) {
        const c = s.charCodeAt(i);
        out += c < 0x80 ? s[i] : '\\u' + c.toString(16).toUpperCase().padStart(4, '0');
    }
    return out;
}

/**
 * A regex, string or plain template literal's source with its non-ASCII
 * characters as \uXXXX escapes, which mean the same in each.
 */
export function asciiLiteral(lit: string): string {
    let out = '';
    for (let i = 0; i < lit.length; i++) {
        const ch = lit[i];
        if (ch === '\\' && i + 1 < lit.length) {
            const next = lit.charCodeAt(i + 1);
            if (next === 0x2028 || next === 0x2029) {
                i++; // a line continuation in a string: no character at all
                continue;
            }
            if (next >= 0x80) {
                // `\X` for a non-syntax X is X itself (and an error under /u);
                // the escape below says X either way.
                continue;
            }
            out += ch + lit[i + 1];
            i++;
            continue;
        }
        out += escapeUnits(ch);
    }
    return out;
}

function stringLiteral(s: string): string {
    return escapeUnits(JSON.stringify(s));
}

const nonAscii = /[^\x00-\x7f]/;

/** The template literal a template piece belongs to. */
function templateOf(node: ts.Node): ts.Node {
    return ts.isNoSubstitutionTemplateLiteral(node) ? node : ts.isTemplateHead(node) ? node.parent : node.parent.parent;
}

export function asciiBundle(code: string, fileName = 'bundle.mjs'): string {
    if (!nonAscii.test(code)) return code;
    const sf = ts.createSourceFile(fileName, code, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
    const edits: { start: number; end: number; text: string }[] = [];
    const comments = new Set<number>();
    const visit = (node: ts.Node): void => {
        for (const r of [...(ts.getLeadingCommentRanges(code, node.pos) ?? []), ...(ts.getTrailingCommentRanges(code, node.end) ?? [])]) {
            if (comments.has(r.pos)) continue;
            comments.add(r.pos);
            const text = code.slice(r.pos, r.end);
            if (nonAscii.test(text)) edits.push({ start: r.pos, end: r.end, text: escapeUnits(text) });
        }
        if (
            ts.isRegularExpressionLiteral(node) ||
            ts.isStringLiteral(node) ||
            ((ts.isNoSubstitutionTemplateLiteral(node) || ts.isTemplateHead(node) || ts.isTemplateMiddle(node) || ts.isTemplateTail(node)) &&
                !ts.isTaggedTemplateExpression(templateOf(node).parent))
        ) {
            const text = node.getText(sf);
            if (nonAscii.test(text)) edits.push({ start: node.getStart(sf), end: node.end, text: asciiLiteral(text) });
            return;
        }
        if (ts.isTaggedTemplateExpression(node) && nonAscii.test(node.template.getText(sf))) {
            const tag = node.tag.getText(sf);
            if (tag !== 'String.raw' || node.typeArguments) {
                throw new Error(`asciiBundle: a ${tag} template with non-ASCII text at ${sf.getLineAndCharacterOfPosition(node.getStart(sf)).line + 1}`);
            }
            const t = node.template;
            // A template piece's raw text is its source between the delimiters.
            const raw = (piece: ts.TemplateLiteralLikeNode, open: number, close: number): string => {
                const src = piece.getText(sf);
                return src.slice(open, src.length - close);
            };
            const raws: string[] = [];
            const subs: string[] = [];
            if (ts.isNoSubstitutionTemplateLiteral(t)) {
                raws.push(raw(t, 1, 1));
            } else {
                raws.push(raw(t.head, 1, 2));
                for (const span of t.templateSpans) {
                    subs.push(code.slice(span.expression.getStart(sf), span.expression.end));
                    raws.push(raw(span.literal, 1, ts.isTemplateTail(span.literal) ? 1 : 2));
                }
            }
            if (subs.some(s => nonAscii.test(s))) {
                throw new Error('asciiBundle: a String.raw substitution with non-ASCII text');
            }
            const text = `String.raw({raw:[${raws.map(stringLiteral).join(',')}]}${subs.map(s => ',' + s).join('')})`;
            edits.push({ start: node.getStart(sf), end: node.end, text });
            return;
        }
        ts.forEachChild(node, visit);
    };
    visit(sf);
    edits.sort((a, b) => a.start - b.start);
    let out = '';
    let at = 0;
    for (const e of edits) {
        out += code.slice(at, e.start) + e.text;
        at = e.end;
    }
    out += code.slice(at);
    const left = out.search(nonAscii);
    if (left >= 0) {
        throw new Error(`asciiBundle: non-ASCII left at ${left}: ${JSON.stringify(out.slice(Math.max(0, left - 60), left + 20))}`);
    }
    return out;
}
