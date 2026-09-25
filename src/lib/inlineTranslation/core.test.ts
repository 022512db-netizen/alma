// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { inlineTranslationCore } from './core';

function select(doc: Document, startNode: Node, startOffset: number, endNode: Node, endOffset: number): Range {
    const range = doc.createRange();
    range.setStart(startNode, startOffset);
    range.setEnd(endNode, endOffset);
    return range;
}

describe('inline translation core', () => {
    it('splits a selection into one segment per block and writes each back in place', () => {
        document.body.innerHTML = '<div id="m"><p>Hello <b>brave</b> world.</p><p>Second paragraph here.</p><pre>code stays</pre></div>';
        const core = inlineTranslationCore(document, { markClass: 'mark' });
        const [p1, p2, pre] = Array.from(document.querySelectorAll('#m > *'));
        const range = select(document, p1.firstChild!, 0, pre.firstChild!, 4);
        const prepared = core.prepare(range)!;
        expect(prepared.segments).toEqual(['Hello brave world.', 'Second paragraph here.']);

        expect(core.apply(prepared.jobId, ['你好，勇敢的世界。', '这里是第二段。'])).toBe(true);
        expect(p1.textContent).toBe('你好，勇敢的世界。');
        expect(p2.textContent).toBe('这里是第二段。');
        expect(pre.textContent).toBe('code stays');
        expect(document.querySelectorAll('.mark[data-alma-translation]')).toHaveLength(2);

        core.revert(prepared.jobId);
        expect(document.getElementById('m')!.innerHTML).toBe('<p>Hello <b>brave</b> world.</p><p>Second paragraph here.</p><pre>code stays</pre>');
    });

    it('leaves translate="no" text alone, like a code view\'s line-number gutter', () => {
        document.body.innerHTML =
            '<div id="v"><div><span translate="no">1</span><span style="display:block">First line.</span></div><div><span translate="no">2</span><span style="display:block">Second line.</span></div></div>';
        const core = inlineTranslationCore(document);
        const rows = document.querySelectorAll('#v > div');
        const range = select(document, rows[0].lastChild!.firstChild!, 0, rows[1].lastChild!.firstChild!, 12);
        const prepared = core.prepare(range)!;
        expect(prepared.segments).toEqual(['First line.', 'Second line.']);
        core.apply(prepared.jobId, ['第一行。', '第二行。']);
        expect(rows[1].textContent).toBe('2第二行。');
    });

    it('keeps the untouched head and tail of a partially selected text node', () => {
        document.body.innerHTML = '<p id="p">alpha beta gamma delta</p>';
        const core = inlineTranslationCore(document);
        const text = document.getElementById('p')!.firstChild as Text;
        const prepared = core.prepare(select(document, text, 6, text, 16))!;
        expect(prepared.segments).toEqual(['beta gamma']);
        core.apply(prepared.jobId, ['贝塔 伽马']);
        expect(document.getElementById('p')!.textContent).toBe('alpha 贝塔 伽马 delta');
        // The node the framework created is the one that kept the head.
        expect(text.data).toBe('alpha ');
        core.revert(prepared.jobId);
        expect(document.getElementById('p')!.textContent).toBe('alpha beta gamma delta');
        expect(text.data).toBe('alpha beta gamma delta');
        expect(document.getElementById('p')!.childNodes).toHaveLength(1);
    });

    it('refuses to apply once the staged nodes left the document, and a click reverts', () => {
        document.body.innerHTML = '<p id="p">Some words</p>';
        const core = inlineTranslationCore(document);
        const p = document.getElementById('p')!;
        const staged = core.prepare(select(document, p.firstChild!, 0, p.firstChild!, 10))!;
        p.textContent = 'rerendered';
        expect(core.apply(staged.jobId, ['一些词'])).toBe(false);
        core.cancel(staged.jobId);

        const again = core.prepare(select(document, p.firstChild!, 0, p.firstChild!, 10))!;
        core.apply(again.jobId, ['重新渲染']);
        const unbind = core.bindRevertOnClick();
        const span = document.querySelector('[data-alma-translation]')!;
        expect(core.jobAt(span.firstChild)).toBe(again.jobId);
        span.dispatchEvent(new MouseEvent('click', { bubbles: true }));
        expect(p.textContent).toBe('rerendered');
        expect(document.querySelector('[data-alma-translation]')).toBeNull();
        unbind();
    });

    it('returns null for whitespace-only or code-only selections', () => {
        document.body.innerHTML = '<p id="p">   </p><pre id="c">let x = 1;</pre>';
        const core = inlineTranslationCore(document);
        const p = document.getElementById('p')!;
        const c = document.getElementById('c')!;
        expect(core.prepare(select(document, p.firstChild!, 0, p.firstChild!, 3))).toBeNull();
        expect(core.prepare(select(document, c.firstChild!, 0, c.firstChild!, 10))).toBeNull();
    });
});
