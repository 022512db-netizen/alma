import type { Element, Root } from 'hast';

const SKIP_TAGS = new Set(['code', 'pre', 'script', 'style', 'svg', 'math', 'mjx-container']);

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

const hasClassName = (node: Element, className: string): boolean => {
    const raw = node.properties?.className;
    if (Array.isArray(raw)) return raw.includes(className);
    return typeof raw === 'string' && raw.split(/\s+/).includes(className);
};

const shouldSkipElement = (node: Element): boolean => SKIP_TAGS.has(node.tagName) || hasClassName(node, 'animate-fade-in');

const transformElement = (node: Element) => {
    if (!node.children || shouldSkipElement(node)) return;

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
        if (child.type === 'element' && !shouldSkipElement(child)) {
            walkElements(child);
        }
    }
};

// LobeHub-compatible word fade, with Alma-specific exclusions for code/math
// renderers that do their own async DOM replacement. We recurse through inline
// markdown elements instead of enumerating every tag, so links/emphasis fade too.
export function rehypeStreamAnimated() {
    return (tree: Root) => {
        walkElements(tree);
    };
}
