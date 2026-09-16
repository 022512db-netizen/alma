import { Children, cloneElement, Fragment, isValidElement, type ReactNode, type FC } from 'react';
import { useStreamingContext } from './streaming-context';

// Word-level fade-in via Streamdown `components` overrides. Walks the React
// children tree and wraps each word in a <span class="alma-fade-word">. CSS
// (.streaming-response .alma-fade-word) handles the fade animation.
//
// We use the components-prop path instead of a rehype plugin because:
//  - Streamdown caches its unified pipeline by plugin function NAME (see
//    fe.generateCacheKey in node_modules/streamdown), so anonymous factory-
//    returned plugins are unreliable cache keys.
//  - Our spans here can never be stripped by rehype-harden — they're React
//    children, not hast nodes.

type WordSegmenter = { segment(input: string): Iterable<{ segment: string; isWordLike?: boolean }> };
const SegmenterCtor = (Intl as unknown as { Segmenter?: new (locale: string, opts: { granularity: string }) => WordSegmenter }).Segmenter;
const segmenter: WordSegmenter | null = SegmenterCtor ? new SegmenterCtor('zh', { granularity: 'word' }) : null;

// "fade" = anything that's visible and worth animating: words AND punctuation.
// Pure whitespace stays as plain text (invisible — no point animating it,
// and skipping spaces halves the DOM-node count).
const isWhitespace = (s: string) => /^\s+$/.test(s);

// Web-search citation markers like [4], [1,2,3], [1-3]. These must stay as ONE token —
// the CJK word segmenter would otherwise split "[4]" into "[", "4", "]" across separate
// fade-word spans, and the post-render citation TreeWalker (response-with-citations) only
// matches "[N]" within a single text node, so split citations never become clickable links.
const CITATION_TOKEN = /\[\d+(?:\s*[-,]\s*\d+)*\](?!\()/g;

const segmentChunk = (chunk: string, out: Array<{ value: string; fade: boolean }>) => {
    if (!chunk) return;
    if (!segmenter) {
        for (const v of chunk.split(/(\s+)/)) {
            if (v) out.push({ value: v, fade: !isWhitespace(v) });
        }
        return;
    }
    for (const seg of segmenter.segment(chunk)) {
        if (seg.segment) out.push({ value: seg.segment, fade: !isWhitespace(seg.segment) });
    }
};

const splitText = (value: string): Array<{ value: string; fade: boolean }> => {
    if (!value) return [];
    const out: Array<{ value: string; fade: boolean }> = [];
    let last = 0;
    CITATION_TOKEN.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = CITATION_TOKEN.exec(value)) !== null) {
        segmentChunk(value.slice(last, m.index), out);
        out.push({ value: m[0], fade: true }); // keep the citation marker atomic
        last = m.index + m[0].length;
    }
    segmentChunk(value.slice(last), out);
    return out;
};

// Position-based keys: when the parent re-renders with grown text (e.g.
// "hello worl" → "hello world"), React reconciles by key first. Stable keys
// per position keep existing DOM nodes (and avoid replaying their fade-in)
// while only newly appearing positions get fresh mounts.
const renderTextAsSpans = (text: string): ReactNode => {
    const parts = splitText(text);
    if (parts.length === 0) return text;
    return parts.map((p, i) => {
        if (!p.fade) return <Fragment key={`t${i}`}>{p.value}</Fragment>;
        return (
            <span key={`w${i}`} className="alma-fade-word">
                {p.value}
            </span>
        );
    });
};

// Recursively walk a React subtree, wrapping text nodes in fading spans.
// Skips known leaf elements that shouldn't be split (code, pre, math, img).
const SKIP_TAGS = new Set(['code', 'pre', 'math', 'mjx-container', 'svg']);

export const fadeWalk = (node: ReactNode): ReactNode => {
    if (node === null || node === undefined || typeof node === 'boolean') return node;
    if (typeof node === 'string') return renderTextAsSpans(node);
    if (typeof node === 'number') return node;
    if (Array.isArray(node)) {
        return Children.map(node, (child, i) => <Fragment key={i}>{fadeWalk(child)}</Fragment>);
    }
    if (isValidElement(node)) {
        const props = node.props as { children?: ReactNode } | undefined;
        // Skip elements whose children we shouldn't tokenize (code blocks etc).
        // Element type can be a string ('code') or a React component — only check string types.
        if (typeof node.type === 'string' && SKIP_TAGS.has(node.type)) return node;
        if (props?.children !== undefined) {
            return cloneElement(node, undefined, fadeWalk(props.children));
        }
    }
    return node;
};

// Build component overrides for Streamdown that fade words inside block-level
// text containers. Pass through other props/children unchanged.
//
// ONLY override `p`. A `components` override REPLACES Streamdown's own component
// for that tag (Streamdown merges `{...defaults, ...userComponents}`), and
// Streamdown applies its layout/typography classes *inside* those default
// components. Streamdown's `p` is bare (`<p className={t}>`), so replacing it
// loses nothing — but its `h1`-`h6` carry `text-3xl`/`text-xl`…, its `li`
// carries `[&>p]:inline` (needed because `ol`/`ul` use `list-inside`), and its
// `blockquote` carries `border-l-4`/padding. Overriding any of those stripped
// the class: headings rendered flat and — the bug users hit — loose-list `<p>`
// children dropped BELOW the `list-inside` marker, detaching "1." / "2." from
// their text. See postmortem: streamdown-list-marker-detached.
//
// We don't lose word-fade elsewhere: `fadeWalk` recurses through the WHOLE
// subtree, so bold/italic/links/etc. inside a faded `<p>` still fade. Headings,
// lists and blockquotes (which have no `.alma-fade-word` inside) fall back to
// the block-level `streamingTextReveal` / `streamingListReveal` CSS fade — the
// `:not(:has(.alma-fade-word))` branch in index.css exists for exactly this.
const FADE_TAGS = ['p'] as const;
type FadeTag = (typeof FADE_TAGS)[number];

// Use `any` props because Streamdown/react-markdown types each tag override
// with that tag's exact intrinsic-element props, but we want one helper that
// works for all of them. Runtime is fine — we just spread props through.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
const makeFader = (Tag: FadeTag): FC<any> => {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const Component: FC<any> = ({ children, ...rest }) => {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const TagAny = Tag as any;
        // Only a message that is still showing its streaming effects gets the
        // per-word spans (the CSS animates them under .streaming-response and
        // nowhere else). Completed history used to carry them inert — a long
        // reply is ~3k extra spans, a quarter of a big thread's DOM, paid on
        // every row mount while scrolling. The provider flips this flag at the
        // same moment it drops .streaming-response, so the swap is invisible.
        const streaming = useStreamingContext();
        return <TagAny {...rest}>{streaming ? fadeWalk(children) : children}</TagAny>;
    };
    Component.displayName = `Fade(${Tag})`;
    return Component;
};

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export const fadeComponents: Record<FadeTag, FC<any>> = Object.fromEntries(FADE_TAGS.map(t => [t, makeFader(t)])) as Record<FadeTag, FC<any>>;
