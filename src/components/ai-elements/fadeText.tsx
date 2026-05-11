import type { Element, Root } from 'hast';

const SKIP_TAGS = new Set(['code', 'pre', 'script', 'style', 'svg', 'table', 'math', 'mjx-container']);

const segmentText = (value: string): string[] => {
    if (!value) return [];
    return Array.from(value);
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

const hasClassName = (node: Element, className: string, exact = true): boolean => {
    const raw = node.properties?.className;
    if (Array.isArray(raw)) return raw.some(value => (exact ? value === className : String(value).includes(className)));
    return typeof raw === 'string' && (exact ? raw.split(/\s+/).includes(className) : raw.includes(className));
};

const shouldSkipElement = (node: Element): boolean =>
    SKIP_TAGS.has(node.tagName) || hasClassName(node, 'katex', false) || hasClassName(node, 'animate-fade-in');

const transformElement = (node: Element) => {
    if (!node.children || shouldSkipElement(node)) return;

    const children: Element['children'] = [];
    for (const child of node.children) {
        if (child.type === 'element') {
            if (!shouldSkipElement(child)) {
                transformElement(child);
            }
            children.push(child);
            continue;
        }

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
    if (node.type === 'element') {
        transformElement(node);
        return;
    }

    for (const child of node.children) {
        if (child.type === 'element' && !shouldSkipElement(child)) {
            transformElement(child);
        }
    }
};

// LobeHub-compatible character fade, with Alma-specific exclusions for code/math
// renderers that do their own async DOM replacement. Splitting text into
// characters keeps adjacent tokens visually connected when the smoother commits
// one or two characters per frame.
export function rehypeStreamAnimated() {
    return (tree: Root) => {
        walkElements(tree);
    };
}
