import { describe, expect, it } from 'vitest';
import katex from 'katex';
import { normalizeMarkdownMath } from './markdownMath';

const displayBlocks = (md: string) => [...md.matchAll(/\$\$\n?([\s\S]*?)\n?\$\$/g)].map(m => m[1].trim());
const katexOk = (tex: string) => {
    katex.renderToString(tex, { displayMode: true, throwOnError: true });
    return true;
};

describe('normalizeMarkdownMath', () => {
    it('turns \\[ \\] and \\( \\) into dollar math', () => {
        const out = normalizeMarkdownMath('a \\(x^2\\) b\n\n\\[\ny = 1\n\\]\n');
        expect(out).toContain('a $x^2$ b');
        expect(displayBlocks(out)).toEqual(['y = 1']);
    });

    it('wraps a bare environment in display math', () => {
        const out = normalizeMarkdownMath('text\n\n\\begin{align}\na &= b \\\\\nc &= d\n\\end{align}\n\nmore');
        const blocks = displayBlocks(out);
        expect(blocks).toHaveLength(1);
        expect(blocks[0]).toMatch(/^\\begin\{align\}/);
        expect(katexOk(blocks[0])).toBe(true);
    });

    it('does not double-wrap an environment already inside $$', () => {
        const md = '$$\n\\begin{aligned}\na &= b\n\\end{aligned}\n$$';
        expect(normalizeMarkdownMath(md)).toBe(md);
    });

    it('adapts what KaTeX cannot parse', () => {
        const md = [
            '\\begin{equation}\\label{eq:1}\nx = 1 \\nonumber\n\\end{equation}',
            '\\begin{eqnarray}\na &=& b \\\\\nc &=& d\n\\end{eqnarray}',
            '\\begin{multline}\na + b \\\\\n= c\n\\end{multline}',
            '\\begin{equation}\na &= b \\\\\nc &= d\n\\end{equation}',
            '$$ y \\eqref{eq:1} \\ref{fig} $$',
        ].join('\n\n');
        const blocks = displayBlocks(normalizeMarkdownMath(md));
        expect(blocks).toHaveLength(5);
        for (const tex of blocks) expect(katexOk(tex)).toBe(true);
    });

    it('leaves code alone', () => {
        const md = '```latex\n\\begin{align}\na &= b\n\\end{align}\n\\[x\\]\n```\n\nuse `\\(x\\)` literally';
        expect(normalizeMarkdownMath(md)).toBe(md);
    });

    it('keeps prices as text but pairs real inline math', () => {
        expect(normalizeMarkdownMath('It costs $5 and $10 today.')).toBe('It costs \\$5 and \\$10 today.');
        expect(normalizeMarkdownMath('Inline $E=mc^2$ and $a*b*c$.')).toBe('Inline $E=mc^2$ and $a*b*c$.');
        expect(normalizeMarkdownMath('Already \\$5 escaped')).toBe('Already \\$5 escaped');
    });

    it('numbers labels the way KaTeX paints them and resolves references', () => {
        const md = [
            'See \\eqref{eq:b} and \\ref{eq:a}.',
            '\\begin{equation}\\label{eq:a}\ne = 1\n\\end{equation}',
            '\\begin{align}\na &= b \\nonumber \\\\\nc &= d \\label{eq:b}\n\\end{align}',
            '$$ \\eqref{eq:a} $$ and \\eqref{missing}',
        ].join('\n\n');
        const out = normalizeMarkdownMath(md);
        expect(out).toContain('See (2) and 1.');
        expect(out).toContain('\\text{(1)}');
        expect(out).toContain('and (??)');
        expect(out).not.toContain('\\label');
        expect(out).toContain('\\nonumber');
        for (const tex of displayBlocks(out)) expect(katexOk(tex)).toBe(true);
    });
});
