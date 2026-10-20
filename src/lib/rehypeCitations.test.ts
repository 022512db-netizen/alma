import { describe, expect, it } from 'vitest';
import { unified } from 'unified';
import remarkParse from 'remark-parse';
import remarkGfm from 'remark-gfm';
import remarkRehype from 'remark-rehype';
import rehypeRaw from 'rehype-raw';
import { toHtml } from 'hast-util-to-html';
import type { Root } from 'hast';
import { rehypeCitations } from './rehypeCitations';

const render = (md: string, indices: number[] = [1, 2, 3]) => {
    const processor = unified()
        .use(remarkParse)
        .use(remarkGfm)
        .use(remarkRehype, { allowDangerousHtml: true })
        .use(rehypeRaw)
        .use(rehypeCitations, { indices: new Set(indices) });
    return toHtml(processor.runSync(processor.parse(md)) as Root);
};

describe('rehypeCitations', () => {
    it('turns known markers into citation elements', () => {
        expect(render('Fact [1] and more [2,3].')).toBe(
            '<p>Fact <alma-citation data-citation-index="1"></alma-citation> and more <alma-citation data-citation-index="2"></alma-citation><alma-citation data-citation-index="3"></alma-citation>.</p>'
        );
    });

    it('expands ranges and drops unknown indices', () => {
        expect(render('See [1-3] [9].', [1, 3])).toBe(
            '<p>See <alma-citation data-citation-index="1"></alma-citation><alma-citation data-citation-index="3"></alma-citation> [9].</p>'
        );
    });

    it('leaves code, links and markdown links alone', () => {
        const html = render('`[1]`\n\n```\n[2]\n```\n\n[1](https://example.com) and <a href="#">[3]</a>');
        expect(html).not.toContain('alma-citation');
    });

    it('handles markers inside table cells with raw <br>', () => {
        const html = render('| a | b |\n|---|---|\n| x [1]<br>y | [2] |');
        expect(html.match(/alma-citation data/g)).toHaveLength(2);
    });

    it('does nothing without search results', () => {
        expect(render('Fact [1].', [])).toBe('<p>Fact [1].</p>');
    });
});
