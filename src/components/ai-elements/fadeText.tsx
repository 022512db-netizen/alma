import type { Element, Root } from 'hast';

const FADE_TAGS = new Set(['p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'li', 'strong']);

type WordSegmenter = { segment(input: string): Iterable<{ segment: string }> };
const SegmenterCtor = (Intl as unknown as { Segmenter?: new (locale: string, opts: { granularity: string }) => WordSegmenter }).Segmenter;
const segmenter: WordSegmenter | null = SegmenterCtor ? new SegmenterCtor('zh', { granularity: 'word' }) : null;

const segmentText = (value: string): string[] => {
    if (!value) return [];
    if (!segmenter) return value.split(/(\s+)/).filter(Boolean);
    return Array.from(segmenter.segment(value))
        .map(segment => segment.segment)
        .filter(Boolean);
};

const createFadeSpan = (value: string): Element => ({
    type: 'element',
    tagName: 'span',
    properties: {
        className: 'animate-fade-in',
    },
    children: [
        {
            type: 'text',
            value,
        },
    ],
});

const transformElement = (node: Element) => {
    if (!FADE_TAGS.has(node.tagName) || !node.children) return;

    const children: Element['children'] = [];
    for (const child of node.children) {
        if (child.type !== 'text') {
            children.push(child);
            continue;
        }

        for (const segment of segmentText(child.value)) {
            children.push(createFadeSpan(segment));
        }
    }
    node.children = children;
};

const walkElements = (node: Root | Element) => {
    if (node.type === 'element') transformElement(node);

    for (const child of node.children) {
        if (child.type === 'element') {
            walkElements(child);
        }
    }
};

// LobeHub-compatible word fade: split direct text children in markdown text
// containers into span.animate-fade-in nodes during rehype. Streamdown then
// memoizes markdown blocks, so completed blocks keep stable DOM.
export function rehypeStreamAnimated() {
    return (tree: Root) => {
        walkElements(tree);
    };
}
