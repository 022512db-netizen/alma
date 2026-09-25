/**
 * In-place, temporary translation of a DOM selection.
 *
 * The selected text is split into one segment per block (paragraph, list
 * item, heading, cell…), each segment is translated, and the translation is
 * written back where the original stood: the covered text nodes are emptied
 * and a marked span carrying the translation goes in front of the first one.
 * Clicking the span puts the original back. Nothing is copied, stored or
 * sent to the conversation — the page just reads in the user's language
 * until they click, navigate away or the view re-renders.
 *
 * Written against the DOM only, with no imports, because the same function
 * is serialised (`String(inlineTranslationCore)`) and run inside the
 * embedded browser's guest page, where the renderer's modules do not exist.
 * Keep it self-contained: no module-scope references, no helpers.
 *
 * React safety (the chat surface): the nodes React created are never moved
 * or removed — only their `nodeValue` changes and a new sibling is inserted
 * before one of them. Text nodes we create by splitting are ours to remove.
 * A re-render that rewrites the text is allowed to win; `revert` then no-ops
 * on nodes that are gone.
 */
export interface InlineTranslationPrepared {
    jobId: string;
    /** One entry per block-level run inside the selection, in document order. */
    segments: string[];
}

export interface InlineTranslationCore {
    /** Read the selection and stage it; returns null when nothing translatable is covered. */
    prepare: (range: Range) => InlineTranslationPrepared | null;
    /** Write the translations into the staged job. Returns false when the job is gone or its nodes left the document. */
    apply: (jobId: string, translations: string[]) => boolean;
    /** Put the original text back. */
    revert: (jobId: string) => void;
    revertAll: () => void;
    /** Drop a staged job that never got applied. */
    cancel: (jobId: string) => void;
    /** The job a node belongs to, if it sits inside a translation span. */
    jobAt: (node: Node | null) => string | null;
    /** A plain click on a translation span puts the original back; a drag-select over it does not. Returns the unbind. */
    bindRevertOnClick: () => () => void;
}

export const INLINE_TRANSLATION_ATTR = 'data-alma-translation';

export function inlineTranslationCore(doc: Document, options?: { markClass?: string; markStyle?: string; revertTitle?: string }): InlineTranslationCore {
    const ATTR = 'data-alma-translation';
    const SKIP = /^(PRE|CODE|SCRIPT|STYLE|TEXTAREA|INPUT|SVG|MATH|KBD|SAMP)$/;
    const INLINE = /^(inline|inline-block|inline-flex|inline-grid|contents|ruby|ruby-text)$/;
    const markClass = options && options.markClass ? options.markClass : '';
    const markStyle = options && options.markStyle ? options.markStyle : '';
    const revertTitle = options && options.revertTitle ? options.revertTitle : '';

    interface Part {
        node: Text;
        start: number;
        end: number;
    }
    interface Segment {
        block: Element;
        parts: Part[];
        text: string;
    }
    interface Restore {
        base: Text;
        original: string;
        created: Text[];
    }
    interface Job {
        segments: Segment[];
        restores: Restore[];
        spans: HTMLElement[];
        applied: boolean;
    }

    const jobs = new Map<string, Job>();
    let counter = 0;
    const win = doc.defaultView;

    function isSkipped(el: Element | null): boolean {
        while (el) {
            // translate="no" is the standard opt-out (line-number gutters, product names).
            if (SKIP.test(el.tagName) || el.hasAttribute(ATTR) || el.getAttribute('translate') === 'no') return true;
            el = el.parentElement;
        }
        return false;
    }

    function blockOf(node: Node): Element {
        let el: Element | null = node.nodeType === 1 ? (node as Element) : node.parentElement;
        while (el && el !== doc.body) {
            const display = win ? win.getComputedStyle(el).display : 'block';
            if (!INLINE.test(display)) return el;
            el = el.parentElement;
        }
        return el || doc.body;
    }

    function collect(range: Range): Segment[] {
        const root = range.commonAncestorContainer;
        const parts: Part[] = [];
        const push = (node: Text) => {
            if (isSkipped(node.parentElement)) return;
            const start = node === range.startContainer ? range.startOffset : 0;
            const end = node === range.endContainer ? range.endOffset : node.data.length;
            if (end <= start) return;
            if (!node.data.slice(start, end).trim()) return;
            parts.push({ node, start, end });
        };
        if (root.nodeType === 3) {
            push(root as Text);
        } else {
            const walker = doc.createTreeWalker(root, 4 /* SHOW_TEXT */);
            let current = walker.nextNode();
            while (current) {
                if (range.intersectsNode(current)) push(current as Text);
                current = walker.nextNode();
            }
        }
        const segments: Segment[] = [];
        for (const part of parts) {
            const block = blockOf(part.node);
            const last = segments[segments.length - 1];
            const text = part.node.data.slice(part.start, part.end);
            if (last && last.block === block) {
                last.parts.push(part);
                last.text += text;
            } else {
                segments.push({ block, parts: [part], text });
            }
        }
        return segments.filter(s => s.text.trim().length > 0);
    }

    function revertJob(job: Job) {
        for (const span of job.spans) {
            if (span.parentNode) span.parentNode.removeChild(span);
        }
        for (const r of job.restores) {
            for (const created of r.created) {
                if (created.parentNode) created.parentNode.removeChild(created);
            }
            if (r.base.isConnected) r.base.nodeValue = r.original;
        }
        job.spans = [];
        job.restores = [];
    }

    function makeSpan(jobId: string, text: string): HTMLElement {
        const span = doc.createElement('span');
        span.setAttribute(ATTR, jobId);
        if (markClass) span.className = markClass;
        if (markStyle) span.setAttribute('style', markStyle);
        if (revertTitle) span.title = revertTitle;
        span.textContent = text;
        return span;
    }

    const core: InlineTranslationCore = {
        prepare(range) {
            const segments = collect(range);
            if (!segments.length) return null;
            const jobId = 't' + Date.now().toString(36) + (++counter).toString(36);
            jobs.set(jobId, { segments, restores: [], spans: [], applied: false });
            return { jobId, segments: segments.map(s => s.text.replace(/\s+/g, ' ').trim()) };
        },
        apply(jobId, translations) {
            const job = jobs.get(jobId);
            if (!job || job.applied) return false;
            if (translations.length !== job.segments.length) return false;
            for (const s of job.segments) {
                for (const p of s.parts) if (!p.node.isConnected) return false;
            }
            job.applied = true;
            job.segments.forEach((segment, i) => {
                const translated = translations[i];
                let first: Text | null = null;
                for (const part of segment.parts) {
                    const base = part.node;
                    const original = base.data;
                    const created: Text[] = [];
                    let covered: Text = base;
                    if (part.start > 0) {
                        covered = base.splitText(part.start);
                        created.push(covered);
                    }
                    const coveredLength = part.end - part.start;
                    if (coveredLength < covered.data.length) {
                        created.push(covered.splitText(coveredLength));
                    }
                    covered.nodeValue = '';
                    job.restores.push({ base, original, created });
                    if (!first) first = covered;
                }
                if (first && first.parentNode) {
                    // Keep the original's edge whitespace so the translation
                    // does not glue itself to neighbouring words.
                    const lead = /^\s/.test(segment.text) ? ' ' : '';
                    const trail = /\s$/.test(segment.text) ? ' ' : '';
                    const span = makeSpan(jobId, lead + translated + trail);
                    first.parentNode.insertBefore(span, first);
                    job.spans.push(span);
                }
            });
            return true;
        },
        revert(jobId) {
            const job = jobs.get(jobId);
            if (!job) return;
            revertJob(job);
            jobs.delete(jobId);
        },
        revertAll() {
            for (const [id, job] of jobs) {
                revertJob(job);
                jobs.delete(id);
            }
        },
        cancel(jobId) {
            const job = jobs.get(jobId);
            if (job && !job.applied) jobs.delete(jobId);
        },
        jobAt(node) {
            let el: Element | null = node ? (node.nodeType === 1 ? (node as Element) : node.parentElement) : null;
            while (el) {
                const id = el.getAttribute(ATTR);
                if (id) return jobs.has(id) ? id : null;
                el = el.parentElement;
            }
            return null;
        },
        bindRevertOnClick() {
            const onClick = (e: Event) => {
                const selection = doc.getSelection();
                if (selection && !selection.isCollapsed) return;
                const id = core.jobAt(e.target as Node);
                if (!id) return;
                e.preventDefault();
                e.stopPropagation();
                core.revert(id);
            };
            doc.addEventListener('click', onClick, true);
            return () => doc.removeEventListener('click', onClick, true);
        },
    };
    return core;
}
